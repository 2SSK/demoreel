package spec

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/2SSK/demoreel/internal/derr"
)

const hello = `
title: Hello demoreel
voice: kokoro:am_michael
pronounce: { "S Q L": SQL }
chapters:
  - id: intro
    title: Hello
    narration: "Hello. This is demoreel."
    slide:
      layout: title
      heading: Hello demoreel
      tags: [one, two]
  - id: why
    title: Why
    narration: "Three reasons."
    slide:
      layout: cards
      heading: Three reasons
      cards:
        - { title: Fast, body: "Builds in seconds", at: 0.1 }
        - { title: Exact, at: { sentence: 1 } }
  - id: live
    title: Live
    narration: "Now the app."
    browser:
      - goto: https://example.com
      - waitFor: { text: Example Domain, timeout: 10 }
      - click: { role: link, name: More information }
      - type: { testId: q, text: "hello", submit: true }
      - press: Control+K
      - scroll: { by: 400 }
      - pause: 1.5
      - screenshot: true
      - mark: done
`

func load(t *testing.T, src string) Result {
	t.Helper()
	return Load([]byte(src), filepath.Join(t.TempDir(), "demo.yaml"))
}

func codes(l derr.List) []derr.Code {
	out := make([]derr.Code, 0, len(l))
	for _, e := range l {
		out = append(out, e.Code)
	}
	return out
}

func TestLoad(t *testing.T) {
	t.Run("valid spec decodes with defaults", func(t *testing.T) {
		r := load(t, hello)
		require.Empty(t, r.Problems.Errors(), "%v", r.Problems)
		s := r.Spec
		assert.Equal(t, Voice{Provider: "kokoro", Name: "am_michael", Speed: 1, SentenceGap: 0.35, ParagraphGap: 0.7,
			Loudness: -16, Stability: 0.5}, s.Voice)
		assert.Equal(t, []int{1600, 900}, s.Size)
		assert.Equal(t, 30, s.FPS)
		assert.Equal(t, DefaultTiming, s.Timing)
		assert.Equal(t, "bars", s.Chapters[0].Slide.Motif)
		assert.Equal(t, KindBrowser, s.Chapters[2].Kind())
		card := s.Chapters[1].Slide.Cards
		require.NotNil(t, card[0].At.Fraction)
		assert.InDelta(t, 0.1, *card[0].At.Fraction, 1e-9)
		require.NotNil(t, card[1].At.Sentence)
		assert.Equal(t, 1, *card[1].At.Sentence)
	})

	t.Run("browser steps decode by kind", func(t *testing.T) {
		st := load(t, hello).Spec.Chapters[2].Browser
		require.Len(t, st, 9)
		assert.Equal(t, "https://example.com", st[0].URL)
		assert.Equal(t, "Example Domain", st[1].Target.Text)
		assert.InDelta(t, 10.0, st[1].Timeout, 1e-9)
		assert.Equal(t, Target{Role: "link", Name: "More information"}, *st[2].Target)
		assert.Equal(t, "q", st[3].Target.TestID)
		assert.Equal(t, "hello", st[3].Text)
		assert.True(t, st[3].Submit)
		assert.Equal(t, "Control+K", st[4].Key)
		assert.InDelta(t, 400.0, st[5].By, 1e-9)
		assert.InDelta(t, 1.5, st[6].Seconds, 1e-9)
		assert.Equal(t, StepScreenshot, st[7].Kind)
		assert.Equal(t, "done", st[8].Name)
	})

	t.Run("JSON decodes the same as YAML", func(t *testing.T) {
		js := `{"title":"T","chapters":[{"id":"a","title":"A","narration":"Hi.","slide":{"layout":"bullets","bullets":["x",{"text":"y","at":0.5}]}}]}`
		r := load(t, js)
		require.Empty(t, r.Problems.Errors(), "%v", r.Problems)
		b := r.Spec.Chapters[0].Slide.Bullets
		assert.Equal(t, "x", b[0].Text)
		assert.Equal(t, "y", b[1].Text)
	})
}

