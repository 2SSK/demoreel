package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/2SSK/demoreel/internal/build"
	"github.com/2SSK/demoreel/internal/derr"
	"github.com/2SSK/demoreel/internal/spec"
	"github.com/2SSK/demoreel/internal/voice"
)

func cmdValidate(g *globals) *cobra.Command {
	return &cobra.Command{
		Use:   "validate <spec>",
		Short: "Check a spec and list every problem with its fix",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			o := g.out()
			s, problems, err := loadSpec(o, args[0], false)
			if err != nil {
				return err
			}
			if w := themeCheck(s); w != nil {
				problems = append(problems, w)
			}
			chapters := make([]map[string]string, len(s.Chapters))
			for i, c := range s.Chapters {
				chapters[i] = map[string]string{"id": c.ID, "kind": c.Kind()}
			}
			if o.json {
				warnings := problems.Warnings()
				if warnings == nil {
					warnings = derr.List{}
				}
				o.jsonLine(map[string]any{"ok": true, "errors": []any{}, "warnings": warnings, "chapters": chapters})
				return nil
			}
			for _, p := range problems.Warnings() {
				o.problem(p)
			}
			o.printf("%s\n", o.ok(fmt.Sprintf("%s is valid: %s, %s", filepath.Base(args[0]),
				plural(len(s.Chapters), "chapter"), plural(len(problems.Warnings()), "warning"))))
			return nil
		},
	}
}

func cmdSchema(g *globals) *cobra.Command {
	return &cobra.Command{
		Use:   "schema",
		Short: "Print the spec's JSON Schema",
		RunE: func(*cobra.Command, []string) error {
			b, err := json.MarshalIndent(spec.JSONSchema(), "", "  ")
			if err != nil {
				return fmt.Errorf("schema: %w", err)
			}
			_, _ = g.stdout.Write(append(b, '\n'))
			return nil
		},
	}
}

func cmdBuild(g *globals) *cobra.Command {
	var opts build.Options
	var only string
	var fresh []string
	c := &cobra.Command{
		Use:   "build <spec>",
		Short: "Build the video, subtitles, deck and player page",
		Long: `Build every output. Only chapters whose inputs changed are rebuilt.

  --chapter id     build one chapter into out/preview/<id>.mp4 (quick timing check)
  --only video     build a subset of outputs (video, pptx, html; comma separated)
  --draft          use the fast piper voice while iterating; the final build uses the spec's voice
  --fresh          re-record every browser chapter (live pages may have changed)`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			o := g.out()
			s, _, err := loadSpec(o, args[0], true)
			if err != nil {
				return err
			}
			if only != "" {
				opts.Only = strings.Split(only, ",")
			}
			opts.FreshChapters = fresh
			opts.Logger = g.logger()
			build.LowerPriority()
			p := newProgress(o, len(s.Chapters), opts.Chapter != "")
			opts.Progress = p.event
			start := time.Now()
			res, err := build.New(s, resolveTools(), opts).Run(cmd.Context())
			if err != nil {
				return p.fail(err)
			}
			p.finish(res, time.Since(start))
			return nil
		},
	}
	f := c.Flags()
	f.StringVar(&opts.Chapter, "chapter", "", "build only this chapter (to out/preview/<id>.mp4)")
	f.StringVar(&only, "only", "", "outputs to build: video,pptx,html")
	f.BoolVar(&opts.Fresh, "fresh", false, "re-record all browser chapters")
	f.StringSliceVar(&fresh, "fresh-chapter", nil, "re-record these browser chapters")
	f.BoolVar(&opts.Draft, "draft", false, "use the fast piper voice (for iterating)")
	f.StringVar(&opts.OutDir, "out", "", "output folder (default: spec output.dir)")
	f.IntVarP(&opts.Jobs, "jobs", "j", 0, fmt.Sprintf("CPU cores the build may use (default %d, half of them)", build.DefaultJobs()))
	return c
}

// progress prints build events.
type progress struct {
	o       *out
	total   int
	preview bool
	stages  map[string]*stageStat
	order   []string
	warns   []*derr.Error
}

type stageStat struct {
	runs, cached int
	ms           int64
}

func newProgress(o *out, total int, preview bool) *progress {
	return &progress{o: o, total: total, preview: preview, stages: map[string]*stageStat{}}
}

func (p *progress) event(e build.Event) {
	if p.o.json {
		p.o.jsonLine(e)
		return
	}
	switch e.Type {
	case "stage-end":
		st := p.stages[e.Stage]
		if st == nil {
			st = &stageStat{}
			p.stages[e.Stage] = st
			p.order = append(p.order, e.Stage)
		}
		st.runs++
		st.ms += e.Ms
		if e.Cached {
			st.cached++
		}
	case "chapter-done":
		p.o.printf("  %s %s\n", p.o.dim(fmt.Sprintf("[%d/%d]", e.Done, e.Total)), e.Chapter)
	case "warning":
		p.warns = append(p.warns, e.Warning)
	case "stage-start":
		if e.Stage == "join" || e.Stage == "pptx" {
			p.o.printf("  %s\n", p.o.dim(e.Stage+"…"))
		}
	}
}

func (p *progress) fail(err error) error {
	code := exitFor(err)
	de := derr.As(err)
	if p.o.json {
		p.o.jsonLine(map[string]any{"ok": false, "error": de})
	} else {
		p.o.problem(de)
	}
	return &ExitError{Code: code}
}

