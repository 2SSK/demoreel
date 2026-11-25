//go:build integration

package slides

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/2SSK/demoreel/internal/chrome"
	"github.com/2SSK/demoreel/internal/spec"
	"github.com/2SSK/demoreel/internal/tools"
)

func TestCaptureCards(t *testing.T) {
	src := `title: T
chapters:
  - id: why
    title: Why
    narration: "Three problems."
    slide:
      layout: cards
      kicker: Why we built it
      heading: Three problems with spreadsheets
      cards:
        - { tag: Before, title: Reports took a day, body: "Someone exported, pasted and checked by hand.", then: "Now: a few seconds" }
        - { title: Numbers didn't match, body: "Every team had its own copy.", then: "Now: one source", color: c2 }
        - { title: Charts weren't trusted, body: "Nobody knew where a number came from.", then: "Now: every number links to its query", color: c4 }
`
	r := spec.Load([]byte(src), filepath.Join(t.TempDir(), "demo.yaml"))
	require.Empty(t, r.Problems.Errors())
	dir := t.TempDir()
	assets := filepath.Join(dir, "assets")
	require.NoError(t, WriteAssets(assets))
	in := Input{Spec: r.Spec, Chapter: &r.Spec.Chapters[0], Narration: 3, Assets: assets}
	html, err := RenderSlide(in)
	require.NoError(t, err)
	hp := filepath.Join(dir, "slide.html")
	require.NoError(t, os.WriteFile(hp, []byte(html), 0o600))

	tl := tools.Resolve(tools.Config{})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	br, err := chrome.Launch(ctx, chrome.Options{Bin: tl.Chrome, Headless: true})
	require.NoError(t, err)
	defer br.Close()
	start := time.Now()
	out := filepath.Join(dir, "slide.mp4")
	res, err := Capture(ctx, br, tl, hp, 1600, 900, 30, in.Length(), out)
	require.NoError(t, err)
	t.Logf("capture %v: %+v", time.Since(start), res)
	assert.Equal(t, 129, res.Frames) // ceil((0.4+3+0.9)*30)
	d, err := tl.Duration(ctx, out)
	require.NoError(t, err)
	assert.InDelta(t, 4.3, d, 0.04)
	still := filepath.Join(dir, "still.png")
	ov, layout, err := Still(br, hp, 1600, 900, still)
	require.NoError(t, err)
	assert.Empty(t, ov)
	require.NotNil(t, layout)
	assert.Greater(t, len(layout.Shapes), 10)
	if keep := os.Getenv("DEMOREEL_KEEP"); keep != "" {
		b, _ := json.MarshalIndent(layout, "", " ")
		_ = os.WriteFile(filepath.Join(keep, "cards-layout.json"), b, 0o600)
	}
	if keep := os.Getenv("DEMOREEL_KEEP"); keep != "" {
		_ = os.MkdirAll(keep, 0o750)
		b, _ := os.ReadFile(still)
		_ = os.WriteFile(filepath.Join(keep, "cards.png"), b, 0o600)
		v, _ := os.ReadFile(out)
		_ = os.WriteFile(filepath.Join(keep, "cards.mp4"), v, 0o600)
	}
}
