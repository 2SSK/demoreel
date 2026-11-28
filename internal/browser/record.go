// Package browser records browser chapters: it runs the spec's steps in headless Chrome with a visible cursor,
// captures CDP screencast frames with their browser timestamps and logs step marks on the same (wall) clock, so
// the editor can line frames up with steps exactly and compress waits.
package browser

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/input"
	"github.com/go-rod/rod/lib/proto"

	"github.com/2SSK/demoreel/internal/chrome"
	"github.com/2SSK/demoreel/internal/derr"
	"github.com/2SSK/demoreel/internal/edit"
	"github.com/2SSK/demoreel/internal/rec"
	"github.com/2SSK/demoreel/internal/spec"
)

//go:embed inject.js
var injectJS string

// Options control a recording.
type Options struct {
	ErrorDir string // where error screenshots go (outside the cache, so they survive a failed stage)
	Preview  string // when set: no screencast; stop at the first screenshot or after the first waitFor and save a PNG here
}

type session struct {
	ctx     context.Context
	page    *rod.Page
	s       *spec.Spec
	ch      *spec.Chapter
	dir     string
	opts    Options
	accent  string
	rng     *rand.Rand
	timeout time.Duration

	mu     sync.Mutex
	marks  []edit.Mark
	frames []edit.Frame
	nFrame int

	cx, cy       float64
	cursorShown  bool
	stillTaken   bool
	screenshotAt float64
	lastGoto     string
}

func now() float64 { return float64(time.Now().UnixNano()) / 1e9 }

func (s *session) mark(label string, step int, kind, name string) float64 {
	t := now()
	st := step
	s.mu.Lock()
	s.marks = append(s.marks, edit.Mark{T: t, Label: label, Step: &st, Kind: kind, Name: name})
	s.mu.Unlock()
	return t
}

// Record runs a browser chapter and returns its frames and marks (frame paths relative to dir).
func Record(ctx context.Context, br *chrome.Browser, sp *spec.Spec, ch *spec.Chapter, dir string, opts Options) (rec.Result, error) {
	var res rec.Result
	page, inc, err := br.IncognitoPage(sp.Width(), sp.Height())
	if err != nil {
		return res, err
	}
	defer func() { _ = inc.Close() }()
	seed := uint64(0)
	for _, c := range ch.ID {
		seed = seed*31 + uint64(c) //nolint:gosec // a hash; overflow is fine
	}
	s := &session{ctx: ctx, page: page.Context(ctx), s: sp, ch: ch, dir: dir, opts: opts, accent: sp.Theme.Accent,
		rng:     rand.New(rand.NewPCG(seed, 7)), //nolint:gosec // deterministic typing rhythm, not security
		timeout: time.Duration(sp.Browser.StepTimeout * float64(time.Second)),
		cx:      float64(sp.Width()) / 2, cy: float64(sp.Height()) / 2}
	if err := s.setup(); err != nil {
		return res, err
	}
	stop := func() {}
	if opts.Preview == "" {
		if err := os.MkdirAll(filepath.Join(dir, "frames"), 0o750); err != nil {
			return res, fmt.Errorf("frames dir: %w", err)
		}
		if stop, err = s.screencast(); err != nil { //nolint:contextcheck // uses s.ctx
			return res, err
		}
	}
	runErr := s.run()
	if runErr == nil && opts.Preview == "" {
		time.Sleep(400 * time.Millisecond) // let the last action settle on screen
		s.mark(edit.MarkEnd, len(ch.Browser), "", "")
		if !s.stillTaken {
			_ = s.still(filepath.Join(dir, "still.png"))
		}
		time.Sleep(200 * time.Millisecond)
	}
	stop()
	if runErr != nil {
		return res, runErr
	}
	if opts.Preview != "" {
		if !s.stillTaken {
			return res, s.still(opts.Preview)
		}
		return res, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.frames) == 0 {
		return res, derr.New(derr.Internal, "the browser produced no frames").WithChapter(ch.ID).
			WithHint("Check that Chrome runs headless on this machine (`demoreel doctor`).")
	}
	res.Frames = s.frames
	res.Marks = s.marks
	res.FinalURL = redact(s.page.MustInfo().URL)
	res.ScreenshotAt = s.screenshotAt
	res.Start, res.End = window(s.marks, ch)
	return res, nil
}

