package jobs

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/2SSK/demoreel/internal/derr"
	"github.com/2SSK/demoreel/internal/execx"
	"github.com/2SSK/demoreel/internal/tools"
)

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func specFile(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "demo.yaml")
	require.NoError(t, os.WriteFile(p, []byte("title: T\nchapters:\n  - {id: a, title: A, narration: Hi., slide: {layout: title, heading: H}}\n"), 0o600))
	return p
}

func TestFailedJob(t *testing.T) {
	// No tools at all: the build fails in preflight with TOOL_MISSING.
	m := NewManager(t.TempDir(), &tools.Tools{Runner: execx.OS{}}, quiet())
	j, reused, err := m.Start(specFile(t), Options{})
	require.NoError(t, err)
	assert.False(t, reused)
	assert.Equal(t, 1, j.Progress.Total)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	done, err := m.Wait(ctx, j.JobID)
	require.NoError(t, err)
	assert.Equal(t, Failed, done.State)
	require.NotNil(t, done.Error)
	assert.Equal(t, derr.ToolMissing, done.Error.Code)

	// the record is on disk
	b, err := os.ReadFile(filepath.Join(m.Dir, j.JobID+".json"))
	require.NoError(t, err)
	var saved Job
	require.NoError(t, json.Unmarshal(b, &saved))
	assert.Equal(t, Failed, saved.State)
}

func TestInvalidSpecRejected(t *testing.T) {
	m := NewManager(t.TempDir(), &tools.Tools{}, quiet())
	p := filepath.Join(t.TempDir(), "demo.yaml")
	require.NoError(t, os.WriteFile(p, []byte("title: T\n"), 0o600))
	_, _, err := m.Start(p, Options{})
	require.Error(t, err)
}

func TestRestartMarksInterrupted(t *testing.T) {
	dir := t.TempDir()
	j := Job{SchemaVersion: 1, JobID: "job_x", State: Running, UpdatedAt: time.Now()}
	b, _ := json.Marshal(j)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "job_x.json"), b, 0o600))
	old := Job{SchemaVersion: 1, JobID: "job_old", State: Succeeded, UpdatedAt: time.Now().Add(-8 * 24 * time.Hour)}
	b, _ = json.Marshal(old)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "job_old.json"), b, 0o600))

	m := NewManager(dir, &tools.Tools{}, quiet())
	got, err := m.Get("job_x")
	require.NoError(t, err)
	assert.Equal(t, Interrupted, got.State)
	_, err = m.Get("job_old")
	assert.Error(t, err, "records older than 7 days are pruned")
	assert.Error(t, m.Cancel("job_x"), "an interrupted job is not running")
}
