package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/2SSK/demoreel/internal/derr"
)

func run(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	root := newRoot(&out, &out)
	root.SetArgs(args)
	err := root.ExecuteContext(context.Background())
	return out.String(), err
}

func TestInitValidateSchema(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "demo")
	out, err := run(t, "init", dir)
	require.NoError(t, err)
	assert.Contains(t, out, "demo.yaml")
	assert.FileExists(t, filepath.Join(dir, "demo.yaml"))
	assert.FileExists(t, filepath.Join(dir, ".gitignore"))

	_, err = run(t, "init", dir)
	require.Error(t, err, "init refuses a non-empty folder")

	out, err = run(t, "validate", filepath.Join(dir, "demo.yaml"))
	require.NoError(t, err)
	assert.Contains(t, out, "is valid: 3 chapters")

	out, err = run(t, "--json", "validate", filepath.Join(dir, "demo.yaml"))
	require.NoError(t, err)
	var v struct {
		OK       bool
		Chapters []map[string]string
	}
	require.NoError(t, json.Unmarshal([]byte(strings.TrimSpace(out)), &v))
	assert.True(t, v.OK)
	assert.Len(t, v.Chapters, 3)

	out, err = run(t, "schema")
	require.NoError(t, err)
	assert.Contains(t, out, `"chapters"`)
}

func TestValidateReportsProblems(t *testing.T) {
	p := filepath.Join(t.TempDir(), "demo.yaml")
	require.NoError(t, os.WriteFile(p, []byte("title: T\nchapters:\n  - {id: a, title: A, narration: Hi., slide: {layout: card}}\n"), 0o600))
	out, err := run(t, "validate", p)
	var ee *ExitError
	require.True(t, errors.As(err, &ee))
	assert.Equal(t, ExitSpecInvalid, ee.Code)
	assert.Contains(t, out, "chapters[0] (id: a) › slide.layout")
	assert.Contains(t, out, `Did you mean "cards"?`)
	assert.Contains(t, out, "1 problem (1 error, 0 warnings)")
}

func TestExitFor(t *testing.T) {
	assert.Equal(t, ExitToolMissing, exitFor(derr.New(derr.ToolMissing, "x")))
	assert.Equal(t, ExitCancelled, exitFor(context.Canceled))
	assert.Equal(t, ExitFailed, exitFor(errors.New("boom")))
}

func TestProblemFormatting(t *testing.T) {
	var b bytes.Buffer
	o := newOut(&b, false)
	i := 2
	o.problem(&derr.Error{Code: derr.StepTimeout, Severity: derr.SevError, Message: "no visible element", Hint: "Check it.",
		Chapter: "ask", ChapterIndex: &i, Path: "chapters[2].browser[3].click", Line: 14, File: "out/errors/ask-step3.png"})
	got := b.String()
	assert.Contains(t, got, "✗ chapters[2] (id: ask) › browser[3].click")
	assert.Contains(t, got, "No visible element")
	assert.Contains(t, got, "Check it.")
	assert.Contains(t, got, "see out/errors/ask-step3.png")
}

func TestDoctorVoicesPreview(t *testing.T) {
	out, err := run(t, "--json", "doctor")
	if err != nil {
		t.Skip("tools missing on this machine")
	}
	assert.Contains(t, out, `"name":"ffmpeg"`)

	out, err = run(t, "--json", "voices")
	require.NoError(t, err)
	assert.Contains(t, out, "af_heart")

	dir := filepath.Join(t.TempDir(), "demo")
	_, err = run(t, "init", dir)
	require.NoError(t, err)
	png := filepath.Join(dir, "why.png")
	out, err = run(t, "--json", "preview", filepath.Join(dir, "demo.yaml"), "why", "--out", png)
	require.NoError(t, err, out)
	b, err := os.ReadFile(png)
	require.NoError(t, err)
	assert.Equal(t, "\x89PNG", string(b[:4]))

	_, err = run(t, "preview", filepath.Join(dir, "demo.yaml"), "nope")
	require.Error(t, err)
}
