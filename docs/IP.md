# demoreel — Implementation Plan (IP)

| | |
|---|---|
| Status | Draft v2, 2026-11-30 — Go, Kokoro voice |
| Builds | [PRD](PRD.md) milestones M1–M5 using [TRD](TRD.md) and [BS](BS.md) |
| Method | TDD per task: failing table-driven test → minimal code → refactor. Each phase ends with its exit check green in CI. |

Estimates are focused engineering days for one developer (or agent with review). Total v1: **~30 days**
(+4 over the TypeScript plan: PPTX writer, screencast plumbing, voice assembly).

---

## 0. Order and dependencies

```mermaid
flowchart LR
  P0[P0 Scaffold] --> P1a[P1a Spec]
  P1a --> P1b[P1b Voice]
  P1a --> P1c[P1c Slides]
  P1b --> P1d[P1d Edit + Join]
  P1c --> P1d
  P1d --> P1e[P1e Cache + CLI]
  P1e --> P2[P2 PPTX writer]
  P1e --> P3[P3 Browser]
  P3 --> P4[P4 Player + Serve]
  P2 --> P4
  P4 --> P5[P5 MCP + Skill]
  P5 --> P6[P6 Examples + v1 release]
```

Pure packages (`edit/segments`, `edit/retime`, `edit/subtitles`, `slides/reveal`, `voice/sentences`,
`cache/key`, `pptx/units`) can be written first and in parallel; they are where regressions would hide.

Spikes S1–S4 (end of this file) run in the first three days, before the code that depends on them.

---

## P0 — Scaffold (1 day)

| # | Task | Output |
|---|---|---|
| 0.1 | `git init`, `go mod init`, `cmd/demoreel/main.go`, cobra root with `--log-level`, `--log-format`, `--json` | `demoreel --help` |
| 0.2 | `.golangci.yml` (errcheck, govet, staticcheck, revive, gosec, wrapcheck, contextcheck, gocyclo ≤ 10), `Makefile` (`fmt lint test test-integration build`) | |
| 0.3 | `internal/execx` (CommandContext, timeout, stderr tail, fake runner for tests) | tests with `go` itself as the child |
| 0.4 | `internal/derr` (Error, codes, `errors.As` helpers) | |
| 0.5 | `internal/build/doctor.go` + `demoreel doctor` | versions of ffmpeg/ffprobe/Chrome/sherpa-onnx/Kokoro |
| 0.6 | CI: Dockerfile (multi-stage; runtime has ffmpeg, chromium, sherpa-onnx CLI, Kokoro int8, Inter; non-root), GitHub Actions: `gofmt -l`, `golangci-lint`, `go test -race -coverprofile`, `go build` | green pipeline |
| 0.7 | `.goreleaser.yaml` (CGO off, 5 targets), `README.md` skeleton, licence (pending decision) | |

**Exit:** lint, `go test -race ./...` and build are green locally and in CI; `demoreel doctor` prints versions.

## P1 — Slides-only video (M1) (10 days)

### P1a Spec (2 days)

| # | Test first | Then |
|---|---|---|
| 1.1 | hello-world decodes; defaults applied (`voice` string form `kokoro:af_heart`) | `spec/types.go`, `defaults.go` |
| 1.2 | each spec error code (BS §9) with chapter, path, message, hint, line/col; several errors at once | `spec/validate.go`, `errors.go` |
| 1.3 | YAML and JSON give identical structs; strict mode rejects `narraton` with "did you mean narration?" | `spec/load.go` |
| 1.4 | polymorphic decode: layouts, steps, targets, `At` (number or `{sentence}`) | `UnmarshalYAML` methods |
| 1.5 | cross-field rules: duplicate ids, exactly-one-of, `at` order, files exist | |
| 1.6 | `demoreel validate` (human + `--json`, exit 0/2); `demoreel schema` validates hello-world | `cli/validate.go`, `cli/schema.go` |

### P1b Voice (3 days)

| # | Test first | Then |
|---|---|---|
| 1.7 | sentence split: abbreviations, `?`/`!`/`:`; paragraphs; `[pause 1.2]`; `…`; bad pause → `SPEC_BAD_PAUSE` | `voice/sentences.go` |
| 1.8 | pronounce: longest key first, whole words; `"A I"` doesn't touch `"MAIL"` | `voice/pronounce.go` |
| 1.9 | Kokoro provider: args built from voice (fake runner); fingerprint changes with model sha / voice / speed | `voice/kokoro.go` |
| 1.10 | integration: Kokoro speaks "Hello world." → WAV > 0.5 s (skipped if engine absent) | |
| 1.11 | piper provider (same contract tests) | `voice/piper.go` |
| 1.12 | assembly: gaps, trims, fades, loudnorm → output −16 ±1 LUFS; sentence times sum correctly | `voice/assemble.go` |
| 1.13 | `demoreel voices`, `demoreel say` | CLI |
| 1.14 | `doctor --install voice`: downloads, verifies sha256, unpacks into user cache dir (test against `httptest` server) | |

