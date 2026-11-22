# demoreel — Background Schema (BS)

| | |
|---|---|
| Status | Draft v2, 2026-11-30 — Go types |
| Scope | Every data structure demoreel reads, writes or exchanges: the spec, cache entries, recording marks and frames, chapter and build artefacts, output metadata, job records, MCP tool I/O, errors |
| Source of truth | `internal/spec/types.go` and the `types.go` of each package. This document describes them; the code wins if they differ. `demoreel schema` prints the JSON Schema generated from the structs. |

demoreel has **no database**. All state is files: the user's spec, a content-addressed cache and job records under
`.demoreel/`, and the outputs. Every file carries `schemaVersion` so later releases can migrate or invalidate it.

---

## 1. Storage map

```
<project>/
  demo.yaml                               §2   spec (user-owned)
  state.json                              §2.6 storage state (user-owned, 0600, git-ignored)
  demoreel.config.yaml       (optional)   §3   tool config
  .demoreel/
    cache/<chapterId>/<stage>-<key>/
      manifest.json                       §4
      sentence.wav | narration.wav | slide.mp4 | still.png | frames/*.jpg + frames.jsonl | marks.jsonl | chapter.mp4 | error.png
    jobs/<jobId>.json                     §8.6
  out/
    demo.mp4 · demo.vtt · demo.pptx · index.html
    chapters.json                         §6
    build-report.json                     §7
    preview/<chapterId>.png|.mp4
<user cache dir>/demoreel/voices/         Kokoro model, voices, tokens, espeak-ng data; piper models
```

## 2. Spec (`demo.yaml` / `demo.json`)

### 2.1 Top level

| Field | Type | Req | Default | Notes |
|---|---|---|---|---|
| `schemaVersion` | `1` | no | `1` | |
| `title` | string 1–120 | yes | | MP4 title, player title, deck title |
| `description` | string ≤ 500 | no | | player header |
| `voice` | string \| `Voice` | no | `kokoro:af_heart` | string form `provider:name` |
| `size` | `[w, h]` even ints, 320–3840 | no | `[1600, 900]` | |
| `fps` | 24 \| 25 \| 30 \| 60 | no | 30 | |
| `theme` | `Theme` | no | DBD §3 | |
| `pronounce` | map spoken → written | no | `{}` | |
| `auth` | `Auth` | when a browser chapter needs it | | |
| `browser` | `BrowserDefaults` | no | | |
| `timing` | `Timing` | no | TRD §7.1 | |
| `output` | `Output` | no | `{dir: out, name: demo}` | |
| `chapters` | `[]Chapter` 1–200 | yes | | |

### 2.2 Go types (abridged; full in `internal/spec/types.go`)

