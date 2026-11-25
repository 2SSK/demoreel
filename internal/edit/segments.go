// Package edit turns recorded pictures and narration into finished chapters: wait compression, speed-up and
// freeze to fit the narration, subtitles, chapter encode and the final join.
package edit

import (
	"github.com/2SSK/demoreel/internal/derr"
	"github.com/2SSK/demoreel/internal/spec"
)

// Mark labels.
const (
	MarkStepStart  = "step-start"
	MarkStepEnd    = "step-end"
	MarkWaitStart  = "wait-start"
	MarkWaitEnd    = "wait-end"
	MarkScreenshot = "screenshot"
	MarkNamed      = "named"
	MarkEnd        = "end"
	MarkError      = "error"
)

// Mark is one entry of a recording's marks log (times in the recording's clock, seconds).
type Mark struct {
	T     float64 `json:"t"`
	Label string  `json:"label"`
	Step  *int    `json:"step,omitempty"`
	Kind  string  `json:"kind,omitempty"`
	Name  string  `json:"name,omitempty"`
}

// Segment kinds.
const (
	KindAction = "action"
	KindWait   = "wait"
)

// Segment is a stretch of source video [From, To) played at Speed.
type Segment struct {
	From  float64 `json:"from"`
	To    float64 `json:"to"`
	Speed float64 `json:"speed"`
	Kind  string  `json:"kind"`
}

// Segments covers [start, end] in order. Stretches between wait-start/wait-end marks are compressed so each wait
// shows for at most maxWaitShown seconds; everything else plays at real speed.
func Segments(marks []Mark, start, end, maxWaitShown float64) []Segment {
	type span struct{ a, b float64 }
	var waits []span
	open := -1.0
	for _, m := range marks {
		switch m.Label {
		case MarkWaitStart:
			open = m.T
		case MarkWaitEnd:
			if open >= 0 {
				waits = append(waits, span{open, m.T})
				open = -1
			}
		}
	}
	var segs []Segment
	cursor := start
	for _, w := range waits {
		a, b := max(w.a, start), min(w.b, end)
		if b <= a || a < cursor {
			continue
		}
		if a > cursor {
			segs = append(segs, Segment{From: cursor, To: a, Speed: 1, Kind: KindAction})
		}
		segs = append(segs, Segment{From: a, To: b, Speed: max(1, (b-a)/maxWaitShown), Kind: KindWait})
		cursor = b
	}
	if end > cursor {
		segs = append(segs, Segment{From: cursor, To: end, Speed: 1, Kind: KindAction})
	}
	return segs
}

// Shown is the playing time of segments after retiming.
func Shown(segs []Segment) float64 {
	total := 0.0
	for _, s := range segs {
		total += (s.To - s.From) / s.Speed
	}
	return total
}

// Fitted is a clip retimed to fit its narration.
type Fitted struct {
	Segments []Segment `json:"segments"`
	Speedup  float64   `json:"speedup"`
	Shown    float64   `json:"shown"`  // picture length after retiming
	Target   float64   `json:"target"` // delay + narration + tail
	Length   float64   `json:"length"` // max(shown, target)
	Held     float64   `json:"held"`   // seconds the last frame is held
	Warnings derr.List `json:"-"`
}

// Fit speeds a clip up (at most maxSpeedup) when it runs far longer than its narration, and holds the last frame
// when it is shorter.
func Fit(segs []Segment, target float64, t spec.Timing) Fitted {
	f := Fitted{Segments: segs, Speedup: 1, Target: target}
	shown := Shown(segs)
	if shown > target*t.SpeedupTrigger {
		f.Speedup = min(shown/(target*t.SpeedupTarget), t.MaxSpeedup)
		out := make([]Segment, len(segs))
		for i, s := range segs {
			s.Speed *= f.Speedup
			out[i] = s
		}
		f.Segments = out
		shown = Shown(out)
		if shown > target*t.SpeedupTrigger {
			f.Warnings = append(f.Warnings, derr.Warn(derr.EditSpeedupCapped,
				"clip is %.1f s after compressing waits and speeding up %.1fx; narration is %.1f s, so %.1f s are silent",
				shown, f.Speedup, target, shown-target).
				WithHint("Lengthen the narration by about %.0f s, or remove steps.", shown-target))
		}
	}
	f.Shown = shown
	f.Length = max(shown, target)
	f.Held = f.Length - shown
	if f.Held > 4 {
		f.Warnings = append(f.Warnings, derr.Warn(derr.EditFrozenLong,
			"the last frame is held for %.1f s because the narration outlasts the clip", f.Held).
			WithHint("Add a pause or more steps, or shorten the narration."))
	}
	return f
}