### P1c Slides (3 days)

| # | Test first | Then |
|---|---|---|
| 1.15 | reveal timing tables: n items, fraction pins, sentence pins, ties, last ≤ 0.85, monotonic | `slides/reveal.go` |
| 1.16 | theme: tokens from accent; contrast warning for `#ffff00` | `slides/theme.go` |
| 1.17 | golden HTML per layout (`title`, `bullets`, `cards`, `steps`, `stats` first); escaping | `slides/layouts/*`, `render.go` |
| 1.18 | runtime JS: `seek(t)` is deterministic (same t → same screenshot hash) | `slides/assets/runtime.js` |
| 1.19 | frame-stepped capture: frame count = ceil(len·fps); static stretches reuse frames; output length exact | `slides/capture.go` |
| 1.20 | still PNG per layout vs golden (≤ 0.1 % pixel diff); overflow → `SLIDE_OVERFLOW` | `slides/still.go` |
| 1.21 | `demoreel preview` | CLI |
| 1.22 | remaining layouts `code`, `diagram`, `image`, `html` | may slip into the P2 window |

### P1d Edit + Join (1.5 days)

| # | Test first | Then |
|---|---|---|
| 1.23 | segments: no waits, one wait, window cuts a wait, waits at edges | `edit/segments.go` |
| 1.24 | retime: trigger/target/cap, hold length, warnings with numbers | `edit/retime.go` |
| 1.25 | ffmpeg arg builders (image2pipe encode, concat with durations, audio adelay/apad/atrim) as golden arg lists | `edit/ffmpeg.go` |
| 1.26 | subtitles from sentence times; long-sentence comma split; clamp; VTT/SRT stamps | `edit/subtitles.go` |
| 1.27 | chapter encode length = target ±1 frame; narration at `narrationAt` | `edit/chapter.go` |
| 1.28 | join: chapter count, `mov_text` eng stream, faststart (`moov` before `mdat`), VTT + chapters.json agree with MP4 | `edit/join.go` |

### P1e Cache + orchestrator + CLI (0.5 + 1 days)

| # | Test first | Then |
|---|---|---|
| 1.29 | canonical JSON stable across map order; key changes only on its listed inputs | `cache/key.go` |
| 1.30 | atomic commit (cancel mid-write leaves nothing); prune | `cache/store.go` |
| 1.31 | DAG: editing one sentence re-runs only that `voice-sentence` + downstream of that chapter (stage spies) | `build/build.go`, `pools.go` |
| 1.32 | `build` with progress, `--json`, `--chapter`, `--fresh`; SIGINT → exit 130, no partial cache | `cli/build.go` |
| 1.33 | `init` writes hello-world; refuses non-empty dir | `cli/init.go`, `examples/hello-world` |
| 1.34 | `build-report.json` on success and failure | `build/report.go` |

**Exit (M1):** CI builds `examples/hello-world` with Kokoro and checks with ffprobe: duration ±1 frame of
expected, 3 chapters, subtitle stream, cue count = sentence count, loudness −16 ±1 LUFS. Warm rebuild ≤ 5 s.
Blind A/B of Kokoro vs piper lessac run once (NFR-11).

## P2 — PPTX writer (M2) (4 days)

| # | Test first | Then |
|---|---|---|
| 2.1 | px → EMU, hex → `srgbClr`, font sizes → hundredths of a point | `pptx/units.go` |
| 2.2 | minimal package (1 blank slide) opens: golden XML parts, `soffice --convert-to pdf` succeeds | `pptx/writer.go`, `templates/` |
| 2.3 | shapes: text box with runs, roundRect with fill/line, ellipse, connector with arrow, picture | `pptx/shapes.go` |
| 2.4 | notes slides with written narration + "Chapter n of N · mm:ss" | `pptx/notes.go` |
| 2.5 | per-layout builders matching HTML positions (golden XML) | `slides/layouts/*_pptx.go` |
| 2.6 | `--only pptx` runs stills only | orchestrator |
| 2.7 | manual: open in PowerPoint, Keynote, Google Slides; screenshots to `docs/design/` | DBD §12 |

**Exit (M2):** the hello-world deck opens in PowerPoint, LibreOffice and Google Slides with editable text and
notes; LibreOffice PDF conversion runs in CI.

## P3 — Browser chapters + cloud voice (M3) (6.5 days)