```go
type Spec struct {
    SchemaVersion int               `yaml:"schemaVersion" json:"schemaVersion,omitempty" jsonschema:"enum=1"`
    Title         string            `yaml:"title" json:"title" jsonschema:"minLength=1,maxLength=120"`
    Description   string            `yaml:"description" json:"description,omitempty"`
    Voice         Voice             `yaml:"voice" json:"voice,omitempty"`      // UnmarshalYAML accepts "kokoro:af_heart"
    Size          [2]int            `yaml:"size" json:"size,omitempty"`
    FPS           int               `yaml:"fps" json:"fps,omitempty" jsonschema:"enum=24,enum=25,enum=30,enum=60"`
    Theme         Theme             `yaml:"theme" json:"theme,omitempty"`
    Pronounce     map[string]string `yaml:"pronounce" json:"pronounce,omitempty"`
    Auth          *Auth             `yaml:"auth" json:"auth,omitempty"`
    Browser       BrowserDefaults   `yaml:"browser" json:"browser,omitempty"`
    Timing        Timing            `yaml:"timing" json:"timing,omitempty"`
    Output        Output            `yaml:"output" json:"output,omitempty"`
    Chapters      []Chapter         `yaml:"chapters" json:"chapters" jsonschema:"minItems=1,maxItems=200"`
}

type Voice struct {
    Provider        string  `yaml:"provider" json:"provider,omitempty" jsonschema:"enum=kokoro,enum=piper,enum=elevenlabs"` // default kokoro
    Name            string  `yaml:"name" json:"name,omitempty"`                  // kokoro: af_heart; piper: en_US-lessac-medium; elevenlabs: voice id
    Speed           float64 `yaml:"speed" json:"speed,omitempty"`                // 0.5–2.0, default 1.0
    SentenceGap     float64 `yaml:"sentenceGap" json:"sentenceGap,omitempty"`    // default 0.35 s
    ParagraphGap    float64 `yaml:"paragraphGap" json:"paragraphGap,omitempty"`  // default 0.7 s
    Loudness        float64 `yaml:"loudness" json:"loudness,omitempty"`          // LUFS, default -16
    Model           string  `yaml:"model" json:"model,omitempty"`                // explicit model path (kokoro/piper)
    Stability       float64 `yaml:"stability" json:"stability,omitempty"`        // elevenlabs only
    Style           float64 `yaml:"style" json:"style,omitempty"`                // elevenlabs only
}

type Theme struct {
    Accent string            `yaml:"accent" json:"accent,omitempty" jsonschema:"pattern=^#[0-9a-fA-F]{6}$"` // default #7c3aed
    Font   string            `yaml:"font" json:"font,omitempty"`                                         // default Inter
    Mode   string            `yaml:"mode" json:"mode,omitempty" jsonschema:"enum=light,enum=dark"`
    Tokens map[string]string `yaml:"tokens" json:"tokens,omitempty"`                                     // "--name": value
}

type Auth struct {
    StorageState string `yaml:"storageState" json:"storageState"` // path; by design there are no other auth fields
}

type BrowserDefaults struct {
    BaseURL     string  `yaml:"baseUrl" json:"baseUrl,omitempty"`
    ColorScheme string  `yaml:"colorScheme" json:"colorScheme,omitempty"` // light | dark
    Locale      string  `yaml:"locale" json:"locale,omitempty"`           // default en-US
    Timezone    string  `yaml:"timezone" json:"timezone,omitempty"`
    StepTimeout float64 `yaml:"stepTimeout" json:"stepTimeout,omitempty"` // seconds, default 30
    Cursor      *bool   `yaml:"cursor" json:"cursor,omitempty"`           // default true
}

type Timing struct {
    NarrationDelay, Tail, CardSeconds, MaxWaitShown, SpeedupTrigger, SpeedupTarget, MaxSpeedup float64
} // yaml keys camelCase; defaults in TRD §7.1

type Chapter struct {
    ID        string   `yaml:"id" json:"id" jsonschema:"pattern=^[a-z0-9][a-z0-9-]{0,40}$"`
    Title     string   `yaml:"title" json:"title" jsonschema:"minLength=1,maxLength=80"`
    Narration string   `yaml:"narration" json:"narration,omitempty" jsonschema:"maxLength=4000"`
    Duration  float64  `yaml:"duration" json:"duration,omitempty"` // required when narration is empty
    Card      *Card    `yaml:"card" json:"card,omitempty"`
    Slide     *Slide   `yaml:"slide" json:"slide,omitempty"`     // exactly one of Slide / Browser
    Browser   []Step   `yaml:"browser" json:"browser,omitempty"`
    PPTX      *ChapterPPTX `yaml:"pptx" json:"pptx,omitempty"`
}

type Card struct{ Title, Subtitle string }
```

**Narration markup:** blank line = paragraph gap; `[pause 1.2]` = silence in seconds (0.1–5); `…` = 0.25 s. The
markup is removed from subtitles and notes.

### 2.3 Slides

```go
type Slide struct {
    Layout     string `yaml:"layout"` // title|bullets|cards|steps|stats|code|diagram|image|html
    Kicker     string `yaml:"kicker"`
    Heading    string `yaml:"heading"`
    Foot       string `yaml:"foot"`
    Background string `yaml:"background"`
    Body       LayoutBody `yaml:",inline"` // decoded into the concrete layout struct by Layout
}

type At struct { // YAML: 0.4  or  { sentence: 2 }
    Fraction *float64 // 0–1 of narration
    Sentence *int     // start of the n-th sentence (1-based)
}
```

| Layout | Fields |
|---|---|
| `title` | `heading` (req), `subtitle`, `tags []string`, `motif: bars\|none` |
| `bullets` | `bullets: []{text, at}` 1–6 (a bare string is allowed), `aside: {image}\|{text}` |
| `cards` | `cards: []{tag, title, body, then, color: c1..c4, at}` 1–4 |
| `steps` | `steps: []{title, body, at}` 2–5 |
| `stats` | `stats: []{value, label, delta, at}` 1–4 (`"42%"`, `"1.8x"`; numeric part counts up) |
| `code` | `code`, `language`, `highlight: []{lines: "3-5", at}` |
| `diagram` | `nodes: []{id, label, group: c1..c4, rank}`, `edges: []{from, to, label, flow}`, `direction: LR\|TB` |
| `image` | `src` (png/jpg/webp/svg), `caption`, `fit: contain\|cover` |
| `html` | `html` (elements may carry `data-at`), `css` |