// window picks the clip: from the end of the first goto (the page has loaded) to just after the end mark.
func window(marks []edit.Mark, ch *spec.Chapter) (float64, float64) {
	start, end := 0.0, 0.0
	for _, m := range marks {
		switch {
		case start == 0 && m.Label == edit.MarkStepEnd && m.Step != nil && *m.Step == 0 && ch.Browser[0].Kind == spec.StepGoto:
			start = m.T
		case start == 0 && m.Label == edit.MarkStepStart && (ch.Browser[0].Kind != spec.StepGoto):
			start = m.T - 0.3
		case m.Label == edit.MarkEnd:
			end = m.T + 0.3
		}
	}
	return start, end
}

func (s *session) setup() error {
	p := s.page
	if _, err := p.EvalOnNewDocument(injectJS); err != nil {
		return fmt.Errorf("inject helpers: %w", err)
	}
	b := s.s.Browser
	_ = proto.EmulationSetEmulatedMedia{Features: []*proto.EmulationMediaFeature{{Name: "prefers-color-scheme", Value: b.ColorScheme}}}.Call(p)
	if b.Locale != "" {
		_ = proto.EmulationSetLocaleOverride{Locale: b.Locale}.Call(p)
	}
	if b.Timezone != "" {
		if err := (proto.EmulationSetTimezoneOverride{TimezoneID: b.Timezone}).Call(p); err != nil {
			return derr.New(derr.SpecInvalidField, "unknown timezone %q", b.Timezone).WithPath("browser.timezone").
				WithHint("Use an IANA name like Europe/London.")
		}
	}
	if s.s.Auth != nil && s.s.Auth.StorageState != "" {
		st, err := LoadStorageState(s.s.Resolve(s.s.Auth.StorageState))
		if err != nil {
			return derr.New(derr.SpecFileMissing, "can't use storage state: %v", err).WithPath("auth.storageState")
		}
		if err := st.Apply(p); err != nil {
			return err
		}
	}
	return nil
}

func (s *session) screencast() (func(), error) {
	w, h := s.s.Width(), s.s.Height()
	q, every := 90, 1
	ctx, cancel := context.WithCancel(s.ctx)
	p := s.page.Context(ctx)
	var wg sync.WaitGroup
	wait := p.EachEvent(func(e *proto.PageScreencastFrame) {
		t := now()
		if e.Metadata != nil && e.Metadata.Timestamp > 0 {
			t = float64(e.Metadata.Timestamp)
		}
		s.mu.Lock()
		s.nFrame++
		name := fmt.Sprintf("frames/%06d.jpg", s.nFrame)
		s.mu.Unlock()
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = proto.PageScreencastFrameAck{SessionID: e.SessionID}.Call(s.page)
		}()
		if err := os.WriteFile(filepath.Join(s.dir, name), e.Data, 0o600); err == nil {
			s.mu.Lock()
			s.frames = append(s.frames, edit.Frame{T: t, Path: name})
			s.mu.Unlock()
		}
	})
	done := make(chan struct{})
	go func() { wait(); close(done) }()
	if err := (proto.PageStartScreencast{Format: proto.PageStartScreencastFormatJpeg, Quality: &q, MaxWidth: &w,
		MaxHeight: &h, EveryNthFrame: &every}).Call(s.page); err != nil {
		cancel()
		return nil, fmt.Errorf("start screencast: %w", err)
	}
	return func() {
		_ = proto.PageStopScreencast{}.Call(s.page)
		time.Sleep(150 * time.Millisecond)
		cancel()
		<-done
		wg.Wait()
		s.mu.Lock()
		sortFrames(s.frames)
		s.mu.Unlock()
	}, nil
}

