package slides

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/2SSK/demoreel/internal/spec"
	"github.com/2SSK/demoreel/internal/voice"
)

//go:embed assets
var assetFS embed.FS

var pageTmpl = template.Must(template.New("layouts").ParseFS(assetFS, "assets/layouts.html.tmpl"))

// Version changes whenever rendering output changes; it is part of slide cache keys.
const Version = 3

// ExtractVersion changes when deck layout extraction changes; it is part of still cache keys only.
const ExtractVersion = 3

// WriteAssets copies the stylesheet, runtime and fonts into dir (idempotent).
func WriteAssets(dir string) error {
	sub, err := fs.Sub(assetFS, "assets")
	if err != nil {
		return fmt.Errorf("assets: %w", err)
	}
	err = fs.WalkDir(sub, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		target := filepath.Join(dir, p)
		if d.IsDir() {
			return os.MkdirAll(target, 0o750)
		}
		data, err := fs.ReadFile(sub, p)
		if err != nil {
			return fmt.Errorf("read asset %s: %w", p, err)
		}
		if old, err := os.ReadFile(target); err == nil && bytes.Equal(old, data) { //nolint:gosec // our own dir
			return nil
		}
		return os.WriteFile(target, data, 0o600)
	})
	if err != nil {
		return fmt.Errorf("write assets: %w", err)
	}
	return nil
}

// Asset returns an embedded asset by name (e.g. "fonts/InterVariable.ttf").
func Asset(name string) ([]byte, error) {
	b, err := assetFS.ReadFile("assets/" + name)
	if err != nil {
		return nil, fmt.Errorf("asset %s: %w", name, err)
	}
	return b, nil
}

// Input is what a slide or card needs to render.
type Input struct {
	Spec      *spec.Spec
	Chapter   *spec.Chapter
	Index     int // 0-based chapter index
	Narration float64
	Sentences []voice.Span
	Assets    string // absolute path of the assets dir
}

// Length is the picture length of a slide chapter: lead + narration + tail.
func (in Input) Length() float64 {
	return in.Spec.Timing.NarrationDelay + in.Narration + in.Spec.Timing.Tail
}

type textItem struct {
	Text  string
	T     float64
	Style string
}

type cardItem struct {
	Tag, Title, Body, Then, Color, Style string
	T, ThenT                             float64
}

type stepItem struct {
	N           int
	Title, Body string
	T           float64
	Style       string
}

type statItem struct {
	Value, Label, Delta, Style string
	Prefix, Suffix             string
	Number                     float64
	Decimals                   int
	Count                      bool
	T                          float64
}

type codeLine struct {
	N    int
	Text string
}

type highlight struct {
	Top, Height int
	T           float64
}

// DiagramNode is a positioned diagram box (also used by the deck).
type DiagramNode struct {
	ID, Label, Group, Style string
	X, Y, W, H              int
	T                       float64
}

// DiagramEdge is a routed diagram arrow (also used by the deck).
type DiagramEdge struct {
	From, To, Label string
	Path            string
	X1, Y1, X2, Y2  int
	LX, LY          int
	Flow            bool
	T               float64
}

type page struct {
	DocTitle   string
	Assets     template.URL
	Tokens     template.CSS
	ExtraCSS   template.CSS
	Width      int
	Height     int
	Background string
	Kind       string
	Cfg        map[string]any

	Kicker, Heading, Foot string
	HeadT, HeadT2         float64

	Subtitle, Motif string
	Tags            []string
	SubtitleT       float64
	TagsT           float64

	Items      []textItem
	HasAside   bool
	AsideImage template.URL
	AsideText  string
	AsideT     float64

	Cards []cardItem
	Steps []stepItem
	Stats []statItem

	Lines      []codeLine
	Highlights []highlight

	Nodes              []DiagramNode
	Edges              []DiagramEdge
	DiagramW, DiagramH int

	Src      template.URL
	Fit      string
	Caption  string
	ImageT   float64
	CaptionT float64

	HTML template.HTML

	CardNumber, CardTitle, CardSubtitle string
	Live                                bool
}