Revealable items also take `style: rise|pop`.

### 2.4 Browser steps

A step is a single-key map; `UnmarshalYAML` reads the key and decodes into the concrete step.

```go
type Target struct {
    TestID   string `yaml:"testId"`
    Role     string `yaml:"role"`
    Name     string `yaml:"name"`     // "/regex/i" allowed
    Text     string `yaml:"text"`     // "/regex/i" allowed
    Label    string `yaml:"label"`
    Selector string `yaml:"selector"` // warning SPEC_RAW_SELECTOR
    Exact    bool   `yaml:"exact"`
    Frame    string `yaml:"frame"`    // iframe selector or testId
    Nth      int    `yaml:"nth"`
} // validate: exactly one of TestID | Role | Text | Label | Selector
```

| Step | Shape | Notes |
|---|---|---|
| `goto` | string \| `{url, waitUntil: load\|domcontentloaded\|networkidle}` | relative URLs join `browser.baseUrl` |
| `waitFor` | `Target + {timeout, state: visible\|hidden}` | compressed in the cut; visible-only |
| `click` | `Target + {button, modifiers}` | cursor moves first |
| `hover` | `Target` | |
| `type` | `Target + ({text} \| {textFromEnv}) + {submit, clear}` | |
| `press` | string (`"Control+K"`) \| `{key, target}` | |
| `scroll` | `{by: px}` \| `{to: Target}` | smooth, 600 ms |
| `pause` | seconds 0–30 | real time, not compressed |
| `screenshot` | `true` \| `{name}` | marks the frame for PPTX/preview |
| `highlight` | `Target + {seconds}` | |
| `mark` | string | named mark |

### 2.5 Example

```yaml
title: Acme Reports
voice: { provider: kokoro, name: af_heart, speed: 1.0 }
theme: { accent: "#7c3aed" }
pronounce: { "S Q L": SQL, "A P I": API }
auth: { storageState: ./state.json }
browser: { baseUrl: https://example.app }
chapters:
  - id: why
    title: Why we built it
    narration: |
      Why did we build Acme Reports? Three things kept going wrong.

      Reports took a day. [pause 0.5] Numbers didn't match. And nobody trusted the charts.
    slide:
      layout: cards
      kicker: Why we built it
      heading: Three problems with spreadsheets
      cards:
        - { title: Reports took a day, then: "Now: a few seconds", at: { sentence: 3 } }
        - { title: Numbers didn't match, then: "Now: one source", at: { sentence: 4 } }
        - { title: Charts weren't trusted, then: "Now: every number links to its query" }
  - id: new-report
    title: Make a report
    card: { subtitle: Ask in plain words, get a chart }
    narration: "To make a report, you just say what you want. Here, revenue by region for last quarter."
    browser:
      - goto: /reports
      - waitFor: { text: Welcome back }
      - click: { testId: new-report }
      - type: { testId: report-prompt, text: Revenue by region last quarter, submit: true }
      - waitFor: { text: Report ready, timeout: 90 }
      - screenshot: true
      - pause: 3
```

### 2.6 Storage state

Playwright-compatible JSON (`{cookies: [...], origins: [{origin, localStorage: [{name, value}]}]}`) so files from
other tools work too. demoreel reads it only to apply it to a browser context; it never logs, hashes into cache keys
or copies it. Re-exporting doesn't force re-recording; use `--fresh`.

## 3. Tool config (`demoreel.config.yaml`, optional)

```go
type Config struct {
    SchemaVersion int
    FFmpeg, FFprobe, Chrome, SherpaTTS, Piper string // binary paths
    VoiceDir string                                  // default <UserCacheDir>/demoreel/voices
    Pools    struct{ CPU, Slides, Browser int }
    CacheDir string                                  // default <specDir>/.demoreel/cache
}
```

Env overrides: `DEMOREEL_FFMPEG`, `DEMOREEL_CHROME`, `DEMOREEL_SHERPA_TTS`, `DEMOREEL_VOICE_DIR`,
`DEMOREEL_CACHE_DIR`; secrets only from env: `ELEVENLABS_API_KEY`.

## 4. Cache entry (`manifest.json`)

