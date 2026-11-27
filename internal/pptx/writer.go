// Package pptx writes PowerPoint decks. It is a small OOXML writer covering exactly what demoreel needs: blank
// 16:9 slides with text boxes, rectangles, ellipses, connectors, pictures and speaker notes.
package pptx

import (
	"archive/zip"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Slide size: 16:9 widescreen, 13.333 × 7.5 in.
const (
	SlideW = 12192000
	SlideH = 6858000
)

// Deck is a presentation being built. Coordinates passed to shapes are in canvas pixels (CanvasW wide).
type Deck struct {
	Title   string
	Accent  string // hex without #
	Font    string
	CanvasW float64 // e.g. 1600: canvas px → EMU scale
	Slides  []*Slide
	media   []media
}

type media struct {
	name string
	data []byte
}

// Slide is one slide.
type Slide struct {
	deck       *Deck
	Background string // hex without #
	shapes     []string
	notes      string
	images     []int // media indexes, in rId order
	nextID     int
}

// New returns an empty deck. canvasW is the width of the pixel space shapes are given in.
func New(title, accentHex, font string, canvasW float64) *Deck {
	return &Deck{Title: title, Accent: strings.TrimPrefix(accentHex, "#"), Font: font, CanvasW: canvasW}
}

// AddSlide appends a slide.
func (d *Deck) AddSlide(bgHex string) *Slide {
	s := &Slide{deck: d, Background: strings.TrimPrefix(bgHex, "#"), nextID: 2}
	d.Slides = append(d.Slides, s)
	return s
}

// EMU converts canvas pixels to EMU.
func (d *Deck) EMU(px float64) int64 { return int64(math.Round(px * float64(SlideW) / d.CanvasW)) }

// Points converts a canvas-pixel font size to points (the canvas spans the slide's 960 pt width).
func (d *Deck) Points(px float64) float64 { return px * 960 / d.CanvasW }

// Notes sets the speaker notes.
func (s *Slide) Notes(text string) { s.notes = text }

func (s *Slide) id() int {
	s.nextID++
	return s.nextID
}

func (s *Slide) xfrm(x, y, w, h float64, extra string) string {
	d := s.deck
	return fmt.Sprintf(`<a:xfrm%s><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></a:xfrm>`,
		extra, d.EMU(x), d.EMU(y), max(d.EMU(w), 1), max(d.EMU(h), 1))
}

// Fill is a colour with alpha (0–1).
type Fill struct {
	Hex   string
	Alpha float64
}

func solid(f *Fill) string {
	if f == nil || f.Hex == "" {
		return "<a:noFill/>"
	}
	alpha := ""
	if f.Alpha > 0 && f.Alpha < 0.999 {
		alpha = fmt.Sprintf(`<a:alpha val="%d"/>`, int(f.Alpha*100000))
	}
	return fmt.Sprintf(`<a:solidFill><a:srgbClr val="%s">%s</a:srgbClr></a:solidFill>`, strings.ToUpper(f.Hex), alpha)
}

// Box adds a rectangle (rounded when radius > 0, an ellipse when ellipse is set).
func (s *Slide) Box(x, y, w, h, radius float64, fill, line *Fill, lineWidth float64, ellipse bool) {
	geom := `<a:prstGeom prst="rect"><a:avLst/></a:prstGeom>`
	switch {
	case ellipse:
		geom = `<a:prstGeom prst="ellipse"><a:avLst/></a:prstGeom>`
	case radius > 0.5:
		adj := int(math.Min(50000, radius/math.Min(w, h)*100000))
		geom = fmt.Sprintf(`<a:prstGeom prst="roundRect"><a:avLst><a:gd name="adj" fmla="val %d"/></a:avLst></a:prstGeom>`, adj)
	}
	ln := "<a:ln><a:noFill/></a:ln>"
	if line != nil && lineWidth > 0 {
		ln = fmt.Sprintf(`<a:ln w="%d">%s</a:ln>`, s.deck.EMU(lineWidth), solid(line))
	}
	id := s.id()
	s.shapes = append(s.shapes, fmt.Sprintf(`<p:sp><p:nvSpPr><p:cNvPr id="%d" name="Shape %d"/><p:cNvSpPr/><p:nvPr/></p:nvSpPr>`+
		`<p:spPr>%s%s%s%s</p:spPr><p:txBody><a:bodyPr/><a:lstStyle/><a:p><a:endParaRPr lang="en-US"/></a:p></p:txBody></p:sp>`,
		id, id, s.xfrm(x, y, w, h, ""), geom, solid(fill), ln))
}

// TextStyle formats a text box.
type TextStyle struct {
	SizePx  float64
	Bold    bool
	Color   *Fill
	Align   string // l | ctr | r
	VAlign  string // t | ctr
	Font    string
	Spacing float64 // letter spacing in px
	Wrap    bool
}

// Text adds a text box. Newlines start new paragraphs.
func (s *Slide) Text(x, y, w, h float64, text string, st TextStyle) {
	d := s.deck
	font := st.Font
	if font == "" {
		font = d.Font
	}
	b := ""
	if st.Bold {
		b = ` b="1"`
	}
	spc := ""
	if st.Spacing != 0 {
		spc = fmt.Sprintf(` spc="%d"`, int(math.Round(d.Points(st.Spacing)*100)))
	}
	algn := st.Align
	if algn == "" {
		algn = "l"
	}
	anchor := st.VAlign
	if anchor == "" {
		anchor = "t"
	}
	wrap := "none"
	if st.Wrap {
		wrap = "square"
	}
	var paras strings.Builder
	for _, line := range strings.Split(text, "\n") {
		fmt.Fprintf(&paras, `<a:p><a:pPr algn="%s"/><a:r><a:rPr lang="en-US" sz="%d"%s%s dirty="0">%s<a:latin typeface="%s"/>`+
			`<a:cs typeface="%s"/></a:rPr><a:t>%s</a:t></a:r></a:p>`, algn, int(math.Round(d.Points(st.SizePx)*100)), b, spc,
			solid(st.Color), esc(font), esc(font), esc(line))
	}
	id := s.id()
	s.shapes = append(s.shapes, fmt.Sprintf(`<p:sp><p:nvSpPr><p:cNvPr id="%d" name="Text %d"/><p:cNvSpPr txBox="1"/><p:nvPr/></p:nvSpPr>`+
		`<p:spPr>%s<a:prstGeom prst="rect"><a:avLst/></a:prstGeom><a:noFill/></p:spPr>`+
		`<p:txBody><a:bodyPr wrap="%s" lIns="0" tIns="0" rIns="0" bIns="0" anchor="%s"><a:noAutofit/></a:bodyPr><a:lstStyle/>%s</p:txBody></p:sp>`,
		id, id, s.xfrm(x, y, w, h, ""), wrap, anchor, paras.String()))
}

// Line adds a straight connector, optionally dashed and with an arrowhead at the end.
func (s *Slide) Line(x1, y1, x2, y2 float64, color *Fill, widthPx float64, dash, arrow bool) {
	flip := ""
	if x2 < x1 {
		flip += ` flipH="1"`
	}
	if y2 < y1 {
		flip += ` flipV="1"`
	}
	x, y := math.Min(x1, x2), math.Min(y1, y2)
	w, h := math.Abs(x2-x1), math.Abs(y2-y1)
	extra := ""
	if dash {
		extra += `<a:prstDash val="dash"/>`
	}
	if arrow {
		extra += `<a:tailEnd type="triangle" w="med" len="med"/>`
	}
	id := s.id()
	s.shapes = append(s.shapes, fmt.Sprintf(`<p:cxnSp><p:nvCxnSpPr><p:cNvPr id="%d" name="Connector %d"/><p:cNvCxnSpPr/><p:nvPr/></p:nvCxnSpPr>`+
		`<p:spPr>%s<a:prstGeom prst="straightConnector1"><a:avLst/></a:prstGeom><a:ln w="%d">%s%s</a:ln></p:spPr></p:cxnSp>`,
		id, id, s.xfrm(x, y, w, h, flip), s.deck.EMU(math.Max(widthPx, 1)), solid(color), extra))
}

// Picture adds an image (PNG or JPEG bytes).
func (s *Slide) Picture(x, y, w, h float64, data []byte, ext string) {
	d := s.deck
	d.media = append(d.media, media{name: fmt.Sprintf("image%d.%s", len(d.media)+1, ext), data: data})
	s.images = append(s.images, len(d.media)-1)
	rid := fmt.Sprintf("rId%d", len(s.images)+2)
	id := s.id()
	s.shapes = append(s.shapes, fmt.Sprintf(`<p:pic><p:nvPicPr><p:cNvPr id="%d" name="Picture %d"/><p:cNvPicPr><a:picLocks noChangeAspect="1"/></p:cNvPicPr><p:nvPr/></p:nvPicPr>`+
		`<p:blipFill><a:blip r:embed="%s"/><a:stretch><a:fillRect/></a:stretch></p:blipFill>`+
		`<p:spPr>%s<a:prstGeom prst="rect"><a:avLst/></a:prstGeom></p:spPr></p:pic>`, id, id, rid, s.xfrm(x, y, w, h, "")))
}

var xmlEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&apos;")

func esc(s string) string {
	// Drop control characters that are invalid in XML 1.0.
	s = strings.Map(func(r rune) rune {
		if r < 0x20 && r != '\t' && r != '\n' && r != '\r' {
			return -1
		}
		return r
	}, s)
	return xmlEscaper.Replace(s)
}

// Save writes the deck to path (atomically).
func (d *Deck) Save(path string) error {
	tmp := path + ".tmp"
	f, err := os.Create(tmp) //nolint:gosec // output path
	if err != nil {
		return fmt.Errorf("create deck: %w", err)
	}
	z := zip.NewWriter(f)
	if err := d.write(z); err != nil {
		_ = z.Close()
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := z.Close(); err != nil {
		_ = f.Close()
		return fmt.Errorf("write deck: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("write deck: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("write deck: %w", err)
	}
	return nil
}

func (d *Deck) write(z *zip.Writer) error {
	put := func(name, content string) error {
		w, err := z.Create(name)
		if err != nil {
			return fmt.Errorf("deck %s: %w", name, err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			return fmt.Errorf("deck %s: %w", name, err)
		}
		return nil
	}
	n := len(d.Slides)
	now := time.Now().UTC().Format(time.RFC3339)
	font := d.Font
	if font == "" {
		font = "Inter"
	}
	files := []struct{ name, content string }{
		{"[Content_Types].xml", d.contentTypes()},
		{"_rels/.rels", relsRoot},
		{"docProps/app.xml", fmt.Sprintf(appXML, n, n)},
		{"docProps/core.xml", fmt.Sprintf(coreXML, esc(d.Title), now, now)},
		{"ppt/presentation.xml", d.presentation()},
		{"ppt/_rels/presentation.xml.rels", d.presentationRels()},
		{"ppt/presProps.xml", presProps},
		{"ppt/viewProps.xml", viewProps},
		{"ppt/tableStyles.xml", tableStyles},
		{"ppt/slideMasters/slideMaster1.xml", slideMaster},
		{"ppt/slideMasters/_rels/slideMaster1.xml.rels", slideMasterRels},
		{"ppt/slideLayouts/slideLayout1.xml", slideLayout},
		{"ppt/slideLayouts/_rels/slideLayout1.xml.rels", slideLayoutRels},
		{"ppt/theme/theme1.xml", fmt.Sprintf(theme, strings.ToUpper(d.Accent), esc(font), esc(font))},
		{"ppt/theme/theme2.xml", fmt.Sprintf(theme, strings.ToUpper(d.Accent), esc(font), esc(font))},
		{"ppt/notesMasters/notesMaster1.xml", notesMaster},
		{"ppt/notesMasters/_rels/notesMaster1.xml.rels", notesMasterRels},
	}
	for _, f := range files {
		if err := put(f.name, f.content); err != nil {
			return err
		}
	}
	for i, s := range d.Slides {
		k := i + 1
		if err := put(fmt.Sprintf("ppt/slides/slide%d.xml", k), s.xml()); err != nil {
			return err
		}
		if err := put(fmt.Sprintf("ppt/slides/_rels/slide%d.xml.rels", k), s.rels(k)); err != nil {
			return err
		}
		if err := put(fmt.Sprintf("ppt/notesSlides/notesSlide%d.xml", k), s.notesXML()); err != nil {
			return err
		}
		if err := put(fmt.Sprintf("ppt/notesSlides/_rels/notesSlide%d.xml.rels", k), notesRels(k)); err != nil {
			return err
		}
	}
	for _, m := range d.media {
		w, err := z.Create("ppt/media/" + m.name)
		if err != nil {
			return fmt.Errorf("deck media: %w", err)
		}
		if _, err := w.Write(m.data); err != nil {
			return fmt.Errorf("deck media: %w", err)
		}
	}
	return nil
}

func (d *Deck) contentTypes() string {
	var b strings.Builder
	b.WriteString(xmlHeader + `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
		`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
		`<Default Extension="xml" ContentType="application/xml"/>` +
		`<Default Extension="png" ContentType="image/png"/><Default Extension="jpeg" ContentType="image/jpeg"/>` +
		`<Default Extension="jpg" ContentType="image/jpeg"/>`)
	o := func(part, typ string) {
		fmt.Fprintf(&b, `<Override PartName="%s" ContentType="application/vnd.openxmlformats-officedocument.%s"/>`, part, typ)
	}
	o("/ppt/presentation.xml", "presentationml.presentation.main+xml")
	o("/ppt/slideMasters/slideMaster1.xml", "presentationml.slideMaster+xml")
	o("/ppt/slideLayouts/slideLayout1.xml", "presentationml.slideLayout+xml")
	o("/ppt/notesMasters/notesMaster1.xml", "presentationml.notesMaster+xml")
	o("/ppt/theme/theme1.xml", "theme+xml")
	o("/ppt/theme/theme2.xml", "theme+xml")
	o("/ppt/presProps.xml", "presentationml.presProps+xml")
	o("/ppt/viewProps.xml", "presentationml.viewProps+xml")
	o("/ppt/tableStyles.xml", "presentationml.tableStyles+xml")
	o("/docProps/app.xml", "extended-properties+xml")
	for i := range d.Slides {
		o(fmt.Sprintf("/ppt/slides/slide%d.xml", i+1), "presentationml.slide+xml")
		o(fmt.Sprintf("/ppt/notesSlides/notesSlide%d.xml", i+1), "presentationml.notesSlide+xml")
	}
	b.WriteString(`<Override PartName="/docProps/core.xml" ContentType="application/vnd.openxmlformats-package.core-properties+xml"/>`)
	b.WriteString(`</Types>`)
	return b.String()
}

func (d *Deck) presentation() string {
	var ids strings.Builder
	for i := range d.Slides {
		fmt.Fprintf(&ids, `<p:sldId id="%d" r:id="rId%d"/>`, 256+i, 10+i)
	}
	return xmlHeader + `<p:presentation ` + nsA + ` ` + nsR + ` ` + nsP + ` saveSubsetFonts="1">` +
		`<p:sldMasterIdLst><p:sldMasterId id="2147483648" r:id="rId1"/></p:sldMasterIdLst>` +
		`<p:notesMasterIdLst><p:notesMasterId r:id="rId2"/></p:notesMasterIdLst>` +
		`<p:sldIdLst>` + ids.String() + `</p:sldIdLst>` +
		fmt.Sprintf(`<p:sldSz cx="%d" cy="%d"/><p:notesSz cx="6858000" cy="9144000"/>`, SlideW, SlideH) +
		`<p:defaultTextStyle>` + textStyle + `</p:defaultTextStyle></p:presentation>`
}

func (d *Deck) presentationRels() string {
	const t = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/"
	var b strings.Builder
	b.WriteString(xmlHeader + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`)
	rel := func(id, typ, target string) {
		fmt.Fprintf(&b, `<Relationship Id="%s" Type="%s%s" Target="%s"/>`, id, t, typ, target)
	}
	rel("rId1", "slideMaster", "slideMasters/slideMaster1.xml")
	rel("rId2", "notesMaster", "notesMasters/notesMaster1.xml")
	rel("rId3", "theme", "theme/theme1.xml")
	rel("rId4", "presProps", "presProps.xml")
	rel("rId5", "viewProps", "viewProps.xml")
	rel("rId6", "tableStyles", "tableStyles.xml")
	for i := range d.Slides {
		rel(fmt.Sprintf("rId%d", 10+i), "slide", fmt.Sprintf("slides/slide%d.xml", i+1))
	}
	b.WriteString(`</Relationships>`)
	return b.String()
}

func (s *Slide) xml() string {
	bg := ""
	if s.Background != "" {
		bg = `<p:bg><p:bgPr>` + solid(&Fill{Hex: s.Background}) + `<a:effectLst/></p:bgPr></p:bg>`
	}
	return xmlHeader + `<p:sld ` + nsA + ` ` + nsR + ` ` + nsP + `><p:cSld>` + bg + `<p:spTree>` + emptyTree +
		strings.Join(s.shapes, "") + `</p:spTree></p:cSld><p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr></p:sld>`
}

func (s *Slide) rels(k int) string {
	const t = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/"
	var b strings.Builder
	b.WriteString(xmlHeader + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`)
	fmt.Fprintf(&b, `<Relationship Id="rId1" Type="%sslideLayout" Target="../slideLayouts/slideLayout1.xml"/>`, t)
	fmt.Fprintf(&b, `<Relationship Id="rId2" Type="%snotesSlide" Target="../notesSlides/notesSlide%d.xml"/>`, t, k)
	for i, m := range s.images {
		fmt.Fprintf(&b, `<Relationship Id="rId%d" Type="%simage" Target="../media/%s"/>`, i+3, t, s.deck.media[m].name)
	}
	b.WriteString(`</Relationships>`)
	return b.String()
}

func (s *Slide) notesXML() string {
	var paras strings.Builder
	for _, line := range strings.Split(s.notes, "\n") {
		fmt.Fprintf(&paras, `<a:p><a:r><a:rPr lang="en-US" dirty="0"/><a:t>%s</a:t></a:r></a:p>`, esc(line))
	}
	return xmlHeader + `<p:notes ` + nsA + ` ` + nsR + ` ` + nsP + `><p:cSld><p:spTree>` + emptyTree +
		`<p:sp><p:nvSpPr><p:cNvPr id="2" name="Slide Image Placeholder 1"/><p:cNvSpPr><a:spLocks noGrp="1" noRot="1" noChangeAspect="1"/></p:cNvSpPr>` +
		`<p:nvPr><p:ph type="sldImg"/></p:nvPr></p:nvSpPr><p:spPr/></p:sp>` +
		`<p:sp><p:nvSpPr><p:cNvPr id="3" name="Notes Placeholder 2"/><p:cNvSpPr><a:spLocks noGrp="1"/></p:cNvSpPr>` +
		`<p:nvPr><p:ph type="body" idx="1"/></p:nvPr></p:nvSpPr><p:spPr/><p:txBody><a:bodyPr/><a:lstStyle/>` +
		paras.String() + `</p:txBody></p:sp></p:spTree></p:cSld><p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr></p:notes>`
}

func notesRels(k int) string {
	const t = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/"
	return xmlHeader + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
		fmt.Sprintf(`<Relationship Id="rId1" Type="%snotesMaster" Target="../notesMasters/notesMaster1.xml"/>`, t) +
		fmt.Sprintf(`<Relationship Id="rId2" Type="%sslide" Target="../slides/slide%d.xml"/>`, t, k) +
		`</Relationships>`
}

// Ext returns "png" or "jpeg" from a file name.
func Ext(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpg", ".jpeg":
		return "jpeg"
	default:
		return "png"
	}
}
