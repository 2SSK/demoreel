// Package mcpserver exposes demoreel to agents over MCP (stdio): validate a spec, preview a slide as an image,
// list layouts and voices, and run builds as background jobs.
package mcpserver

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/2SSK/demoreel/internal/derr"
	"github.com/2SSK/demoreel/internal/jobs"
	"github.com/2SSK/demoreel/internal/spec"
	"github.com/2SSK/demoreel/internal/tools"
	"github.com/2SSK/demoreel/internal/voice"
)

// Previewer renders a chapter preview PNG (provided by the CLI package to avoid an import cycle).
type Previewer func(ctx context.Context, s *spec.Spec, t *tools.Tools, idx int, out string, card bool) (derr.List, error)

// Server holds the MCP server's dependencies.
type Server struct {
	Tools   *tools.Tools
	Jobs    *jobs.Manager
	Preview Previewer
	Version string
}

// ValidateIn is validate_spec's input.
type ValidateIn struct {
	Path   string `json:"path,omitempty" jsonschema:"path to demo.yaml (or demo.json)"`
	Spec   string `json:"spec,omitempty" jsonschema:"the spec itself, when there is no file yet"`
	Format string `json:"format,omitempty" jsonschema:"yaml or json (for spec)"`
}

// ChapterRef names a chapter and its kind.
type ChapterRef struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
}

// ValidateOut is validate_spec's output.
type ValidateOut struct {
	OK       bool         `json:"ok"`
	Errors   derr.List    `json:"errors"`
	Warnings derr.List    `json:"warnings"`
	Chapters []ChapterRef `json:"chapters"`
}

// PreviewIn is preview_slide's input.
type PreviewIn struct {
	Path    string `json:"path" jsonschema:"path to the spec"`
	Chapter string `json:"chapter" jsonschema:"chapter id"`
	Card    bool   `json:"card,omitempty" jsonschema:"render the chapter's title card instead"`
}

// PreviewOut is preview_slide's output.
type PreviewOut struct {
	Path     string    `json:"path"`
	Warnings derr.List `json:"warnings"`
}

// LayoutsOut is list_layouts' output.
type LayoutsOut struct {
	Layouts []spec.LayoutInfo `json:"layouts"`
	Steps   []string          `json:"browserSteps"`
}

// VoicesIn is list_voices' input.
type VoicesIn struct {
	Provider string `json:"provider,omitempty" jsonschema:"kokoro, piper or elevenlabs (default all)"`
}

// VoicesOut is list_voices' output.
type VoicesOut struct {
	Voices []voice.Info `json:"voices"`
}

// BuildIn is build's input.
type BuildIn struct {
	Path    string   `json:"path" jsonschema:"path to the spec"`
	Chapter string   `json:"chapter,omitempty" jsonschema:"build only this chapter (quick timing check)"`
	Only    []string `json:"only,omitempty" jsonschema:"subset of outputs: video, pptx, html"`
	Fresh   bool     `json:"fresh,omitempty" jsonschema:"re-record browser chapters"`
	Draft   bool     `json:"draft,omitempty" jsonschema:"use the fast piper voice while iterating"`
}

// BuildOut is build's output.
type BuildOut struct {
	JobID  string `json:"jobId"`
	Reused bool   `json:"reused"`
	Hint   string `json:"hint"`
}

// JobIn names a job.
type JobIn struct {
	JobID string `json:"jobId" jsonschema:"the jobId returned by build"`
}

// CancelOut is cancel_build's output.
type CancelOut struct {
	OK bool `json:"ok"`
}

// New builds the MCP server with every tool registered.
func (s *Server) New() *mcp.Server {
	srv := mcp.NewServer(&mcp.Implementation{Name: "demoreel", Title: "demoreel", Version: s.Version,
		Description: "Turn one spec into a narrated demo video, a slide deck and a player page."}, &mcp.ServerOptions{
		Instructions: "Write demo.yaml, then: validate_spec → fix errors (each has a hint) → preview_slide to look at " +
			"slides → build (returns a jobId) → poll build_status every 10–20 s. Use list_layouts for slide fields. " +
			"Browser chapters of signed-in apps need a storage state that only a human can create: ask the user to run " +
			"`demoreel auth export --url <app> --out state.json`.",
	})
	mcp.AddTool(srv, &mcp.Tool{Name: "validate_spec", Description: "Check a demoreel spec. Returns every error with the " +
		"chapter, field path and a hint on how to fix it. Pass path, or spec (inline YAML/JSON)."}, s.validate)
	mcp.AddTool(srv, &mcp.Tool{Name: "preview_slide", Description: "Render one chapter's slide (final state, every item " +
		"shown) as a PNG image, to check layout before building. Browser chapters run up to their first screenshot or waitFor."},
		s.preview)
	mcp.AddTool(srv, &mcp.Tool{Name: "list_layouts", Description: "Slide layouts with their fields, limits and a valid example, " +
		"plus the browser step kinds."}, s.layouts)
	mcp.AddTool(srv, &mcp.Tool{Name: "list_voices", Description: "Voices that can narrate (kokoro is the default and sounds " +
		"most natural offline; piper is fast for drafts; elevenlabs needs an API key)."}, s.voices)
	mcp.AddTool(srv, &mcp.Tool{Name: "build", Description: "Start building the video, subtitles, deck and player page. Returns " +
		"a jobId immediately; poll build_status. Only changed chapters are rebuilt."}, s.build)
	mcp.AddTool(srv, &mcp.Tool{Name: "build_status", Description: "State of a build job: queued, running (with stage and " +
		"chapters done), succeeded (with output paths and warnings) or failed (with a structured error)."}, s.status)
	mcp.AddTool(srv, &mcp.Tool{Name: "cancel_build", Description: "Stop a running build."}, s.cancel)
	return srv
}