```go
type Manifest struct {
    SchemaVersion int               `json:"schemaVersion"` // 1
    Stage         string            `json:"stage"`         // voice-sentence|narrate|slide-capture|slide-still|browser-record|chapter-encode
    StageVersion  int               `json:"stageVersion"`
    Key           string            `json:"key"`           // sha256 hex
    Chapter       string            `json:"chapter"`
    CreatedAt     time.Time         `json:"createdAt"`
    Inputs        json.RawMessage   `json:"inputs"`        // canonical object that was hashed (no secrets) — for debugging
    Tools         map[string]string `json:"tools"`         // {"ffmpeg":"7.1","voice":"kokoro/sherpa-1.12/<sha>","chrome":"131"}
    Files         map[string]File   `json:"files"`         // name → {path, bytes, sha256}
    Data          json.RawMessage   `json:"data"`          // per stage, below
    DurationMs    int64             `json:"durationMs"`
}
```

| Stage | `data` |
|---|---|
| `voice-sentence` | `{seconds, text, provider, voice}` |
| `narrate` | `{seconds, sampleRate, loudnessLUFS, sentences: [{index, start, end, spoken, written}], spokenText, writtenText}` |
| `slide-capture` | `{seconds, frames, uniqueFrames, reveals: [{item, t}]}` |
| `slide-still` | `{width, height}` |
| `browser-record` | `{seconds, frames, firstFrameAt, finalUrl, screenshotAt?, droppedGaps: [{from, to}]}` |
| `chapter-encode` | `{seconds, narrationAt, segments: [{from, to, speed, kind}], speedup, held, cardSeconds}` |

Key derivation (canonical JSON: sorted keys, no whitespace, shortest round-trip floats):

```
key = sha256(canonical({stage, stageVersion, chapterSpec, globals, tools, upstreamKeys}))
```

`globals`: voice-sentence → `voice` (+ the sentence text); narrate → `voice` gaps/loudness + sentence keys;
slide-* → `size, fps, theme, timing, narration sentence times`; browser-record → `size, fps, browser`;
chapter-encode → `size, fps, timing, card` + upstream keys.

## 5. Recording logs

`marks.jsonl` — one object per line; `t` is Unix seconds (float) on the same wall clock as screencast frames.

```go
type Mark struct {
    T     float64 `json:"t"`
    Label string  `json:"label"` // step-start|step-end|wait-start|wait-end|screenshot|named|end|error
    Step  *int    `json:"step,omitempty"`
    Kind  string  `json:"kind,omitempty"`
    Name  string  `json:"name,omitempty"`
}
```

`frames.jsonl` — `{"n": 412, "t": 1764500000.533}`; frame `n` is `frames/000412.jpg`, shown from `t` until the next
frame's `t`.

Invariants (checked in `marks.go`): `t` non-decreasing; `wait-start`/`wait-end` strictly paired and
non-overlapping; one `end`, last; first frame `t` ≤ first `step-start`.

## 6. `chapters.json` (output)

```go
type ChaptersFile struct {
    SchemaVersion int       `json:"schemaVersion"` // 1
    Title         string    `json:"title"`
    TotalSeconds  float64   `json:"totalSeconds"`
    Chapters      []ChapterOut `json:"chapters"`
}
type ChapterOut struct {
    ID          string  `json:"id"`
    Index       int     `json:"index"`
    Title       string  `json:"title"`
    Kind        string  `json:"kind"`        // slide | browser
    Start       float64 `json:"start"`       // 2 dp, from ffprobe of the muxed chapter
    Seconds     float64 `json:"seconds"`
    NarrationAt float64 `json:"narrationAt"` // absolute
    Still       string  `json:"still,omitempty"`
}
```

## 7. `build-report.json` (output)

```go
type Report struct {
    SchemaVersion int               `json:"schemaVersion"`
    BuildID       string            `json:"buildId"`  // ULID
    Spec, SpecHash string
    StartedAt, FinishedAt time.Time
    Status        string            `json:"status"`   // succeeded | failed | cancelled
    Tools         map[string]string `json:"tools"`
    Stages        []StageTiming     `json:"stages"`   // {stage, chapter, cached, ms}
    Totals        struct{ Seconds float64; Chapters, Cues int; Bytes int64; VoiceSeconds float64; CloudCharacters int } `json:"totals"`
    Outputs       map[string]string `json:"outputs"`  // mp4, vtt, pptx, html, chapters
    Warnings      []*derr.Error     `json:"warnings"`
    Error         *derr.Error       `json:"error,omitempty"`
}
```

`CloudCharacters` counts characters sent to a paid voice in this build (0 for offline voices, and for cached sentences).

## 8. MCP tools

