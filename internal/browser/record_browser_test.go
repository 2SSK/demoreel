//go:build browser

package browser

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/2SSK/demoreel/internal/chrome"
	"github.com/2SSK/demoreel/internal/derr"
	"github.com/2SSK/demoreel/internal/edit"
	"github.com/2SSK/demoreel/internal/serve"
	"github.com/2SSK/demoreel/internal/spec"
	"github.com/2SSK/demoreel/internal/tools"
)

func site(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(serve.Handler(filepath.Join("..", "..", "examples", "product-tour", "site")))
	t.Cleanup(srv.Close)
	return srv.URL
}

func loadSpec(t *testing.T, src string) *spec.Spec {
	t.Helper()
	r := spec.Load([]byte(src), filepath.Join(t.TempDir(), "demo.yaml"))
	require.Empty(t, r.Problems.Errors(), "%v", r.Problems)
	return r.Spec
}

func launch(ctx context.Context, t *testing.T) (*chrome.Browser, *tools.Tools) {
	t.Helper()
	tl := tools.Resolve(tools.Config{})
	br, err := chrome.Launch(ctx, chrome.Options{Bin: tl.Chrome, Headless: true, Width: 1600, Height: 900})
	require.NoError(t, err)
	t.Cleanup(br.Close)
	return br, tl
}

func TestRecordFixture(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	s := loadSpec(t, `title: T
browser: { baseUrl: "`+site(t)+`/" }
chapters:
  - id: live
    title: Live
    narration: "Make a report."
    browser:
      - goto: index.html?delay=6
      - waitFor: { text: Welcome back }
      - waitFor: { text: Fresh, timeout: 3 }
      - click: { testId: new-report }
      - type: { testId: report-prompt, text: "Revenue by region", submit: true }
      - waitFor: { text: Report ready, timeout: 30 }
      - highlight: { role: img, name: Revenue by region bar chart, seconds: 1 }
      - click: { testId: embed-toggle, frame: dashboard }
      - waitFor: { text: "Table view", frame: dashboard }
      - pause: 0.5
`)
	br, tl := launch(ctx, t)
	dir := t.TempDir()
	res, err := Record(ctx, br, s, &s.Chapters[0], dir, Options{})
	require.NoError(t, err)

	assert.Greater(t, len(res.Frames), 20, "screencast produced frames")
	assert.Greater(t, res.End-res.Start, 8.0)
	_, err = os.Stat(filepath.Join(dir, "still.png"))
	assert.NoError(t, err)

	segs := edit.Segments(res.Marks, res.Start, res.End, 2.2)
	var longest edit.Segment
	for _, sg := range segs {
		if sg.Kind == edit.KindWait && sg.To-sg.From > longest.To-longest.From {
			longest = sg
		}
	}
	assert.Greater(t, longest.To-longest.From, 5.0, "the report wait was recorded")
	assert.InDelta(t, 2.2, (longest.To-longest.From)/longest.Speed, 0.01, "and is shown for 2.2 s")
	assert.Less(t, edit.Shown(segs), res.End-res.Start-3, "the cut is shorter than real time")

	out := filepath.Join(dir, "clip.mp4")
	frames := make([]edit.Frame, len(res.Frames))
	for i, f := range res.Frames {
		frames[i] = edit.Frame{T: f.T, Path: filepath.Join(dir, f.Path)}
	}
	fit := edit.Fit(segs, 6, s.Timing)
	require.NoError(t, edit.EncodeClip(ctx, tl, frames, fit.Segments, fit.Length, 1600, 900, 30, out))
	d, err := tl.Duration(ctx, out)
	require.NoError(t, err)
	assert.InDelta(t, fit.Length, d, 0.1)
	if keep := os.Getenv("DEMOREEL_KEEP"); keep != "" {
		b, _ := os.ReadFile(out)
		_ = os.WriteFile(filepath.Join(keep, "clip.mp4"), b, 0o600)
	}
}

func TestHiddenTextIsNeverMatched(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	s := loadSpec(t, `title: T
chapters:
  - id: c
    title: C
    narration: "x"
    browser:
      - goto: "`+site(t)+`/index.html"
      - waitFor: { text: Refresh, exact: true, timeout: 1.5 }
`)
	br, _ := launch(ctx, t)
	_, err := Record(ctx, br, s, &s.Chapters[0], t.TempDir(), Options{ErrorDir: t.TempDir()})
	require.Error(t, err)
	de := derr.As(err)
	assert.Equal(t, derr.StepTimeout, de.Code)
	assert.Equal(t, 1, *de.Step)
	assert.Equal(t, "chapters[0].browser[1].waitFor", de.Path)
	assert.NotEmpty(t, de.File, "an error screenshot is saved")
}

func TestStorageStateSignsIn(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	base := site(t)
	dir := t.TempDir()
	state := `{"cookies":[],"origins":[{"origin":"` + base + `","localStorage":[{"name":"acme_token","value":"t"}]}]}`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "state.json"), []byte(state), 0o600))
	src := `title: T
auth: { storageState: state.json }
chapters:
  - id: c
    title: C
    narration: "x"
    browser:
      - goto: "` + base + `/account.html"
      - waitFor: { testId: account-name, timeout: 3 }
`
	r := spec.Load([]byte(src), filepath.Join(dir, "demo.yaml"))
	require.Empty(t, r.Problems.Errors(), "%v", r.Problems)
	br, _ := launch(ctx, t)
	_, err := Record(ctx, br, r.Spec, &r.Spec.Chapters[0], t.TempDir(), Options{})
	require.NoError(t, err)

	// Without the state the page redirects to sign-in and the hint says so.
	s2 := loadSpec(t, `title: T
chapters:
  - id: c
    title: C
    narration: "x"
    browser:
      - goto: "`+base+`/account.html"
      - waitFor: { testId: account-name, timeout: 2 }
`)
	_, err = Record(ctx, br, s2, &s2.Chapters[0], t.TempDir(), Options{})
	require.Error(t, err)
	assert.Contains(t, derr.As(err).Hint, "auth export")
}
