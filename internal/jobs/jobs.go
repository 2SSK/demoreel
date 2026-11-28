// Package jobs runs builds in the background for the MCP server, so a long build never blocks a tool call. Job
// records are saved as JSON so status survives a server restart.
package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/2SSK/demoreel/internal/build"
	"github.com/2SSK/demoreel/internal/cache"
	"github.com/2SSK/demoreel/internal/derr"
	"github.com/2SSK/demoreel/internal/spec"
	"github.com/2SSK/demoreel/internal/tools"
)

// Job states.
const (
	Queued      = "queued"
	Running     = "running"
	Succeeded   = "succeeded"
	Failed      = "failed"
	Cancelled   = "cancelled"
	Interrupted = "interrupted"
)

// Options are the build options a job was started with.
type Options struct {
	Chapter string   `json:"chapter,omitempty"`
	Only    []string `json:"only,omitempty"`
	Fresh   bool     `json:"fresh,omitempty"`
	Draft   bool     `json:"draft,omitempty"`
}

// Progress counts finished chapters.
type Progress struct {
	Done  int `json:"done"`
	Total int `json:"total"`
}

// Job is a build job record (docs/BS.md §8.6).
type Job struct {
	SchemaVersion int               `json:"schemaVersion"`
	JobID         string            `json:"jobId"`
	Spec          string            `json:"spec"`
	Options       Options           `json:"options"`
	State         string            `json:"state"`
	Stage         string            `json:"stage,omitempty"`
	Progress      Progress          `json:"progress"`
	CreatedAt     time.Time         `json:"createdAt"`
	UpdatedAt     time.Time         `json:"updatedAt"`
	Outputs       map[string]string `json:"outputs,omitempty"`
	Seconds       float64           `json:"seconds,omitempty"`
	Warnings      derr.List         `json:"warnings"`
	Error         *derr.Error       `json:"error,omitempty"`
	Report        string            `json:"report,omitempty"`
}

// Terminal reports whether the job has finished.
func (j *Job) Terminal() bool {
	return j.State == Succeeded || j.State == Failed || j.State == Cancelled || j.State == Interrupted
}

// Manager runs and tracks jobs.
type Manager struct {
	Dir   string // where job records are saved
	Tools *tools.Tools
	Log   *slog.Logger

	mu      sync.Mutex
	jobs    map[string]*Job
	cancels map[string]context.CancelFunc
	bySpec  map[string]string // spec path → running job id
}

// DefaultDir is <user cache dir>/demoreel/jobs.
func DefaultDir() string {
	base, err := os.UserCacheDir()
	if err != nil {
		base = os.TempDir()
	}
	return filepath.Join(base, "demoreel", "jobs")
}

// NewManager loads saved jobs, marks unfinished ones interrupted and prunes records older than 7 days.
func NewManager(dir string, t *tools.Tools, log *slog.Logger) *Manager {
	m := &Manager{Dir: dir, Tools: t, Log: log, jobs: map[string]*Job{}, cancels: map[string]context.CancelFunc{},
		bySpec: map[string]string{}}
	_ = os.MkdirAll(dir, 0o750)
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		p := filepath.Join(dir, e.Name())
		b, err := os.ReadFile(p) //nolint:gosec // our dir
		if err != nil {
			continue
		}
		var j Job
		if json.Unmarshal(b, &j) != nil {
			continue
		}
		if time.Since(j.UpdatedAt) > 7*24*time.Hour {
			_ = os.Remove(p)
			continue
		}
		if !j.Terminal() {
			j.State = Interrupted
			j.Error = derr.New(derr.Cancelled, "the server stopped while this build was running").
				WithHint("Start the build again; finished work is cached.")
			m.save(&j)
		}
		m.jobs[j.JobID] = &j
	}
	return m
}

func (m *Manager) save(j *Job) {
	j.UpdatedAt = time.Now().UTC()
	b, err := json.MarshalIndent(j, "", "  ")
	if err != nil {
		return
	}
	tmp := filepath.Join(m.Dir, j.JobID+".json.tmp")
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, filepath.Join(m.Dir, j.JobID+".json"))
	}
}