func basePage(in Input, kind string) *page {
	s := in.Spec
	return &page{
		DocTitle: in.Chapter.Title,
		Assets:   template.URL(fileURL(in.Assets)), //nolint:gosec // local file path we created
		Tokens:   template.CSS(ThemeTokens(s.Theme).CSS()),
		Width:    s.Width(),
		Height:   s.Height(),
		Kind:     kind,
		Cfg: map[string]any{"delay": s.Timing.NarrationDelay, "narration": in.Narration,
			"width": s.Width(), "height": s.Height()},
	}
}

func fileURL(p string) string {
	return (&url.URL{Scheme: "file", Path: filepath.ToSlash(p)}).String()
}

// RenderCard renders the title card shown before a chapter.
func RenderCard(in Input) (string, error) {
	c := in.Chapter
	p := basePage(in, "card")
	p.Cfg["narration"] = in.Spec.Timing.CardSeconds
	p.CardNumber = fmt.Sprintf("Chapter %d", in.Index+1)
	p.CardTitle = c.Title
	if c.Card != nil {
		if c.Card.Title != "" {
			p.CardTitle = c.Card.Title
		}
		p.CardSubtitle = c.Card.Subtitle
	}
	p.Live = c.Kind() == spec.KindBrowser
	return execute(p)
}

// RenderSlide renders a slide chapter.
func RenderSlide(in Input) (string, error) {
	sl := in.Chapter.Slide
	if sl == nil {
		return "", fmt.Errorf("chapter %s has no slide", in.Chapter.ID)
	}
	p := basePage(in, sl.Layout)
	p.Kicker, p.Heading, p.Foot, p.Background = sl.Kicker, sl.Heading, sl.Foot, sl.Background
	p.HeadT = 0.1
	L, d := in.Narration, in.Spec.Timing.NarrationDelay
	times := func(ats []*spec.At) []float64 { return Times(ats, L, d, in.Sentences) }
	switch sl.Layout {
	case spec.LayoutTitle:
		p.Motif = map[bool]string{true: "bars"}[sl.Motif == "bars"]
		p.HeadT2 = 0.25
		p.Subtitle, p.Tags = sl.Subtitle, sl.Tags
		p.SubtitleT = d + 0.25*L
		p.TagsT = max(p.SubtitleT+0.3, d+0.55*L)
	case spec.LayoutBullets:
		ats := make([]*spec.At, len(sl.Bullets))
		for i, b := range sl.Bullets {
			ats[i] = b.At
		}
		ts := times(ats)
		for i, b := range sl.Bullets {
			p.Items = append(p.Items, textItem{Text: b.Text, T: ts[i], Style: b.Style})
		}
		if a := sl.Aside; a != nil && (a.Image != "" || a.Text != "") {
			p.HasAside = true
			p.AsideText = a.Text
			if a.Image != "" {
				p.AsideImage = template.URL(fileURL(in.Spec.Resolve(a.Image))) //nolint:gosec // author's file
			}
			p.AsideT = ts[0]
		}
	case spec.LayoutCards:
		ats := make([]*spec.At, len(sl.Cards))
		for i, c := range sl.Cards {
			ats[i] = c.At
		}
		ts := times(ats)
		for i, c := range sl.Cards {
			next := in.Length() - in.Spec.Timing.Tail
			if i+1 < len(ts) {
				next = ts[i+1]
			}
			p.Cards = append(p.Cards, cardItem{Tag: c.Tag, Title: c.Title, Body: c.Body, Then: c.Then, Color: c.Color,
				Style: c.Style, T: ts[i], ThenT: ts[i] + 0.35*max(next-ts[i], 0.5)})
		}
	case spec.LayoutSteps:
		ats := make([]*spec.At, len(sl.Steps))
		for i, s := range sl.Steps {
			ats[i] = s.At
		}
		ts := times(ats)
		for i, s := range sl.Steps {
			p.Steps = append(p.Steps, stepItem{N: i + 1, Title: s.Title, Body: s.Body, T: ts[i], Style: s.Style})
		}
	case spec.LayoutStats:
		ats := make([]*spec.At, len(sl.Stats))
		for i, s := range sl.Stats {
			ats[i] = s.At
		}
		ts := times(ats)
		for i, s := range sl.Stats {
			it := statItem{Value: s.Value, Label: s.Label, Delta: s.Delta, Style: s.Style, T: ts[i]}
			it.Prefix, it.Number, it.Suffix, it.Decimals, it.Count = ParseStat(s.Value)
			p.Stats = append(p.Stats, it)
		}
	case spec.LayoutCode:
		for i, l := range strings.Split(strings.TrimRight(sl.Code, "\n"), "\n") {
			p.Lines = append(p.Lines, codeLine{N: i + 1, Text: l})
		}
		ats := make([]*spec.At, len(sl.Highlight))
		for i, h := range sl.Highlight {
			ats[i] = h.At
		}
		ts := times(ats)
		for i, h := range sl.Highlight {
			a, b := LineRange(h.Lines)
			p.Highlights = append(p.Highlights, highlight{Top: 22 + (a-1)*36, Height: (b - a + 1) * 36, T: ts[i]})
		}
	case spec.LayoutDiagram:
		p.DiagramW, p.DiagramH = 1420, 540
		p.Nodes, p.Edges = LayoutDiagram(sl, p.DiagramW, p.DiagramH)
		ats := make([]*spec.At, len(p.Nodes))
		byID := map[string]*spec.Node{}
		for i := range sl.Nodes {
			byID[sl.Nodes[i].ID] = &sl.Nodes[i]
		}
		for i, n := range p.Nodes {
			ats[i] = byID[n.ID].At
		}
		ts := times(ats)
		at := map[string]float64{}
		for i := range p.Nodes {
			p.Nodes[i].T = ts[i]
			at[p.Nodes[i].ID] = ts[i]
		}
		for i := range p.Edges {
			p.Edges[i].T = max(at[p.Edges[i].From], at[p.Edges[i].To]) + 0.3
		}
	case spec.LayoutImage:
		p.Src = template.URL(fileURL(in.Spec.Resolve(sl.Src))) //nolint:gosec // author's file
		p.Fit, p.Caption = sl.Fit, sl.Caption
		p.ImageT = d + 0.02*L
		p.CaptionT = d + 0.3*L
	case spec.LayoutHTML:
		p.HTML = template.HTML(sl.HTML)   //nolint:gosec // the html layout is the author's own trusted markup
		p.ExtraCSS = template.CSS(sl.CSS) //nolint:gosec // same
	}
	return execute(p)
}

