package build

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"

	"golang.org/x/sync/errgroup"

	"github.com/2SSK/demoreel/internal/cache"
	"github.com/2SSK/demoreel/internal/derr"
	"github.com/2SSK/demoreel/internal/edit"
	"github.com/2SSK/demoreel/internal/rec"
	"github.com/2SSK/demoreel/internal/slides"
	"github.com/2SSK/demoreel/internal/spec"
	"github.com/2SSK/demoreel/internal/voice"
)

// Stage versions: bump when a stage's output changes so old cache entries are not reused.
const (
	voiceSentenceVersion = 1
	narrateVersion       = 1
	encodeVersion        = 1
)

const voiceChapter = "_voice" // sentences are shared across chapters

func slidesWriteAssets(dir string) error { return slides.WriteAssets(dir) }

func themeWarning(s *spec.Spec) *derr.Error { return slides.CheckTheme(s.Theme) }

// narration is the narrate stage's result.
type narration struct {
	Path    string
	Seconds float64
	Spans   []voice.Span
	Written string
	Key     string
}

type narrateData struct {
	Seconds float64      `json:"seconds"`
	Spans   []voice.Span `json:"spans"`
	Written string       `json:"written"`
}

type sentenceData struct {
	Seconds float64 `json:"seconds"`
}

