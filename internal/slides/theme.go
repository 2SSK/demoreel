package slides

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/2SSK/demoreel/internal/derr"
	"github.com/2SSK/demoreel/internal/spec"
)

// Tokens are CSS custom properties (name → value) derived from a theme (docs/DBD.md §3).
type Tokens map[string]string

var lightBase = Tokens{
	"--bg": "#f5f7fb", "--card": "#ffffff", "--ink": "#0f172a", "--muted": "#475569", "--line": "#dbe2ee",
	"--c1": "#2563eb", "--c2": "#15925a", "--c3": "#64748b", "--c4": "#b45309",
	"--good": "#15925a", "--warn": "#b45309", "--code-bg": "#0f172a", "--code-ink": "#e2e8f0",
	"--card-shadow": "0 6px 24px rgba(15,23,42,.06)",
}

var darkBase = Tokens{
	"--bg": "#0b1220", "--card": "#111a2c", "--ink": "#e5ecf6", "--muted": "#9fb0c8", "--line": "#23314a",
	"--c1": "#60a5fa", "--c2": "#34d399", "--c3": "#94a3b8", "--c4": "#fbbf24",
	"--good": "#34d399", "--warn": "#fbbf24", "--code-bg": "#020617", "--code-ink": "#e2e8f0",
	"--card-shadow": "0 6px 24px rgba(0,0,0,.35)",
}

// ThemeTokens derives every token from the spec theme and applies overrides.
func ThemeTokens(th spec.Theme) Tokens {
	base := lightBase
	if th.Mode == "dark" {
		base = darkBase
	}
	t := Tokens{}
	for k, v := range base {
		t[k] = v
	}
	accent := th.Accent
	t["--accent"] = accent
	t["--accent-soft"] = Mix(accent, t["--bg"], 0.88)
	t["--accent-ink"] = readableOn(accent, t["--accent-soft"])
	t["--accent-light"] = Mix(accent, "#ffffff", 0.45)
	t["--font"] = fmt.Sprintf("%q, \"Noto Sans\", \"Liberation Sans\", sans-serif", th.Font)
	for k, v := range th.Tokens {
		t[k] = v
	}
	return t
}

// CSS renders tokens as a :root block (sorted for stable output).
func (t Tokens) CSS() string {
	keys := make([]string, 0, len(t))
	for k := range t {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString(":root{")
	for _, k := range keys {
		fmt.Fprintf(&b, "%s:%s;", k, t[k])
	}
	b.WriteString("}")
	return b.String()
}

// CheckTheme warns when the accent is hard to read on the background.
func CheckTheme(th spec.Theme) *derr.Error {
	t := ThemeTokens(th)
	if c := Contrast(th.Accent, t["--bg"]); c < 3 {
		return derr.Warn(derr.ThemeLowContrast, "accent %s has contrast %.1f:1 on the background (want ≥ 3:1)", th.Accent, c).
			WithPath("theme.accent").WithHint("Try a darker shade such as %s.", darkenTo(th.Accent, t["--bg"], 3.2))
	}
	return nil
}

type rgb struct{ r, g, b float64 }

func parseHex(s string) rgb {
	s = strings.TrimPrefix(s, "#")
	if len(s) != 6 {
		return rgb{}
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return rgb{}
	}
	return rgb{float64(v >> 16 & 0xff), float64(v >> 8 & 0xff), float64(v & 0xff)}
}

func (c rgb) hex() string {
	r := func(f float64) int { return int(math.Round(clamp(f, 0, 255))) }
	return fmt.Sprintf("#%02x%02x%02x", r(c.r), r(c.g), r(c.b))
}

// Mix returns a·(1−t) + b·t.
func Mix(a, b string, t float64) string {
	x, y := parseHex(a), parseHex(b)
	return rgb{x.r + (y.r-x.r)*t, x.g + (y.g-x.g)*t, x.b + (y.b-x.b)*t}.hex()
}

func luminance(c rgb) float64 {
	ch := func(v float64) float64 {
		v /= 255
		if v <= 0.03928 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*ch(c.r) + 0.7152*ch(c.g) + 0.0722*ch(c.b)
}

// Contrast is the WCAG contrast ratio between two hex colours.
func Contrast(a, b string) float64 {
	la, lb := luminance(parseHex(a)), luminance(parseHex(b))
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// readableOn darkens (or lightens) fg until it reaches 4.5:1 on bg.
func readableOn(fg, bg string) string { return darkenTo(fg, bg, 4.5) }

func darkenTo(fg, bg string, ratio float64) string {
	target := "#000000"
	if luminance(parseHex(bg)) < 0.2 {
		target = "#ffffff"
	}
	for t := 0.0; t <= 1; t += 0.05 {
		c := Mix(fg, target, t)
		if Contrast(c, bg) >= ratio {
			return c
		}
	}
	return target
}