func execute(p *page) (string, error) {
	var b bytes.Buffer
	if err := pageTmpl.ExecuteTemplate(&b, "page", p); err != nil {
		return "", fmt.Errorf("render slide: %w", err)
	}
	return b.String(), nil
}

var statPattern = regexp.MustCompile(`^([^0-9-]*)(-?[0-9][0-9,]*(?:\.[0-9]+)?)(.*)$`)

// ParseStat splits "$1,240.5k" into prefix "$", number 1240.5, suffix "k", 1 decimal.
func ParseStat(v string) (prefix string, number float64, suffix string, decimals int, ok bool) {
	m := statPattern.FindStringSubmatch(strings.TrimSpace(v))
	if m == nil {
		return "", 0, "", 0, false
	}
	num := strings.ReplaceAll(m[2], ",", "")
	f, err := strconv.ParseFloat(num, 64)
	if err != nil {
		return "", 0, "", 0, false
	}
	if i := strings.Index(num, "."); i >= 0 {
		decimals = len(num) - i - 1
	}
	return m[1], f, m[3], decimals, true
}

// LineRange parses "3" or "3-5" (validated earlier).
func LineRange(s string) (int, int) {
	a, b, ok := strings.Cut(s, "-")
	x, _ := strconv.Atoi(a)
	if !ok {
		return x, x
	}
	y, _ := strconv.Atoi(b)
	if y < x {
		y = x
	}
	return x, y
}