| # | Test first | Then |
|---|---|---|
| 3.1 | fixture site `testdata/site` (served by `httptest`): element after 20 s, iframe, hidden "Refresh" + visible "Fresh", login redirect, animated chart | test helper |
| 3.2 | locators for each target kind, `frame`, visible-only, regex strings | `browser/locate.go` |
| 3.3 | screencast: frames + timestamps written; acks; variable-rate → constant-rate frame list | `browser/screencast.go` |
| 3.4 | marks writer + invariants; frames and marks on one timeline | `browser/marks.go` |
| 3.5 | step executors, `STEP_*` errors with `error.png` | `browser/steps.go` |
| 3.6 | cursor overlay survives navigation; moves before click; seeded typing jitter | `browser/cursor.go` |
| 3.7 | storage state applied (cookies + localStorage) — fixture checks a cookie and a localStorage key | `browser/run.go` |
| 3.8 | end-to-end on the fixture: 20 s wait shows ≤ 2.5 s; clip ≥ narration; hidden-label case waits for the visible one | edit integration |
| 3.9 | `--fresh` / `--fresh-chapter` | orchestrator |
| 3.10 | title card with LIVE badge | `slides/layouts/card` |
| 3.11 | `auth export`: 0600, git-ignore warning (temp git repo), `--wait-for-url` | `browser/auth.go` |
| 3.12 | `highlight` step; browser `preview` (run to first `screenshot`/`waitFor`) | |
| 3.13 | browser chapters in PPTX (screenshot + title strip) | `pptx` |
| 3.14 | ElevenLabs provider against an `httptest` fake: request shape, key from env only, `VOICE_AUTH`/`VOICE_QUOTA`, `CloudCharacters` counted, cached sentences not re-sent | `voice/elevenlabs.go` |

**Exit (M3):** browser tests green in CI (localhost only); a manual run against one real signed-in app using
`auth export` succeeds.

## P4 — Player + serve (M4) (1.5 days)

| # | Test first | Then |
|---|---|---|
| 4.1 | serve: `Range: bytes=0-`, `100-199`, `-500`, invalid → 416; traversal blocked; loopback default | `serve/server.go` (`http.ServeContent`) |
| 4.2 | player golden HTML; asserts no external URLs | `player/` |
| 4.3 | rod test against `serve`: click chapter 3 → `currentTime ≈ start`; highlight follows playback; `#chapter=id`; CC toggle; 375 px has no horizontal scroll | |

**Exit (M4):** seeking works from `demoreel serve` in Chrome and Firefox (CI) and Safari (manual).

## P5 — MCP server + skill (M5) (3 days)

| # | Test first | Then |
|---|---|---|
| 5.1 | tool schemas derived from input structs; `list_layouts` examples each validate | `mcpserver/tools.go` |
| 5.2 | `validate_spec` by path and inline; `preview_slide` image block; `list_voices` | |
| 5.3 | job queue: one job per spec, reuse, state machine, persistence, `interrupted` on restart, 7-day prune | `jobs/` |
| 5.4 | `build` + `build_status` happy and failure paths via the SDK's in-memory transport | |
| 5.5 | `skills/demoreel/SKILL.md`: spec reference, layout catalogue (generated from `list_layouts`), choosing a voice, narration-writing tips (TRD §4.3), auth (ask the user to run `! demoreel auth export …`), preview-fix-build loop, poll every 10–20 s | |
| 5.6 | agent trial: fresh session with only the skill + MCP builds hello-world and a 4-chapter demo from a prompt in ≤ 3 validate rounds, on 5 prompts | PRD §8 |

## P6 — Examples + v1 release (2.5 days)

| # | Task |
|---|---|
| 6.1 | `examples/product-tour`: a 10–12 chapter demo of the fictional "Acme Reports" app, recording `testdata/site` (all layouts, waits, iframe, highlight, card) |
| 6.2 | Private check, outside the repo: rebuild the hand-built reference demo from one spec; compare chapter lengths (≤ 0.5 s each). Don't commit anything from it |
| 6.3 | README: install (ffmpeg, Chrome, `doctor --install voice`), quick start, voices, spec reference, troubleshooting (sign-in expiry, dropped frames, Range) |
| 6.4 | goreleaser dry run, v1.0.0, changelog |

**Exit (v1):** PRD §8 success metrics met; all P0 requirements traced to passing tests.

---

## Traceability (P0 requirements → tests)

| FR | Test location |
|---|---|
| FR-1…4 | `internal/spec/*_test.go` |
| FR-5…8c | `internal/voice/*_test.go` |
| FR-9…12 | `internal/slides/*_test.go`, golden stills |
| FR-13…21 | `internal/browser/*_test.go` (`browser` tag) |
| FR-22, 23 | `internal/edit/*_test.go`, `test/integration/hello_world_test.go` |
| FR-24 | `internal/pptx/*_test.go` |
| FR-25, 26 | `internal/serve`, `internal/player` tests |
| FR-27…30, 33 | `internal/build`, `internal/cache`, `internal/cli` tests |
| FR-31 | `internal/mcpserver/*_test.go` |

