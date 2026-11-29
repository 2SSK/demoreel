package cli

import (
	"context"
	_ "embed"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/2SSK/demoreel/internal/chrome"
	"github.com/2SSK/demoreel/internal/derr"
	"github.com/2SSK/demoreel/internal/install"
	"github.com/2SSK/demoreel/internal/slides"
	"github.com/2SSK/demoreel/internal/spec"
	"github.com/2SSK/demoreel/internal/tools"
	"github.com/2SSK/demoreel/internal/voice"
)

func slidesCheckTheme(s *spec.Spec) *derr.Error { return slides.CheckTheme(s.Theme) }

// say synthesises text sentence by sentence and assembles it like a chapter's narration.
func say(ctx context.Context, t *tools.Tools, p voice.Provider, v spec.Voice, text, out string) (float64, error) {
	sc := voice.Split(text, v.SentenceGap, v.ParagraphGap, nil)
	if len(sc.Sentences) == 0 {
		return 0, derr.New(derr.SpecInvalidField, "nothing to say")
	}
	dir, err := os.MkdirTemp("", "demoreel-say-")
	if err != nil {
		return 0, fmt.Errorf("temp dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	parts := make([]voice.Part, len(sc.Sentences))
	for i, s := range sc.Sentences {
		raw := filepath.Join(dir, fmt.Sprintf("%d.raw.wav", i))
		if err := p.Synthesize(ctx, s.Spoken, v, raw); err != nil {
			return 0, err
		}
		trimmed := filepath.Join(dir, fmt.Sprintf("%d.wav", i))
		secs, err := voice.Trim(ctx, t, raw, trimmed)
		if err != nil {
			return 0, err
		}
		parts[i] = voice.Part{Path: trimmed, Seconds: secs, GapAfter: s.GapAfter, Sentence: s}
	}
	_, total, err := voice.Assemble(ctx, t, parts, sc.Lead, v.Loudness, out)
	return total, err
}

// play tries a few common players; silently does nothing when none is available or there is no TTY.
func play(ctx context.Context, path string) {
	if st, err := os.Stdout.Stat(); err != nil || st.Mode()&os.ModeCharDevice == 0 {
		return
	}
	for _, c := range [][]string{{"ffplay", "-nodisp", "-autoexit", "-loglevel", "quiet", path}, {"paplay", path},
		{"afplay", path}, {"aplay", "-q", path}} {
		if _, err := exec.LookPath(c[0]); err == nil {
			ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
			_ = exec.CommandContext(ctx, c[0], c[1:]...).Run() //nolint:gosec // fixed player list
			cancel()
			return
		}
	}
}

//go:embed init/demo.yaml
var initSpec string

func cmdInit(g *globals) *cobra.Command {
	var force bool
	c := &cobra.Command{
		Use:   "init [dir]",
		Short: "Create an example spec to start from",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			o := g.out()
			dir := "."
			if len(args) == 1 {
				dir = args[0]
			}
			if entries, err := os.ReadDir(dir); err == nil && len(entries) > 0 && !force {
				return &ExitError{Code: ExitFailed, Err: fmt.Errorf("%s is not empty (use --force to write into it anyway)", dir)}
			}
			if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o750); err != nil {
				return fmt.Errorf("init: %w", err)
			}
			files := map[string]string{
				"demo.yaml":  initSpec,
				".gitignore": ".demoreel/\nout/\n*.state.json\nstate.json\n",
			}
			for name, content := range files {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
					return fmt.Errorf("init: %w", err)
				}
			}
			specPath := filepath.Join(dir, "demo.yaml")
			if o.json {
				o.jsonLine(map[string]any{"ok": true, "spec": specPath})
				return nil
			}
			o.printf("%s\n\nNext:\n  demoreel validate %s\n  demoreel preview %s why\n  demoreel build %s\n",
				o.ok("wrote "+specPath), specPath, specPath, specPath)
			return nil
		},
	}
	c.Flags().BoolVar(&force, "force", false, "write into a non-empty folder")
	return c
}