func (p *progress) finish(res *build.Result, took time.Duration) {
	if p.o.json {
		p.o.jsonLine(map[string]any{"ok": true, "outputs": res.Outputs, "seconds": res.Total,
			"chapters": len(res.Chapters), "cues": len(res.Cues), "warnings": res.Report.Warnings})
		return
	}
	for _, name := range p.order {
		st := p.stages[name]
		note := ""
		if st.cached > 0 {
			note = fmt.Sprintf("(%d cached)", st.cached)
		}
		p.o.printf("%s\n", p.o.ok(fmt.Sprintf("%-15s %3d  %-12s %6.1f s", name, st.runs, note, float64(st.ms)/1000)))
	}
	for _, w := range p.warns {
		p.o.problem(w)
	}
	keys := make([]string, 0, len(res.Outputs))
	for k := range res.Outputs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	mins := int(res.Total) / 60
	secs := int(res.Total) % 60
	p.o.printf("\n%s  %d:%02d · %s · %s · built in %.0f s\n", rel(res.Outputs["mp4"]), mins, secs,
		plural(len(res.Chapters), "chapter"), plural(len(res.Cues), "subtitle"), took.Seconds())
	for _, k := range keys {
		if k != "mp4" {
			p.o.printf("  %s\n", p.o.dim(rel(res.Outputs[k])))
		}
	}
	if len(p.warns) > 0 {
		p.o.printf("%s\n", p.o.warn(plural(len(p.warns), "warning")+" (see build-report.json)"))
	}
}

func cmdVoices(g *globals) *cobra.Command {
	return &cobra.Command{
		Use:   "voices",
		Short: "List the voices you can use",
		RunE: func(cmd *cobra.Command, _ []string) error {
			o := g.out()
			t := resolveTools()
			var all []voice.Info
			for _, name := range []string{"kokoro", "piper", "elevenlabs"} {
				vs, _ := voice.Providers(t)[name].Voices(cmd.Context())
				all = append(all, vs...)
			}
			if o.json {
				o.jsonLine(map[string]any{"voices": all})
				return nil
			}
			last := ""
			for _, v := range all {
				if v.Provider != last {
					state := "installed"
					if !v.Installed {
						state = "not installed"
						if v.Provider == "kokoro" {
							state += " — run `demoreel doctor --install voice`"
						}
						if v.Provider == "elevenlabs" {
							state = "needs ELEVENLABS_API_KEY"
						}
					}
					o.printf("\n%s %s\n", v.Provider, o.dim("("+state+")"))
					last = v.Provider
				}
				o.printf("  %-24s %-6s %s\n", v.Provider+":"+v.Name, v.Language, v.Gender)
			}
			o.printf("\nAudition one:  demoreel say \"Here's how reports work.\" --voice kokoro:am_michael\n")
			return nil
		},
	}
}

func cmdSay(g *globals) *cobra.Command {
	var voiceName, outPath string
	var speed float64
	c := &cobra.Command{
		Use:   "say <text>",
		Short: "Speak a line with a voice, to audition it",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			o := g.out()
			ctx := cmd.Context()
			t := resolveTools()
			v := spec.ParseVoice(voiceName)
			v.Speed = speed
			v.SentenceGap, v.ParagraphGap, v.Loudness, v.Stability = spec.DefaultSentenceGap, spec.DefaultParagraphGap, spec.DefaultLoudness, 0.5
			p, err := voice.Get(t, v)
			if err == nil {
				err = p.Check(ctx, v)
			}
			if err != nil {
				return (&progress{o: o}).fail(err)
			}
			start := time.Now()
			secs, err := say(ctx, t, p, v, args[0], outPath)
			if err != nil {
				return (&progress{o: o}).fail(err)
			}
			if o.json {
				o.jsonLine(map[string]any{"ok": true, "path": outPath, "seconds": secs})
				return nil
			}
			o.printf("%s\n", o.ok(fmt.Sprintf("%s  %.1f s of speech in %.1f s", outPath, secs, time.Since(start).Seconds())))
			play(ctx, outPath)
			return nil
		},
	}
	c.Flags().StringVar(&voiceName, "voice", "kokoro:af_heart", "provider:name, e.g. kokoro:am_michael or piper:en_US-lessac-medium")
	c.Flags().Float64Var(&speed, "speed", 1, "0.5 to 2")
	c.Flags().StringVar(&outPath, "out", "say.wav", "output WAV")
	return c
}

func cmdCache(g *globals) *cobra.Command {
	c := &cobra.Command{Use: "cache", Short: "Inspect or clear the build cache"}
	c.AddCommand(&cobra.Command{
		Use:   "clear <spec>",
		Short: "Delete the cache next to a spec (the next build starts from scratch)",
		Args:  cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			dir := filepath.Join(filepath.Dir(args[0]), ".demoreel", "cache")
			if err := os.RemoveAll(dir); err != nil {
				return fmt.Errorf("clear cache: %w", err)
			}
			g.out().printf("%s\n", g.out().ok("cleared "+dir))
			return nil
		},
	})
	return c
}

func themeCheck(s *spec.Spec) *derr.Error { return slidesCheckTheme(s) }

var _ = context.Background

// rel shows a path relative to the working directory when it is inside it.
func rel(p string) string {
	wd, err := os.Getwd()
	if err != nil {
		return p
	}
	r, err := filepath.Rel(wd, p)
	if err != nil || strings.HasPrefix(r, "..") {
		return p
	}
	return r
}