## Spikes (first three days)

| Spike | Question | Fallback |
|---|---|---|
| S1 Screencast fidelity | Are CDP screencast JPEG frames (q92) sharp enough for 22 px text at 1600×900, and is the frame rate during animations ≥ 25 fps? | PNG format for browser frames (larger, slower); or `HeadlessExperimental.beginFrame` with chrome-headless-shell |
| S2 Frame stepping speed | Seconds per slide chapter with frame reuse (target ≤ 1 s of capture per 1 s of video) | Lower screenshot cost with `Page.captureScreenshot{optimizeForSpeed}`; more parallel pages |
| S3 PPTX minimal package | Smallest OOXML set PowerPoint, Keynote and Google Slides all accept | Start from a PowerPoint-saved template, embedded as-is |
| S4 Kokoro via sherpa-onnx | Exact CLI flags for the installed sherpa-onnx version; voice → speaker id map; speed control; real-time factor on 4 cores; acronym handling | Kokoro through the Go bindings (CGO, per-OS builds); or piper default with Kokoro opt-in |

## Definition of done (every phase)

- Tests first; `gofmt`, `golangci-lint`, `go test -race` and build green; coverage thresholds met.
- Errors wrapped with context; `context.Context` passed through; slog attributes on new paths.
- New error codes in BS §9 with hints; docs updated when behaviour or schema changes.
- No secrets or confidential content in fixtures, examples or tests (fictional "Acme" only).

## As built (2026-11-30)

P0–P5 are implemented. All of them pass `golangci-lint` (0 issues, all build tags) and `go test -race` (unit,
`integration` and `browser` tags).

**Verified by tests or by running it**

- Spec: all-errors-at-once validation with paths, line numbers, hints and "did you mean"; JSON Schema export.
- Voice: Kokoro (fp32 and int8), piper and ElevenLabs (against a fake server). Sentence splitting, `[pause n]`,
  pronounce, assembly at −16 LUFS (measured −16.4).
- Slides: all nine layouts plus title cards, captured frame by frame. The deck renders in LibreOffice.
- Browser: steps, cursor, ripple, highlight, iframe targets, visible-only matching, storage-state sign-in, and a
  sign-in-redirect hint. A 6 s wait is shown as exactly 2.2 s. Elements that move while the cursor travels are
  followed.
- Cache: a no-change rebuild is fully cached. Editing one chapter's narration rebuilds only that chapter's
  narrate and encode stages (`internal/build/build_integration_test.go`).
- Outputs: MP4 with chapter markers, an `eng` mov_text track and faststart; VTT, chapters.json, deck, and a player
  with deep links, LIVE badges and a phone layout; `serve` with byte ranges.
- MCP over the in-memory transport: every tool, image previews, structured errors, jobs (including
  `interrupted` after a restart).
- `examples/product-tour`: a 1:00 video of the fictional Acme app, 6 chapters, built in 109 s with Kokoro.

**Differences from TRD/BS**

- Deck: shapes come from the **rendered slide's real geometry** (`slides/assets/extract.js`), not per-layout
  builders. This keeps video and deck identical and makes `html` slides editable too.
- No viper: config comes from flags and `DEMOREEL_*` env. Job records live in `<user cache>/demoreel/jobs/`.
- Sentences are cached under a shared `_voice` folder, so the same sentence in two chapters is voiced once.
- Extra MCP tool `cancel_build`. `…` is left to the voice rather than becoming a fixed pause.
- `REC_FRAMES_DROPPED` is defined but not emitted. Chrome only sends frames when the screen changes, so a gap
  can't be told apart from a still page.

**Measured on the development laptop (i5-12450H, no GPU)**

- Kokoro: about 1.1–1.5 s of compute per second of speech, plus about 4.5 s to load the model. Sentences run in
  parallel and are cached; the fp32 model is faster than int8 on this CPU. Use `--draft` (piper) while iterating.
- Slide capture: about 85 ms per changed frame, with 4 pages in parallel; unchanged frames are reused.

**Open**

- Coverage across all test tags is about 70% (target 80%). Not covered: `install` (needs a bzip2 fixture),
  headed `auth export`, and parts of the CLI.
- Manual checks not yet done: Safari playback; PowerPoint, Keynote and Google Slides opening the deck; one real
  signed-in app; the agent trial (5.6); `doctor --install voice` on a clean machine.
- Possible speed-ups: a persistent Kokoro process (in-process sherpa-onnx would need CGO), and faster slide
  capture (`HeadlessExperimental.beginFrame`).

## Post-v1 backlog

Background music with ducking, element zoom/spotlight, vertical 1080×1920 preset, PDF export of the deck,
embedded clips in PPTX, `demoreel migrate`, more cloud voices (OpenAI, Azure), voice cloning from a sample (only
with the speaker's consent).