// Start begins a build of specPath. When a build of the same spec is already running, that job is returned with
// reused = true.
func (m *Manager) Start(specPath string, opts Options) (*Job, bool, error) {
	abs, err := filepath.Abs(specPath)
	if err != nil {
		return nil, false, fmt.Errorf("spec path: %w", err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if id, ok := m.bySpec[abs]; ok {
		if j := m.jobs[id]; j != nil && !j.Terminal() {
			c := *j
			return &c, true, nil
		}
	}
	r := spec.LoadFile(abs)
	if r.Problems.HasErrors() {
		return nil, false, &derr.ListError{List: r.Problems}
	}
	now := time.Now().UTC()
	j := &Job{SchemaVersion: 1, JobID: newID(now), Spec: abs, Options: opts, State: Queued, CreatedAt: now,
		Progress: Progress{Total: len(r.Spec.Chapters)}, Warnings: r.Problems.Warnings()}
	if opts.Chapter != "" {
		j.Progress.Total = 1
	}
	m.jobs[j.JobID] = j
	m.bySpec[abs] = j.JobID
	ctx, cancel := context.WithCancel(context.Background())
	m.cancels[j.JobID] = cancel
	m.save(j)
	go m.run(ctx, j, r.Spec)
	c := *j
	return &c, false, nil
}

func (m *Manager) update(j *Job, fn func(*Job)) {
	m.mu.Lock()
	fn(j)
	m.save(j)
	m.mu.Unlock()
}

func (m *Manager) run(ctx context.Context, j *Job, s *spec.Spec) {
	defer func() {
		m.mu.Lock()
		delete(m.cancels, j.JobID)
		if m.bySpec[j.Spec] == j.JobID {
			delete(m.bySpec, j.Spec)
		}
		m.mu.Unlock()
	}()
	m.update(j, func(j *Job) { j.State = Running })
	last := time.Now()
	opts := build.Options{Chapter: j.Options.Chapter, Only: j.Options.Only, Fresh: j.Options.Fresh, Draft: j.Options.Draft,
		Logger: m.Log, Progress: func(e build.Event) {
			m.mu.Lock()
			defer m.mu.Unlock()
			switch e.Type {
			case "stage-start", "stage-end":
				j.Stage = e.Stage
			case "chapter-done":
				j.Progress.Done = e.Done
			case "warning":
				j.Warnings = append(j.Warnings, e.Warning)
			}
			if time.Since(last) > 500*time.Millisecond || e.Type == "chapter-done" {
				m.save(j)
				last = time.Now()
			}
		}}
	res, err := build.New(s, m.Tools, opts).Run(ctx)
	m.update(j, func(j *Job) {
		j.Stage = ""
		switch {
		case err == nil:
			j.State = Succeeded
			j.Outputs = res.Outputs
			j.Seconds = res.Total
			j.Progress.Done = j.Progress.Total
			if res.Report != nil {
				j.Warnings = res.Report.Warnings
			}
			if p, ok := res.Outputs["mp4"]; ok {
				j.Report = filepath.Join(filepath.Dir(p), "build-report.json")
			}
		case errors.Is(err, context.Canceled):
			j.State = Cancelled
			j.Error = derr.New(derr.Cancelled, "the build was cancelled")
		default:
			j.State = Failed
			j.Error = derr.As(err)
		}
	})
}

// Get returns a copy of a job.
func (m *Manager) Get(id string) (*Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, ok := m.jobs[id]
	if !ok {
		return nil, derr.New(derr.SpecInvalidField, "no job %q", id).WithHint("Use the jobId returned by build.")
	}
	c := *j
	return &c, nil
}

// Cancel stops a running job.
func (m *Manager) Cancel(id string) error {
	m.mu.Lock()
	cancel, ok := m.cancels[id]
	m.mu.Unlock()
	if !ok {
		return derr.New(derr.SpecInvalidField, "job %q is not running", id)
	}
	cancel()
	return nil
}

// Wait blocks until the job is terminal or ctx ends (used by tests).
func (m *Manager) Wait(ctx context.Context, id string) (*Job, error) {
	for {
		j, err := m.Get(id)
		if err != nil {
			return nil, err
		}
		if j.Terminal() {
			return j, nil
		}
		select {
		case <-ctx.Done():
			return j, fmt.Errorf("wait: %w", ctx.Err())
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func newID(t time.Time) string {
	return fmt.Sprintf("job_%s_%s", t.Format("20060102T150405"), cache.RandomID()[:6])
}