Input/output types live in `internal/mcpserver/tools.go`; the SDK derives JSON Schemas from their tags.

| Tool | Input | Output |
|---|---|---|
| `validate_spec` | `{path}` or `{spec, format: yaml\|json}` | `{ok, errors[], warnings[], chapters: [{id, kind}]}` |
| `preview_slide` | `{path, chapter, state: final\|start}` | image content (PNG) + text content (absolute path) |
| `list_layouts` | `{}` | `{layouts: [{name, description, fields (JSON Schema), example, limits}]}` |
| `list_voices` | `{provider?}` | `{voices: [{provider, name, language, gender, installed}]}` |
| `build` | `{path, chapter?, only?: [video\|pptx\|html], fresh?}` | `{jobId, reused}` |
| `build_status` | `{jobId}` | job record (§8.6) |

### 8.6 Job record (`.demoreel/jobs/<jobId>.json`)

```go
type Job struct {
    SchemaVersion int               `json:"schemaVersion"`
    JobID         string            `json:"jobId"`   // ULID
    Spec          string            `json:"spec"`
    Options       BuildOptions      `json:"options"` // chapter, only, fresh
    State         string            `json:"state"`   // queued|running|succeeded|failed|cancelled|interrupted
    Stage         string            `json:"stage,omitempty"`
    Progress      struct{ Done, Total int } `json:"progress"`
    CreatedAt, UpdatedAt time.Time
    Outputs       map[string]string `json:"outputs,omitempty"`
    Warnings      []*derr.Error     `json:"warnings"`
    Error         *derr.Error       `json:"error,omitempty"`
    Report        string            `json:"report,omitempty"`
}
```

States: `queued → running → succeeded | failed | cancelled`; non-terminal at server start → `interrupted`.
Records older than 7 days are pruned at start.

## 9. Errors and warnings

```go
type Error struct {
    Code         Code   `json:"code"`
    Severity     string `json:"severity"`         // error | warning
    Message      string `json:"message"`          // what is wrong
    Hint         string `json:"hint,omitempty"`   // what to do
    Chapter      string `json:"chapter,omitempty"`
    ChapterIndex *int   `json:"chapterIndex,omitempty"`
    Path         string `json:"path,omitempty"`   // "chapters[2].browser[3].click.testId"
    Step         *int   `json:"step,omitempty"`
    Line, Column int    `json:"line,omitempty"`
    File         string `json:"file,omitempty"`   // e.g. error.png
    Err          error  `json:"-"`                // wrapped cause
}
```

| Code | Sev | When |
|---|---|---|
| `SPEC_PARSE` | error | YAML/JSON syntax |
| `SPEC_INVALID_FIELD` | error | type, range, pattern |
| `SPEC_UNKNOWN_FIELD` | error | typo'd key — hint suggests the closest |
| `SPEC_CHAPTER_KIND` | error | not exactly one of `slide`/`browser` |
| `SPEC_DUPLICATE_ID` / `SPEC_UNKNOWN_LAYOUT` / `SPEC_FILE_MISSING` | error | |
| `SPEC_RAW_SELECTOR` / `SPEC_LOOKS_LIKE_SECRET` | warning | |
| `SPEC_BAD_PAUSE` | error | `[pause x]` out of range or malformed |
| `SLIDE_TEXT_LONG` / `SLIDE_OVERFLOW` | warning / error | DBD §4 |
| `THEME_LOW_CONTRAST` | warning | DBD §3 |
| `TOOL_MISSING` / `TOOL_VERSION` | error | doctor |
| `VOICE_FAILED` / `VOICE_UNKNOWN` | error | engine exit ≠ 0; voice name not found (hint lists close names) |
| `VOICE_AUTH` / `VOICE_QUOTA` | error | cloud voice key missing/invalid; quota exceeded |
| `STEP_TIMEOUT` / `STEP_NOT_FOUND` / `STEP_NAVIGATION` | error | browser |
| `REC_FRAMES_DROPPED` | warning | screencast gap during motion |
| `EDIT_SPEEDUP_CAPPED` / `EDIT_FROZEN_LONG` | warning | TRD §7.2 |
| `FFMPEG_FAILED` | error | |
| `CANCELLED` / `INTERNAL` | error | |

## 10. Versioning rules

- Adding an optional spec field: no version bump.
- Changing a default that alters output: bump that stage's `StageVersion` (invalidates only those entries).
- Breaking spec change: `schemaVersion: 2` plus `demoreel migrate`; v1 specs keep loading.
