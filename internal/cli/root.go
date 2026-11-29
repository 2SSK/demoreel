// Package cli implements the demoreel command line.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"

	"github.com/spf13/cobra"

	"github.com/2SSK/demoreel/internal/derr"
	"github.com/2SSK/demoreel/internal/spec"
	"github.com/2SSK/demoreel/internal/tools"
)

// Version is set at build time with -ldflags "-X github.com/2SSK/demoreel/internal/cli.Version=v1.0.0".
var Version = "dev"

type globals struct {
	json      bool
	logLevel  string
	logFormat string
	stdout    io.Writer
	stderr    io.Writer
}

func (g *globals) logger() *slog.Logger {
	var lvl slog.Level
	_ = lvl.UnmarshalText([]byte(g.logLevel))
	opts := &slog.HandlerOptions{Level: lvl}
	if g.logFormat == "json" {
		return slog.New(slog.NewJSONHandler(g.stderr, opts))
	}
	return slog.New(slog.NewTextHandler(g.stderr, opts))
}

func (g *globals) out() *out { return newOut(g.stdout, g.json) }

// NewRoot builds the command tree writing to stdout and stderr.
func NewRoot() *cobra.Command { return newRoot(os.Stdout, os.Stderr) }

func newRoot(stdout, stderr io.Writer) *cobra.Command {
	g := &globals{stdout: stdout, stderr: stderr}
	root := &cobra.Command{
		Use:   "demoreel",
		Short: "Turn one spec into a narrated demo video, a slide deck and a player page",
		Long: `demoreel turns one spec file (demo.yaml) into a narrated demo video with chapters and subtitles,
an editable PowerPoint deck and a shareable player page.

Start with:  demoreel init my-demo && demoreel build my-demo/demo.yaml`,
		SilenceUsage:  true,
		SilenceErrors: true,
		Version:       Version,
	}
	root.PersistentFlags().BoolVar(&g.json, "json", false, "machine-readable JSON output")
	root.PersistentFlags().StringVar(&g.logLevel, "log-level", "warn", "debug | info | warn | error")
	root.PersistentFlags().StringVar(&g.logFormat, "log-format", "text", "text | json (logs go to stderr)")
	//nolint:contextcheck // commands use cmd.Context()
	root.AddCommand(cmdInit(g), cmdValidate(g), cmdSchema(g), cmdPreview(g), cmdBuild(g), cmdVoices(g), cmdSay(g),
		cmdDoctor(g), cmdServe(g), cmdAuth(g), cmdCache(g), cmdMCP(g))
	return root
}

// Execute runs the CLI and returns the process exit code.
func Execute(ctx context.Context) int {
	root := NewRoot() //nolint:contextcheck // commands get ctx through ExecuteContext
	err := root.ExecuteContext(ctx)
	if err == nil {
		return ExitOK
	}
	var ee *ExitError
	if errors.As(err, &ee) {
		if ee.Err != nil {
			fmt.Fprintln(os.Stderr, "demoreel:", ee.Err)
		}
		return ee.Code
	}
	if errors.Is(err, context.Canceled) {
		fmt.Fprintln(os.Stderr, "demoreel: cancelled")
		return ExitCancelled
	}
	fmt.Fprintln(os.Stderr, "demoreel:", err)
	return ExitFailed
}

// loadSpec loads and validates a spec, printing problems. It returns nil and an ExitError when invalid.
func loadSpec(o *out, path string, printWarnings bool) (*spec.Spec, derr.List, error) {
	r := spec.LoadFile(path)
	if r.Problems.HasErrors() {
		if o.json {
			o.jsonLine(map[string]any{"ok": false, "errors": r.Problems.Errors(), "warnings": r.Problems.Warnings()})
		} else {
			for _, p := range r.Problems {
				o.problem(p)
			}
			o.printf("%s\n", summary(r.Problems))
		}
		return nil, r.Problems, &ExitError{Code: ExitSpecInvalid}
	}
	if printWarnings && !o.json {
		for _, p := range r.Problems.Warnings() {
			o.problem(p)
		}
	}
	return r.Spec, r.Problems, nil
}

func summary(l derr.List) string {
	e, w := len(l.Errors()), len(l.Warnings())
	return fmt.Sprintf("%s (%s, %s)", plural(e+w, "problem"), plural(e, "error"), plural(w, "warning"))
}

func resolveTools() *tools.Tools { return tools.Resolve(tools.Config{}) }

// exitFor maps an error to an exit code.
func exitFor(err error) int {
	if errors.Is(err, context.Canceled) {
		return ExitCancelled
	}
	var de *derr.Error
	if errors.As(err, &de) {
		switch de.Code {
		case derr.ToolMissing, derr.ToolVersion:
			return ExitToolMissing
		case derr.Cancelled:
			return ExitCancelled
		}
	}
	return ExitFailed
}