// LayoutDiagram places nodes by rank and routes edges inside a w×h box. Nodes come back in reveal order.
func LayoutDiagram(sl *spec.Slide, w, h int) ([]DiagramNode, []DiagramEdge) {
	rank := ranks(sl)
	byRank := map[int][]spec.Node{}
	maxRank := 0
	for _, n := range sl.Nodes {
		r := rank[n.ID]
		byRank[r] = append(byRank[r], n)
		maxRank = max(maxRank, r)
	}
	lr := sl.Direction != "TB"
	pos := map[string]DiagramNode{}
	var nodes []DiagramNode
	for r := 0; r <= maxRank; r++ {
		col := byRank[r]
		k := len(col)
		for i, n := range col {
			var dn DiagramNode
			if lr {
				colW := w / (maxRank + 1)
				nw, nh := min(280, colW-70), 96
				gap := 44
				total := k*nh + (k-1)*gap
				dn = DiagramNode{X: r*colW + (colW-nw)/2, Y: (h-total)/2 + i*(nh+gap), W: nw, H: nh}
			} else {
				rowH := h / (maxRank + 1)
				nw, nh := 260, min(96, rowH-50)
				gap := 50
				total := k*nw + (k-1)*gap
				dn = DiagramNode{X: (w-total)/2 + i*(nw+gap), Y: r*rowH + (rowH-nh)/2, W: nw, H: nh}
			}
			dn.ID, dn.Label, dn.Group, dn.Style = n.ID, n.Label, n.Group, n.Style
			pos[n.ID] = dn
			nodes = append(nodes, dn)
		}
	}
	var edges []DiagramEdge
	for _, e := range sl.Edges {
		a, b := pos[e.From], pos[e.To]
		var x1, y1, x2, y2 int
		var path string
		if lr {
			x1, y1, x2, y2 = a.X+a.W, a.Y+a.H/2, b.X-4, b.Y+b.H/2
			dx := (x2 - x1) / 2
			path = fmt.Sprintf("M%d,%d C%d,%d %d,%d %d,%d", x1, y1, x1+dx, y1, x2-dx, y2, x2, y2)
		} else {
			x1, y1, x2, y2 = a.X+a.W/2, a.Y+a.H, b.X+b.W/2, b.Y-4
			dy := (y2 - y1) / 2
			path = fmt.Sprintf("M%d,%d C%d,%d %d,%d %d,%d", x1, y1, x1, y1+dy, x2, y2-dy, x2, y2)
		}
		edges = append(edges, DiagramEdge{From: e.From, To: e.To, Label: e.Label, Flow: e.Flow, Path: path,
			X1: x1, Y1: y1, X2: x2, Y2: y2, LX: (x1 + x2) / 2, LY: (y1+y2)/2 - 10})
	}
	return nodes, edges
}

// ranks uses explicit ranks, else the longest path from a source node.
func ranks(sl *spec.Slide) map[string]int {
	r := map[string]int{}
	for _, n := range sl.Nodes {
		if n.Rank != nil {
			r[n.ID] = *n.Rank
		} else {
			r[n.ID] = 0
		}
	}
	explicit := map[string]bool{}
	for _, n := range sl.Nodes {
		explicit[n.ID] = n.Rank != nil
	}
	for range sl.Nodes { // Bellman-Ford style relaxation, bounded so cycles terminate
		changed := false
		for _, e := range sl.Edges {
			if !explicit[e.To] && r[e.To] < r[e.From]+1 && r[e.From]+1 < len(sl.Nodes) {
				r[e.To] = r[e.From] + 1
				changed = true
			}
		}
		if !changed {
			break
		}
	}
	// compact ranks to 0..n-1
	set := map[int]bool{}
	for _, v := range r {
		set[v] = true
	}
	var levels []int
	for v := range set {
		levels = append(levels, v)
	}
	sort.Ints(levels)
	idx := map[int]int{}
	for i, v := range levels {
		idx[v] = i
	}
	for k, v := range r {
		r[k] = idx[v]
	}
	return r
}

// CfgJSON is exposed for tests.
func CfgJSON(p map[string]any) string {
	b, _ := json.Marshal(p)
	return string(b)
}
