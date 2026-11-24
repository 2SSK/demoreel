// Package voice turns narration text into a natural-sounding, loudness-normalised WAV with sentence timings.
//
// Narration is split into sentences, each sentence is synthesised on its own by a Provider (Kokoro by default),
// and the pieces are joined with natural gaps. Per-sentence synthesis gives the model short prosody units, lets one
// edited sentence re-synthesise alone (and be paid for once with a cloud voice), and yields real sentence times
// for subtitles and reveal pins.
package voice

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// Sentence is one unit of speech.
type Sentence struct {
	Index    int     // 1-based
	Spoken   string  // text sent to the voice
	Written  string  // text shown in subtitles and notes (pronounce map applied)
	GapAfter float64 // silence after this sentence, in seconds
}

// Script is a chapter's narration split for synthesis.
type Script struct {
	Lead      float64 // silence before the first sentence (from a leading [pause n])
	Sentences []Sentence
}

var (
	paragraphBreak = regexp.MustCompile(`\n[ \t]*\n`)
	pauseToken     = regexp.MustCompile(`\[pause\s+([0-9]*\.?[0-9]+)\s*\]`)
	spaces         = regexp.MustCompile(`\s+`)
)

// abbreviations never end a sentence.
var abbreviations = map[string]bool{"e.g": true, "i.e": true, "etc": true, "vs": true, "mr": true, "mrs": true,
	"ms": true, "dr": true, "st": true, "no": true, "approx": true, "inc": true, "ltd": true, "jr": true, "sr": true}

// Split turns narration into a Script. Blank lines separate paragraphs; [pause n] inserts n seconds of silence.
func Split(narration string, sentenceGap, paragraphGap float64, pronounce map[string]string) Script {
	var sc Script
	paragraphs := paragraphBreak.Split(strings.TrimSpace(narration), -1)
	for pi, para := range paragraphs {
		pending := -1.0 // explicit pause waiting to attach to the previous sentence
		pos := 0
		chunks := pauseToken.FindAllStringSubmatchIndex(para, -1)
		emit := func(text string) {
			for _, s := range splitSentences(text) {
				if pending >= 0 {
					attachGap(&sc, pending)
					pending = -1
				}
				sc.Sentences = append(sc.Sentences, Sentence{Spoken: s, GapAfter: sentenceGap})
			}
		}
		for _, m := range chunks {
			emit(para[pos:m[0]])
			f, _ := strconv.ParseFloat(para[m[2]:m[3]], 64)
			if pending < 0 {
				pending = 0
			}
			pending += f
			pos = m[1]
		}
		emit(para[pos:])
		if pending >= 0 {
			attachGap(&sc, pending)
		}
		if pi < len(paragraphs)-1 && len(sc.Sentences) > 0 {
			last := &sc.Sentences[len(sc.Sentences)-1]
			last.GapAfter = max(last.GapAfter, paragraphGap)
		}
	}
	for i := range sc.Sentences {
		sc.Sentences[i].Index = i + 1
		sc.Sentences[i].Written = Written(sc.Sentences[i].Spoken, pronounce)
	}
	if n := len(sc.Sentences); n > 0 {
		sc.Sentences[n-1].GapAfter = 0
	}
	return sc
}

// attachGap sets an explicit pause after the last sentence, or before the first one.
func attachGap(sc *Script, seconds float64) {
	if len(sc.Sentences) == 0 {
		sc.Lead += seconds
		return
	}
	sc.Sentences[len(sc.Sentences)-1].GapAfter = seconds
}

// splitSentences splits text after . ? ! : followed by whitespace, keeping abbreviations together.
func splitSentences(text string) []string {
	text = strings.TrimSpace(spaces.ReplaceAllString(text, " "))
	if text == "" {
		return nil
	}
	var out []string
	runes := []rune(text)
	start := 0
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if r != '.' && r != '?' && r != '!' && r != ':' {
			continue
		}
		end := i + 1
		for end < len(runes) && strings.ContainsRune(`"')]”’»`, runes[end]) {
			end++
		}
		if end < len(runes) && !unicode.IsSpace(runes[end]) {
			continue
		}
		if r == '.' && isAbbreviation(runes[start:i], runes[end:]) {
			continue
		}
		if s := strings.TrimSpace(string(runes[start:end])); s != "" {
			out = append(out, s)
		}
		start = end
		i = end - 1
	}
	if s := strings.TrimSpace(string(runes[start:])); s != "" {
		out = append(out, s)
	}
	return out
}

func isAbbreviation(before, after []rune) bool {
	s := string(before)
	if i := strings.LastIndexAny(s, " (\""); i >= 0 {
		s = s[i+1:]
	}
	s = strings.ToLower(s)
	if abbreviations[s] || strings.Contains(s, ".") { // "e.g", "u.s"
		return true
	}
	// A lone letter ("John F. Kennedy") is an initial only when the next word starts in lowercase; otherwise
	// it ends a sentence ("Use S Q L. Done.").
	if len([]rune(s)) == 1 && unicode.IsLetter([]rune(s)[0]) {
		next := strings.TrimSpace(string(after))
		return next != "" && unicode.IsLower([]rune(next)[0])
	}
	return false
}

// Written maps spoken forms back to written forms (longest key first, whole words only).
// Example: {"S Q L": "SQL"} turns "Run S Q L queries" into "Run SQL queries".
func Written(spoken string, pronounce map[string]string) string {
	if len(pronounce) == 0 {
		return spoken
	}
	keys := make([]string, 0, len(pronounce))
	for k := range pronounce {
		if strings.TrimSpace(k) != "" {
			keys = append(keys, k)
		}
	}
	sort.Slice(keys, func(i, j int) bool {
		if len(keys[i]) != len(keys[j]) {
			return len(keys[i]) > len(keys[j])
		}
		return keys[i] < keys[j]
	})
	out := spoken
	for _, k := range keys {
		out = replaceWord(out, strings.TrimSpace(k), pronounce[k])
	}
	return out
}

func replaceWord(s, old, repl string) string {
	var b strings.Builder
	i := 0
	for {
		j := strings.Index(s[i:], old)
		if j < 0 {
			b.WriteString(s[i:])
			return b.String()
		}
		j += i
		k := j + len(old)
		if boundary(s, j-1) && boundary(s, k) {
			b.WriteString(s[i:j])
			b.WriteString(repl)
		} else {
			b.WriteString(s[i:k])
		}
		i = k
	}
}

func boundary(s string, i int) bool {
	if i < 0 || i >= len(s) {
		return true
	}
	r := rune(s[i])
	return !unicode.IsLetter(r) && !unicode.IsDigit(r)
}

// WrittenText is the whole narration as written (markup removed, pronounce applied).
func (sc Script) WrittenText() string {
	parts := make([]string, len(sc.Sentences))
	for i, s := range sc.Sentences {
		parts[i] = s.Written
	}
	return strings.Join(parts, " ")
}
