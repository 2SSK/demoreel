# demoreel — Product Requirements Document (PRD)

| | |
|---|---|
| Status | Draft v2, 2026-11-30 (Go, Kokoro voice) |
| Source | `PLAN.md`, lessons from a private hand-built demo |
| Related | [TRD](TRD.md) · [AFD](AFD.md) · [DBD](DBD.md) · [BS](BS.md) · [IP](IP.md) |

---

## 1. Problem

Building a product demo by hand (18 chapters, about 8.5 minutes) took a Python assembly script, an HTML
scene file, a narration JSON, per-recording manifests, a hand-maintained table of which recording covers which
chapter, and a lot of trial and error with ffmpeg, Playwright and piper. Most of the effort went into things that
have to be exact and are easy to get wrong:

- narration length deciding chapter length,
- recording lead-in (recordings start at first paint, not when the page is created),
- compressing 20–70 s AI waits to about 2 s without speeding up the actions around them,
- subtitles that show "SQL" when the voice had to say "S Q L",
- seekable video (byte-range serving), chapter markers, a player page and a deck that all agree.

An AI agent is good at deciding *what* to show and say. It is bad at all of the above. Today there is no tool that
takes a description of a demo and returns a finished, narrated, chaptered video plus a deck.

## 2. Product vision

**One spec file in; a narrated video, a slide deck and a shareable player page out.** The agent (or person) writes
what to show and say; demoreel does everything that has to be exact: voice, timing, recording, editing, packaging.

## 3. Users

| Persona | Who | What they need |
|---|---|---|
| **Agent author** (primary) | Claude Code or another agent, driven by a developer's request ("make a demo of the new analytics feature") | A spec format it can write without shell tricks; validation errors it can fix by itself; previews it can look at; long builds that don't block a tool call |
| **Developer author** | An engineer who wants a feature walkthrough for a PR, release or customer | One command, editable YAML, fast rebuilds after small edits |
| **Viewer** | Colleague, customer, stakeholder | A video that plays and seeks in a browser, a chapter list, subtitles, a deck they can open in PowerPoint/Keynote/Google Slides |
| **Presenter** | Someone presenting live from the deck | Editable slides with the narration as speaker notes |

## 4. Goals and non-goals

**Goals (v1)**

- G1. One spec in, five outputs out: `demo.mp4` (chapters + subtitles), `demo.vtt`, `demo.pptx`, `index.html`,
  `chapters.json`.
- G2. Usable by agents without shell tricks: CLI, MCP server, and a Claude skill that teaches the spec.
- G3. Deterministic and cached: editing one chapter only rebuilds that chapter.
- G4. Works offline for slides and voice; needs the network only for the pages it records.
- G5. Records signed-in web apps without ever putting a password in the spec.

**Non-goals (v1)**

- A video editor UI.
- Cloud rendering or hosting.
- Avatars, lip sync, or AI-generated footage.
- Recording native desktop or mobile apps (browser only).
- Background music, a second voice provider, vertical/social sizes, PDF export (planned for later, see §9).

## 5. User stories

| ID | As a… | I want to… | So that… |
|---|---|---|---|
| US-1 | agent author | write one YAML file describing chapters, narration, slides and browser steps | I never touch ffmpeg or a browser driver directly |
| US-2 | agent author | get validation errors that name the chapter, the field and the fix | I can repair the spec without asking a human |
| US-3 | agent author | render a PNG of one slide at its final state | I can check the layout before a long build |
| US-4 | agent author | start a build over MCP and poll its status | a 10-minute build doesn't time out my tool call |
| US-5 | developer | export a signed-in browser session once and reuse it | recordings of internal apps work without passwords in the spec |
| US-6 | developer | edit one chapter's narration and rebuild in under a minute | iterating on a long demo is cheap |
| US-7 | developer | have long AI/API waits automatically shortened | the video isn't full of spinners |
| US-8 | viewer | click a chapter and jump there, turn on subtitles | I can watch only what I need |
| US-9 | presenter | open the deck and find editable text and speaker notes | I can present or rework it |
| US-10 | developer | spell acronyms for the voice and see them written normally in subtitles | the voice is clear and the captions are correct |

## 6. Functional requirements

Priority: **P0** = required for the milestone it belongs to, **P1** = v1 but can slip, **P2** = later.

### Spec and validation

| ID | Requirement | Pri | Milestone |
|---|---|---|---|
| FR-1 | Read a spec in YAML or JSON (same schema). Relative paths resolve against the spec file's folder. | P0 | M1 |
| FR-2 | Validate against a schema. Every error names the chapter id, the field path, what is wrong and what to do. All errors are reported at once, not first-error-only. | P0 | M1 |
| FR-3 | Check that `ffmpeg`, `ffprobe`, the voice engine and model (Kokoro by default) and (for browser chapters) Chrome exist, with versions, before any work. | P0 | M1 |
| FR-4 | `demoreel schema` prints the spec's JSON Schema, so agents and editors can validate locally. | P1 | M1 |

### Narration

