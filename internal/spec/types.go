// Package spec defines the demoreel spec (demo.yaml / demo.json), loads it with precise error locations and
// validates it. See docs/BS.md §2.
package spec

// Spec is a whole demo.
type Spec struct {
	SchemaVersion int               `yaml:"schemaVersion" json:"schemaVersion,omitempty" jsonschema:"enum=1"`
	Title         string            `yaml:"title" json:"title" jsonschema:"minLength=1,maxLength=120"`
	Description   string            `yaml:"description" json:"description,omitempty" jsonschema:"maxLength=500"`
	Voice         Voice             `yaml:"voice" json:"voice,omitempty"`
	Size          []int             `yaml:"size" json:"size,omitempty" jsonschema:"minItems=2,maxItems=2"`
	FPS           int               `yaml:"fps" json:"fps,omitempty" jsonschema:"enum=24,enum=25,enum=30,enum=60"`
	Theme         Theme             `yaml:"theme" json:"theme,omitempty"`
	Pronounce     map[string]string `yaml:"pronounce" json:"pronounce,omitempty"`
	Auth          *Auth             `yaml:"auth" json:"auth,omitempty"`
	Browser       BrowserDefaults   `yaml:"browser" json:"browser,omitempty"`
	Timing        Timing            `yaml:"timing" json:"timing,omitempty"`
	Output        Output            `yaml:"output" json:"output,omitempty"`
	Chapters      []Chapter         `yaml:"chapters" json:"chapters" jsonschema:"minItems=1,maxItems=200"`

	// Dir is the folder the spec was loaded from; relative paths resolve against it.
	Dir string `yaml:"-" json:"-"`
	// File is the spec file path.
	File string `yaml:"-" json:"-"`
}

// Voice selects and tunes the narration voice. In YAML it may also be a string: "kokoro:af_heart".
type Voice struct {
	Provider     string  `yaml:"provider" json:"provider,omitempty" jsonschema:"enum=kokoro,enum=piper,enum=elevenlabs"`
	Name         string  `yaml:"name" json:"name,omitempty"`
	Speed        float64 `yaml:"speed" json:"speed,omitempty" jsonschema:"minimum=0.5,maximum=2"`
	SentenceGap  float64 `yaml:"sentenceGap" json:"sentenceGap,omitempty"`
	ParagraphGap float64 `yaml:"paragraphGap" json:"paragraphGap,omitempty"`
	Loudness     float64 `yaml:"loudness" json:"loudness,omitempty"`
	Model        string  `yaml:"model" json:"model,omitempty"`
	Stability    float64 `yaml:"stability" json:"stability,omitempty"`
	Style        float64 `yaml:"style" json:"style,omitempty"`
}

// Theme sets colours and font for slides, cards, the player and the deck.
type Theme struct {
	Accent string            `yaml:"accent" json:"accent,omitempty" jsonschema:"pattern=^#[0-9a-fA-F]{6}$"`
	Font   string            `yaml:"font" json:"font,omitempty"`
	Mode   string            `yaml:"mode" json:"mode,omitempty" jsonschema:"enum=light,enum=dark"`
	Tokens map[string]string `yaml:"tokens" json:"tokens,omitempty"`
}

// Auth points at a signed-in browser session. By design there is no field for passwords.
type Auth struct {
	StorageState string `yaml:"storageState" json:"storageState"`
}

// BrowserDefaults apply to every browser chapter.
type BrowserDefaults struct {
	BaseURL     string  `yaml:"baseUrl" json:"baseUrl,omitempty"`
	ColorScheme string  `yaml:"colorScheme" json:"colorScheme,omitempty" jsonschema:"enum=light,enum=dark"`
	Locale      string  `yaml:"locale" json:"locale,omitempty"`
	Timezone    string  `yaml:"timezone" json:"timezone,omitempty"`
	StepTimeout float64 `yaml:"stepTimeout" json:"stepTimeout,omitempty"`
	Cursor      *bool   `yaml:"cursor" json:"cursor,omitempty"`
}

// Timing holds the editing constants (docs/TRD.md §7.1).
type Timing struct {
	NarrationDelay float64 `yaml:"narrationDelay" json:"narrationDelay,omitempty"`
	Tail           float64 `yaml:"tail" json:"tail,omitempty"`
	CardSeconds    float64 `yaml:"cardSeconds" json:"cardSeconds,omitempty"`
	MaxWaitShown   float64 `yaml:"maxWaitShown" json:"maxWaitShown,omitempty"`
	SpeedupTrigger float64 `yaml:"speedupTrigger" json:"speedupTrigger,omitempty"`
	SpeedupTarget  float64 `yaml:"speedupTarget" json:"speedupTarget,omitempty"`
	MaxSpeedup     float64 `yaml:"maxSpeedup" json:"maxSpeedup,omitempty"`
}

// Output names the output folder and file base name.
type Output struct {
	Dir  string `yaml:"dir" json:"dir,omitempty"`
	Name string `yaml:"name" json:"name,omitempty"`
}

