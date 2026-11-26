package build

import (
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/2SSK/demoreel/internal/derr"
)

// Event is a progress notification for the CLI and MCP jobs.
type Event struct {
	Type    string      `json:"type"` // stage-start | stage-end | chapter-done | warning | done
	Stage   string      `json:"stage,omitempty"`
	Chapter string      `json:"chapter,omitempty"`
	Cached  bool        `json:"cached,omitempty"`
	Ms      int64       `json:"ms,omitempty"`
	Done    int         `json:"done,omitempty"`
	Total   int         `json:"total,omitempty"`
	Warning *derr.Error `json:"warning,omitempty"`
}

// StageTiming is one stage run in the report.
type StageTiming struct {
	Stage   string `json:"stage"`
	Chapter string `json:"chapter,omitempty"`
	Cached  bool   `json:"cached"`
	Ms      int64  `json:"ms"`
}

// Totals summarise the output.
type Totals struct {
	Seconds         float64 `json:"seconds"`
	Chapters        int     `json:"chapters"`
	Cues            int     `json:"cues"`
	Bytes           int64   `json:"bytes"`
	VoiceSeconds    float64 `json:"voiceSeconds"`
	CloudCharacters int     `json:"cloudCharacters"`
}

// Report is build-report.json (docs/BS.md §7).
type Report struct {
	SchemaVersion int               `json:"schemaVersion"`
	BuildID       string            `json:"buildId"`
	Spec          string            `json:"spec"`
	StartedAt     time.Time         `json:"startedAt"`
	FinishedAt    time.Time         `json:"finishedAt"`
	Status        string            `json:"status"`
	Tools         map[string]string `json:"tools"`
	Stages        []StageTiming     `json:"stages"`
	Totals        Totals            `json:"totals"`
	Outputs       map[string]string `json:"outputs"`
	Warnings      derr.List         `json:"warnings"`
	Error         *derr.Error       `json:"error,omitempty"`

	mu sync.Mutex
}

func (r *Report) addStage(st StageTiming) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.Stages = append(r.Stages, st)
}

func (r *Report) warn(w ...*derr.Error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.Warnings = append(r.Warnings, w...)
}

func (r *Report) addCloud(chars int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.Totals.CloudCharacters += chars
}

// Write saves the report as JSON.
func (r *Report) Write(path string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return fmt.Errorf("report: %w", err)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil { //nolint:gosec // a shareable output
		return fmt.Errorf("write report: %w", err)
	}
	return nil
}

// CachedCount returns how many stage runs were served from cache, and the total.
func (r *Report) CachedCount() (int, int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, s := range r.Stages {
		if s.Cached {
			n++
		}
	}
	return n, len(r.Stages)
}
