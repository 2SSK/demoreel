package edit

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/2SSK/demoreel/internal/derr"
	"github.com/2SSK/demoreel/internal/spec"
	"github.com/2SSK/demoreel/internal/voice"
)

func marks(pairs ...float64) []Mark {
	var m []Mark
	for i := 0; i+1 < len(pairs); i += 2 {
		m = append(m, Mark{T: pairs[i], Label: MarkWaitStart}, Mark{T: pairs[i+1], Label: MarkWaitEnd})
	}
	return m
}

func TestSegments(t *testing.T) {
	tests := []struct {
		name  string
		marks []Mark
		start float64
		end   float64
		want  []Segment
	}{
		{"no waits", nil, 0, 10, []Segment{{0, 10, 1, KindAction}}},
		{"one long wait compressed", marks(2, 24), 0, 30, []Segment{{0, 2, 1, KindAction}, {2, 24, 10, KindWait}, {24, 30, 1, KindAction}}},
		{"short wait not slowed", marks(2, 3), 0, 5, []Segment{{0, 2, 1, KindAction}, {2, 3, 1, KindWait}, {3, 5, 1, KindAction}}},
		{"window cuts a wait", marks(2, 24), 13, 30, []Segment{{13, 24, 5, KindWait}, {24, 30, 1, KindAction}}},
		{"wait at the end", marks(8, 30), 0, 30, []Segment{{0, 8, 1, KindAction}, {8, 30, 10, KindWait}}},
		{"unclosed wait ignored", []Mark{{T: 1, Label: MarkWaitStart}}, 0, 4, []Segment{{0, 4, 1, KindAction}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Segments(tc.marks, tc.start, tc.end, 2.2)
			require.Len(t, got, len(tc.want))
			for i := range got {
				assert.InDelta(t, tc.want[i].From, got[i].From, 1e-9)
				assert.InDelta(t, tc.want[i].To, got[i].To, 1e-9)
				assert.InDelta(t, tc.want[i].Speed, got[i].Speed, 1e-9)
				assert.Equal(t, tc.want[i].Kind, got[i].Kind)
			}
		})
	}
}

func TestWaitShownAtMostMax(t *testing.T) {
	segs := Segments(marks(1, 61), 0, 62, 2.2)
	assert.InDelta(t, 1+2.2+1, Shown(segs), 1e-9)
}

func TestFit(t *testing.T) {
	tm := spec.DefaultTiming
	t.Run("shorter clip holds last frame", func(t *testing.T) {
		f := Fit([]Segment{{0, 5, 1, KindAction}}, 8, tm)
		assert.InDelta(t, 1.0, f.Speedup, 1e-9)
		assert.InDelta(t, 8, f.Length, 1e-9)
		assert.InDelta(t, 3, f.Held, 1e-9)
		assert.Empty(t, f.Warnings)
	})
	t.Run("slightly long clip untouched", func(t *testing.T) {
		f := Fit([]Segment{{0, 10, 1, KindAction}}, 8, tm)
		assert.InDelta(t, 1.0, f.Speedup, 1e-9)
		assert.InDelta(t, 10, f.Length, 1e-9)
	})
	t.Run("long clip sped up to target", func(t *testing.T) {
		f := Fit([]Segment{{0, 20, 1, KindAction}}, 10, tm)
		assert.InDelta(t, 20.0/11.5, f.Speedup, 1e-9)
		assert.InDelta(t, 11.5, f.Shown, 1e-9)
		assert.Empty(t, f.Warnings)
	})
	t.Run("very long clip capped with warning", func(t *testing.T) {
		f := Fit([]Segment{{0, 40, 1, KindAction}}, 10, tm)
		assert.InDelta(t, 1.8, f.Speedup, 1e-9)
		require.Len(t, f.Warnings, 1)
		assert.Equal(t, derr.EditSpeedupCapped, f.Warnings[0].Code)
		assert.Contains(t, f.Warnings[0].Hint, "Lengthen the narration")
	})
	t.Run("long hold warns", func(t *testing.T) {
		f := Fit([]Segment{{0, 2, 1, KindAction}}, 9, tm)
		require.Len(t, f.Warnings, 1)
		assert.Equal(t, derr.EditFrozenLong, f.Warnings[0].Code)
	})
}

func TestChapterCues(t *testing.T) {
	long := "When you ask a question, the assistant reads the schema, writes a query, runs it on a copy of the data, and draws a chart for you."
	spans := []voice.Span{
		{Index: 1, Start: 0, End: 2, Written: "Hello there."},
		{Index: 2, Start: 2.35, End: 10.35, Written: long},
	}
	cues := ChapterCues(spans, 10.4, 30)
	require.Len(t, cues, 3)
	assert.InDelta(t, 10.4, cues[0].Start, 1e-9)
	assert.InDelta(t, 12.75, cues[0].End, 1e-9, "held until the next cue")
	assert.LessOrEqual(t, len(cues[1].Text), 95)
	assert.True(t, strings.HasSuffix(cues[1].Text, ","))
	assert.InDelta(t, 20.75, cues[2].End, 1e-9)
	assert.Equal(t, long, cues[1].Text+" "+cues[2].Text)
}

func TestCuesClampedToChapter(t *testing.T) {
	cues := ChapterCues([]voice.Span{{Start: 0, End: 5, Written: "x"}}, 0, 3)
	assert.InDelta(t, 3, cues[0].End, 1e-9)
}

func TestStamp(t *testing.T) {
	assert.Equal(t, "00:01:02.500", Stamp(62.5, false))
	assert.Equal(t, "01:00:00,001", Stamp(3600.001, true))
	assert.Contains(t, VTT([]Cue{{0, 1, "Hi"}}), "WEBVTT\n\n00:00:00.000 --> 00:00:01.000\nHi")
	assert.Contains(t, SRT([]Cue{{0, 1, "Hi"}}), "1\n00:00:00,000 --> 00:00:01,000\nHi")
}

func TestMetadata(t *testing.T) {
	m := Metadata("Demo; one", []JoinChapter{{Title: "A=B", Start: 0, Seconds: 2.5}, {Title: "C", Start: 2.5, Seconds: 1}})
	assert.Contains(t, m, "title=Demo\\; one")
	assert.Contains(t, m, "START=2500\nEND=3500\ntitle=C")
	assert.Contains(t, m, "title=A\\=B")
}

func TestClipList(t *testing.T) {
	frames := []Frame{{T: 0, Path: "a"}, {T: 1, Path: "b"}, {T: 5, Path: "c"}}
	segs := []Segment{{0.5, 1, 1, KindAction}, {1, 5, 2, KindWait}, {5, 6, 1, KindAction}}
	paths, durs := ClipList(frames, segs)
	assert.Equal(t, []string{"a", "b", "c"}, paths)
	assert.InDeltaSlice(t, []float64{0.5, 2, 1}, durs, 1e-9)
}
