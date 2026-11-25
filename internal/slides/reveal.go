// Package slides renders slide chapters and title cards to HTML and captures them frame by frame.
package slides

import (
	"github.com/2SSK/demoreel/internal/spec"
	"github.com/2SSK/demoreel/internal/voice"
)

// Reveal timing constants (fractions of the narration).
const (
	firstAt     = 0.02 // the first unpinned item appears almost immediately
	lastAt      = 0.85 // an unpinned last item appears early enough to stay on screen a while
	minSeparate = 0.15 // seconds between two items that would otherwise appear together
)

// Times resolves when each revealable item appears, in seconds from the start of the chapter picture.
//
// Pinned items keep their time: `at: 0.4` → delay + 0.4·L, `at: {sentence: k}` → the start of sentence k.
// Unpinned items are spread evenly between their pinned neighbours; a leading run starts at 0.02 and a trailing
// run ends by 0.85. The result is non-decreasing with at least 0.15 s between items.
func Times(ats []*spec.At, narration, delay float64, sentences []voice.Span) []float64 {
	n := len(ats)
	if n == 0 {
		return nil
	}
	if narration <= 0 {
		narration = 1
	}
	frac := make([]float64, n)
	pinned := make([]bool, n)
	for i, a := range ats {
		switch {
		case a == nil:
		case a.Fraction != nil:
			frac[i], pinned[i] = clamp(*a.Fraction, 0, 1), true
		case a.Sentence != nil && len(sentences) > 0:
			k := min(max(*a.Sentence, 1), len(sentences)) - 1
			frac[i], pinned[i] = clamp(sentences[k].Start/narration, 0, 1), true
		}
	}
	i := 0
	for i < n {
		if pinned[i] {
			i++
			continue
		}
		j := i
		for j < n && !pinned[j] {
			j++
		}
		fillRun(frac, i, j, pinned)
		i = j
	}
	out := make([]float64, n)
	for k, f := range frac {
		out[k] = delay + f*narration
		if k > 0 && out[k] < out[k-1]+minSeparate {
			out[k] = out[k-1] + minSeparate
		}
	}
	return out
}

// fillRun spreads the unpinned items frac[i:j] between their neighbours.
func fillRun(frac []float64, i, j int, pinned []bool) {
	m := j - i
	hasPrev, hasNext := i > 0 && pinned[i-1], j < len(frac) && pinned[j]
	switch {
	case !hasPrev && !hasNext: // nothing pinned at all
		for k := range m {
			if m == 1 {
				frac[i+k] = firstAt
			} else {
				frac[i+k] = firstAt + float64(k)*(lastAt-firstAt)/float64(m-1)
			}
		}
	case !hasPrev: // leading run before a pin
		q := max(frac[j], firstAt)
		for k := range m {
			frac[i+k] = firstAt + float64(k)*(q-firstAt)/float64(m)
		}
	case !hasNext: // trailing run after a pin
		p := frac[i-1]
		end := clamp(max(lastAt, p+0.05), p, 0.95)
		for k := range m {
			frac[i+k] = p + float64(k+1)*(end-p)/float64(m)
		}
	default: // between two pins
		p, q := frac[i-1], frac[j]
		for k := range m {
			frac[i+k] = p + float64(k+1)*(q-p)/float64(m+1)
		}
	}
}

func clamp(v, lo, hi float64) float64 { return min(max(v, lo), hi) }
