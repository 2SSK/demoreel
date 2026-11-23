package spec

import (
	"fmt"
	"os"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/2SSK/demoreel/internal/derr"
)

var (
	idPattern    = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,40}$`)
	hexColor     = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	lineRange    = regexp.MustCompile(`^\d+(-\d+)?$`)
	pauseMarker  = regexp.MustCompile(`\[pause\s+([0-9]*\.?[0-9]+)\s*\]`)
	anyPause     = regexp.MustCompile(`\[pause[^\]]*\]?`)
	secretLike   = regexp.MustCompile(`^(eyJ[\w-]{10,}\.[\w-]{10,}\.|sk-[A-Za-z0-9]{16,}|ghp_[A-Za-z0-9]{20,}|xox[bap]-|[A-Za-z0-9+/=]{40,}$)`)
	layoutFields = map[string][]string{
		LayoutTitle:   {"subtitle", "tags", "motif"},
		LayoutBullets: {"bullets", "aside"},
		LayoutCards:   {"cards"},
		LayoutSteps:   {"steps"},
		LayoutStats:   {"stats"},
		LayoutCode:    {"code", "language", "highlight"},
		LayoutDiagram: {"nodes", "edges", "direction"},
		LayoutImage:   {"src", "caption", "fit"},
		LayoutHTML:    {"html", "css"},
	}
	commonSlideFields = map[string]bool{"layout": true, "kicker": true, "heading": true, "foot": true, "background": true,
		"motif": true, "direction": true, "fit": true} // the last three get defaults, so they are always set
	providers = []string{"kokoro", "piper", "elevenlabs"}
)

// v collects problems during validation.
type v struct {
	list derr.List
}

func (x *v) err(code derr.Code, path, hint, format string, args ...any) {
	e := derr.New(code, format, args...).WithPath(path)
	if hint != "" {
		e.Hint = hint
	}
	x.list = append(x.list, e)
}

func (x *v) warn(code derr.Code, path, hint, format string, args ...any) {
	e := derr.Warn(code, format, args...).WithPath(path)
	if hint != "" {
		e.Hint = hint
	}
	x.list = append(x.list, e)
}

// Validate checks a decoded, defaulted spec and returns every problem found.
func Validate(s *Spec) derr.List {
	x := &v{}
	if strings.TrimSpace(s.Title) == "" {
		x.err(derr.SpecInvalidField, "title", "Add a title, e.g. `title: Acme Reports`.", "title is required")
	} else if len(s.Title) > 120 {
		x.err(derr.SpecInvalidField, "title", "Shorten it to 120 characters.", "title is too long")
	}
	x.voice(s.Voice, "voice")
	if len(s.Size) != 2 {
		x.err(derr.SpecInvalidField, "size", "Use `size: [1600, 900]`.", "size must be [width, height]")
	} else {
		for i, n := range s.Size {
			if n < 320 || n > 3840 || n%2 != 0 {
				x.err(derr.SpecInvalidField, index("size", i), "Use an even number between 320 and 3840.",
					"%d is not a usable video dimension", n)
			}
		}
	}
	if s.FPS != 24 && s.FPS != 25 && s.FPS != 30 && s.FPS != 60 {
		x.err(derr.SpecInvalidField, "fps", "Use 24, 25, 30 or 60.", "fps %d is not supported", s.FPS)
	}
	if !hexColor.MatchString(s.Theme.Accent) {
		x.err(derr.SpecInvalidField, "theme.accent", "Use a 6-digit hex colour like \"#7c3aed\".",
			"%q is not a hex colour", s.Theme.Accent)
	}
	if s.Theme.Mode != "light" && s.Theme.Mode != "dark" {
		x.err(derr.SpecInvalidField, "theme.mode", "Use light or dark.", "unknown theme mode %q", s.Theme.Mode)
	}
	for k := range s.Theme.Tokens {
		if !strings.HasPrefix(k, "--") {
			x.err(derr.SpecInvalidField, join("theme.tokens", k), "Token names start with --, e.g. \"--bg\".",
				"%q is not a CSS custom property", k)
		}
	}
	for k := range s.Pronounce {
		if strings.TrimSpace(k) == "" {
			x.err(derr.SpecInvalidField, "pronounce", "Remove the empty key.", "pronounce has an empty spoken form")
		}
	}
	x.timing(s.Timing)
	if s.Browser.StepTimeout <= 0 {
		x.err(derr.SpecInvalidField, "browser.stepTimeout", "Use seconds, e.g. 30.", "stepTimeout must be positive")
	}
	if len(s.Chapters) == 0 {
		x.err(derr.SpecInvalidField, "chapters", "Add at least one chapter with id, title, narration and a slide or browser steps.",
			"the spec has no chapters")
	}
	if len(s.Chapters) > 200 {
		x.err(derr.SpecInvalidField, "chapters", "Split the demo into several specs.", "more than 200 chapters")
	}
	seen := map[string]int{}
	hasBrowser := false
	for i := range s.Chapters {
		c := &s.Chapters[i]
		p := index("chapters", i)
		if prev, dup := seen[c.ID]; dup && c.ID != "" {
			x.err(derr.SpecDuplicateID, join(p, "id"), "Give every chapter a unique id.",
				"id %q is already used by chapters[%d]", c.ID, prev)
		}
		seen[c.ID] = i
		if c.Browser != nil {
			hasBrowser = true
		}
		x.chapter(s, c, p)
	}
	if hasBrowser && s.Auth != nil {
		if s.Auth.StorageState == "" {
			x.err(derr.SpecInvalidField, "auth.storageState", "Point it at a file made by `demoreel auth export`.",
				"auth.storageState is empty")
		} else if _, err := os.Stat(s.Resolve(s.Auth.StorageState)); err != nil {
			x.err(derr.SpecFileMissing, "auth.storageState",
				"Ask the user to run `demoreel auth export --url <app url> --out "+s.Auth.StorageState+"` and sign in.",
				"storage state %q not found", s.Auth.StorageState)
		}
	}
	return x.list
}

func (x *v) voice(vc Voice, p string) {
	if !contains(providers, vc.Provider) {
		x.err(derr.SpecInvalidField, join(p, "provider"), "Use kokoro, piper or elevenlabs.",
			"unknown voice provider %q", vc.Provider)
	}
	if vc.Speed < 0.5 || vc.Speed > 2 {
		x.err(derr.SpecInvalidField, join(p, "speed"), "Use 0.5 to 2 (1 is normal).", "speed %.2f is out of range", vc.Speed)
	}
	if vc.SentenceGap < 0 || vc.SentenceGap > 3 || vc.ParagraphGap < 0 || vc.ParagraphGap > 5 {
		x.err(derr.SpecInvalidField, p, "Use gaps between 0 and 3 seconds.", "voice gaps are out of range")
	}
	if vc.Loudness < -40 || vc.Loudness > -5 {
		x.err(derr.SpecInvalidField, join(p, "loudness"), "Use LUFS between -40 and -5 (-16 is typical).",
			"loudness %.1f is out of range", vc.Loudness)
	}
}

func (x *v) timing(t Timing) {
	if t.MaxSpeedup < 1 || t.MaxSpeedup > 4 {
		x.err(derr.SpecInvalidField, "timing.maxSpeedup", "Use 1 to 4.", "maxSpeedup %.2f is out of range", t.MaxSpeedup)
	}
	if t.SpeedupTrigger < 1 || t.SpeedupTarget < 1 {
		x.err(derr.SpecInvalidField, "timing", "speedupTrigger and speedupTarget must be at least 1.",
			"speed-up factors below 1")
	}
	if t.MaxWaitShown < 0.2 {
		x.err(derr.SpecInvalidField, "timing.maxWaitShown", "Use at least 0.2 seconds.", "maxWaitShown is too short")
	}
}

func (x *v) chapter(s *Spec, c *Chapter, p string) {
	if !idPattern.MatchString(c.ID) {
		x.err(derr.SpecInvalidField, join(p, "id"), "Use lowercase letters, digits and dashes, e.g. `intro` or `new-report`.",
			"id %q is not valid", c.ID)
	}
	if strings.TrimSpace(c.Title) == "" {
		x.err(derr.SpecInvalidField, join(p, "title"), "Add a short chapter title (shown in the chapter list).", "title is required")
	} else if len(c.Title) > 80 {
		x.err(derr.SpecInvalidField, join(p, "title"), "Shorten it to 80 characters.", "title is too long")
	}
	if len(c.Narration) > 4000 {
		x.err(derr.SpecInvalidField, join(p, "narration"), "Split it into two chapters.", "narration is longer than 4000 characters")
	}
	if strings.TrimSpace(StripMarkup(c.Narration)) == "" && c.Duration <= 0 {
		x.err(derr.SpecInvalidField, join(p, "narration"),
			"Add narration, or set `duration: <seconds>` for a silent chapter.", "chapter has no narration and no duration")
	}
	x.pauses(c.Narration, join(p, "narration"))
	switch {
	case c.Slide == nil && c.Browser == nil:
		x.err(derr.SpecChapterKind, p, "Add `slide:` (a layout) or `browser:` (a list of steps).",
			"chapter needs a slide or browser steps")
	case c.Slide != nil && c.Browser != nil:
		x.err(derr.SpecChapterKind, p, "Split it into two chapters: one with `slide:`, one with `browser:`.",
			"chapter has both a slide and browser steps")
	case c.Slide != nil:
		x.slide(s, c.Slide, join(p, "slide"))
	default:
		x.browser(s, c.Browser, join(p, "browser"))
	}
}

func (x *v) pauses(text, p string) {
	for _, m := range anyPause.FindAllString(text, -1) {
		sm := pauseMarker.FindStringSubmatch(m)
		if sm == nil {
			x.err(derr.SpecBadPause, p, "Write pauses as [pause 1.2] (seconds).", "malformed pause marker %q", m)
			continue
		}
		f, _ := strconv.ParseFloat(sm[1], 64)
		if f < 0.1 || f > 5 {
			x.err(derr.SpecBadPause, p, "Use 0.1 to 5 seconds.", "pause %s is out of range", sm[1])
		}
	}
}

// StripMarkup removes narration markup ([pause n]) and returns plain text.
func StripMarkup(s string) string { return anyPause.ReplaceAllString(s, " ") }

func (x *v) slide(s *Spec, sl *Slide, p string) {
	allowed, ok := layoutFields[sl.Layout]
	if !ok {
		hint := "Use one of: " + strings.Join(Layouts, ", ") + "."
		if sg := suggest(sl.Layout, Layouts); sg != "" {
			hint = fmt.Sprintf("Did you mean %q? Layouts: %s.", sg, strings.Join(Layouts, ", "))
		}
		x.err(derr.SpecUnknownLayout, join(p, "layout"), hint, "unknown layout %q", sl.Layout)
		return
	}
	for _, f := range setSlideFields(sl) {
		if !commonSlideFields[f] && !contains(allowed, f) {
			x.err(derr.SpecInvalidField, join(p, f), fmt.Sprintf("Layout %s uses: %s.", sl.Layout, strings.Join(allowed, ", ")),
				"field %q isn't used by layout %s", f, sl.Layout)
		}
	}
	textLimit := func(path, text string, limit int) {
		if len([]rune(text)) > limit {
			x.warn(derr.SlideTextLong, path, fmt.Sprintf("Keep it under %d characters so it reads at a glance.", limit),
				"text is %d characters", len([]rune(text)))
		}
	}
	textLimit(join(p, "heading"), sl.Heading, 60)
	var ats []*At
	var atPaths []string
	addAt := func(a *At, path string) {
		if a.IsSet() {
			ats = append(ats, a)
			atPaths = append(atPaths, join(path, "at"))
		}
	}
	switch sl.Layout {
	case LayoutTitle:
		if sl.Heading == "" {
			x.err(derr.SpecInvalidField, join(p, "heading"), "The title layout needs a heading.", "heading is required")
		}
		if sl.Motif != "bars" && sl.Motif != "none" {
			x.err(derr.SpecInvalidField, join(p, "motif"), "Use bars or none.", "unknown motif %q", sl.Motif)
		}
	case LayoutBullets:
		x.count(join(p, "bullets"), len(sl.Bullets), 1, 6, "bullets")
		for i, b := range sl.Bullets {
			bp := index(join(p, "bullets"), i)
			if b.Text == "" {
				x.err(derr.SpecInvalidField, bp, "Give the bullet some text.", "bullet is empty")
			}
			textLimit(bp, b.Text, 110)
			addAt(b.At, bp)
		}
		if sl.Aside != nil && sl.Aside.Image != "" {
			x.file(s, sl.Aside.Image, join(p, "aside.image"))
		}
	case LayoutCards:
		x.count(join(p, "cards"), len(sl.Cards), 1, 4, "cards")
		for i, c := range sl.Cards {
			cp := index(join(p, "cards"), i)
			if c.Title == "" {
				x.err(derr.SpecInvalidField, join(cp, "title"), "Give every card a title.", "card title is required")
			}
			textLimit(join(cp, "body"), c.Body, 160)
			x.group(c.Color, join(cp, "color"))
			addAt(c.At, cp)
		}
	case LayoutSteps:
		x.count(join(p, "steps"), len(sl.Steps), 2, 5, "steps")
		for i, st := range sl.Steps {
			sp := index(join(p, "steps"), i)
			if st.Title == "" {
				x.err(derr.SpecInvalidField, join(sp, "title"), "Give every step a title.", "step title is required")
			}
			addAt(st.At, sp)
		}
	case LayoutStats:
		x.count(join(p, "stats"), len(sl.Stats), 1, 4, "stats")
		for i, st := range sl.Stats {
			sp := index(join(p, "stats"), i)
			if st.Value == "" || st.Label == "" {
				x.err(derr.SpecInvalidField, sp, "Each stat needs a value and a label.", "stat needs value and label")
			}
			addAt(st.At, sp)
		}
	case LayoutCode:
		if strings.TrimSpace(sl.Code) == "" {
			x.err(derr.SpecInvalidField, join(p, "code"), "Add the code to show.", "code is required")
		}
		lines := strings.Split(strings.TrimRight(sl.Code, "\n"), "\n")
		if len(lines) > 18 {
			x.warn(derr.SlideTextLong, join(p, "code"), "Show at most 18 lines; cut to the part you talk about.",
				"code has %d lines", len(lines))
		}
		for i, h := range sl.Highlight {
			hp := index(join(p, "highlight"), i)
			if !lineRange.MatchString(h.Lines) {
				x.err(derr.SpecInvalidField, join(hp, "lines"), "Use a line or a range like \"3\" or \"3-5\".",
					"%q is not a line range", h.Lines)
			}
			addAt(h.At, hp)
		}
	case LayoutDiagram:
		x.diagram(sl, p)
		for i, n := range sl.Nodes {
			addAt(n.At, index(join(p, "nodes"), i))
		}
	case LayoutImage:
		if sl.Src == "" {
			x.err(derr.SpecInvalidField, join(p, "src"), "Point src at a png, jpg, webp or svg file.", "src is required")
		} else {
			x.file(s, sl.Src, join(p, "src"))
		}
		if sl.Fit != "contain" && sl.Fit != "cover" {
			x.err(derr.SpecInvalidField, join(p, "fit"), "Use contain or cover.", "unknown fit %q", sl.Fit)
		}
	case LayoutHTML:
		if strings.TrimSpace(sl.HTML) == "" {
			x.err(derr.SpecInvalidField, join(p, "html"), "Add markup; elements with data-at=\"0.3\" reveal over time.",
				"html is required")
		}
	}
	x.ats(ats, atPaths)
}

func (x *v) ats(ats []*At, paths []string) {
	last := -1.0
	for i, a := range ats {
		if a.Fraction != nil {
			f := *a.Fraction
			if f < 0 || f > 1 {
				x.err(derr.SpecInvalidField, paths[i], "Use a fraction of the narration between 0 and 1.", "at %.2f is out of range", f)
				continue
			}
			if f < last {
				x.err(derr.SpecInvalidField, paths[i], "Items appear in order; make `at` values increase.",
					"at %.2f is earlier than the item before it (%.2f)", f, last)
			}
			last = f
		}
		if a.Sentence != nil && *a.Sentence < 1 {
			x.err(derr.SpecInvalidField, paths[i], "Sentences are numbered from 1.", "sentence %d is not valid", *a.Sentence)
		}
	}
}

func (x *v) count(p string, n, lo, hi int, what string) {
	if n < lo || n > hi {
		x.err(derr.SpecInvalidField, p, fmt.Sprintf("Use %d to %d %s; split the slide if you need more.", lo, hi, what),
			"%d %s (allowed %d–%d)", n, what, lo, hi)
	}
}

func (x *v) group(g, p string) {
	if g != "" && g != "c1" && g != "c2" && g != "c3" && g != "c4" {
		x.err(derr.SpecInvalidField, p, "Use c1, c2, c3 or c4.", "unknown colour group %q", g)
	}
}

func (x *v) file(s *Spec, path, p string) {
	if _, err := os.Stat(s.Resolve(path)); err != nil {
		x.err(derr.SpecFileMissing, p, "Paths are relative to the spec file's folder.", "file %q not found", path)
	}
}

func (x *v) diagram(sl *Slide, p string) {
	x.count(join(p, "nodes"), len(sl.Nodes), 1, 12, "nodes")
	ids := map[string]bool{}
	for i, n := range sl.Nodes {
		np := index(join(p, "nodes"), i)
		if n.ID == "" {
			x.err(derr.SpecInvalidField, join(np, "id"), "Give every node an id used by edges.", "node id is required")
		}
		if ids[n.ID] {
			x.err(derr.SpecDuplicateID, join(np, "id"), "Node ids must be unique.", "node id %q is repeated", n.ID)
		}
		ids[n.ID] = true
		x.group(n.Group, join(np, "group"))
	}
	for i, e := range sl.Edges {
		ep := index(join(p, "edges"), i)
		for _, end := range []struct{ name, id string }{{"from", e.From}, {"to", e.To}} {
			if !ids[end.id] {
				x.err(derr.SpecInvalidField, join(ep, end.name), "Use the id of a node in this diagram.",
					"no node with id %q", end.id)
			}
		}
	}
	if sl.Direction != "LR" && sl.Direction != "TB" {
		x.err(derr.SpecInvalidField, join(p, "direction"), "Use LR or TB.", "unknown direction %q", sl.Direction)
	}
}

// setSlideFields returns the YAML names of slide fields that are set.
func setSlideFields(sl *Slide) []string {
	rv := reflect.ValueOf(sl).Elem()
	t := rv.Type()
	var out []string
	for i := range t.NumField() {
		name, _, _ := strings.Cut(t.Field(i).Tag.Get("yaml"), ",")
		if name == "" || name == "-" {
			continue
		}
		if !rv.Field(i).IsZero() {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

func (x *v) browser(s *Spec, steps []Step, p string) {
	if len(steps) == 0 {
		x.err(derr.SpecInvalidField, p, "Add steps, starting with `- goto: <url>`.", "browser has no steps")
		return
	}
	for i := range steps {
		st := &steps[i]
		sp := join(index(p, i), st.Kind)
		needsTarget := map[string]bool{StepWaitFor: true, StepClick: true, StepHover: true, StepType: true, StepHighlight: true}
		if needsTarget[st.Kind] {
			x.target(st.Target, sp)
		} else if st.Target != nil && !st.Target.IsZero() {
			x.target(st.Target, sp)
		}
		switch st.Kind {
		case StepGoto:
			x.gotoURL(s, st.URL, sp)
			if st.WaitUntil != "" && !contains([]string{"load", "domcontentloaded", "networkidle"}, st.WaitUntil) {
				x.err(derr.SpecInvalidField, join(sp, "waitUntil"), "Use load, domcontentloaded or networkidle.",
					"unknown waitUntil %q", st.WaitUntil)
			}
		case StepWaitFor:
			if st.Timeout < 0 {
				x.err(derr.SpecInvalidField, join(sp, "timeout"), "Use seconds, e.g. 90.", "timeout must be positive")
			}
			if st.State != "" && st.State != "visible" && st.State != "hidden" {
				x.err(derr.SpecInvalidField, join(sp, "state"), "Use visible or hidden.", "unknown state %q", st.State)
			}
		case StepType:
			if (st.Text == "") == (st.TextFromEnv == "") {
				x.err(derr.SpecInvalidField, sp, "Set exactly one of text or textFromEnv.", "type needs text or textFromEnv")
			}
			if secretLike.MatchString(st.Text) {
				x.warn(derr.SpecLooksLikeSecret, join(sp, "text"),
					"Never put secrets in the spec; use `textFromEnv: VAR_NAME` instead.", "this text looks like a token or key")
			}
		case StepPress:
			if st.Key == "" {
				x.err(derr.SpecInvalidField, sp, "Name a key, e.g. Enter or Control+K.", "press needs a key")
			}
		case StepScroll:
			if st.By == 0 && st.To.IsZero() {
				x.err(derr.SpecInvalidField, sp, "Use `by: 600` (pixels) or `to: {testId: ...}`.", "scroll needs by or to")
			}
			if st.To != nil && !st.To.IsZero() {
				x.target(st.To, join(sp, "to"))
			}
		case StepPause:
			if st.Seconds < 0 || st.Seconds > 30 {
				x.err(derr.SpecInvalidField, sp, "Use 0 to 30 seconds.", "pause %.1f is out of range", st.Seconds)
			}
		case StepHighlight:
			if st.Seconds < 0 || st.Seconds > 10 {
				x.err(derr.SpecInvalidField, join(sp, "seconds"), "Use 0 to 10 seconds.", "highlight is too long")
			}
		case StepMark:
			if st.Name == "" {
				x.err(derr.SpecInvalidField, sp, "Name the mark.", "mark needs a name")
			}
		}
	}
}

func (x *v) gotoURL(s *Spec, u, p string) {
	switch {
	case u == "":
		x.err(derr.SpecInvalidField, p, "Use `goto: https://…` or a path with browser.baseUrl set.", "goto needs a URL")
	case strings.HasPrefix(u, "http://"), strings.HasPrefix(u, "https://"), strings.HasPrefix(u, "file://"):
	case s.Browser.BaseURL == "":
		x.err(derr.SpecInvalidField, p, "Use a full URL, or set browser.baseUrl.", "relative URL %q without browser.baseUrl", u)
	}
}

func (x *v) target(t *Target, p string) {
	if t.IsZero() {
		x.err(derr.SpecInvalidField, p, "Find the element with testId, role (+ name), text, label or selector.",
			"step needs a target")
		return
	}
	n := 0
	for _, f := range []string{t.TestID, t.Role, t.Text, t.Label, t.Selector} {
		if f != "" {
			n++
		}
	}
	if n > 1 {
		x.err(derr.SpecInvalidField, p, "Use only one of testId, role, text, label or selector.", "target has more than one locator")
	}
	if t.Name != "" && t.Role == "" {
		x.err(derr.SpecInvalidField, join(p, "name"), "name goes with role, e.g. {role: button, name: Save}.", "name without role")
	}
	if t.Selector != "" {
		x.warn(derr.SpecRawSelector, join(p, "selector"),
			"Raw CSS selectors break when the page changes. Prefer testId or role + name.", "raw CSS selector")
	}
}
