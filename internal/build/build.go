// Package build is the orchestrator: it runs every stage of every chapter (narrate, picture, chapter encode) in
// parallel pools with caching, then joins the chapters and writes the outputs.
package build

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/2SSK/demoreel/internal/cache"
	"github.com/2SSK/demoreel/internal/chrome"
	"github.com/2SSK/demoreel/internal/derr"
	"github.com/2SSK/demoreel/internal/edit"
	"github.com/2SSK/demoreel/internal/spec"
	"github.com/2SSK/demoreel/internal/tools"
	"github.com/2SSK/demoreel/internal/voice"
)

// Output kinds for Options.Only.
const (
	OnlyVideo = "video"
	OnlyPPTX  = "pptx"
	OnlyHTML  = "html"
)

// Options control a build.
type Options struct {
	Chapter       string   // build only this chapter, written as out/preview/<id>.mp4
	Only          []string // subset of outputs: video, pptx, html (empty = all)
	Fresh         bool     // re-record every browser chapter
	FreshChapters []string // re-record these browser chapters
	Draft         bool     // use the fast piper voice instead of the spec's voice
	OutDir        string   // overrides spec output.dir
	Jobs          int      // CPU budget: how many cores the build may keep busy (default: half the cores)
	Logger        *slog.Logger
	Progress      func(Event)
}

// Hooks let later packages (deck, player, browser recorder) plug in without import cycles.
type Hooks struct {
	Record func(ctx context.Context, b *Builder, ch *spec.Chapter, dir string) (any, error)
	PPTX   func(ctx context.Context, b *Builder, r *Result, out string) error
	Player func(b *Builder, r *Result, out string) error
}

// DefaultHooks is set by packages that register outputs (see cmd/demoreel).
var DefaultHooks Hooks

// Builder holds one build's state.
type Builder struct {
	Spec   *spec.Spec
	Tools  *tools.Tools
	Opts   Options
	Cache  *cache.Store
	Report *Report
	Log    *slog.Logger
	Voice  spec.Voice
	Assets string // slide assets dir
	hooks  Hooks

	voiceSem, pageSem, recSem, ffSem chan struct{}

	slideOnce sync.Once
	slideBr   *chrome.Browser
	slideErr  error
	recOnce   sync.Once
	recBr     *chrome.Browser
	recErr    error

	visMu   sync.Mutex
	visuals map[string]Visuals

	keepMu sync.Mutex
	keep   map[string]bool
	done   int
	doneMu sync.Mutex
}

// Visuals are the cache dirs holding a chapter's still layout and title card, for the deck.
type Visuals struct {
	StillDir string // has still.png + layout.json (slide chapters)
	CardDir  string // has card.png + layout.json (chapters with a title card)
}

func (b *Builder) setVisuals(id, stillDir string, card *cache.Entry) {
	v := Visuals{StillDir: stillDir}
	if card != nil {
		v.CardDir = card.Dir
	}
	b.visMu.Lock()
	b.visuals[id] = v
	b.visMu.Unlock()
}

// VisualsFor returns a chapter's visuals.
func (b *Builder) VisualsFor(id string) Visuals {
	b.visMu.Lock()
	defer b.visMu.Unlock()
	return b.visuals[id]
}

// ChapterResult is one finished chapter.
type ChapterResult struct {
	ID          string       `json:"id"`
	Index       int          `json:"index"`
	Title       string       `json:"title"`
	Kind        string       `json:"kind"`
	Path        string       `json:"-"`
	Seconds     float64      `json:"seconds"`
	NarrationAt float64      `json:"narrationAt"` // within the chapter
	CardSeconds float64      `json:"cardSeconds"`
	Spans       []voice.Span `json:"-"`
	Written     string       `json:"-"`
	Still       string       `json:"-"`
	Start       float64      `json:"start"` // in the final video
}

// Result is a finished build.
type Result struct {
	Chapters []*ChapterResult
	Cues     []edit.Cue
	Total    float64
	Outputs  map[string]string
	Report   *Report
}

// DefaultJobs is half the CPU cores (at least 1), so a build never takes the whole machine.
func DefaultJobs() int { return max(1, runtime.NumCPU()/2) }