func sortFrames(f []edit.Frame) {
	for i := 1; i < len(f); i++ { // nearly sorted already
		for j := i; j > 0 && f[j].T < f[j-1].T; j-- {
			f[j], f[j-1] = f[j-1], f[j]
		}
	}
}

func (s *session) run() error {
	for i := range s.ch.Browser {
		st := &s.ch.Browser[i]
		if err := s.ctx.Err(); err != nil {
			return fmt.Errorf("recording cancelled: %w", err)
		}
		s.mark(edit.MarkStepStart, i, st.Kind, "")
		err := s.step(i, st)
		s.mark(edit.MarkStepEnd, i, st.Kind, "")
		if err != nil {
			return s.fail(i, st, err)
		}
		if s.opts.Preview != "" && (st.Kind == spec.StepWaitFor || s.stillTaken) {
			return nil
		}
	}
	return nil
}

func (s *session) fail(i int, st *spec.Step, err error) error {
	var de *derr.Error
	if !errors.As(err, &de) {
		de = derr.New(derr.StepNotFound, "%v", err)
	}
	_ = de.WithChapter(s.ch.ID).WithStep(i)
	ci := chapterIndex(s.s, s.ch)
	de.Path = fmt.Sprintf("chapters[%d].browser[%d].%s", ci, i, st.Kind)
	de.ChapterIndex = &ci
	if s.opts.ErrorDir != "" {
		if os.MkdirAll(s.opts.ErrorDir, 0o750) == nil {
			p := filepath.Join(s.opts.ErrorDir, fmt.Sprintf("%s-step%d.png", s.ch.ID, i))
			if png, err := chrome.PNG(s.page.Timeout(5 * time.Second)); err == nil && os.WriteFile(p, png, 0o600) == nil {
				de.File = p
			}
		}
	}
	return de
}

func chapterIndex(sp *spec.Spec, ch *spec.Chapter) int {
	for i := range sp.Chapters {
		if &sp.Chapters[i] == ch {
			return i
		}
	}
	return 0
}

func (s *session) step(i int, st *spec.Step) error {
	switch st.Kind {
	case spec.StepGoto:
		return s.gotoURL(i, st)
	case spec.StepWaitFor:
		return s.waitFor(i, st)
	case spec.StepClick, spec.StepHover:
		el, err := s.find(i, st.Target, s.timeout)
		if err != nil {
			return err
		}
		return s.pointAt(el, st.Kind == spec.StepClick, st.Button)
	case spec.StepType:
		return s.typeText(i, st)
	case spec.StepPress:
		if st.Target != nil && !st.Target.IsZero() {
			el, err := s.find(i, st.Target, s.timeout)
			if err != nil {
				return err
			}
			if err := s.pointAt(el, true, ""); err != nil {
				return err
			}
		}
		mods, key, err := ParseKeys(st.Key)
		if err != nil {
			return derr.New(derr.SpecInvalidField, "%v", err).WithHint("Examples: Enter, Escape, Control+K, Shift+Tab.")
		}
		if err := s.page.KeyActions().Press(mods...).Type(key).Do(); err != nil {
			return fmt.Errorf("press %s: %w", st.Key, err)
		}
		s.sleep(0.35)
		return nil
	case spec.StepScroll:
		return s.scroll(i, st)
	case spec.StepPause:
		s.sleep(st.Seconds)
		return nil
	case spec.StepScreenshot:
		out := filepath.Join(s.dir, "still.png")
		if s.opts.Preview != "" {
			out = s.opts.Preview
		}
		s.screenshotAt = s.mark(edit.MarkScreenshot, i, "", st.Name)
		return s.still(out)
	case spec.StepHighlight:
		el, err := s.find(i, st.Target, s.timeout)
		if err != nil {
			return err
		}
		return s.highlight(el, max(st.Seconds, 0.1))
	case spec.StepMark:
		s.mark(edit.MarkNamed, i, "", st.Name)
		return nil
	}
	return derr.New(derr.SpecInvalidField, "unknown step %q", st.Kind)
}

