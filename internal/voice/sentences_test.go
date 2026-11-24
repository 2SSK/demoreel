package voice

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func spoken(sc Script) []string {
	out := make([]string, len(sc.Sentences))
	for i, s := range sc.Sentences {
		out[i] = s.Spoken
	}
	return out
}

func TestSplit(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want []string
	}{
		{"simple", "Hello there. How are you? Great!", []string{"Hello there.", "How are you?", "Great!"}},
		{"colon splits", "There are four parts: the app, the engine.", []string{"There are four parts:", "the app, the engine."}},
		{"abbreviations stay", "Use tools, e.g. ffmpeg. Then stop.", []string{"Use tools, e.g. ffmpeg.", "Then stop."}},
		{"initials stay", "Made in the U.S. by people. Done.", []string{"Made in the U.S. by people.", "Done."}},
		{"decimals stay", "Version 1.5 is out. Yes.", []string{"Version 1.5 is out.", "Yes."}},
		{"quotes", `He said "go." Then left.`, []string{`He said "go."`, "Then left."}},
		{"newlines collapse", "One line\ncontinues here. Next.", []string{"One line continues here.", "Next."}},
		{"no final stop", "Trailing words", []string{"Trailing words"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, spoken(Split(tc.in, 0.35, 0.7, nil)))
		})
	}
}

func TestGaps(t *testing.T) {
	sc := Split("First. Second.\n\nThird. [pause 1.2] Fourth. [pause 0.3]", 0.35, 0.7, nil)
	require.Len(t, sc.Sentences, 4)
	gaps := []float64{sc.Sentences[0].GapAfter, sc.Sentences[1].GapAfter, sc.Sentences[2].GapAfter, sc.Sentences[3].GapAfter}
	assert.Equal(t, []float64{0.35, 0.7, 1.2, 0}, gaps, "last sentence never has a gap")
	assert.Equal(t, []int{1, 2, 3, 4}, []int{sc.Sentences[0].Index, sc.Sentences[1].Index, sc.Sentences[2].Index, sc.Sentences[3].Index})
}

func TestLeadPause(t *testing.T) {
	sc := Split("[pause 1] Hello.", 0.35, 0.7, nil)
	assert.InDelta(t, 1.0, sc.Lead, 1e-9)
	assert.Equal(t, []string{"Hello."}, spoken(sc))
}

func TestWritten(t *testing.T) {
	m := map[string]string{"S Q L": "SQL", "A I": "AI", "M C P server": "MCP server", "M C P": "MCP"}
	tests := []struct{ in, want string }{
		{"Run S Q L now.", "Run SQL now."},
		{"An A I agent.", "An AI agent."},
		{"MAIL A I", "MAIL AI"},
		{"The M C P server and M C P.", "The MCP server and MCP."},
		{"BRAIN stays", "BRAIN stays"},
	}
	for _, tc := range tests {
		assert.Equal(t, tc.want, Written(tc.in, m))
	}
	sc := Split("Use S Q L. Done.", 0.3, 0.7, m)
	assert.Equal(t, "Use SQL.", sc.Sentences[0].Written)
	assert.Equal(t, "Use S Q L.", sc.Sentences[0].Spoken)
	assert.Equal(t, "Use SQL. Done.", sc.WrittenText())
}
