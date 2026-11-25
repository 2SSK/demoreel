package slides

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/2SSK/demoreel/internal/spec"
	"github.com/2SSK/demoreel/internal/voice"
)

func f(v float64) *spec.At { return &spec.At{Fraction: &v} }
func sent(k int) *spec.At  { return &spec.At{Sentence: &k} }

func TestTimes(t *testing.T) {
	const L, d = 10.0, 0.4
	spans := []voice.Span{{Index: 1, Start: 0}, {Index: 2, Start: 3}, {Index: 3, Start: 7}}
	tests := []struct {
		name string
		ats  []*spec.At
		want []float64
	}{
		{"single item appears almost at once", []*spec.At{nil}, []float64{0.6}},
		{"unpinned spread from 0.02 to 0.85", []*spec.At{nil, nil, nil}, []float64{0.6, 4.75, 8.9}},
		{"pinned kept", []*spec.At{f(0.1), f(0.5)}, []float64{1.4, 5.4}},
		{"between pins", []*spec.At{f(0.2), nil, f(0.6)}, []float64{2.4, 4.4, 6.4}},
		{"leading run before pin", []*spec.At{nil, nil, f(0.5)}, []float64{0.6, 3.0, 5.4}},
		{"trailing run after pin", []*spec.At{f(0.25), nil}, []float64{2.9, 8.9}},
		{"sentence pins", []*spec.At{sent(2), sent(3)}, []float64{3.4, 7.4}},
		{"sentence beyond last clamps", []*spec.At{sent(9)}, []float64{7.4}},
		{"ties separated", []*spec.At{f(0.5), f(0.5)}, []float64{5.4, 5.55}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Times(tc.ats, L, d, spans)
			require.Len(t, got, len(tc.want))
			for i := range got {
				assert.InDelta(t, tc.want[i], got[i], 1e-9, "item %d", i)
			}
		})
	}
}

func TestTimesMonotonic(t *testing.T) {
	got := Times([]*spec.At{f(0.9), nil, nil, nil}, 5, 0.4, nil)
	for i := 1; i < len(got); i++ {
		assert.GreaterOrEqual(t, got[i]-got[i-1], minSeparate-1e-9)
	}
}

func TestTheme(t *testing.T) {
	tok := ThemeTokens(spec.Theme{Accent: "#7c3aed", Font: "Inter", Mode: "light"})
	assert.Equal(t, "#7c3aed", tok["--accent"])
	assert.GreaterOrEqual(t, Contrast(tok["--accent-ink"], tok["--accent-soft"]), 4.5)
	assert.Nil(t, CheckTheme(spec.Theme{Accent: "#7c3aed", Mode: "light"}))
	w := CheckTheme(spec.Theme{Accent: "#ffff00", Mode: "light"})
	require.NotNil(t, w)
	assert.Contains(t, w.Hint, "#")
	over := ThemeTokens(spec.Theme{Accent: "#7c3aed", Tokens: map[string]string{"--bg": "#fff"}})
	assert.Equal(t, "#fff", over["--bg"])
	assert.InDelta(t, 21, Contrast("#000000", "#ffffff"), 0.01)
	assert.Equal(t, "#808080", Mix("#000000", "#ffffff", 0.5))
}
