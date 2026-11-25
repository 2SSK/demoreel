package edit

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/2SSK/demoreel/internal/voice"
)

// Cue is one subtitle.
type Cue struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	Text  string  `json:"text"`
}

const (
	maxCueChars   = 95  // a sentence longer than this is split at commas
	chunkCueChars = 90  // target length of split chunks
	maxHoldAfter  = 1.0 // a cue stays up until the next one if the gap is at most this long
)

var commaSplit = regexp.MustCompile(`,\s+`)

// ChapterCues builds cues for one chapter from its real sentence times. offset is where the narration starts in
// the final video; limit is the chapter's end (cues never cross into the next chapter).
func ChapterCues(spans []voice.Span, offset, limit float64) []Cue {
	var cues []Cue
	for _, s := range spans {
		pieces := splitLong(s.Written)
		total := 0
		for _, p := range pieces {
			total += len(p)
		}
		if total == 0 {
			continue
		}
		at := offset + s.Start
		dur := s.End - s.Start
		for _, p := range pieces {
			d := dur * float64(len(p)) / float64(total)
			cues = append(cues, Cue{Start: at, End: at + d, Text: p})
			at += d
		}
	}
	for i := range cues {
		if i+1 < len(cues) && cues[i+1].Start-cues[i].End <= maxHoldAfter {
			cues[i].End = cues[i+1].Start
		}
		cues[i].End = min(cues[i].End, limit)
		cues[i].Start = min(cues[i].Start, cues[i].End)
	}
	return cues
}

// splitLong splits a sentence longer than 95 characters at commas into chunks of about 90.
func splitLong(sentence string) []string {
	sentence = strings.TrimSpace(sentence)
	if len(sentence) <= maxCueChars {
		if sentence == "" {
			return nil
		}
		return []string{sentence}
	}
	parts := commaSplit.Split(sentence, -1)
	var out []string
	chunk := ""
	for i, p := range parts {
		if i < len(parts)-1 {
			p += ","
		}
		if chunk != "" && len(chunk)+1+len(p) > chunkCueChars {
			out = append(out, chunk)
			chunk = p
			continue
		}
		chunk = strings.TrimSpace(chunk + " " + p)
	}
	if chunk != "" {
		out = append(out, chunk)
	}
	return out
}

// Stamp formats seconds as 00:00:00.000 (VTT) or 00:00:00,000 (SRT).
func Stamp(seconds float64, comma bool) string {
	ms := int64(seconds*1000 + 0.5)
	h, ms := ms/3600000, ms%3600000
	m, ms := ms/60000, ms%60000
	s, ms := ms/1000, ms%1000
	sep := "."
	if comma {
		sep = ","
	}
	return fmt.Sprintf("%02d:%02d:%02d%s%03d", h, m, s, sep, ms)
}

// VTT renders cues as WebVTT.
func VTT(cues []Cue) string {
	var b strings.Builder
	b.WriteString("WEBVTT\n\n")
	for _, c := range cues {
		fmt.Fprintf(&b, "%s --> %s\n%s\n\n", Stamp(c.Start, false), Stamp(c.End, false), c.Text)
	}
	return b.String()
}

// SRT renders cues as SubRip (used for the MP4's mov_text track).
func SRT(cues []Cue) string {
	var b strings.Builder
	for i, c := range cues {
		fmt.Fprintf(&b, "%d\n%s --> %s\n%s\n\n", i+1, Stamp(c.Start, true), Stamp(c.End, true), c.Text)
	}
	return b.String()
}