| ID | Requirement | Pri | Milestone |
|---|---|---|---|
| FR-5 | Synthesise narration with a natural-sounding offline voice: **Kokoro** by default (voice and speed configurable), synthesised sentence by sentence and joined with natural pauses (sentence, paragraph, explicit `[pause n]`). | P0 | M1 |
| FR-6 | The narration length sets the chapter length (plus a fixed lead and tail). | P0 | M1 |
| FR-7 | A `pronounce` map converts spoken forms back to written forms for subtitles, VTT and speaker notes. | P0 | M1 |
| FR-8 | A voice-provider interface: `kokoro` (default), `piper` (small/fast, for CI and drafts). | P0 | M1 |
| FR-8a | Opt-in cloud voice `elevenlabs` (API key from env only, cached so each sentence is paid for once). | P1 | M3 |
| FR-8b | Narration audio is loudness-normalised (−16 LUFS) and subtitles are timed from real sentence boundaries. | P0 | M1 |
| FR-8c | `demoreel voices` lists available voices; `demoreel say "text" --voice x` plays/writes a sample. | P1 | M1 |

### Slides

| ID | Requirement | Pri | Milestone |
|---|---|---|---|
| FR-9 | Layouts: `title`, `bullets`, `cards`, `steps`, `stats`, `code`, `diagram`, `image`, `html`. | P0 (first five), P1 (rest) | M1 |
| FR-10 | Items reveal spread across the narration automatically; an item may pin `at` (0–1 fraction of narration). | P0 | M1 |
| FR-11 | A theme (accent colour, font) applies to every layout, title card and the player page. | P0 | M1 |
| FR-12 | Each slide also produces a still PNG of its final state (preview, PPTX fallback, poster). | P0 | M1 |

### Browser chapters

| ID | Requirement | Pri | Milestone |
|---|---|---|---|
| FR-13 | Steps: `goto`, `waitFor`, `click`, `hover`, `type`, `press`, `scroll`, `pause`, `screenshot`, `highlight`. | P0 (`highlight` P1) | M3 |
| FR-14 | Selectors: `testId`, `role` + `name`, `text`, `label`, raw `selector` (discouraged; produces a warning). Optional `frame` for iframes. | P0 | M3 |
| FR-15 | Waits only match visible elements. | P0 | M3 |
| FR-16 | Load a (Playwright-compatible) storage state for auth; never accept passwords in the spec. | P0 | M3 |
| FR-17 | `demoreel auth export` opens a headed browser, the user signs in, the session is saved with owner-only permissions. | P0 | M3 |
| FR-18 | A visible cursor overlay that moves to and clicks on targets. | P0 | M3 |
| FR-19 | Every `waitFor` is compressed to about 2 s in the final cut; actions stay at real speed. | P0 | M3 |
| FR-20 | Clip far longer than narration → speed up (≤ 1.8x) and warn; shorter → freeze last frame. | P0 | M3 |
| FR-21 | Optional title card before a chapter (`card:`). | P0 | M1 (slides), M3 (browser) |

### Outputs

| ID | Requirement | Pri | Milestone |
|---|---|---|---|
| FR-22 | `demo.mp4`: H.264 + AAC, configured size (default 1600x900), 30 fps, chapter markers, English `mov_text` subtitle track, faststart. | P0 | M1 |
| FR-23 | `demo.vtt` and `chapters.json` matching the MP4 exactly. | P0 | M1 |
| FR-24 | `demo.pptx`: one slide per chapter; editable text for slide chapters, a screenshot for browser chapters, written narration as speaker notes. | P0 | M2 |
| FR-25 | `index.html`: video player, clickable chapter list that highlights the current chapter, subtitle toggle, light/dark. Works from a static host. | P0 | M4 |
| FR-26 | `demoreel serve` serves an output folder with HTTP Range support. | P0 | M4 |

### Build, cache and interfaces

| ID | Requirement | Pri | Milestone |
|---|---|---|---|
| FR-27 | Per-chapter cache keyed on inputs; unchanged chapters are reused. `--fresh` ignores the cache; `--chapter id` limits work to one chapter. | P0 | M1 |
| FR-28 | `--only video|pptx|html` builds a subset of outputs. | P1 | M2 |
| FR-29 | `demoreel init [dir]` writes a working example spec and folders. | P0 | M1 |
| FR-30 | `demoreel preview spec chapter` writes a PNG of a slide's final state (or the first screenshot of a browser chapter). | P0 | M1 |
| FR-31 | MCP server: `validate_spec`, `preview_slide` (returns an image), `build` (starts a job), `build_status`, `list_layouts`. | P0 | M5 |
| FR-32 | Claude skill (`skills/demoreel/SKILL.md`): spec format, layouts, auth export, preview-fix-build loop, narration tips. | P0 | M5 |
| FR-33 | Every build writes a `build-report.json` with per-stage timings, cache hits, warnings (e.g. silent stretches). | P1 | M1 |

## 7. Non-functional requirements