func (s *session) sleep(sec float64) {
	t := time.NewTimer(time.Duration(sec * float64(time.Second)))
	defer t.Stop()
	select {
	case <-t.C:
	case <-s.ctx.Done():
	}
}

func (s *session) resolveURL(u string) string {
	if strings.Contains(u, "://") || s.s.Browser.BaseURL == "" {
		return u
	}
	base, err := url.Parse(s.s.Browser.BaseURL)
	if err != nil {
		return u
	}
	ref, err := url.Parse(u)
	if err != nil {
		return u
	}
	return base.ResolveReference(ref).String()
}

func (s *session) gotoURL(i int, st *spec.Step) error {
	u := s.resolveURL(st.URL)
	s.lastGoto = u
	first := i == 0
	if !first {
		s.mark(edit.MarkWaitStart, i, st.Kind, "") // page loads are waits: compressed in the cut
		defer s.mark(edit.MarkWaitEnd, i, st.Kind, "")
	}
	p := s.page.Timeout(s.timeout)
	var waitIdle func()
	switch st.WaitUntil {
	case "networkidle":
		waitIdle = p.WaitRequestIdle(500*time.Millisecond, nil, nil, nil)
	case "domcontentloaded":
		waitIdle = p.WaitNavigation(proto.PageLifecycleEventNameDOMContentLoaded)
	}
	if err := p.Navigate(u); err != nil {
		return derr.New(derr.StepNavigation, "can't open %s: %v", redact(u), err).
			WithHint("Check the URL and that the site is reachable from this machine.")
	}
	if waitIdle != nil {
		waitIdle()
	} else if err := p.WaitLoad(); err != nil {
		return derr.New(derr.StepTimeout, "%s did not finish loading within %.0f s", redact(u), s.timeout.Seconds()).
			WithHint("Raise browser.stepTimeout, or use `goto: {url: …, waitUntil: domcontentloaded}`.")
	}
	if s.cursorShown {
		_, _ = s.page.Eval(`(x, y) => window.__demoreelCursor && window.__demoreelCursor.place(x, y)`, s.cx, s.cy)
	}
	s.sleep(0.25)
	return nil
}

func targetMap(t *spec.Target) map[string]any {
	return map[string]any{"testId": t.TestID, "role": t.Role, "name": t.Name, "text": t.Text, "label": t.Label,
		"selector": t.Selector, "exact": t.Exact, "nth": t.Nth}
}

// describe renders a target for messages.
func describe(t *spec.Target) string {
	switch {
	case t.TestID != "":
		return fmt.Sprintf("testId %q", t.TestID)
	case t.Role != "" && t.Name != "":
		return fmt.Sprintf("%s %q", t.Role, t.Name)
	case t.Role != "":
		return "a " + t.Role
	case t.Text != "":
		return fmt.Sprintf("text %q", t.Text)
	case t.Label != "":
		return fmt.Sprintf("label %q", t.Label)
	}
	return fmt.Sprintf("selector %q", t.Selector)
}

// framePage resolves the page (main or iframe) a target lives in, and the iframe element when there is one.
func (s *session) framePage(t *spec.Target) (*rod.Page, *rod.Element, error) {
	if t.Frame == "" {
		return s.page, nil, nil
	}
	sel := t.Frame
	if !strings.ContainsAny(sel, "[#.:> ") {
		sel = fmt.Sprintf(`iframe[data-testid=%q], iframe[name=%q], iframe#%s`, t.Frame, t.Frame, t.Frame)
	}
	// Elements doesn't wait; the caller polls. (Element.Frame copies the page the element came from, so the page
	// must not carry a short timeout.)
	els, err := s.page.Elements(sel)
	if err != nil || len(els) == 0 {
		return nil, nil, fmt.Errorf("no iframe %q yet", t.Frame)
	}
	el := els.First()
	fp, err := el.Frame()
	if err != nil {
		return nil, nil, fmt.Errorf("open frame %q: %w", t.Frame, err)
	}
	return fp, el, nil
}

