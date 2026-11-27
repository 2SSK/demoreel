package pptx

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"

	"github.com/2SSK/demoreel/internal/build"
	"github.com/2SSK/demoreel/internal/slides"
	"github.com/2SSK/demoreel/internal/spec"
)

// Hook builds the deck at the end of a build: one slide per chapter (plus its title card), editable shapes for
// slide chapters, a screenshot for browser chapters and the written narration as speaker notes.
func Hook(_ context.Context, b *build.Builder, res *build.Result, out string) error {
	s := b.Spec
	d := New(s.Title, s.Theme.Accent, s.Theme.Font, 1600)
	n := len(res.Chapters)
	for _, c := range res.Chapters {
		ch := &s.Chapters[c.Index]
		if ch.PPTX != nil && ch.PPTX.Skip {
			continue
		}
		vis := b.VisualsFor(c.ID)
		notes := fmt.Sprintf("%s\n\nChapter %d of %d · %s in the video", c.Written, c.Index+1, len(s.Chapters), clock(c.Start))
		if vis.CardDir != "" {
			if l, err := readLayout(filepath.Join(vis.CardDir, "layout.json")); err == nil {
				sl := d.AddSlide("0F172A")
				AddLayout(sl, l, true)
				sl.Notes(fmt.Sprintf("Title card for chapter %d: %s", c.Index+1, ch.Title))
			}
		}
		switch {
		case c.Kind == spec.KindSlide && vis.StillDir != "":
			l, err := readLayout(filepath.Join(vis.StillDir, "layout.json"))
			if err != nil {
				return fmt.Errorf("deck: chapter %s: %w", c.ID, err)
			}
			bg := "F5F7FB"
			if l.Background != nil {
				bg = l.Background.Hex
			}
			sl := d.AddSlide(bg)
			AddLayout(sl, l, false)
			sl.Notes(notes)
		default:
			sl := d.AddSlide("0F172A")
			if c.Still != "" {
				if img, err := os.ReadFile(c.Still); err == nil { //nolint:gosec // our output
					sl.Picture(0, 0, 1600, 900, img, Ext(c.Still))
				}
			}
			sl.Box(0, 780, 1600, 120, 0, &Fill{Hex: "0F172A", Alpha: 0.82}, nil, 0, false)
			sl.Text(64, 806, 1472, 70, ch.Title, TextStyle{SizePx: 40, Bold: true, Color: &Fill{Hex: "FFFFFF"}, VAlign: "ctr"})
			sl.Notes(notes)
		}
	}
	_ = n
	return d.Save(out)
}

func clock(s float64) string {
	n := int(s + 0.5)
	return fmt.Sprintf("%d:%02d", n/60, n%60)
}

func readLayout(path string) (*slides.Layout, error) {
	b, err := os.ReadFile(path) //nolint:gosec // our cache
	if err != nil {
		return nil, fmt.Errorf("read layout: %w", err)
	}
	var l slides.Layout
	if err := json.Unmarshal(b, &l); err != nil {
		return nil, fmt.Errorf("decode layout: %w", err)
	}
	return &l, nil
}

func fill(c *slides.Color) *Fill {
	if c == nil {
		return nil
	}
	return &Fill{Hex: c.Hex, Alpha: c.Alpha}
}

// AddLayout draws an extracted slide layout as native shapes.
func AddLayout(sl *Slide, l *slides.Layout, dark bool) {
	for _, sh := range l.Shapes {
		switch sh.Kind {
		case "box":
			if dark && sh.Fill != nil && sh.W >= 1500 && sh.H >= 850 { // the card's full-bleed backdrop is the slide background
				continue
			}
			sl.Box(sh.X, sh.Y, sh.W, sh.H, sh.Radius, fill(sh.Fill), fill(sh.Line), sh.LineWidth, sh.Ellipse)
		case "line":
			sl.Line(sh.X1, sh.Y1, sh.X2, sh.Y2, fill(sh.Color), sh.Width, sh.Dash, sh.Arrow)
		case "image":
			addImage(sl, sh)
		case "text":
			if sh.Text == "" {
				continue
			}
			align := map[string]string{"center": "ctr", "right": "r"}[sh.Align]
			valign := map[string]string{"middle": "ctr"}[sh.VAlign]
			font := ""
			if sh.Mono {
				font = "JetBrains Mono"
			}
			lines := 1.0
			if sh.LineHeight > 0 {
				lines = math.Round(sh.H / sh.LineHeight)
			}
			// PowerPoint's text metrics differ slightly from the browser's; give boxes a little room.
			w := sh.W * 1.04
			x := sh.X
			if align == "ctr" {
				x -= (w - sh.W) / 2
			}
			sl.Text(x, sh.Y, w, sh.H, sh.Text, TextStyle{SizePx: sh.Size, Bold: sh.Weight >= 600, Color: fill(sh.Color),
				Align: align, VAlign: valign, Font: font, Spacing: sh.Spacing, Wrap: lines > 1})
		}
	}
}

func addImage(sl *Slide, sh slides.Shape) {
	u, err := url.Parse(sh.Src)
	if err != nil || u.Scheme != "file" {
		return
	}
	data, err := os.ReadFile(u.Path) //nolint:gosec // author's image referenced by the spec
	if err != nil {
		return
	}
	x, y, w, h := sh.X, sh.Y, sh.W, sh.H
	if sh.Fit == "contain" && sh.NW > 0 && sh.NH > 0 {
		r := math.Min(w/float64(sh.NW), h/float64(sh.NH))
		cw, chh := float64(sh.NW)*r, float64(sh.NH)*r
		x, y, w, h = x+(w-cw)/2, y+(h-chh)/2, cw, chh
	}
	sl.Picture(x, y, w, h, data, Ext(u.Path))
}
