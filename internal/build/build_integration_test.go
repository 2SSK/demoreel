//go:build integration

package build_test

import (
	"archive/zip"
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/2SSK/demoreel/internal/browser"
	"github.com/2SSK/demoreel/internal/build"
	"github.com/2SSK/demoreel/internal/player"
	"github.com/2SSK/demoreel/internal/pptx"
	"github.com/2SSK/demoreel/internal/serve"
	"github.com/2SSK/demoreel/internal/spec"
	"github.com/2SSK/demoreel/internal/tools"
)

func init() {
	build.DefaultHooks = build.Hooks{Record: browser.Hook, PPTX: pptx.Hook, Player: player.Hook}
}

const specTmpl = `title: Integration
voice: piper:en_US-lessac-medium
browser: { baseUrl: "BASE/" }
chapters:
  - id: intro
    title: Intro
    card: { subtitle: "A card first" }
    narration: "Hello there. NARRATION"
    slide: { layout: bullets, heading: Two points, bullets: [One, Two] }
  - id: live
    title: Live
    narration: "Here is the app. It thinks for a while, then answers."
    browser:
      - goto: index.html?delay=5
      - click: { testId: new-report }
      - type: { testId: report-prompt, text: "Revenue", submit: true }
      - waitFor: { text: Report ready, timeout: 30 }
      - pause: 1
`

func write(t *testing.T, dir, base, narration string) *spec.Spec {
	t.Helper()
	src := strings.ReplaceAll(strings.ReplaceAll(specTmpl, "BASE", base), "NARRATION", narration)
	p := filepath.Join(dir, "demo.yaml")
	require.NoError(t, os.WriteFile(p, []byte(src), 0o600))
	r := spec.LoadFile(p)
	require.Empty(t, r.Problems.Errors(), "%v", r.Problems)
	return r.Spec
}

func cached(r *build.Report, chapter string) map[string]bool {
	out := map[string]bool{}
	for _, s := range r.Stages {
		if s.Chapter == chapter {
			out[s.Stage] = s.Cached
		}
	}
	return out
}

func TestBuildAndRebuild(t *testing.T) {
	srv := httptest.NewServer(serve.Handler(filepath.Join("..", "..", "examples", "product-tour", "site")))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()
	dir := t.TempDir()
	tl := tools.Resolve(tools.Config{})

	// 1. cold build
	s := write(t, dir, srv.URL, "This is the first version.")
	res, err := build.New(s, tl, build.Options{}).Run(ctx)
	require.NoError(t, err)
	for _, k := range []string{"mp4", "vtt", "pptx", "html", "chapters"} {
		require.FileExists(t, res.Outputs[k], k)
	}
	require.Len(t, res.Chapters, 2)
	assert.InDelta(t, 3.0, res.Chapters[0].CardSeconds, 1e-9)

	out, err := exec.Command(tl.FFprobe, "-v", "error", "-show_chapters", "-show_streams", "-of", "json", res.Outputs["mp4"]).Output()
	require.NoError(t, err)
	var probe struct {
		Chapters []struct{ Tags map[string]string } `json:"chapters"`
		Streams  []struct {
			CodecType string            `json:"codec_type"`
			Tags      map[string]string `json:"tags"`
		} `json:"streams"`
	}
	require.NoError(t, json.Unmarshal(out, &probe))
	require.Len(t, probe.Chapters, 2)
	assert.Equal(t, "Live", probe.Chapters[1].Tags["title"])
	kinds := map[string]string{}
	for _, st := range probe.Streams {
		kinds[st.CodecType] = st.Tags["language"]
	}
	assert.Equal(t, "eng", kinds["subtitle"])
	assert.Contains(t, kinds, "audio")

	var cf build.ChaptersFile
	b, _ := os.ReadFile(res.Outputs["chapters"])
	require.NoError(t, json.Unmarshal(b, &cf))
	assert.InDelta(t, res.Total, cf.TotalSeconds, 0.02)
	assert.Equal(t, "stills/intro.png", cf.Chapters[0].Still)

	z, err := zip.OpenReader(res.Outputs["pptx"])
	require.NoError(t, err)
	slides := 0
	for _, f := range z.File {
		if strings.HasPrefix(f.Name, "ppt/slides/slide") && strings.HasSuffix(f.Name, ".xml") {
			slides++
		}
	}
	_ = z.Close()
	assert.Equal(t, 3, slides, "card + slide + browser screenshot")

	// 2. no change: everything cached
	res2, err := build.New(s, tl, build.Options{}).Run(ctx)
	require.NoError(t, err)
	for _, st := range res2.Report.Stages {
		if st.Chapter != "" { // join and packaging always run; they take about a second
			assert.True(t, st.Cached, "%s/%s should be cached on an unchanged rebuild", st.Chapter, st.Stage)
		}
	}

	// 3. edit one chapter's narration: only that chapter re-voices and re-encodes
	s = write(t, dir, srv.URL, "This is the second version.")
	res3, err := build.New(s, tl, build.Options{}).Run(ctx)
	require.NoError(t, err)
	intro, live := cached(res3.Report, "intro"), cached(res3.Report, "live")
	assert.False(t, intro["narrate"])
	assert.False(t, intro["chapter-encode"])
	assert.True(t, intro["card"], "the card does not depend on narration")
	assert.True(t, intro["slide-still"])
	for stage, c := range live {
		assert.True(t, c, "live/%s should be cached", stage)
	}

	// 4. one chapter only
	res4, err := build.New(s, tl, build.Options{Chapter: "intro"}).Run(ctx)
	require.NoError(t, err)
	assert.FileExists(t, filepath.Join(dir, "out", "preview", "intro.mp4"))
	assert.Len(t, res4.Chapters, 1)
}