// target is a found element and, for elements inside an iframe, the iframe element.
type target struct {
	el    *rod.Element
	frame *rod.Element
}

// lookup finds a visible element once (nil when absent).
func (s *session) lookup(t *spec.Target) (*target, error) {
	fp, frame, err := s.framePage(t)
	if err != nil {
		return nil, nil //nolint:nilerr // the frame may not exist yet; keep polling
	}
	obj, err := fp.Context(s.ctx).Evaluate(rod.Eval(`(s) => window.__demoreelFind ? window.__demoreelFind(s) : null`,
		targetMap(t)).ByObject())
	if err != nil || obj == nil || obj.ObjectID == "" {
		return nil, nil //nolint:nilerr // not found yet
	}
	el, err := fp.ElementFromObject(obj)
	if err != nil {
		return nil, nil //nolint:nilerr // detached between calls
	}
	return &target{el: el, frame: frame}, nil
}

// find waits up to timeout for a visible target. Any time spent waiting is marked as a wait.
func (s *session) find(i int, t *spec.Target, timeout time.Duration) (*target, error) {
	deadline := time.Now().Add(timeout)
	waiting := false
	for {
		el, err := s.lookup(t)
		if err != nil {
			return nil, err
		}
		if el != nil {
			if waiting {
				s.mark(edit.MarkWaitEnd, i, "", "")
			}
			return el, nil
		}
		if !waiting {
			s.mark(edit.MarkWaitStart, i, "", "")
			waiting = true
		}
		if time.Now().After(deadline) {
			s.mark(edit.MarkWaitEnd, i, "", "")
			return nil, s.notFound(t, timeout)
		}
		if s.ctx.Err() != nil {
			return nil, fmt.Errorf("find: %w", s.ctx.Err())
		}
		s.sleep(0.1)
	}
}

var loginPath = regexp.MustCompile(`(?i)(log-?in|sign-?in|auth|sso|oauth)`)

func (s *session) notFound(t *spec.Target, timeout time.Duration) error {
	e := derr.New(derr.StepTimeout, "no visible element with %s after %.0f s", describe(t), timeout.Seconds())
	cur := ""
	if info, err := s.page.Info(); err == nil {
		cur = info.URL
	}
	switch {
	case cur != "" && loginPath.MatchString(cur) && !loginPath.MatchString(s.lastGoto):
		e.WithHint("The page went to a sign-in screen (%s). The saved session may have expired: ask the user to run "+
			"`demoreel auth export --url <app url> --out %s` again.", redact(cur), authPath(s.s))
	case t.Selector != "":
		e.WithHint("Check the selector against the page, or use testId / role + name instead.")
	default:
		e.WithHint("Check the spelling, that the element is visible (not hidden or off-screen), or raise `timeout:` on a waitFor.")
	}
	return e
}

func authPath(sp *spec.Spec) string {
	if sp.Auth != nil && sp.Auth.StorageState != "" {
		return sp.Auth.StorageState
	}
	return "state.json"
}

func (s *session) waitFor(i int, st *spec.Step) error {
	timeout := s.timeout
	if st.Timeout > 0 {
		timeout = time.Duration(st.Timeout * float64(time.Second))
	}
	s.mark(edit.MarkWaitStart, i, st.Kind, "")
	defer s.mark(edit.MarkWaitEnd, i, st.Kind, "")
	deadline := time.Now().Add(timeout)
	for {
		el, err := s.lookup(st.Target)
		if err != nil {
			return err
		}
		if (st.State == "hidden") == (el == nil) {
			s.sleep(0.2)
			return nil
		}
		if time.Now().After(deadline) {
			if st.State == "hidden" {
				return derr.New(derr.StepTimeout, "%s is still visible after %.0f s", describe(st.Target), timeout.Seconds())
			}
			return s.notFound(st.Target, timeout)
		}
		if s.ctx.Err() != nil {
			return fmt.Errorf("wait: %w", s.ctx.Err())
		}
		s.sleep(0.1)
	}
}

