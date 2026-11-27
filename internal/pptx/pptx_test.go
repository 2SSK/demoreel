package pptx

import (
	"archive/zip"
	"encoding/xml"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/2SSK/demoreel/internal/slides"
)

// a 1x1 PNG
var png1 = []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 0x0d, 0x49, 0x48, 0x44, 0x52, 0, 0, 0, 1, 0, 0, 0, 1,
	8, 6, 0, 0, 0, 0x1f, 0x15, 0xc4, 0x89, 0, 0, 0, 0x0a, 0x49, 0x44, 0x41, 0x54, 0x78, 0x9c, 0x63, 0, 1, 0, 0, 5, 0, 1,
	0x0d, 0x0a, 0x2d, 0xb4, 0, 0, 0, 0, 0x49, 0x45, 0x4e, 0x44, 0xae, 0x42, 0x60, 0x82}

func TestUnits(t *testing.T) {
	d := New("T", "#7c3aed", "Inter", 1600)
	assert.Equal(t, int64(SlideW), d.EMU(1600))
	assert.Equal(t, int64(7620), d.EMU(1))
	assert.InDelta(t, 34.8, d.Points(58), 1e-9)
}

func TestDeckIsWellFormed(t *testing.T) {
	d := New("Acme & Co <demo>", "#7c3aed", "Inter", 1600)
	s := d.AddSlide("F5F7FB")
	s.Text(90, 70, 600, 30, "WHY WE BUILT IT", TextStyle{SizePx: 20, Bold: true, Color: &Fill{Hex: "7c3aed"}, Spacing: 2.8})
	s.Box(90, 215, 457, 300, 18, &Fill{Hex: "ffffff"}, &Fill{Hex: "dbe2ee"}, 1, false)
	s.Box(100, 100, 44, 44, 22, &Fill{Hex: "0f172a"}, nil, 0, true)
	s.Line(10, 10, 300, 20, &Fill{Hex: "475569"}, 2.5, true, true)
	s.Line(300, 200, 10, 20, &Fill{Hex: "475569", Alpha: 0.5}, 2.5, false, true)
	s.Picture(0, 0, 160, 90, png1, "png")
	s.Notes("Hello & welcome.\nSecond line <b>")
	s2 := d.AddSlide("0F172A")
	s2.Picture(0, 0, 1600, 900, png1, "png")
	s2.Notes("Two")
	path := filepath.Join(t.TempDir(), "deck.pptx")
	require.NoError(t, d.Save(path))

	z, err := zip.OpenReader(path)
	require.NoError(t, err)
	defer z.Close()
	names := map[string]bool{}
	for _, f := range z.File {
		names[f.Name] = true
		if strings.HasSuffix(f.Name, ".xml") || strings.HasSuffix(f.Name, ".rels") {
			r, err := f.Open()
			require.NoError(t, err)
			dec := xml.NewDecoder(r)
			for {
				_, err := dec.Token()
				if err == io.EOF {
					break
				}
				require.NoError(t, err, "%s is not well-formed XML", f.Name)
			}
			_ = r.Close()
		}
	}
	for _, want := range []string{"[Content_Types].xml", "ppt/presentation.xml", "ppt/slides/slide1.xml", "ppt/slides/slide2.xml",
		"ppt/notesSlides/notesSlide2.xml", "ppt/media/image1.png", "ppt/media/image2.png", "ppt/theme/theme1.xml"} {
		assert.True(t, names[want], want)
	}
	assert.Contains(t, read(t, z, "ppt/slides/_rels/slide2.xml.rels"), `Target="../media/image2.png"`)
	assert.Contains(t, read(t, z, "ppt/notesSlides/notesSlide1.xml"), "Hello &amp; welcome.")
	assert.Contains(t, read(t, z, "docProps/core.xml"), "Acme &amp; Co &lt;demo&gt;")
	assert.Contains(t, read(t, z, "ppt/slides/slide1.xml"), `flipH="1" flipV="1"`)
}

func read(t *testing.T, z *zip.ReadCloser, name string) string {
	t.Helper()
	f, err := z.Open(name)
	require.NoError(t, err)
	b, err := io.ReadAll(f)
	require.NoError(t, err)
	return string(b)
}

func TestAddLayout(t *testing.T) {
	d := New("T", "#7c3aed", "Inter", 1600)
	s := d.AddSlide("F5F7FB")
	AddLayout(s, &slides.Layout{Shapes: []slides.Shape{
		{Kind: "box", X: 0, Y: 0, W: 10, H: 10, Fill: &slides.Color{Hex: "ffffff", Alpha: 1}},
		{Kind: "text", X: 0, Y: 0, W: 100, H: 60, Text: "Two\nlines", Size: 22, Weight: 700, LineHeight: 30, Align: "center"},
		{Kind: "line", X1: 0, Y1: 0, X2: 10, Y2: 0, Width: 1, Dash: true},
		{Kind: "image", Src: "https://example.com/x.png"},
	}}, false)
	x := s.xml()
	assert.Contains(t, x, `wrap="square"`)
	assert.Contains(t, x, `b="1"`)
	assert.Contains(t, x, `algn="ctr"`)
	assert.Contains(t, x, `<a:prstDash val="dash"/>`)
	assert.NotContains(t, x, "<p:pic>", "remote images are never fetched")
}