func (b *Builder) narrate(ctx context.Context, ch *spec.Chapter) (*narration, error) {
	v := b.Voice
	sc := voice.Split(ch.Narration, v.SentenceGap, v.ParagraphGap, b.Spec.Pronounce)
	if len(sc.Sentences) == 0 {
		inputs := map[string]any{"v": narrateVersion, "silence": ch.Duration}
		e, err := b.cached(ctx, ch.ID, "narrate", inputs, false, func(dir string) (any, error) {
			return narrateData{Seconds: ch.Duration}, voice.Silence(ctx, b.Tools, ch.Duration, filepath.Join(dir, "narration.wav"))
		})
		if err != nil {
			return nil, err
		}
		return &narration{Path: e.Path("narration.wav"), Seconds: ch.Duration, Key: e.Manifest.Key}, nil
	}
	p, err := voice.Get(b.Tools, v)
	if err != nil {
		return nil, err
	}
	fp, err := p.Fingerprint(ctx, v)
	if err != nil {
		return nil, err
	}
	parts := make([]voice.Part, len(sc.Sentences))
	keys := make([]string, len(sc.Sentences))
	g, gctx := errgroup.WithContext(ctx)
	for i, s := range sc.Sentences {
		g.Go(func() error {
			inputs := map[string]any{"v": voiceSentenceVersion, "voice": fp, "speed": v.Speed, "text": s.Spoken}
			e, err := b.cached(gctx, voiceChapter, "voice-sentence", inputs, false, func(dir string) (any, error) {
				if err := acquire(gctx, b.voiceSem); err != nil {
					return nil, err
				}
				defer release(b.voiceSem)
				raw := filepath.Join(dir, "raw.wav")
				if err := p.Synthesize(gctx, s.Spoken, v, raw); err != nil {
					return nil, err
				}
				if p.ID() == "elevenlabs" {
					b.Report.addCloud(len(s.Spoken))
				}
				secs, err := voice.Trim(gctx, b.Tools, raw, filepath.Join(dir, "sentence.wav"))
				if err != nil {
					return nil, err
				}
				_ = os.Remove(raw)
				return sentenceData{Seconds: secs}, nil
			})
			if err != nil {
				return err
			}
			var d sentenceData
			if err := e.Decode(&d); err != nil {
				return err
			}
			parts[i] = voice.Part{Path: e.Path("sentence.wav"), Seconds: d.Seconds, GapAfter: s.GapAfter, Sentence: s}
			keys[i] = e.Manifest.Key
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return nil, err //nolint:wrapcheck // our own goroutines' errors, already wrapped
	}
	written := sc.WrittenText()
	type sentenceIn struct {
		Key     string  `json:"key"`
		Gap     float64 `json:"gap"`
		Written string  `json:"written"`
	}
	ins := make([]sentenceIn, len(parts))
	for i, pt := range parts {
		ins[i] = sentenceIn{Key: keys[i], Gap: pt.GapAfter, Written: pt.Sentence.Written}
	}
	inputs := map[string]any{"v": narrateVersion, "sentences": ins, "lead": sc.Lead, "loudness": v.Loudness}
	e, err := b.cached(ctx, ch.ID, "narrate", inputs, false, func(dir string) (any, error) {
		if err := acquire(ctx, b.ffSem); err != nil {
			return nil, err
		}
		defer release(b.ffSem)
		spans, total, err := voice.Assemble(ctx, b.Tools, parts, sc.Lead, v.Loudness, filepath.Join(dir, "narration.wav"))
		if err != nil {
			return nil, err
		}
		return narrateData{Seconds: total, Spans: spans, Written: written}, nil
	})
	if err != nil {
		return nil, err
	}
	var d narrateData
	if err := e.Decode(&d); err != nil {
		return nil, err
	}
	return &narration{Path: e.Path("narration.wav"), Seconds: d.Seconds, Spans: d.Spans, Written: d.Written,
		Key: e.Manifest.Key}, nil
}

// fileHashes hashes files a slide references so editing an image rebuilds the slide.
func fileHashes(s *spec.Spec, sl *spec.Slide) map[string]string {
	out := map[string]string{}
	var files []string
	if sl.Src != "" {
		files = append(files, sl.Src)
	}
	if sl.Aside != nil && sl.Aside.Image != "" {
		files = append(files, sl.Aside.Image)
	}
	for _, f := range files {
		if h, err := voice.FileSHA256(s.Resolve(f)); err == nil {
			out[f] = h
		}
	}
	return out
}

type captureData struct {
	Capture slides.CaptureResult `json:"capture"`
}

type stillData struct {
	Overflow []string `json:"overflow,omitempty"`
}

func (b *Builder) visualInputs() map[string]any {
	s := b.Spec
	return map[string]any{"slides": slides.Version, "size": s.Size, "fps": s.FPS, "theme": s.Theme}
}

// renderTo writes a slide or card page into dir and returns its path.
func (b *Builder) renderTo(dir, name string, in slides.Input, card bool) (string, error) {
	var html string
	var err error
	if card {
		html, err = slides.RenderCard(in)
	} else {
		html, err = slides.RenderSlide(in)
	}
	if err != nil {
		return "", err
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(html), 0o600); err != nil {
		return "", fmt.Errorf("write %s: %w", name, err)
	}
	return p, nil
}

func (b *Builder) capture(ctx context.Context, htmlPath string, length float64, out string) (slides.CaptureResult, error) {
	br, err := b.slideBrowser(ctx)
	if err != nil {
		return slides.CaptureResult{}, err
	}
	if err := acquire(ctx, b.pageSem); err != nil {
		return slides.CaptureResult{}, err
	}
	defer release(b.pageSem)
	s := b.Spec
	return slides.Capture(ctx, br, b.Tools, htmlPath, s.Width(), s.Height(), s.FPS, length, out)
}

// card renders and captures a chapter's title card.
func (b *Builder) card(ctx context.Context, i int) (*cache.Entry, error) {
	ch := &b.Spec.Chapters[i]
	in := slides.Input{Spec: b.Spec, Chapter: ch, Index: i, Assets: b.Assets}
	inputs := b.visualInputs()
	inputs["card"], inputs["title"], inputs["index"], inputs["kind"] = ch.Card, ch.Title, i, ch.Kind()
	inputs["seconds"] = b.Spec.Timing.CardSeconds
	return b.cached(ctx, ch.ID, "card", inputs, false, func(dir string) (any, error) {
		p, err := b.renderTo(dir, "card.html", in, true)
		if err != nil {
			return nil, err
		}
		res, err := b.capture(ctx, p, b.Spec.Timing.CardSeconds, filepath.Join(dir, "card.mp4"))
		if err != nil {
			return nil, err
		}
		br, err := b.slideBrowser(ctx)
		if err != nil {
			return nil, err
		}
		_, layout, err := slides.Still(br, p, b.Spec.Width(), b.Spec.Height(), filepath.Join(dir, "card.png"))
		if err != nil {
			return nil, err
		}
		return captureData{Capture: res}, writeJSON(filepath.Join(dir, "layout.json"), layout)
	})
}

// picture builds the chapter's picture and encodes the chapter. It returns the chapter-encode entry and a still.
func (b *Builder) picture(ctx context.Context, i int, narr *narration, card *cache.Entry) (*cache.Entry, string, error) {
	ch := &b.Spec.Chapters[i]
	if ch.Kind() == spec.KindBrowser {
		return b.browserChapter(ctx, i, narr, card)
	}
	s := b.Spec
	in := slides.Input{Spec: s, Chapter: ch, Index: i, Narration: narr.Seconds, Sentences: narr.Spans, Assets: b.Assets}
	starts := make([]float64, len(narr.Spans))
	for k, sp := range narr.Spans {
		starts[k] = math.Round(sp.Start*1000) / 1000
	}
	vis := b.visualInputs()
	vis["slide"], vis["files"], vis["extract"] = ch.Slide, fileHashes(s, ch.Slide), slides.ExtractVersion
	still, err := b.cached(ctx, ch.ID, "slide-still", vis, false, func(dir string) (any, error) {
		p, err := b.renderTo(dir, "slide.html", in, false)
		if err != nil {
			return nil, err
		}
		br, err := b.slideBrowser(ctx)
		if err != nil {
			return nil, err
		}
		if err := acquire(ctx, b.pageSem); err != nil {
			return nil, err
		}
		defer release(b.pageSem)
		ov, layout, err := slides.Still(br, p, s.Width(), s.Height(), filepath.Join(dir, "still.png"))
		if err != nil {
			return nil, err
		}
		return stillData{Overflow: ov}, writeJSON(filepath.Join(dir, "layout.json"), layout)
	})
	if err != nil {
		return nil, "", err
	}
	var sd stillData
	_ = still.Decode(&sd)
	for _, name := range sd.Overflow {
		b.warn(derr.Warn(derr.SlideOverflow, "%s sticks out of the slide", name).WithChapter(ch.ID).
			WithPath(fmt.Sprintf("chapters[%d].slide.%s", i, name)).
			WithHint("Shorten the text or use fewer items; check `demoreel preview`."))
	}
	capIn := b.visualInputs()
	capIn["slide"], capIn["files"], capIn["title"] = ch.Slide, fileHashes(s, ch.Slide), ch.Title
	capIn["narration"], capIn["starts"], capIn["timing"] = math.Round(narr.Seconds*1000)/1000, starts, s.Timing
	length := in.Length()
	pic, err := b.cached(ctx, ch.ID, "slide-capture", capIn, false, func(dir string) (any, error) {
		p, err := b.renderTo(dir, "slide.html", in, false)
		if err != nil {
			return nil, err
		}
		res, err := b.capture(ctx, p, length, filepath.Join(dir, "slide.mp4"))
		return captureData{Capture: res}, err
	})
	if err != nil {
		return nil, "", err
	}
	var cd captureData
	if err := pic.Decode(&cd); err != nil {
		return nil, "", err
	}
	enc, err := b.encode(ctx, ch, card, []string{pic.Manifest.Key}, narr, func(string) ([]string, float64, *edit.Fitted, error) {
		return []string{pic.Path("slide.mp4")}, cd.Capture.Seconds, nil, nil
	})
	b.setVisuals(ch.ID, still.Dir, card)
	return enc, still.Path("still.png"), err
}

// encode runs the chapter-encode stage. picture returns the picture files (after the card), their length and the
// fit (browser chapters).
func (b *Builder) encode(ctx context.Context, ch *spec.Chapter, card *cache.Entry, upstream []string, narr *narration,
	picture func(dir string) ([]string, float64, *edit.Fitted, error)) (*cache.Entry, error) {
	cardKey := ""
	if card != nil {
		cardKey = card.Manifest.Key
	}
	inputs := map[string]any{"v": encodeVersion, "card": cardKey, "upstream": upstream, "narration": narr.Key,
		"timing": b.Spec.Timing, "fps": b.Spec.FPS, "size": b.Spec.Size}
	return b.cached(ctx, ch.ID, "chapter-encode", inputs, false, func(dir string) (any, error) {
		files, seconds, fit, err := picture(dir)
		if err != nil {
			return nil, err
		}
		if err := acquire(ctx, b.ffSem); err != nil {
			return nil, err
		}
		defer release(b.ffSem)
		at := b.Spec.Timing.NarrationDelay
		var pics []string
		if card != nil {
			pics = append(pics, card.Path("card.mp4"))
			seconds += b.Spec.Timing.CardSeconds
			at += b.Spec.Timing.CardSeconds
		}
		pics = append(pics, files...)
		secs, err := edit.EncodeChapter(ctx, b.Tools, edit.ChapterInput{Pictures: pics, Seconds: seconds,
			Narration: narr.Path, NarrationAt: at, Out: filepath.Join(dir, "chapter.mp4")})
		if err != nil {
			return nil, err
		}
		d := encodeData{Seconds: secs, NarrationAt: at, Fit: fit}
		if fit != nil {
			d.Warnings = fit.Warnings
		}
		return d, nil
	})
}

// recordData is the browser-record stage's stored data.
type recordData struct {
	Result rec.Result `json:"result"`
}

func (b *Builder) browserChapter(ctx context.Context, i int, narr *narration, card *cache.Entry) (*cache.Entry, string, error) {
	ch := &b.Spec.Chapters[i]
	if b.hooks.Record == nil {
		return nil, "", derr.New(derr.Internal, "browser recording is not available in this build")
	}
	force := b.Opts.Fresh
	for _, id := range b.Opts.FreshChapters {
		force = force || id == ch.ID
	}
	s := b.Spec
	inputs := map[string]any{"browser": rec.Version, "steps": ch.Browser, "defaults": s.Browser, "size": s.Size,
		"fps": s.FPS, "auth": s.Auth != nil}
	rec, err := b.cached(ctx, ch.ID, "browser-record", inputs, force, func(dir string) (any, error) {
		if err := acquire(ctx, b.recSem); err != nil {
			return nil, err
		}
		defer release(b.recSem)
		r, err := b.hooks.Record(ctx, b, ch, dir)
		if err != nil {
			return nil, err
		}
		res, ok := r.(rec.Result)
		if !ok {
			return nil, derr.New(derr.Internal, "unexpected recorder result %T", r)
		}
		return recordData{Result: res}, nil
	})
	if err != nil {
		return nil, "", err
	}
	var rd recordData
	if err := rec.Decode(&rd); err != nil {
		return nil, "", err
	}
	res := rd.Result
	for _, g := range res.DroppedGaps {
		b.warn(derr.Warn(derr.RecFramesDropped, "no frames for %.1f s at %.1f s into the recording", g[1]-g[0], g[0]-res.Start).
			WithChapter(ch.ID).WithHint("The machine may be busy; close other apps or record fewer chapters at once."))
	}
	enc, err := b.encode(ctx, ch, card, []string{rec.Manifest.Key}, narr, func(dir string) ([]string, float64, *edit.Fitted, error) {
		segs := edit.Segments(res.Marks, res.Start, res.End, s.Timing.MaxWaitShown)
		target := s.Timing.NarrationDelay + narr.Seconds + s.Timing.Tail
		fit := edit.Fit(segs, target, s.Timing)
		frames := make([]edit.Frame, len(res.Frames))
		for k, f := range res.Frames {
			frames[k] = edit.Frame{T: f.T, Path: rec.Path(f.Path)}
		}
		clip := filepath.Join(dir, "clip.mp4")
		if err := acquire(ctx, b.ffSem); err != nil {
			return nil, 0, nil, err
		}
		err := edit.EncodeClip(ctx, b.Tools, frames, fit.Segments, fit.Length, s.Width(), s.Height(), s.FPS, clip)
		release(b.ffSem)
		if err != nil {
			return nil, 0, nil, err
		}
		secs, err := b.Tools.Duration(ctx, clip)
		if err != nil {
			return nil, 0, nil, err
		}
		return []string{clip}, secs, &fit, nil
	})
	if err != nil {
		return nil, "", err
	}
	still := rec.Path("still.png")
	if _, err := os.Stat(still); err != nil {
		still = ""
	}
	b.setVisuals(ch.ID, "", card)
	return enc, still, nil
}

func writeJSON(path string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("encode %s: %w", filepath.Base(path), err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		return fmt.Errorf("write %s: %w", filepath.Base(path), err)
	}
	return nil
}

// MarshalJSON keeps Result printable in debug logs.
func (r *ChapterResult) String() string {
	b, _ := json.Marshal(r)
	return string(b)
}