// center returns the element's centre in top-page viewport coordinates, scrolling it into view smoothly when
// it is off screen. Elements inside an iframe are offset by the iframe's position (and border).
func (s *session) center(tg *target) (float64, float64, *proto.DOMRect, error) {
	r, err := s.rect(tg)
	if err != nil {
		return 0, 0, nil, err
	}
	vw, vh := float64(s.s.Width()), float64(s.s.Height())
	if r.Y < 0 || r.X < 0 || r.Y+r.Height > vh || r.X+r.Width > vw {
		_, _ = tg.el.Eval(`function () { this.scrollIntoView({ behavior: "smooth", block: "center" }); }`)
		s.sleep(0.8)
		if r, err = s.rect(tg); err != nil {
			return 0, 0, nil, err
		}
	}
	return r.X + r.Width/2, r.Y + r.Height/2, r, nil
}

const rectJS = `function () { const r = this.getBoundingClientRect();
	return { x: r.left, y: r.top, w: r.width, h: r.height, bl: this.clientLeft, bt: this.clientTop }; }`

// rect measures an element in top-page viewport coordinates.
func (s *session) rect(tg *target) (*proto.DOMRect, error) {
	box := func(e *rod.Element) (x, y, w, h, bl, bt float64, err error) {
		res, err := e.Eval(rectJS)
		if err != nil {
			return 0, 0, 0, 0, 0, 0, fmt.Errorf("measure element: %w", err)
		}
		v := res.Value
		return v.Get("x").Num(), v.Get("y").Num(), v.Get("w").Num(), v.Get("h").Num(), v.Get("bl").Num(), v.Get("bt").Num(), nil
	}
	x, y, w, h, _, _, err := box(tg.el)
	if err != nil {
		return nil, err
	}
	if w < 1 || h < 1 {
		return nil, derr.New(derr.StepNotFound, "the element has no size on screen")
	}
	if tg.frame != nil {
		fx, fy, _, _, bl, bt, err := box(tg.frame)
		if err != nil {
			return nil, err
		}
		x, y = x+fx+bl, y+fy+bt
	}
	return &proto.DOMRect{X: x, Y: y, Width: w, Height: h}, nil
}

// pointAt moves the cursor to the element (animated) and clicks or hovers it.
func (s *session) pointAt(tg *target, click bool, button string) error {
	x, y, _, err := s.center(tg)
	if err != nil {
		return err
	}
	if *s.s.Browser.Cursor {
		dist := math.Hypot(x-s.cx, y-s.cy)
		ms := min(max(dist/1.6, 250), 700)
		if !s.cursorShown {
			ms = 450
			_, _ = s.page.Eval(`(x, y) => window.__demoreelCursor.place(x, y)`, x-160, y+90)
			s.sleep(0.05)
		}
		if _, err := s.page.Eval(`(x, y, ms) => window.__demoreelCursor.moveTo(x, y, ms)`, x, y, ms); err == nil {
			s.cursorShown = true
			s.sleep(ms/1000 + 0.06)
		}
	}
	// The page may have shifted while the cursor was moving (late content pushing things around): re-measure and
	// follow the element before acting.
	for range 3 {
		r, err := s.rect(tg)
		if err != nil {
			return err
		}
		nx, ny := r.X+r.Width/2, r.Y+r.Height/2
		if math.Hypot(nx-x, ny-y) < 2 {
			break
		}
		x, y = nx, ny
		if *s.s.Browser.Cursor {
			_, _ = s.page.Eval(`(x, y, ms) => window.__demoreelCursor.moveTo(x, y, ms)`, x, y, 220)
			s.sleep(0.26)
		}
	}
	if err := s.page.Mouse.MoveTo(proto.Point{X: x, Y: y}); err != nil {
		return fmt.Errorf("move mouse: %w", err)
	}
	s.cx, s.cy = x, y
	if !click {
		s.sleep(0.4)
		return nil
	}
	if *s.s.Browser.Cursor {
		_, _ = s.page.Eval(`(x, y, c) => window.__demoreelCursor.ripple(x, y, c)`, x, y, s.accent)
	}
	btn := proto.InputMouseButtonLeft
	if button == "right" {
		btn = proto.InputMouseButtonRight
	}
	if err := s.page.Mouse.Click(btn, 1); err != nil {
		return fmt.Errorf("click: %w", err)
	}
	s.sleep(0.35)
	return nil
}

