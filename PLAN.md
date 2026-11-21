# demoreel — plan

A tool that lets an AI agent (or a person) turn one spec file into a narrated demo video, a slide deck and a
shareable player page. The agent writes *what* to show and say; the tool does everything that has to be exact:
voice, timing, recording, editing, packaging.

Status: plan, not started. Drafted 2026-11-21 from building an 18-chapter product demo by hand; revised
2026-11-30 (Go instead of TypeScript, Kokoro voice instead of piper). Detailed docs are in `docs/`.

---

## 1. Goals and non-goals

**Goals**

- One spec in, four outputs out: `demo.mp4` (chapters + subtitles), `demo.vtt`, `demo.pptx`, `index.html`.
- Usable by agents without shell tricks: CLI, MCP server, and a Claude skill that teaches the spec.
- Deterministic and cached: rebuilding after editing one chapter only redoes that chapter.
- Works offline for slides and voice; needs network only for the pages it records.
- Records signed-in web apps without ever putting a password in the spec.

**Non-goals (v1)**

- A video editor UI.
- Cloud rendering or hosting.
- Avatars, lip sync, or AI-generated footage.
- Recording native desktop or mobile apps (browser only).

---

## 2. Language decision: Go (revised 2026-11-30)

| Part | Node / TypeScript | Go (chosen) |
|---|---|---|
| Recording a browser | Playwright `recordVideo` (VP8, start time unknown) | `rod` over CDP: `Page.startScreencast` frames, **each with a browser timestamp** → exact sync, sharper frames, piped to ffmpeg |
| Slide animation | Recorded in real time | Frame-stepped: pause the page's animations, seek to each frame, screenshot → deterministic |
| PowerPoint files | `pptxgenjs` | Own small OOXML writer (`text/template` + `archive/zip`): text boxes, shapes, connectors, pictures, notes. ~3 extra days |
| MCP server | official TS SDK | official Go SDK (`modelcontextprotocol/go-sdk`) |
| Serving with Range | hand-written | `http.ServeContent` does it |
| Distribution | npm, needs Node | one static binary (`CGO_ENABLED=0`) per OS via goreleaser |

Go costs a few days more (PPTX writer, screencast plumbing) and gives a single binary, exact frame timing and
deterministic slides. External tools (ffmpeg, Chrome, the voice engine) are needed either way.

**Stack**

- Go ≥ 1.24, modules, `cmd/demoreel` + `internal/...`
- `github.com/go-rod/rod` — headless Chrome (system Chrome preferred; download only on request)
- `github.com/goccy/go-yaml` — spec parsing with line/column positions
- `github.com/invopop/jsonschema` — JSON Schema from the spec structs
- `github.com/spf13/cobra` + `viper` — CLI and config/env
- `github.com/modelcontextprotocol/go-sdk` — MCP server
- `log/slog` — logs; `golang.org/x/sync/errgroup` — bounded parallelism
- `testify` — tests (table-driven, `-race`); `golangci-lint`
- External binaries, checked at startup: `ffmpeg`, `ffprobe`, Chrome/Chromium, and the voice engine
  (`sherpa-onnx-offline-tts` + a Kokoro model by default; `piper` optional)

## 2a. Voice decision: Kokoro (revised 2026-11-30)

piper's lessac voice is clear but flat. Default to **Kokoro** (82M-parameter open model, Apache-2.0), which sounds
much closer to a person and still runs offline on a CPU, several times faster than real time. It runs through
sherpa-onnx's prebuilt `sherpa-onnx-offline-tts` CLI as a child process, so the Go binary stays CGO-free.

| Provider | Quality | Offline | Use |
|---|---|---|---|
| `kokoro` (default) | natural, many voices (US/UK, female/male, e.g. `af_heart`, `am_michael`, `bf_emma`) | yes | everyday demos |
| `piper` | plain, small, very fast | yes | CI, drafts |
| `elevenlabs` (opt-in) | most human, expressive | no; API key from env | customer-facing videos |

Beyond the model, narration sounds more human when it is synthesised **sentence by sentence** with natural gaps
(about 0.35 s between sentences, 0.7 s between paragraphs, explicit `[pause 1.2]` markers), loudness-normalised
(−16 LUFS), and written conversationally (contractions, short sentences). Per-sentence synthesis also gives real
sentence timings, so subtitles follow the actual audio instead of a share-of-characters estimate.

