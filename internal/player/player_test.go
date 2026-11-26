package player

import (
	"path/filepath"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/2SSK/demoreel/internal/build"
	"github.com/2SSK/demoreel/internal/spec"
)

func TestRender(t *testing.T) {
	s := &spec.Spec{Title: "Acme <Reports>", Description: "A tour.", Chapters: []spec.Chapter{{ID: "a"}, {ID: "b"}}}
	spec.ApplyDefaults(s)
	out := t.TempDir()
	res := &build.Result{
		Total: 75.4,
		Chapters: []*build.ChapterResult{
			{ID: "intro", Title: "Hello", Kind: "slide", Start: 0, Still: filepath.Join(out, "stills", "intro.png")},
			{ID: "live", Title: "Make a report", Kind: "browser", Start: 61.2},
		},
		Outputs: map[string]string{"mp4": filepath.Join(out, "demo.mp4"), "vtt": filepath.Join(out, "demo.vtt"),
			"pptx": filepath.Join(out, "demo.pptx")},
	}
	html, err := Render(s, res, out)
	require.NoError(t, err)
	assert.Contains(t, html, "Acme &lt;Reports&gt;", "title is escaped")
	assert.Contains(t, html, `src="demo.mp4"`)
	assert.Contains(t, html, `src="demo.vtt"`)
	assert.Contains(t, html, `poster="stills/intro.png"`)
	assert.Contains(t, html, `data-start="61.2"`)
	assert.Contains(t, html, "<time>1:01</time>")
	assert.Contains(t, html, `class="live"`)
	assert.Contains(t, html, "1:15 · narrated")
	ext := regexp.MustCompile(`(src|href)="https?://`)
	assert.False(t, ext.MatchString(html), "the page must not load anything external")
}

func TestClock(t *testing.T) {
	assert.Equal(t, "0:00", Clock(0))
	assert.Equal(t, "8:31", Clock(510.6))
}