func cmdPreview(g *globals) *cobra.Command {
	var outPath string
	var at float64
	var card bool
	c := &cobra.Command{
		Use:   "preview <spec> <chapter>",
		Short: "Render a PNG of one slide at its final state (no voice needed)",
		Long: `Render a PNG of a slide chapter's final state (every item shown) to check the layout quickly.
For a browser chapter this runs its steps up to the first screenshot or waitFor step and saves that frame.`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			o := g.out()
			s, _, err := loadSpec(o, args[0], false)
			if err != nil {
				return err
			}
			idx := -1
			for i := range s.Chapters {
				if s.Chapters[i].ID == args[1] {
					idx = i
				}
			}
			if idx < 0 {
				return (&progress{o: o}).fail(derr.New(derr.SpecInvalidField, "no chapter %q", args[1]).
					WithHint("Chapters: %s.", strings.Join(chapterIDs(s), ", ")))
			}
			if outPath == "" {
				outPath = filepath.Join(s.Resolve(s.Output.Dir), "preview", args[1]+".png")
			}
			res, err := Preview(cmd.Context(), s, resolveTools(), idx, PreviewOptions{Out: outPath, At: at, Card: card})
			if err != nil {
				return (&progress{o: o}).fail(err)
			}
			if o.json {
				o.jsonLine(map[string]any{"ok": true, "path": res.Path, "warnings": res.Warnings})
				return nil
			}
			for _, w := range res.Warnings {
				o.problem(w)
			}
			o.printf("%s\n", o.ok(res.Path))
			return nil
		},
	}
	c.Flags().StringVar(&outPath, "out", "", "PNG path (default out/preview/<chapter>.png)")
	c.Flags().Float64Var(&at, "at", -1, "render the slide at this second instead of its final state")
	c.Flags().BoolVar(&card, "card", false, "render the chapter's title card")
	return c
}

func chapterIDs(s *spec.Spec) []string {
	ids := make([]string, len(s.Chapters))
	for i, c := range s.Chapters {
		ids[i] = c.ID
	}
	return ids
}

// PreviewOptions control a preview.
type PreviewOptions struct {
	Out  string
	At   float64 // < 0: final state
	Card bool
}

// PreviewResult is a written preview.
type PreviewResult struct {
	Path     string
	Warnings derr.List
}

// PreviewBrowser is set by the browser package to preview browser chapters.
var PreviewBrowser func(ctx context.Context, s *spec.Spec, t *tools.Tools, idx int, out string) error

// Preview renders one chapter to a PNG.
func Preview(ctx context.Context, s *spec.Spec, t *tools.Tools, idx int, o PreviewOptions) (*PreviewResult, error) {
	ch := &s.Chapters[idx]
	if err := os.MkdirAll(filepath.Dir(o.Out), 0o750); err != nil {
		return nil, fmt.Errorf("preview dir: %w", err)
	}
	if ch.Kind() == spec.KindBrowser && !o.Card {
		if PreviewBrowser == nil {
			return nil, derr.New(derr.Internal, "browser preview is not available")
		}
		return &PreviewResult{Path: o.Out}, PreviewBrowser(ctx, s, t, idx, o.Out)
	}
	assets := filepath.Join(s.Dir, ".demoreel", "assets")
	if err := slides.WriteAssets(assets); err != nil {
		return nil, err
	}
	// Without synthesising the voice, estimate narration at 150 words per minute.
	words := len(strings.Fields(spec.StripMarkup(ch.Narration)))
	narr := max(float64(words)/2.5, ch.Duration, 2)
	in := slides.Input{Spec: s, Chapter: ch, Index: idx, Narration: narr, Assets: assets}
	var html string
	var err error
	if o.Card {
		html, err = slides.RenderCard(in)
	} else {
		html, err = slides.RenderSlide(in)
	}
	if err != nil {
		return nil, err
	}
	work, err := os.MkdirTemp(filepath.Join(s.Dir, ".demoreel"), "preview-")
	if err != nil {
		return nil, fmt.Errorf("preview: %w", err)
	}
	defer func() { _ = os.RemoveAll(work) }()
	hp := filepath.Join(work, "slide.html")
	if err := os.WriteFile(hp, []byte(html), 0o600); err != nil {
		return nil, fmt.Errorf("preview: %w", err)
	}
	if t.Chrome == "" {
		return nil, derr.New(derr.ToolMissing, "Chrome or Chromium not found").WithHint("Install Chrome or set DEMOREEL_CHROME.")
	}
	br, err := chrome.Launch(ctx, chrome.Options{Bin: t.Chrome, Headless: true})
	if err != nil {
		return nil, err
	}
	defer br.Close()
	res := &PreviewResult{Path: o.Out}
	if o.At >= 0 {
		return res, slides.SaveFrame(br, hp, s.Width(), s.Height(), o.At, o.Out)
	}
	ov, _, err := slides.Still(br, hp, s.Width(), s.Height(), o.Out)
	if err != nil {
		return nil, err
	}
	for _, name := range ov {
		res.Warnings = append(res.Warnings, derr.Warn(derr.SlideOverflow, "%s sticks out of the slide", name).
			WithChapter(ch.ID).WithHint("Shorten the text or use fewer items."))
	}
	return res, nil
}