---

## 3. What it produces

```
demo.yaml ──► demoreel build ──► out/demo.mp4     1600x900 (configurable), 30 fps, H.264 + AAC,
                                                  chapter markers, English subtitle track, faststart
                               ├─ out/demo.vtt     subtitles for the web player
                               ├─ out/demo.pptx    one slide per chapter; editable for slide chapters,
                               │                   a screenshot for browser chapters; narration as speaker notes
                               ├─ out/index.html   player with a clickable, highlighted chapter list
                               └─ out/chapters.json chapter start times
```

---

## 4. The spec

```yaml
title: Acme Reports
voice: { provider: kokoro, name: af_heart, speed: 1.0 }   # or piper / elevenlabs
size: [1600, 900]
theme: { accent: "#7c3aed", font: "Inter" }
pronounce:                          # spoken form -> written form (subtitles)
  "S Q L": SQL
  "M C P": MCP
auth:
  storageState: ./state.json        # signed-in session exported from a browser; never passwords
chapters:
  - id: why
    title: Why we built it
    narration: "Why did we build Acme Reports? Three things kept going wrong…"
    slide:
      layout: cards
      kicker: Why we built it
      heading: Three problems with spreadsheets
      cards:
        - { title: "Reports took a day", body: "…", then: "Now: a few seconds" }

  - id: new-report
    title: Make a report
    card: { subtitle: "Ask in plain words, get a chart" }   # optional title card before a live clip
    narration: "To make a report, you just say what you want…"
    browser:
      - goto: https://example.app/reports
      - waitFor: { text: "Welcome back" }          # every wait is sped up in the final cut
      - click: { testId: new-report }
      - type: { testId: report-prompt, text: "Revenue by region last quarter", submit: true }
      - waitFor: { text: "Report ready", timeout: 90 }
      - scroll: { by: 600 }
      - pause: 3
```

**Slide layouts (v1):** `title`, `bullets`, `cards`, `steps`, `stats` (big numbers), `code`, `diagram`
(boxes + arrows from a small node/edge list), `image` (screenshot + caption), `html` (raw, escape hatch).
Items reveal spread across the narration automatically; an item may pin its own `at: 0.4` (fraction of narration).

**Browser steps (v1):** `goto`, `waitFor` (text, testId, selector; optional `frame`), `click`, `hover`, `type`,
`press`, `scroll`, `pause`, `screenshot`, `highlight` (outline an element for a moment). Selectors prefer
`testId` and `role` + `name`; raw CSS is allowed but discouraged.

Validation errors name the chapter, the field and what to do, so an agent can fix the spec on its own.

---

## 5. Pipeline

Each stage writes into `.demoreel/cache/<chapter>/<hash>`; a chapter is rebuilt only when its inputs change.

1. **Validate** — parse YAML, decode strictly into the spec types and validate, check binaries and voice model exist.
2. **Narrate** — the voice provider per sentence -> WAV, joined with natural gaps and loudness-normalised;
   measure the length and sentence times. The narration length sets the chapter length.
3. **Slides** — render the layout to HTML, capture it frame by frame (animations paused and seeked) for
   `narration + tail` seconds with timed reveals; also emit a still PNG for previews and the PPTX fallback.
4. **Browser** — run the steps in a fresh headless context (storage state loaded, cursor overlay injected),
   capture CDP screencast frames with their timestamps, log `wait-start`/`wait-end` marks and step timings.
5. **Edit** — per chapter: trim lead-in, compress waits to about 2 s, speed up the whole clip a little (at most
   1.8x) when it runs far longer than its narration, freeze the last frame when shorter, prepend the title card,
   lay narration at a small offset.
6. **Join** — concat chapters, add chapter metadata, subtitle track (sentences split at commas, timed by share
   of characters), faststart.
7. **Package** — PPTX (editable text for slide chapters, a screenshot for browser chapters, narration as
   speaker notes), VTT, `chapters.json`, `index.html`.

---

## 6. Interfaces for agents

**CLI**

```
demoreel init [dir]                 # example spec + folders
demoreel validate demo.yaml
demoreel preview demo.yaml why      # PNG of one slide at its final state, to check layout
demoreel build demo.yaml [--only video|pptx|html] [--chapter ask]
demoreel serve out/                 # local server with HTTP Range support (needed to seek video)
demoreel auth export --url … --out state.json   # open a headed browser, user signs in, save storage state
```