// Chapter is one section of the demo: narration plus exactly one of Slide or Browser.
type Chapter struct {
	ID        string       `yaml:"id" json:"id" jsonschema:"pattern=^[a-z0-9][a-z0-9-]{0\\,40}$"`
	Title     string       `yaml:"title" json:"title" jsonschema:"minLength=1,maxLength=80"`
	Narration string       `yaml:"narration" json:"narration,omitempty" jsonschema:"maxLength=4000"`
	Duration  float64      `yaml:"duration" json:"duration,omitempty"`
	Card      *Card        `yaml:"card" json:"card,omitempty"`
	Slide     *Slide       `yaml:"slide" json:"slide,omitempty"`
	Browser   []Step       `yaml:"browser" json:"browser,omitempty"`
	PPTX      *ChapterPPTX `yaml:"pptx" json:"pptx,omitempty"`
}

// Kind is "slide" or "browser".
func (c *Chapter) Kind() string {
	if c.Browser != nil {
		return KindBrowser
	}
	return KindSlide
}

// Chapter kinds.
const (
	KindSlide   = "slide"
	KindBrowser = "browser"
)

// Card is an optional title card shown before the chapter.
type Card struct {
	Title    string `yaml:"title" json:"title,omitempty"`
	Subtitle string `yaml:"subtitle" json:"subtitle,omitempty"`
}

// ChapterPPTX tunes the deck slide for a chapter.
type ChapterPPTX struct {
	Skip bool `yaml:"skip" json:"skip,omitempty"`
}

// Layouts.
const (
	LayoutTitle   = "title"
	LayoutBullets = "bullets"
	LayoutCards   = "cards"
	LayoutSteps   = "steps"
	LayoutStats   = "stats"
	LayoutCode    = "code"
	LayoutDiagram = "diagram"
	LayoutImage   = "image"
	LayoutHTML    = "html"
)

// Layouts lists every layout name in catalogue order.
var Layouts = []string{LayoutTitle, LayoutBullets, LayoutCards, LayoutSteps, LayoutStats, LayoutCode,
	LayoutDiagram, LayoutImage, LayoutHTML}

// Slide is a slide chapter's visual. Fields not used by the chosen layout are rejected by validation.
type Slide struct {
	Layout     string `yaml:"layout" json:"layout" jsonschema:"enum=title,enum=bullets,enum=cards,enum=steps,enum=stats,enum=code,enum=diagram,enum=image,enum=html"`
	Kicker     string `yaml:"kicker" json:"kicker,omitempty"`
	Heading    string `yaml:"heading" json:"heading,omitempty"`
	Foot       string `yaml:"foot" json:"foot,omitempty"`
	Background string `yaml:"background" json:"background,omitempty"`

	// title
	Subtitle string   `yaml:"subtitle" json:"subtitle,omitempty"`
	Tags     []string `yaml:"tags" json:"tags,omitempty"`
	Motif    string   `yaml:"motif" json:"motif,omitempty" jsonschema:"enum=bars,enum=none"`
	// bullets
	Bullets []Bullet `yaml:"bullets" json:"bullets,omitempty"`
	Aside   *Aside   `yaml:"aside" json:"aside,omitempty"`
	// cards
	Cards []CardItem `yaml:"cards" json:"cards,omitempty"`
	// steps
	Steps []StepItem `yaml:"steps" json:"steps,omitempty"`
	// stats
	Stats []Stat `yaml:"stats" json:"stats,omitempty"`
	// code
	Code      string          `yaml:"code" json:"code,omitempty"`
	Language  string          `yaml:"language" json:"language,omitempty"`
	Highlight []CodeHighlight `yaml:"highlight" json:"highlight,omitempty"`
	// diagram
	Nodes     []Node `yaml:"nodes" json:"nodes,omitempty"`
	Edges     []Edge `yaml:"edges" json:"edges,omitempty"`
	Direction string `yaml:"direction" json:"direction,omitempty" jsonschema:"enum=LR,enum=TB"`
	// image
	Src     string `yaml:"src" json:"src,omitempty"`
	Caption string `yaml:"caption" json:"caption,omitempty"`
	Fit     string `yaml:"fit" json:"fit,omitempty" jsonschema:"enum=contain,enum=cover"`
	// html
	HTML string `yaml:"html" json:"html,omitempty"`
	CSS  string `yaml:"css" json:"css,omitempty"`
}

// At pins when an item appears: a fraction of the narration (0–1) or the start of a sentence (1-based).
// In YAML: `at: 0.4` or `at: { sentence: 2 }`.
type At struct {
	Fraction *float64 `yaml:"-" json:"-"`
	Sentence *int     `yaml:"sentence" json:"sentence,omitempty"`
}

// IsSet reports whether the item is pinned.
func (a *At) IsSet() bool { return a != nil && (a.Fraction != nil || a.Sentence != nil) }

// Reveal is common to every revealable item.
type Reveal struct {
	At    *At    `yaml:"at" json:"at,omitempty"`
	Style string `yaml:"style" json:"style,omitempty" jsonschema:"enum=rise,enum=pop"`
}

// Bullet is a bullet line. In YAML it may be a plain string.
type Bullet struct {
	Text   string `yaml:"text" json:"text"`
	Reveal `yaml:",inline"`
}