func (s *session) typeText(i int, st *spec.Step) error {
	tg, err := s.find(i, st.Target, s.timeout)
	if err != nil {
		return err
	}
	if err := s.pointAt(tg, true, ""); err != nil {
		return err
	}
	if st.Clear {
		_ = tg.el.SelectAllText()
		_ = s.page.Keyboard.Type(input.Backspace)
	}
	text := st.Text
	if st.TextFromEnv != "" {
		text = os.Getenv(st.TextFromEnv)
		if text == "" {
			return derr.New(derr.SpecInvalidField, "environment variable %s is empty", st.TextFromEnv).
				WithHint("Export %s before building.", st.TextFromEnv)
		}
	}
	for _, r := range text {
		if r == '\n' {
			_ = s.page.Keyboard.Type(input.Enter)
		} else if err := s.page.InsertText(string(r)); err != nil {
			return fmt.Errorf("type: %w", err)
		}
		s.sleep(0.035 + s.rng.Float64()*0.025)
	}
	s.sleep(0.25)
	if st.Submit {
		if err := s.page.Keyboard.Type(input.Enter); err != nil {
			return fmt.Errorf("submit: %w", err)
		}
		s.sleep(0.3)
	}
	return nil
}

func (s *session) scroll(i int, st *spec.Step) error {
	if st.To != nil && !st.To.IsZero() {
		tg, err := s.find(i, st.To, s.timeout)
		if err != nil {
			return err
		}
		if _, err := tg.el.Eval(`function () { this.scrollIntoView({ behavior: "smooth", block: "center" }); }`); err != nil {
			return fmt.Errorf("scroll: %w", err)
		}
	} else if _, err := s.page.Eval(`(by) => window.__demoreelScroller().scrollBy({ top: by, behavior: "smooth" })`, st.By); err != nil {
		return fmt.Errorf("scroll: %w", err)
	}
	s.sleep(0.8)
	return nil
}

func (s *session) highlight(tg *target, seconds float64) error {
	_, _, r, err := s.center(tg)
	if err != nil {
		return err
	}
	ms := seconds * 1000
	if _, err := s.page.Eval(`(x, y, w, h, c, ms) => window.__demoreelCursor.highlight(x, y, w, h, c, ms)`,
		r.X, r.Y, r.Width, r.Height, s.accent, ms); err != nil {
		return fmt.Errorf("highlight: %w", err)
	}
	s.sleep(seconds + 0.1)
	return nil
}

func (s *session) still(out string) error {
	png, err := chrome.PNG(s.page.Timeout(10 * time.Second))
	if err != nil {
		return err
	}
	if err := os.WriteFile(out, png, 0o600); err != nil {
		return fmt.Errorf("write screenshot: %w", err)
	}
	s.stillTaken = true
	return nil
}

// redact drops query strings and fragments (they may hold tokens) from URLs that end up in messages or caches.
func redact(u string) string {
	p, err := url.Parse(u)
	if err != nil {
		return u
	}
	if p.RawQuery != "" {
		p.RawQuery = "…"
	}
	p.Fragment = ""
	p.User = nil
	return p.String()
}
