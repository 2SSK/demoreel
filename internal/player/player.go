// Package player writes index.html: the video with a clickable, highlighted chapter list, subtitles and deep
// links. The page loads nothing external.
package player

import (
	"bytes"
	_ "embed"
	"fmt"
	"html/template"
	"os"
	"path/filepath"

	"github.com/2SSK/demoreel/internal/build"
	"github.com/2SSK/demoreel/internal/slides"
	"github.com/2SSK/demoreel/internal/spec"
)

//go:embed template.html
var tmplText string

var tmpl = template.Must(template.New("player").Parse(tmplText))

type chapter struct {
	ID, Title, Kind, Clock string
	Start                  float64
}

type page struct {
	Title, Description, Length    string
	Accent, AccentSoft, AccentInk string
	AccentSoftDark, AccentInkDark string
	Aspect                        string
	Video, VTT, PPTX, Poster      string
	Chapters                      []chapter
}

// Clock formats seconds as m:ss.
func Clock(s float64) string {
	n := int(s + 0.5)
	return fmt.Sprintf("%d:%02d", n/60, n%60)
}

// Render returns the player HTML for a build result. Paths are relative to outDir.
func Render(s *spec.Spec, res *build.Result, outDir string) (string, error) {
	rel := func(p string) string {
		if p == "" {
			return ""
		}
		r, err := filepath.Rel(outDir, p)
		if err != nil {
			return ""
		}
		return filepath.ToSlash(r)
	}
	tok := slides.ThemeTokens(spec.Theme{Accent: s.Theme.Accent, Font: s.Theme.Font, Mode: "light"})
	dark := slides.ThemeTokens(spec.Theme{Accent: s.Theme.Accent, Font: s.Theme.Font, Mode: "dark"})
	p := page{
		Title: s.Title, Description: s.Description, Length: Clock(res.Total),
		Accent: s.Theme.Accent, AccentSoft: tok["--accent-soft"], AccentInk: tok["--accent-ink"],
		AccentSoftDark: dark["--accent-soft"], AccentInkDark: slides.Mix(s.Theme.Accent, "#ffffff", 0.45),
		Aspect: fmt.Sprintf("%d / %d", s.Width(), s.Height()),
		Video:  rel(res.Outputs["mp4"]), VTT: rel(res.Outputs["vtt"]), PPTX: rel(res.Outputs["pptx"]),
	}
	for _, c := range res.Chapters {
		p.Chapters = append(p.Chapters, chapter{ID: c.ID, Title: c.Title, Kind: c.Kind, Start: c.Start, Clock: Clock(c.Start)})
	}
	if len(res.Chapters) > 0 {
		p.Poster = rel(res.Chapters[0].Still)
	}
	var b bytes.Buffer
	if err := tmpl.Execute(&b, p); err != nil {
		return "", fmt.Errorf("render player: %w", err)
	}
	return b.String(), nil
}

// Hook writes the player page during a build.
func Hook(b *build.Builder, res *build.Result, out string) error {
	html, err := Render(b.Spec, res, filepath.Dir(out))
	if err != nil {
		return err
	}
	if err := os.WriteFile(out, []byte(html), 0o644); err != nil { //nolint:gosec // a shareable output
		return fmt.Errorf("write player: %w", err)
	}
	return nil
}