func TestValidationErrors(t *testing.T) {
	tests := []struct {
		name     string
		src      string
		code     derr.Code
		path     string
		chapter  string
		hintPart string
	}{
		{"typo suggests field", `title: T
chapters:
  - id: a
    title: A
    narraton: "Hi."
    slide: {layout: title, heading: H}`, derr.SpecUnknownField, "chapters[0].narraton", "a", "narration"},
		{"unknown layout suggests", `title: T
chapters:
  - {id: a, title: A, narration: Hi., slide: {layout: card, heading: H}}`, derr.SpecUnknownLayout, "chapters[0].slide.layout", "a", "cards"},
		{"needs slide or browser", `title: T
chapters:
  - {id: a, title: A, narration: Hi.}`, derr.SpecChapterKind, "chapters[0]", "a", "slide:"},
		{"duplicate id", `title: T
chapters:
  - {id: a, title: A, narration: Hi., slide: {layout: title, heading: H}}
  - {id: a, title: B, narration: Hi., slide: {layout: title, heading: H}}`, derr.SpecDuplicateID, "chapters[1].id", "a", "unique"},
		{"field from another layout", `title: T
chapters:
  - {id: a, title: A, narration: Hi., slide: {layout: bullets, bullets: [x], cards: [{title: c}]}}`, derr.SpecInvalidField, "chapters[0].slide.cards", "a", "bullets"},
		{"unknown step", `title: T
chapters:
  - {id: a, title: A, narration: Hi., browser: [{clik: {testId: x}}]}`, derr.SpecInvalidField, "chapters[0].browser[0].clik", "a", "click"},
		{"click without target", `title: T
chapters:
  - {id: a, title: A, narration: Hi., browser: [{goto: "https://x.dev"}, {click: {button: left}}]}`, derr.SpecInvalidField, "chapters[0].browser[1].click", "a", "testId"},
		{"wrong type", `title: T
fps: fast
chapters:
  - {id: a, title: A, narration: Hi., slide: {layout: title, heading: H}}`, derr.SpecInvalidField, "fps", "", ""},
		{"bad pause", `title: T
chapters:
  - {id: a, title: A, narration: "Hi. [pause 9]", slide: {layout: title, heading: H}}`, derr.SpecBadPause, "chapters[0].narration", "a", "0.1 to 5"},
		{"missing storage state", `title: T
auth: {storageState: ./nope.json}
chapters:
  - {id: a, title: A, narration: Hi., browser: [{goto: "https://x.dev"}]}`, derr.SpecFileMissing, "auth.storageState", "", "auth export"},
		{"at out of order", `title: T
chapters:
  - {id: a, title: A, narration: Hi., slide: {layout: bullets, bullets: [{text: x, at: 0.5}, {text: y, at: 0.2}]}}`, derr.SpecInvalidField, "chapters[0].slide.bullets[1].at", "a", "increase"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := load(t, tc.src)
			var found *derr.Error
			for _, e := range r.Problems {
				if e.Code == tc.code && e.Path == tc.path {
					found = e
				}
			}
			require.NotNil(t, found, "want %s at %s, got %v", tc.code, tc.path, r.Problems)
			assert.Equal(t, tc.chapter, found.Chapter)
			assert.Contains(t, found.Hint, tc.hintPart)
		})
	}
}

func TestAllErrorsReportedTogether(t *testing.T) {
	r := load(t, `title: ""
fps: 7
chapters:
  - {id: "Bad Id", title: "", narration: "", slide: {layout: nope}}`)
	errs := r.Problems.Errors()
	assert.GreaterOrEqual(t, len(errs), 5, "%v", codes(errs))
}

func TestPositions(t *testing.T) {
	r := load(t, "title: T\nchapters:\n  - id: a\n    title: A\n    narraton: hi\n    slide: {layout: title, heading: H}\n")
	require.NotEmpty(t, r.Problems)
	assert.Equal(t, 5, r.Problems[0].Line)
}

func TestWarnings(t *testing.T) {
	r := load(t, `title: T
chapters:
  - {id: a, title: A, narration: Hi., browser: [{goto: "https://x.dev"}, {click: {selector: "#go"}},
     {type: {testId: k, text: "sk-abcdefghijklmnopqrstuvwxyz"}}]}`)
	assert.Empty(t, r.Problems.Errors())
	assert.ElementsMatch(t, []derr.Code{derr.SpecRawSelector, derr.SpecLooksLikeSecret}, codes(r.Problems.Warnings()))
}

func TestParseError(t *testing.T) {
	r := load(t, "title: [unclosed\nchapters: x")
	require.Len(t, r.Problems, 1)
	assert.Equal(t, derr.SpecParse, r.Problems[0].Code)
	assert.Nil(t, r.Spec)
}

func TestParseVoice(t *testing.T) {
	assert.Equal(t, Voice{Provider: "piper", Name: "en_US-lessac-medium"}, ParseVoice("en_US-lessac-medium"))
	assert.Equal(t, Voice{Provider: "kokoro", Name: "bf_emma"}, ParseVoice("bf_emma"))
	assert.Equal(t, Voice{Provider: "elevenlabs", Name: "abc"}, ParseVoice("elevenlabs:abc"))
}

func TestImageFileResolvesRelativeToSpec(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "shot.png"), []byte("x"), 0o600))
	src := `title: T
chapters:
  - {id: a, title: A, narration: Hi., slide: {layout: image, src: shot.png}}`
	r := Load([]byte(src), filepath.Join(dir, "demo.yaml"))
	assert.Empty(t, r.Problems.Errors(), "%v", r.Problems)
}

func TestSuggest(t *testing.T) {
	assert.Equal(t, "narration", suggest("narraton", []string{"id", "title", "narration"}))
	assert.Empty(t, suggest("zzzzzz", []string{"id", "title"}))
}
