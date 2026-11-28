package mcpserver

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/2SSK/demoreel/internal/derr"
	"github.com/2SSK/demoreel/internal/jobs"
	"github.com/2SSK/demoreel/internal/spec"
	"github.com/2SSK/demoreel/internal/tools"
)

func connect(t *testing.T) *mcp.ClientSession {
	t.Helper()
	tl := tools.Resolve(tools.Config{})
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	s := &Server{Tools: tl, Jobs: jobs.NewManager(t.TempDir(), tl, log), Version: "test",
		Preview: func(_ context.Context, _ *spec.Spec, _ *tools.Tools, _ int, out string, _ bool) (derr.List, error) {
			_ = os.MkdirAll(filepath.Dir(out), 0o750)
			return nil, os.WriteFile(out, []byte("\x89PNG fake"), 0o600)
		}}
	ct, st := mcp.NewInMemoryTransports()
	ctx := context.Background()
	_, err := s.New().Connect(ctx, st, nil)
	require.NoError(t, err)
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, ct, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func call(t *testing.T, cs *mcp.ClientSession, name string, args any, out any) *mcp.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	require.NoError(t, err)
	if out != nil && res.StructuredContent != nil {
		b, _ := json.Marshal(res.StructuredContent)
		require.NoError(t, json.Unmarshal(b, out))
	}
	return res
}

func TestTools(t *testing.T) {
	cs := connect(t)
	list, err := cs.ListTools(context.Background(), nil)
	require.NoError(t, err)
	var names []string
	for _, tl := range list.Tools {
		names = append(names, tl.Name)
	}
	assert.ElementsMatch(t, []string{"validate_spec", "preview_slide", "list_layouts", "list_voices", "build",
		"build_status", "cancel_build"}, names)
}

func TestValidateInline(t *testing.T) {
	cs := connect(t)
	var out ValidateOut
	call(t, cs, "validate_spec", map[string]any{"spec": "title: T\nchapters:\n  - {id: a, title: A, narration: Hi., slide: {layout: card}}"}, &out)
	assert.False(t, out.OK)
	require.Len(t, out.Errors, 1)
	assert.Equal(t, derr.SpecUnknownLayout, out.Errors[0].Code)
	assert.Equal(t, "a", out.Errors[0].Chapter)
	assert.Contains(t, out.Errors[0].Hint, "cards")

	call(t, cs, "validate_spec", map[string]any{"spec": "title: T\nchapters:\n  - {id: a, title: A, narration: Hi., slide: {layout: cards, cards: [{title: x}]}}"}, &out)
	assert.True(t, out.OK)
	assert.Equal(t, []ChapterRef{{ID: "a", Kind: "slide"}}, out.Chapters)
}

func TestLayoutExamplesAreValid(t *testing.T) {
	cs := connect(t)
	var out LayoutsOut
	call(t, cs, "list_layouts", map[string]any{}, &out)
	require.Len(t, out.Layouts, len(spec.Layouts))
	for _, l := range out.Layouts {
		if l.Name == spec.LayoutImage {
			continue // needs a file on disk
		}
		ch := map[string]any{"id": "x", "title": "X", "narration": "Hi.", "slide": l.Example}
		doc, _ := json.Marshal(map[string]any{"title": "T", "chapters": []any{ch}})
		r := spec.Load(doc, filepath.Join(t.TempDir(), "demo.json"))
		assert.Empty(t, r.Problems.Errors(), "example for %s: %v", l.Name, r.Problems)
	}
}

func TestPreviewReturnsImage(t *testing.T) {
	cs := connect(t)
	dir := t.TempDir()
	p := filepath.Join(dir, "demo.yaml")
	require.NoError(t, os.WriteFile(p, []byte("title: T\nchapters:\n  - {id: a, title: A, narration: Hi., slide: {layout: title, heading: H}}\n"), 0o600))
	res := call(t, cs, "preview_slide", map[string]any{"path": p, "chapter": "a"}, nil)
	require.False(t, res.IsError)
	img, ok := res.Content[0].(*mcp.ImageContent)
	require.True(t, ok)
	assert.Equal(t, "image/png", img.MIMEType)

	res = call(t, cs, "preview_slide", map[string]any{"path": p, "chapter": "nope"}, nil)
	assert.True(t, res.IsError)
}

func TestBuildErrors(t *testing.T) {
	cs := connect(t)
	res := call(t, cs, "build", map[string]any{"path": filepath.Join(t.TempDir(), "missing.yaml")}, nil)
	assert.True(t, res.IsError)
	res = call(t, cs, "build_status", map[string]any{"jobId": "job_nope"}, nil)
	assert.True(t, res.IsError)
}