// Aside is the right-hand column of a bullets slide.
type Aside struct {
	Image string `yaml:"image" json:"image,omitempty"`
	Text  string `yaml:"text" json:"text,omitempty"`
}

// CardItem is one card of a cards slide.
type CardItem struct {
	Tag    string `yaml:"tag" json:"tag,omitempty"`
	Title  string `yaml:"title" json:"title"`
	Body   string `yaml:"body" json:"body,omitempty"`
	Then   string `yaml:"then" json:"then,omitempty"`
	Color  string `yaml:"color" json:"color,omitempty" jsonschema:"enum=c1,enum=c2,enum=c3,enum=c4"`
	Reveal `yaml:",inline"`
}

// StepItem is one step of a steps slide.
type StepItem struct {
	Title  string `yaml:"title" json:"title"`
	Body   string `yaml:"body" json:"body,omitempty"`
	Reveal `yaml:",inline"`
}

// Stat is one big number.
type Stat struct {
	Value  string `yaml:"value" json:"value"`
	Label  string `yaml:"label" json:"label"`
	Delta  string `yaml:"delta" json:"delta,omitempty"`
	Reveal `yaml:",inline"`
}

// CodeHighlight highlights a line range ("3-5") at a moment.
type CodeHighlight struct {
	Lines  string `yaml:"lines" json:"lines"`
	Reveal `yaml:",inline"`
}

// Node is a diagram box.
type Node struct {
	ID     string `yaml:"id" json:"id"`
	Label  string `yaml:"label" json:"label"`
	Group  string `yaml:"group" json:"group,omitempty" jsonschema:"enum=c1,enum=c2,enum=c3,enum=c4"`
	Rank   *int   `yaml:"rank" json:"rank,omitempty"`
	Reveal `yaml:",inline"`
}

// Edge is a diagram arrow.
type Edge struct {
	From  string `yaml:"from" json:"from"`
	To    string `yaml:"to" json:"to"`
	Label string `yaml:"label" json:"label,omitempty"`
	Flow  bool   `yaml:"flow" json:"flow,omitempty"`
}

// Step kinds.
const (
	StepGoto       = "goto"
	StepWaitFor    = "waitFor"
	StepClick      = "click"
	StepHover      = "hover"
	StepType       = "type"
	StepPress      = "press"
	StepScroll     = "scroll"
	StepPause      = "pause"
	StepScreenshot = "screenshot"
	StepHighlight  = "highlight"
	StepMark       = "mark"
)

// StepKinds lists every browser step kind.
var StepKinds = []string{StepGoto, StepWaitFor, StepClick, StepHover, StepType, StepPress, StepScroll, StepPause,
	StepScreenshot, StepHighlight, StepMark}

// Target finds one element on the page. Exactly one of TestID, Role, Text, Label or Selector is set.
type Target struct {
	TestID   string `yaml:"testId" json:"testId,omitempty"`
	Role     string `yaml:"role" json:"role,omitempty"`
	Name     string `yaml:"name" json:"name,omitempty"`
	Text     string `yaml:"text" json:"text,omitempty"`
	Label    string `yaml:"label" json:"label,omitempty"`
	Selector string `yaml:"selector" json:"selector,omitempty"`
	Exact    bool   `yaml:"exact" json:"exact,omitempty"`
	Frame    string `yaml:"frame" json:"frame,omitempty"`
	Nth      int    `yaml:"nth" json:"nth,omitempty"`
}

// IsZero reports whether no locator is set.
func (t *Target) IsZero() bool {
	return t == nil || (t.TestID == "" && t.Role == "" && t.Text == "" && t.Label == "" && t.Selector == "")
}

// Step is one browser action. Kind says which fields apply. In YAML a step is a single-key map: `- click: {...}`.
type Step struct {
	Kind string `yaml:"-" json:"-"`

	Target *Target `yaml:"-" json:"-"`

	URL         string  `yaml:"url" json:"url,omitempty"`                 // goto
	WaitUntil   string  `yaml:"waitUntil" json:"waitUntil,omitempty"`     // goto
	Timeout     float64 `yaml:"timeout" json:"timeout,omitempty"`         // waitFor (seconds)
	State       string  `yaml:"state" json:"state,omitempty"`             // waitFor: visible | hidden
	Button      string  `yaml:"button" json:"button,omitempty"`           // click
	Text        string  `yaml:"-" json:"-"`                               // type
	TextFromEnv string  `yaml:"textFromEnv" json:"textFromEnv,omitempty"` // type
	Submit      bool    `yaml:"submit" json:"submit,omitempty"`           // type
	Clear       bool    `yaml:"clear" json:"clear,omitempty"`             // type
	Key         string  `yaml:"key" json:"key,omitempty"`                 // press
	By          float64 `yaml:"by" json:"by,omitempty"`                   // scroll
	To          *Target `yaml:"to" json:"to,omitempty"`                   // scroll
	Seconds     float64 `yaml:"seconds" json:"seconds,omitempty"`         // pause, highlight
	Name        string  `yaml:"-" json:"-"`                               // screenshot, mark
}