func cmdDoctor(g *globals) *cobra.Command {
	var installWhat string
	var full bool
	c := &cobra.Command{
		Use:   "doctor",
		Short: "Check that ffmpeg, Chrome and the voice engine are installed",
		RunE: func(cmd *cobra.Command, _ []string) error {
			o := g.out()
			ctx := cmd.Context()
			if installWhat != "" {
				if installWhat != "voice" {
					return &ExitError{Code: ExitFailed, Err: fmt.Errorf("can only install: voice")}
				}
				log := func(s string) {
					if !o.json {
						o.printf("  %s\n", o.dim(s))
					}
				}
				if err := install.Voice(ctx, tools.DefaultVoiceDir(), full, log); err != nil {
					return (&progress{o: o}).fail(err)
				}
			}
			checks := Doctor(ctx, resolveTools())
			bad := 0
			if o.json {
				o.jsonLine(map[string]any{"checks": checks})
			}
			for _, ch := range checks {
				if !ch.OK && ch.Required {
					bad++
				}
				if o.json {
					continue
				}
				line := fmt.Sprintf("%-10s %s", ch.Name, ch.Detail)
				switch {
				case ch.OK:
					o.printf("%s\n", o.ok(line))
				case ch.Required:
					o.printf("%s\n  %s\n", o.bad(line), o.dim(ch.Hint))
				default:
					o.printf("%s\n  %s\n", o.warn(line), o.dim(ch.Hint))
				}
			}
			if bad > 0 {
				return &ExitError{Code: ExitToolMissing}
			}
			return nil
		},
	}
	c.Flags().StringVar(&installWhat, "install", "", "download a component: voice (sherpa-onnx + Kokoro)")
	c.Flags().BoolVar(&full, "full", true, "with --install voice: full-precision model (faster on most CPUs; int8 when false)")
	return c
}

// Check is one doctor line.
type Check struct {
	Name     string `json:"name"`
	OK       bool   `json:"ok"`
	Required bool   `json:"required"`
	Detail   string `json:"detail"`
	Hint     string `json:"hint,omitempty"`
}

// Doctor checks every external tool.
func Doctor(ctx context.Context, t *tools.Tools) []Check {
	bin := func(name, path, flag, hint string, required bool) Check {
		if path == "" {
			return Check{Name: name, Required: required, Detail: "not found", Hint: hint}
		}
		return Check{Name: name, OK: true, Required: required, Detail: firstLine(t.Version(ctx, path, flag)) + "  " + path}
	}
	out := []Check{
		bin("ffmpeg", t.FFmpeg, "-version", "Install ffmpeg 6+ (e.g. `sudo pacman -S ffmpeg`, `brew install ffmpeg`).", true),
		bin("ffprobe", t.FFprobe, "-version", "Installed with ffmpeg.", true),
		bin("chrome", t.Chrome, "--version", "Install Google Chrome or Chromium, or set DEMOREEL_CHROME.", true),
	}
	k := voice.Providers(t)["kokoro"]
	kc := Check{Name: "kokoro", Detail: "ready (default voice)", OK: true}
	if err := k.Check(ctx, spec.Voice{Provider: "kokoro", Name: spec.DefaultKokoroVoice}); err != nil {
		kc = Check{Name: "kokoro", Detail: derr.As(err).Message, Hint: "Run `demoreel doctor --install voice` (≈ 350 MB), or use `voice: piper:en_US-lessac-medium`."}
	}
	out = append(out, kc)
	pc := Check{Name: "piper", Detail: "ready (draft voice)", OK: true}
	if err := voice.Providers(t)["piper"].Check(ctx, spec.Voice{Provider: "piper", Name: spec.DefaultPiperVoice}); err != nil {
		pc = Check{Name: "piper", Detail: derr.As(err).Message, Hint: derr.As(err).Hint + " (only needed for --draft)"}
	}
	out = append(out, pc)
	if os.Getenv("ELEVENLABS_API_KEY") != "" {
		out = append(out, Check{Name: "elevenlabs", OK: true, Detail: "API key set (opt-in cloud voice)"})
	}
	return out
}