**MCP server** (`demoreel mcp`): `validate_spec`, `preview_slide` (returns an image),
`build` (starts a job), `build_status`, `list_layouts`. Long builds run as jobs so the agent isn't blocked on a
single tool call.

**Claude skill** (`skills/demoreel/SKILL.md`): the spec format, layout catalogue, how to export auth, the
preview-fix-build loop, and narration writing tips (short sentences, spell acronyms for the voice).

---

## 7. Lessons from the hand-built demo (bake in from day one)

- **Record headless at a fixed size.** A visible browser window gets cropped when it's bigger than the screen.
- **Reuse a signed-in session via storage state.** Session storage isn't included; anything that relies on it
  (for example a preview token) must come from the URL.
- **Trust frame counts, not timers.** A recording starts at first paint, not when the page is created, and
  concurrent recordings shift the lead-in.
- **Compress waits, keep actions at real speed.** AI answers that take 20–70 s look fine at about 2 s.
- **Spell acronyms for the voice** ("S Q L") and map them back for subtitles.
- **Serve with byte-range support** or the video can't be seeked; Python's `http.server` doesn't do it.
- **Elements inside iframes** (embedded dashboards) need frame-aware waits.
- **Let the agent check preview images** before recording anything long; most layout bugs are visible there.
- **Waits must target visible elements;** a regex like `/Fresh/` matched a hidden "Refresh" label.
- **Narration should describe what is on screen.** A clip far longer than its narration means silent stretches;
  lengthen the narration or tighten the steps.

---

## 8. Repository layout

```
demoreel/
  cmd/demoreel/    main.go
  internal/
    spec/          types.go, load.go, validate.go, errors.go
    voice/         provider.go, kokoro.go, piper.go, elevenlabs.go, sentences.go, pronounce.go
    slides/        layouts/*.go + templates, render.go, reveal.go, theme.go, capture.go
    browser/       run.go, steps.go, locate.go, cursor.go, marks.go, screencast.go
    edit/          segments.go, retime.go, chapter.go, join.go, subtitles.go, ffmpeg.go
    pptx/          writer.go, shapes.go, templates/
    player/        player.go, template.html
    cache/         store.go, key.go
    build/         build.go (orchestrator), report.go, doctor.go
    jobs/          queue.go
    mcpserver/     server.go
    cli/           root.go, commands
  skills/demoreel/SKILL.md
  examples/        hello-world/, product-tour/ (records the bundled fixture app)
  testdata/
```

---

## 9. Testing

- **Unit (`go test -race`, table-driven):** spec validation messages, reveal timing, wait-compression segment maths, subtitle splitting
  and timing, pronunciation mapping, cache keys.
- **Integration:** build `examples/hello-world` (slides only, no network) and check the output's duration,
  chapter count, subtitle count and audio level with `ffprobe`.
- **Browser:** record a local fixture page with a delayed element; assert the wait is compressed and the clip
  covers the narration.
- **CI:** ffmpeg + sherpa-onnx + Kokoro (int8) + Chrome in a container; hello-world build on every push.

---

## 10. Milestones

1. **Slides-only video:** spec -> voice -> slides -> MP4 with chapters and subtitles. The core.
2. **PPTX** from the same spec (editable slides, narration as notes).
3. **Browser chapters** with storage-state auth, cursor overlay, wait compression.
4. **Player page + `serve`.**
5. **MCP server + skill.**
6. **Later:** background music with ducking, a second voice provider, element highlighting, configurable output
   sizes (vertical for social), PDF export of the deck.

---

## 11. Open questions

- ~~Default voice~~ — decided: Kokoro, with piper and ElevenLabs behind the same interface (§2a).
- ~~PPTX for browser chapters~~ — decided: still screenshot in v1; embedded clip later.
- ~~Spec format~~ — decided: YAML and JSON, same schema.
- ~~Distribution~~ — decided: single Go binary (goreleaser), plus `go install`.
- **Licence:** MIT or Apache-2.0?

---

## 12. Reference material

The logic was first worked out in a private, hand-built demo kept outside this repository. Port the *logic*
(wait compression, chapter assembly, subtitle splitting, chapter metadata, timed reveals, the player's chapter
list) — never its names, screens, narration or branding. Public examples use the fictional "Acme" app and the
bundled fixture site.