// New prepares a builder.
func New(s *spec.Spec, t *tools.Tools, opts Options) *Builder {
	log := opts.Logger
	if log == nil {
		log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	v := s.Voice
	if opts.Draft {
		v = spec.Voice{Provider: "piper", Name: spec.DefaultPiperVoice, Speed: v.Speed, SentenceGap: v.SentenceGap,
			ParagraphGap: v.ParagraphGap, Loudness: v.Loudness}
	}
	jobs := opts.Jobs
	if jobs <= 0 {
		jobs = DefaultJobs()
	}
	LimitCPUs(jobs)
	voicePool := jobs
	switch v.Provider {
	case "kokoro":
		voicePool = max(1, jobs/voice.KokoroThreads())
	case "elevenlabs":
		voicePool = 4 // network-bound
	}
	root := filepath.Join(s.Dir, ".demoreel")
	return &Builder{
		Spec:     s,
		Tools:    t,
		Opts:     opts,
		Cache:    &cache.Store{Root: filepath.Join(root, "cache")},
		Report:   &Report{SchemaVersion: 1, BuildID: cache.RandomID(), Spec: s.File, Status: "running", Tools: map[string]string{}, Outputs: map[string]string{}},
		Log:      log,
		Voice:    v,
		Assets:   filepath.Join(root, "assets"),
		hooks:    DefaultHooks,
		voiceSem: make(chan struct{}, voicePool),
		pageSem:  make(chan struct{}, min(4, max(1, jobs/2))),
		recSem:   make(chan struct{}, 1),
		ffSem:    make(chan struct{}, max(1, jobs/tools.EncodeThreads)),
		keep:     map[string]bool{},
		visuals:  map[string]Visuals{},
	}
}

func acquire(ctx context.Context, sem chan struct{}) error {
	select {
	case sem <- struct{}{}:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("wait for worker: %w", ctx.Err())
	}
}

func release(sem chan struct{}) { <-sem }

func (b *Builder) emit(e Event) {
	if b.Opts.Progress != nil {
		b.Opts.Progress(e)
	}
}

func (b *Builder) warn(w ...*derr.Error) {
	for _, x := range w {
		b.Report.warn(x)
		b.emit(Event{Type: "warning", Chapter: x.Chapter, Warning: x})
	}
}

// OutDir is the absolute output folder.
func (b *Builder) OutDir() string {
	if b.Opts.OutDir != "" {
		abs, _ := filepath.Abs(b.Opts.OutDir)
		return abs
	}
	return b.Spec.Resolve(b.Spec.Output.Dir)
}

func (b *Builder) wants(kind string) bool {
	if len(b.Opts.Only) == 0 {
		return true
	}
	for _, o := range b.Opts.Only {
		if o == kind {
			return true
		}
	}
	return false
}

// cached runs a cached stage: Get, or Put with fn. It records timing and the entry for pruning.
func (b *Builder) cached(ctx context.Context, chapter, stage string, inputs any, force bool,
	fn func(dir string) (any, error)) (*cache.Entry, error) {
	key := cache.Key(map[string]any{"stage": stage, "inputs": inputs})
	b.keepMu.Lock()
	b.keep[cache.ID(chapter, stage, key)] = true
	b.keepMu.Unlock()
	start := time.Now()
	if !force {
		if e, ok := b.Cache.Get(chapter, stage, key); ok {
			b.Report.addStage(StageTiming{Stage: stage, Chapter: chapter, Cached: true})
			b.emit(Event{Type: "stage-end", Stage: stage, Chapter: chapter, Cached: true})
			return e, nil
		}
	} else if e, ok := b.Cache.Get(chapter, stage, key); ok {
		_ = os.RemoveAll(e.Dir)
	}
	if ctx.Err() != nil {
		return nil, fmt.Errorf("%s: %w", stage, ctx.Err())
	}
	b.emit(Event{Type: "stage-start", Stage: stage, Chapter: chapter})
	e, err := b.Cache.Put(chapter, stage, key, inputs, nil, fn)
	ms := time.Since(start).Milliseconds()
	if err != nil {
		return nil, err
	}
	b.Report.addStage(StageTiming{Stage: stage, Chapter: chapter, Ms: ms})
	b.emit(Event{Type: "stage-end", Stage: stage, Chapter: chapter, Ms: ms})
	b.Log.Debug("stage done", "stage", stage, "chapter", chapter, "ms", ms)
	return e, nil
}

// Run executes the build.
func (b *Builder) Run(ctx context.Context) (*Result, error) {
	b.Report.StartedAt = time.Now().UTC()
	res, err := b.run(ctx)
	b.Report.FinishedAt = time.Now().UTC()
	switch {
	case err == nil:
		b.Report.Status = "succeeded"
	case errors.Is(err, context.Canceled):
		b.Report.Status = "cancelled"
		b.Report.Error = derr.New(derr.Cancelled, "build cancelled")
	default:
		b.Report.Status = "failed"
		b.Report.Error = derr.As(err)
	}
	b.closeBrowsers()
	if b.Opts.Chapter == "" {
		if out := b.OutDir(); os.MkdirAll(out, 0o750) == nil {
			_ = b.Report.Write(filepath.Join(out, "build-report.json"))
		}
	}
	return res, err
}

func (b *Builder) closeBrowsers() {
	if b.slideBr != nil {
		b.slideBr.Close()
	}
	if b.recBr != nil {
		b.recBr.Close()
	}
}

func (b *Builder) chapters() ([]int, error) {
	var idx []int
	for i := range b.Spec.Chapters {
		if b.Opts.Chapter == "" || b.Spec.Chapters[i].ID == b.Opts.Chapter {
			idx = append(idx, i)
		}
	}
	if len(idx) == 0 {
		return nil, derr.New(derr.SpecInvalidField, "no chapter with id %q", b.Opts.Chapter).
			WithHint("Use one of the chapter ids in the spec.")
	}
	return idx, nil
}

func (b *Builder) run(ctx context.Context) (*Result, error) {
	if err := b.preflight(ctx); err != nil {
		return nil, err
	}
	if err := slidesWriteAssets(b.Assets); err != nil {
		return nil, err
	}
	if w := themeWarning(b.Spec); w != nil {
		b.warn(w)
	}
	idx, err := b.chapters()
	if err != nil {
		return nil, err
	}
	results := make([]*ChapterResult, len(idx))
	g, gctx := errgroup.WithContext(ctx)
	for k, i := range idx {
		g.Go(func() error {
			r, err := b.chapter(gctx, i)
			if err != nil {
				return err
			}
			results[k] = r
			b.doneMu.Lock()
			b.done++
			done := b.done
			b.doneMu.Unlock()
			b.emit(Event{Type: "chapter-done", Chapter: r.ID, Done: done, Total: len(idx)})
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return nil, err //nolint:wrapcheck // our own goroutines' errors, already wrapped
	}
	return b.finish(ctx, results)
}

// preflight checks tools before any work.
func (b *Builder) preflight(ctx context.Context) error {
	t := b.Tools
	if t.FFmpeg == "" || t.FFprobe == "" {
		return derr.New(derr.ToolMissing, "ffmpeg/ffprobe not found").WithHint("Install ffmpeg (6 or newer), or set DEMOREEL_FFMPEG.")
	}
	if t.Chrome == "" {
		return derr.New(derr.ToolMissing, "Chrome or Chromium not found").WithHint("Install Google Chrome or Chromium, or set DEMOREEL_CHROME.")
	}
	p, err := voice.Get(t, b.Voice)
	if err != nil {
		return err
	}
	if err := p.Check(ctx, b.Voice); err != nil {
		return err
	}
	b.Report.Tools["ffmpeg"] = t.Version(ctx, t.FFmpeg, "-version")
	b.Report.Tools["chrome"] = t.Version(ctx, t.Chrome, "--version")
	fp, _ := p.Fingerprint(ctx, b.Voice)
	b.Report.Tools["voice"] = fp
	return nil
}

func (b *Builder) slideBrowser(ctx context.Context) (*chrome.Browser, error) {
	b.slideOnce.Do(func() {
		b.slideBr, b.slideErr = chrome.Launch(context.WithoutCancel(ctx), chrome.Options{Bin: b.Tools.Chrome, Headless: true})
	})
	return b.slideBr, b.slideErr
}

// RecordBrowser returns the Chrome used for browser chapters (window sized to the video).
func (b *Builder) RecordBrowser(ctx context.Context) (*chrome.Browser, error) {
	b.recOnce.Do(func() {
		b.recBr, b.recErr = chrome.Launch(context.WithoutCancel(ctx), chrome.Options{Bin: b.Tools.Chrome, Headless: true,
			Width: b.Spec.Width(), Height: b.Spec.Height()})
	})
	return b.recBr, b.recErr
}

// chapter runs one chapter's stages.
func (b *Builder) chapter(ctx context.Context, i int) (*ChapterResult, error) {
	ch := &b.Spec.Chapters[i]
	r := &ChapterResult{ID: ch.ID, Index: i, Title: ch.Title, Kind: ch.Kind()}
	narr, err := b.narrate(ctx, ch)
	if err != nil {
		return nil, chapterErr(ch, err)
	}
	r.Spans = narr.Spans
	r.Written = narr.Written
	var card *cache.Entry
	if ch.Card != nil {
		if card, err = b.card(ctx, i); err != nil {
			return nil, chapterErr(ch, err)
		}
		r.CardSeconds = b.Spec.Timing.CardSeconds
	}
	enc, still, err := b.picture(ctx, i, narr, card)
	if err != nil {
		return nil, chapterErr(ch, err)
	}
	var data encodeData
	if err := enc.Decode(&data); err != nil {
		return nil, err
	}
	for _, w := range data.Warnings {
		w.Chapter = ch.ID
		b.warn(w)
	}
	r.Path = enc.Path("chapter.mp4")
	r.Seconds = data.Seconds
	r.NarrationAt = data.NarrationAt
	r.Still = still
	return r, nil
}

func chapterErr(ch *spec.Chapter, err error) error {
	var de *derr.Error
	if errors.As(err, &de) && de.Chapter == "" {
		de.Chapter = ch.ID
	}
	return err
}

// encodeData is the chapter-encode stage's stored data.
type encodeData struct {
	Seconds     float64       `json:"seconds"`
	NarrationAt float64       `json:"narrationAt"`
	Fit         *edit.Fitted  `json:"fit,omitempty"`
	Warnings    []*derr.Error `json:"warnings,omitempty"`
}

// finish joins chapters and writes outputs.
func (b *Builder) finish(ctx context.Context, chapters []*ChapterResult) (*Result, error) {
	res := &Result{Chapters: chapters, Outputs: map[string]string{}, Report: b.Report}
	clock := 0.0
	var joins []edit.JoinChapter
	for _, c := range chapters {
		c.Start = math.Round(clock*1000) / 1000
		joins = append(joins, edit.JoinChapter{Title: c.Title, Path: c.Path, Start: clock, Seconds: c.Seconds})
		res.Cues = append(res.Cues, edit.ChapterCues(c.Spans, clock+c.NarrationAt, clock+c.Seconds)...)
		clock += c.Seconds
	}
	res.Total = clock
	out := b.OutDir()
	if b.Opts.Chapter != "" {
		dir := filepath.Join(out, "preview")
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return nil, fmt.Errorf("preview dir: %w", err)
		}
		dst := filepath.Join(dir, b.Opts.Chapter+".mp4")
		if err := copyFile(chapters[0].Path, dst); err != nil {
			return nil, err
		}
		res.Outputs["mp4"] = dst
		return res, nil
	}
	if err := os.MkdirAll(filepath.Join(out, "stills"), 0o750); err != nil {
		return nil, fmt.Errorf("output dir: %w", err)
	}
	name := b.Spec.Output.Name
	for _, c := range chapters {
		if c.Still != "" {
			dst := filepath.Join(out, "stills", c.ID+".png")
			if err := copyFile(c.Still, dst); err == nil {
				c.Still = dst
			}
		}
	}
	if b.wants(OnlyVideo) || b.wants(OnlyHTML) {
		work := filepath.Join(b.Spec.Dir, ".demoreel", "join")
		if err := os.MkdirAll(work, 0o750); err != nil {
			return nil, fmt.Errorf("join dir: %w", err)
		}
		mp4 := filepath.Join(out, name+".mp4")
		start := time.Now()
		b.emit(Event{Type: "stage-start", Stage: "join"})
		if err := edit.Join(ctx, b.Tools, b.Spec.Title, joins, res.Cues, work, mp4); err != nil {
			return nil, err
		}
		b.Report.addStage(StageTiming{Stage: "join", Ms: time.Since(start).Milliseconds()})
		b.emit(Event{Type: "stage-end", Stage: "join", Ms: time.Since(start).Milliseconds()})
		res.Outputs["mp4"] = mp4
		vtt := filepath.Join(out, name+".vtt")
		if err := os.WriteFile(vtt, []byte(edit.VTT(res.Cues)), 0o644); err != nil { //nolint:gosec // a shareable output
			return nil, fmt.Errorf("write vtt: %w", err)
		}
		res.Outputs["vtt"] = vtt
		if st, err := os.Stat(mp4); err == nil {
			b.Report.Totals.Bytes = st.Size()
		}
	}
	cj := filepath.Join(out, "chapters.json")
	if err := writeChapters(cj, b.Spec, res); err != nil {
		return nil, err
	}
	res.Outputs["chapters"] = cj
	if b.wants(OnlyPPTX) && b.hooks.PPTX != nil {
		start := time.Now()
		b.emit(Event{Type: "stage-start", Stage: "pptx"})
		p := filepath.Join(out, name+".pptx")
		if err := b.hooks.PPTX(ctx, b, res, p); err != nil {
			return nil, err
		}
		res.Outputs["pptx"] = p
		b.emit(Event{Type: "stage-end", Stage: "pptx", Ms: time.Since(start).Milliseconds()})
	}
	if b.wants(OnlyHTML) && b.hooks.Player != nil {
		p := filepath.Join(out, "index.html")
		if err := b.hooks.Player(b, res, p); err != nil {
			return nil, err
		}
		res.Outputs["html"] = p
	}
	b.Report.Outputs = res.Outputs
	b.Report.Totals.Seconds = math.Round(res.Total*100) / 100
	b.Report.Totals.Chapters = len(chapters)
	b.Report.Totals.Cues = len(res.Cues)
	if _, err := b.Cache.Prune(b.keep); err != nil {
		b.Log.Warn("cache prune failed", "err", err)
	}
	b.emit(Event{Type: "done"})
	return res, nil
}

// ChaptersFile is chapters.json (docs/BS.md §6).
type ChaptersFile struct {
	SchemaVersion int          `json:"schemaVersion"`
	Title         string       `json:"title"`
	TotalSeconds  float64      `json:"totalSeconds"`
	Chapters      []ChapterOut `json:"chapters"`
}

// ChapterOut is one chapters.json entry.
type ChapterOut struct {
	ID          string  `json:"id"`
	Index       int     `json:"index"`
	Title       string  `json:"title"`
	Kind        string  `json:"kind"`
	Start       float64 `json:"start"`
	Seconds     float64 `json:"seconds"`
	NarrationAt float64 `json:"narrationAt"`
	Still       string  `json:"still,omitempty"`
}

// Chapters converts a result to chapters.json entries (paths relative to the output dir).
func Chapters(s *spec.Spec, res *Result, outDir string) ChaptersFile {
	f := ChaptersFile{SchemaVersion: 1, Title: s.Title, TotalSeconds: round2(res.Total)}
	for _, c := range res.Chapters {
		still := ""
		if c.Still != "" {
			if rel, err := filepath.Rel(outDir, c.Still); err == nil {
				still = filepath.ToSlash(rel)
			}
		}
		f.Chapters = append(f.Chapters, ChapterOut{ID: c.ID, Index: c.Index, Title: c.Title, Kind: c.Kind,
			Start: round2(c.Start), Seconds: round2(c.Seconds), NarrationAt: round2(c.Start + c.NarrationAt), Still: still})
	}
	return f
}

func writeChapters(path string, s *spec.Spec, res *Result) error {
	b, _ := json.MarshalIndent(Chapters(s, res, filepath.Dir(path)), "", "  ")
	if err := os.WriteFile(path, b, 0o644); err != nil { //nolint:gosec // a shareable output
		return fmt.Errorf("write chapters.json: %w", err)
	}
	return nil
}

func round2(f float64) float64 { return math.Round(f*100) / 100 }

func copyFile(src, dst string) error {
	in, err := os.Open(src) //nolint:gosec // our cache
	if err != nil {
		return fmt.Errorf("copy %s: %w", src, err)
	}
	defer func() { _ = in.Close() }()
	tmp := dst + ".tmp"
	out, err := os.Create(tmp) //nolint:gosec // output dir
	if err != nil {
		return fmt.Errorf("copy to %s: %w", dst, err)
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return fmt.Errorf("copy to %s: %w", dst, err)
	}
	if err := out.Close(); err != nil {
		return fmt.Errorf("copy to %s: %w", dst, err)
	}
	if err := os.Rename(tmp, dst); err != nil {
		return fmt.Errorf("copy to %s: %w", dst, err)
	}
	return nil
}