// Run serves MCP on stdio until ctx ends.
func (s *Server) Run(ctx context.Context) error {
	if err := s.New().Run(ctx, &mcp.StdioTransport{}); err != nil && ctx.Err() == nil {
		return fmt.Errorf("mcp: %w", err)
	}
	return nil
}

func toolErr(err error) (*mcp.CallToolResult, error) {
	de := derr.As(err)
	msg := de.Error()
	if de.Hint != "" {
		msg += "\nHint: " + de.Hint
	}
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: msg}}}, nil
}

func (s *Server) validate(_ context.Context, _ *mcp.CallToolRequest, in ValidateIn) (*mcp.CallToolResult, ValidateOut, error) {
	var r spec.Result
	switch {
	case in.Path != "":
		r = spec.LoadFile(in.Path)
	case in.Spec != "":
		wd, _ := os.Getwd()
		r = spec.Load([]byte(in.Spec), filepath.Join(wd, "inline."+map[bool]string{true: "json", false: "yaml"}[in.Format == "json"]))
	default:
		res, err := toolErr(derr.New(derr.SpecInvalidField, "pass path or spec"))
		return res, ValidateOut{}, err
	}
	out := ValidateOut{OK: !r.Problems.HasErrors(), Errors: r.Problems.Errors(), Warnings: r.Problems.Warnings()}
	if out.Errors == nil {
		out.Errors = derr.List{}
	}
	if out.Warnings == nil {
		out.Warnings = derr.List{}
	}
	if r.Spec != nil {
		for _, c := range r.Spec.Chapters {
			out.Chapters = append(out.Chapters, ChapterRef{ID: c.ID, Kind: c.Kind()})
		}
	}
	return nil, out, nil
}

func (s *Server) preview(ctx context.Context, _ *mcp.CallToolRequest, in PreviewIn) (*mcp.CallToolResult, PreviewOut, error) {
	r := spec.LoadFile(in.Path)
	if r.Problems.HasErrors() {
		res, err := toolErr(&derr.ListError{List: r.Problems})
		return res, PreviewOut{}, err
	}
	idx := -1
	for i := range r.Spec.Chapters {
		if r.Spec.Chapters[i].ID == in.Chapter {
			idx = i
		}
	}
	if idx < 0 {
		ids := make([]string, len(r.Spec.Chapters))
		for i, c := range r.Spec.Chapters {
			ids[i] = c.ID
		}
		res, err := toolErr(derr.New(derr.SpecInvalidField, "no chapter %q", in.Chapter).WithHint("Chapters: %s.", strings.Join(ids, ", ")))
		return res, PreviewOut{}, err
	}
	out := filepath.Join(r.Spec.Resolve(r.Spec.Output.Dir), "preview", in.Chapter+".png")
	if in.Card {
		out = filepath.Join(r.Spec.Resolve(r.Spec.Output.Dir), "preview", in.Chapter+"-card.png")
	}
	warnings, err := s.Preview(ctx, r.Spec, s.Tools, idx, out, in.Card)
	if err != nil {
		res, err := toolErr(err)
		return res, PreviewOut{}, err
	}
	png, err := os.ReadFile(out) //nolint:gosec // we just wrote it
	if err != nil {
		res, err := toolErr(err)
		return res, PreviewOut{}, err
	}
	po := PreviewOut{Path: out, Warnings: warnings}
	if po.Warnings == nil {
		po.Warnings = derr.List{}
	}
	text := "Preview of " + in.Chapter + " saved to " + out
	for _, w := range warnings {
		text += "\nWarning: " + w.Message + " — " + w.Hint
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.ImageContent{Data: png, MIMEType: "image/png"},
		&mcp.TextContent{Text: text}}}, po, nil
}

func (s *Server) layouts(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, LayoutsOut, error) {
	return nil, LayoutsOut{Layouts: spec.Catalog, Steps: spec.StepKinds}, nil
}

func (s *Server) voices(ctx context.Context, _ *mcp.CallToolRequest, in VoicesIn) (*mcp.CallToolResult, VoicesOut, error) {
	var out VoicesOut
	for name, p := range voice.Providers(s.Tools) {
		if in.Provider != "" && in.Provider != name {
			continue
		}
		vs, _ := p.Voices(ctx)
		out.Voices = append(out.Voices, vs...)
	}
	return nil, out, nil
}

func (s *Server) build(_ context.Context, _ *mcp.CallToolRequest, in BuildIn) (*mcp.CallToolResult, BuildOut, error) {
	//nolint:contextcheck // the job outlives this request
	j, reused, err := s.Jobs.Start(in.Path, jobs.Options{Chapter: in.Chapter, Only: in.Only, Fresh: in.Fresh, Draft: in.Draft})
	if err != nil {
		res, err := toolErr(err)
		return res, BuildOut{}, err
	}
	return nil, BuildOut{JobID: j.JobID, Reused: reused, Hint: "Poll build_status with this jobId every 10–20 seconds."}, nil
}

func (s *Server) status(_ context.Context, _ *mcp.CallToolRequest, in JobIn) (*mcp.CallToolResult, *jobs.Job, error) {
	j, err := s.Jobs.Get(in.JobID)
	if err != nil {
		res, err := toolErr(err)
		return res, nil, err
	}
	return nil, j, nil
}

func (s *Server) cancel(_ context.Context, _ *mcp.CallToolRequest, in JobIn) (*mcp.CallToolResult, CancelOut, error) {
	if err := s.Jobs.Cancel(in.JobID); err != nil {
		res, err := toolErr(err)
		return res, CancelOut{}, err
	}
	return nil, CancelOut{OK: true}, nil
}