| ID | Area | Requirement |
|---|---|---|
| NFR-1 | Performance | Slides-only `hello-world` (3 chapters, ~45 s) builds cold in ≤ 60 s on a 4-core laptop; warm rebuild with no change ≤ 5 s. |
| NFR-2 | Performance | Editing one slide chapter of an 18-chapter demo rebuilds in ≤ 60 s (chapter + join + package). |
| NFR-3 | Determinism | Same spec + same tool versions → same chapter timings and cue times (±1 frame). Video bytes may differ. |
| NFR-4 | Offline | Slides, voice (Kokoro/piper), PPTX and player work with no network. Fonts are bundled. Only the opt-in cloud voice and recorded pages use the network. |
| NFR-5 | Security | No passwords or tokens in the spec; storage-state files written `0600`; warning when a storage state lives inside a git work tree and isn't ignored; no telemetry. |
| NFR-6 | Portability | One static binary per OS (linux/darwin amd64+arm64; windows best-effort). No runtime needed besides ffmpeg, Chrome and the voice engine. |
| NFR-7 | Agent-friendliness | Every error is a single structured object (code, chapter, path, message, hint); CLI has `--json` output. |
| NFR-8 | Observability | Structured `log/slog` logs (JSON with `--log-format json`), per-stage timings in the build report. |
| NFR-9 | Quality | gofmt, golangci-lint clean, `go test -race` green, ≥ 90 % coverage on `spec`, `edit` and `slides/reveal`, ≥ 80 % overall. |
| NFR-11 | Voice quality | In a blind A/B of 10 sentences, ≥ 4 of 5 listeners prefer the default voice over piper lessac. |
| NFR-10 | Accessibility | Subtitles always on the MP4 and the player; player keyboard-navigable; theme contrast ≥ 4.5:1 for body text. |

## 8. Success metrics

- **Port parity:** the private hand-built reference demo (18 chapters, kept outside the repo) rebuilds from one
  spec with no hand-written scripts or manifests. The public `examples/product-tour` (fictional "Acme" app on
  the bundled fixture site) shows the same features.
- **Agent autonomy:** from a natural-language request, an agent produces a valid spec in ≤ 3 validate rounds without
  human help (measured on 5 sample requests).
- **Iteration speed:** NFR-2 met.
- **Zero manual steps** after `auth export`: no ffmpeg, no manifests, no editing of timing tables.

## 9. Release scope

| Milestone | Delivers | Exit criterion |
|---|---|---|
| M1 Slides-only video | spec, validate, narrate, slides, edit, join, cache, init, preview | `hello-world` → MP4 + VTT + chapters.json, checked by ffprobe in CI |
| M2 PPTX | deck from the same spec | deck opens in PowerPoint, LibreOffice and Google Slides; notes present |
| M3 Browser chapters | steps, auth, cursor, wait compression | fixture page with a 20 s delay shows as ~2 s; auth example works |
| M4 Player + serve | `index.html`, `serve` | seeking works in Chrome/Firefox/Safari from `serve` and a static host |
| M5 MCP + skill | MCP server, skill | an agent builds `hello-world` via MCP only |
| Later | music with ducking, second voice, element zoom, vertical size, PDF deck | — |

## 10. Decisions on the plan's open questions

| Question | Decision (v1) | Why |
|---|---|---|
| Language | Go (revised from TypeScript) | Single static binary, exact frame timing from CDP screencast, deterministic frame-stepped slides; costs ~3 days for a PPTX writer |
| Default voice | Kokoro `af_heart` via sherpa-onnx (offline); piper as fallback; ElevenLabs opt-in | Much more human than piper lessac and still offline; cloud only when the author chooses it |
| PPTX for browser chapters | Still screenshot (last meaningful frame) by default; `pptx: { embedClip: true }` later (P2) | Embedded video bloats decks and plays inconsistently across apps |
| Spec format | YAML and JSON, same schema | Free once parsing is behind one loader; some agents emit JSON more reliably |
| Distribution | Single binary per OS (goreleaser) + `go install`; `demoreel doctor --install` fetches the voice engine and model on request | Nothing to install except ffmpeg and Chrome |

## 11. Risks

| Risk | Impact | Mitigation |
|---|---|---|
| Live pages change between recordings | Broken or different browser chapters | Visible-only waits, clear step-level errors with a screenshot, cache browser chapters until `--fresh` |
| Recording lead-in varies with load | Narration out of sync | Slides are frame-stepped (no real-time recording); browser frames carry CDP timestamps on the same clock as step marks (TRD §6) |
| Kokoro mispronounces product names or acronyms | Odd-sounding narration | `pronounce` map, per-word lexicon overrides, `demoreel say` to audition |
| Kokoro model is large (~300 MB fp32, ~100 MB int8) | Slow first setup, heavier CI image | int8 model by default in CI; download once on request, cached in the user data dir |
| Go has no PPTX library | Extra work | Small own OOXML writer covering only what the layouts need; validated with LibreOffice in CI |
| Fonts differ between machines | Layout shifts, PPTX mismatch | Bundle Inter; slide renderer and PPTX use the same font name |
| Agents write narration that doesn't match the screen | Silent stretches | Build warning when clip ≫ narration, with numbers and a suggested fix |
