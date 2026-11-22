# demoreel — Technical Requirements Document (TRD)

| | |
|---|---|
| Status | Draft v2, 2026-11-30 — Go implementation, Kokoro voice |
| Implements | [PRD](PRD.md) FR-1 … FR-33, NFR-1 … NFR-11 |
| Data contracts | [BS](BS.md) |

---

## 1. Technology

| Concern | Choice | Notes |
|---|---|---|
| Language | Go ≥ 1.24, modules | `cmd/demoreel` + `internal/...`; `CGO_ENABLED=0` |
| CLI + config | `spf13/cobra`, `spf13/viper` | flags > env (`DEMOREEL_*`) > `demoreel.config.yaml` > defaults |
| YAML | `goccy/go-yaml` | strict decoding (unknown fields are errors), line/column for every node |
| JSON Schema | `invopop/jsonschema` | generated from the spec structs (`demoreel schema`) |
| Browser | `go-rod/rod` (CDP) | system Chrome/Chromium; `--download-browser` uses rod's launcher only on request |
| Deck | own package `internal/pptx` | OOXML via `text/template` + `archive/zip` |
| MCP | `modelcontextprotocol/go-sdk` | stdio transport |
| Logs | `log/slog` | text or JSON handler |
| Concurrency | `golang.org/x/sync/errgroup` with `SetLimit` | per-pool limits |
| Tests | `testing` + `stretchr/testify`, table-driven, `-race` | golden files under `testdata/` |
| Lint | `gofmt`, `golangci-lint` (errcheck, govet, staticcheck, revive, gosec, wrapcheck, contextcheck) | |
| Release | `goreleaser` | linux/darwin × amd64/arm64, windows/amd64 |
| External binaries | `ffmpeg` ≥ 6 + `ffprobe`; Chrome/Chromium ≥ 120; voice engine (§4) | found via config, env, `PATH`; versions logged |

Embedded with `embed.FS`: slide templates and CSS, the reveal/seek runtime JS, cursor overlay JS, Inter font files,
the player template, PPTX XML templates.

## 2. Architecture

```mermaid
flowchart LR
  subgraph Interfaces
    CLI[internal/cli]
    MCP[internal/mcpserver]
  end
  CLI --> B
  MCP --> JQ[internal/jobs] --> B
  subgraph B[internal/build — orchestrator]
    V[spec: load + validate] --> N[voice]
    N --> S[slides]
    N --> BR[browser]
    S --> E[edit: chapter]
    BR --> E
    E --> J[edit: join]
    J --> P[pptx · player · vtt]
  end
  B <--> C[(internal/cache<br/>.demoreel/cache)]
  N -. exec .-> TTS[sherpa-onnx-offline-tts / piper / HTTPS]
  S -. CDP .-> CH[Chrome headless]
  BR -. CDP .-> CH
  E -. exec .-> FF[ffmpeg / ffprobe]
  J -. exec .-> FF
```

Rules:

- **Stages are functions of their inputs:** `func(ctx context.Context, in StageInput, w Workdir) (Artifact, error)`.
  The orchestrator owns caching, concurrency and logging; stages don't know about the cache.
- **`context.Context` everywhere**; cancellation kills child processes (`exec.CommandContext`) and closes CDP pages.
- **Errors are wrapped** with `fmt.Errorf("encode chapter %s: %w", id, err)`; user-facing failures are
  `*derr.Error` (BS §9) found with `errors.As`.
- **Small interfaces, concrete returns:** `voice.Provider`, `exec.Runner` (fakeable in tests), `browser.Driver`.
- No package-level mutable state; a `build.Context` (spec, paths, logger, tools, options) is passed down.

### 2.1 Package map

```
cmd/demoreel/main.go
internal/
  spec/        types.go (structs + tags), load.go (YAML/JSON, positions), validate.go, errors.go (hints), defaults.go
  voice/       provider.go, kokoro.go, piper.go, elevenlabs.go, sentences.go (split + pause markers),
               pronounce.go, assemble.go (gaps, fades, loudnorm)
  slides/      layouts/*.go + layouts/*.html.tmpl, render.go, reveal.go, theme.go, capture.go (frame stepping),
               still.go, assets/ (css, js, fonts)
  browser/     run.go, steps.go, locate.go, cursor.go, marks.go, screencast.go, auth.go
  edit/        segments.go, retime.go, chapter.go, join.go, subtitles.go, ffmpeg.go (graph builders), probe.go
  pptx/        writer.go, slide.go, shapes.go, notes.go, units.go, templates/
  player/      player.go, template.html
  cache/       key.go (canonical JSON + sha256), store.go
  build/       build.go (DAG), pools.go, report.go, doctor.go
  jobs/        queue.go, store.go
  mcpserver/   server.go, tools.go
  serve/       server.go
  cli/         root.go, init.go, validate.go, preview.go, build.go, serve.go, auth.go, voices.go, say.go, schema.go, mcp.go
  execx/       runner.go (exec with ctx, stderr tail, timeout)
  derr/        error.go, codes.go
```

## 3. Spec loading and validation (FR-1…FR-4)

- `load.go` decodes YAML (and JSON, a YAML subset) with `goccy/go-yaml`'s `yaml.Strict()` and keeps an
  `ast` path → position index, so every error can carry line and column.
- Types are plain structs with `yaml`/`json`/`jsonschema` tags (BS §2). Polymorphic parts (a chapter's `slide`
  layout, a browser step, a target) use a small `UnmarshalYAML` that reads the discriminating key first, then
  decodes strictly into the concrete type.
- `validate.go` is a hand-written pass (not tag-based) so each rule produces a specific code and hint. It collects
  **all** problems into `[]*derr.Error` and never stops at the first.
- Cross-field checks: unique ids (`^[a-z0-9][a-z0-9-]{0,40}$`), exactly one of `slide`/`browser`, `at` in [0, 1] and
  non-decreasing, referenced files exist, `auth.storageState` exists when any chapter needs it, raw `selector`
  → warning, unknown key → error with a "did you mean" suggestion (Levenshtein ≤ 2).
- `doctor.go` resolves and versions each binary, checks the voice model files, and returns `TOOL_MISSING` with an
  OS-specific install hint (or `demoreel doctor --install voice` to fetch sherpa-onnx + Kokoro).

## 4. Voice (FR-5…FR-8c)

### 4.1 Provider interface

```go
type Provider interface {
    ID() string
    // Fingerprint identifies the exact engine + model + voice, for cache keys.
    Fingerprint(ctx context.Context, v spec.Voice) (string, error)
    // Synthesize writes one sentence as a WAV file.
    Synthesize(ctx context.Context, text string, v spec.Voice, outWAV string) error
    Voices(ctx context.Context) ([]VoiceInfo, error)
}
```

| Provider | How it runs | Fingerprint |
|---|---|---|
| `kokoro` (default) | `sherpa-onnx-offline-tts` child process with `--kokoro-model`, `--kokoro-voices`, `--kokoro-tokens`, `--kokoro-data-dir` (espeak-ng data), `--kokoro-lexicon`, `--sid <voice index>`, speed, `--num-threads`, `--output-filename` | engine version + sha256 of model and voices file + voice name |
| `piper` | `piper` child process, text on stdin | piper version + model sha256 |
| `elevenlabs` (opt-in) | HTTPS `POST /v1/text-to-speech/{voice}` with `ELEVENLABS_API_KEY` from env; returns PCM/MP3 → WAV via ffmpeg | model id + voice id + settings (stability, style) |

Kokoro is called as a child process rather than through the sherpa-onnx Go bindings, so the binary stays CGO-free.
Exact CLI flag names are pinned by spike S4 (IP) against the installed sherpa-onnx version. Kokoro voice names map
to speaker ids through the model's `voices` list. The default is `af_heart`, with `am_michael`, `bf_emma` and `bm_george` as
documented alternatives.

### 4.2 Making it sound human (`sentences.go`, `assemble.go`)

1. **Split** written narration into sentences (`. ? ! :` followed by space; keeps abbreviations like "e.g." via a
   small list). Blank lines mark paragraphs; `[pause 1.2]` inserts silence; `…` inserts 0.25 s.
2. **Speak form:** the narration is spoken exactly as written in the spec (authors spell "S Q L"); the `pronounce`
   map (spoken → written, longest key first, whole words) gives the written form for subtitles and notes.
3. **Synthesize each sentence** separately (cached per sentence, §10). This gives the model short, natural
   prosody units and lets one edited sentence re-synthesise alone.
4. **Assemble** with ffmpeg: trim leading/trailing silence per sentence (`silenceremove`, −50 dB), 15 ms fades,
   gaps `sentenceGap` 0.35 s / `paragraphGap` 0.7 s, then `loudnorm=I=-16:TP=-1.5:LRA=11` (two-pass), resample
   48 kHz stereo.
5. **Record sentence times** (start/end within the chapter's narration) → used for subtitles (§8) and for
   `at: { sentence: 2 }` reveal pins.

### 4.3 Narration-writing guidance (in the skill)

Short sentences, contractions, second person, describe what is on screen, roughly 150 words per minute, spell out
acronyms the voice reads badly, avoid parentheses and long lists.

## 5. Slides (FR-9…FR-12)

### 5.1 Rendering

- `render.go` executes `html/template` per layout (auto-escaping; only the `html` layout injects raw markup via
  `template.HTML`). Theme tokens become CSS custom properties; Inter is inlined as `@font-face` data URLs from the
  embedded fonts so the page needs no network.
- Each revealable element carries `data-at` in **seconds** (resolved by `reveal.go`).
- The runtime JS exposes `window.__demoreel = { seek(t): boolean /* still animating? */, final(): void }`. All
  motion is Web Animations API (`element.animate`) created paused, so `seek(t)` sets `currentTime` on every
  animation deterministically.

### 5.2 Reveal timing (`reveal.go`)

Given `n` items, narration length `L`, narration delay `d` (0.4 s) and optional sentence times:

- Pinned items: `at: 0.4` → `d + 0.4·L`; `at: { sentence: k }` → start of sentence k.
- Unpinned items spread evenly between pinned neighbours; first defaults to 0.02, last at most 0.85.
- Monotonic; ties separated by 0.15 s. Pure function, table-tested.

### 5.3 Frame-stepped capture (`capture.go`)

Real-time recording drifts and its start time is unknown, so slides are not recorded; they're **stepped**:

```
for frame i in 0 ..< ceil((d + L + tail) · fps):
    t = i / fps
    animating := page.Eval("__demoreel.seek(t)")
    if i > 0 && !animating && !changedSinceLast: reuse previous JPEG (no screenshot)
    else: CDP Page.captureScreenshot (png → raw RGB, or jpeg q95) → write to ffmpeg stdin
```

- ffmpeg reads `-f image2pipe -framerate 30 -i -` and encodes directly to the chapter's intermediate H.264.
  Reusing frames when nothing moves makes static stretches nearly free (most of a slide's time).
- Frame count, not wall time, defines length → exact and deterministic (NFR-3).
- Still PNG: `final()` then one screenshot.
- Concurrency: one Chrome, up to `min(4, NumCPU/2)` pages capturing in parallel.

## 6. Browser chapters (FR-13…FR-21)

### 6.1 Screencast with timestamps (`screencast.go`)

- `Page.startScreencast{format: jpeg, quality: 92, maxWidth: W, maxHeight: H, everyNthFrame: 1}`; each
  `Page.screencastFrame` carries `metadata.timestamp` (seconds, wall clock). Frames are acknowledged immediately
  (`screencastFrameAck`) and written to disk as `frames/<n>.jpg` with an index `frames.jsonl {n, t}`.
- Step marks (BS §5) are taken with `time.Now()` on the same machine's wall clock, so marks and frames share a
  timeline with no sync flash and no guessing about lead-in (fixes the "trust frame counts, not timers" problem
  from `PLAN.md` §7).
- Chrome only emits a frame when the screen changes, so frames are variable-rate. The edit stage turns them into
  constant 30 fps by holding each frame until the next timestamp (ffmpeg concat demuxer with per-frame
  `duration`).
- `REC_FRAMES_DROPPED` warning if any gap > 0.5 s during a non-wait step while the page was animating
  (`Animation` domain events), which suggests lowering parallelism.

### 6.2 Running steps

- Fresh incognito browser context per chapter; storage state applied (cookies via `Network.setCookies`,
  `localStorage` per origin via a pre-navigation script on each origin); viewport via
  `Emulation.setDeviceMetricsOverride{W, H, deviceScaleFactor: 1}`; colour scheme, locale, timezone emulated.
- Session storage isn't in storage state; tokens that live there must come through the URL (documented).
- `locate.go` maps targets: `testId` → `[data-testid="…"]`; `role`+`name` → rod's accessibility query
  (`Page.ElementByAXQuery` / CDP `Accessibility.queryAXTree`); `text` → `ElementR("*", regex)` limited to leaf
  text; `label` → associated control; `selector` → CSS. `frame` resolves the iframe's frame first. Every wait
  requires the element to be **visible** (`el.Visible()` + non-zero box) — fixes the hidden "Refresh" match.
- Each step logs `step-start`/`step-end`; `waitFor` logs `wait-start`/`wait-end`. Failures stop the chapter,
  save `error.png` and the last marks, and return `STEP_TIMEOUT | STEP_NOT_FOUND | STEP_NAVIGATION` with
  chapter, step index and the step as written.

### 6.3 Cursor and highlight (`cursor.go`)

- Injected with `Page.addScriptToEvaluateOnNewDocument` so it survives navigation: fixed, `pointer-events: none`,
  max z-index SVG arrow.
- Before `click`/`hover`/`type`, Go computes the target box centre and calls
  `__demoreelCursor.moveTo(x, y, ms)` (ease-out, `clamp(dist/1.6, 250, 700)` ms), waits for it, shows a click
  ripple, then dispatches the real input (`Input.dispatchMouseEvent`).
- `type`: per-character `Input.insertText`/key events with 35–60 ms jitter from a PRNG seeded by chapter id
  (deterministic).
- `highlight`: overlay ring around the target for `seconds`; the page's own styles are never changed.

### 6.4 Auth export (FR-16, FR-17)

`demoreel auth export --url <u> --out state.json [--wait-for-url <glob>]`: launch **headed** Chrome with a
temporary profile, user signs in, wait for the URL glob or Enter, read cookies (`Storage.getCookies`) and each
visited origin's `localStorage`, write Playwright-compatible storage state JSON (BS §2.6) with `0600`, and warn if
it's inside a git work tree and not ignored (`git check-ignore`).

## 7. Edit (FR-19, FR-20, FR-6)

### 7.1 Timing defaults (configurable under `timing:`)

| Name | Default | Meaning |
|---|---|---|
| `narrationDelay` | 0.4 s | narration starts this long after the chapter picture |
| `tail` | 0.9 s | picture continues after the narration ends |
| `cardSeconds` | 3.0 s | title card length |
| `maxWaitShown` | 2.2 s | a wait is shown at most this long |
| `speedupTrigger` | 1.35 | speed up when shown ≥ target × this |
| `speedupTarget` | 1.15 | …to shown ≈ target × this |
| `maxSpeedup` | 1.8 | never faster than this |

### 7.2 Segment maths (`segments.go`, `retime.go`)

```
input:  marks (video time), clip window [start, end]
waits:  pairs (wait-start, wait-end), clipped to the window
output: []Segment{From, To, Speed, Kind} covering [start, end] in order
        action stretches speed 1.0; a wait of length w gets speed max(1, w / maxWaitShown)
shown  = Σ (To − From) / Speed
target = narrationDelay + L + tail
if shown > target·speedupTrigger { factor = min(shown / (target·speedupTarget), maxSpeedup); Speed *= factor }
clipLength = max(shown, target)      // shorter → hold last frame
```

Window start = first `step-start` − 0.3 s (skips blank first paint). Warnings: `EDIT_SPEEDUP_CAPPED` (with
seconds of silence left and a suggested fix), `EDIT_FROZEN_LONG` (hold > 4 s).

Because browser frames are timestamped, retiming is applied while building the frame list (each frame's display
duration divided by its segment's speed), then encoded once — no `setpts` chain needed. Slides are already at
the target length.

### 7.3 Chapter encode (`chapter.go`)

- Picture: card frames (frame-stepped like slides) + clip frames → `libx264 -preset medium -crf 20 -pix_fmt
  yuv420p -r 30 -g 60`, `scale=W:H:flags=lanczos,setsar=1`.
- Audio: narration WAV with `adelay`, `apad`, `atrim=duration=len` → AAC 160 kb/s, 48 kHz stereo.
- Every chapter file uses identical encode parameters so the join is a stream copy. Chapter length is measured
  from the muxed file with `ffprobe` and used for chapter starts.

## 8. Join (FR-22, FR-23)

1. Concat demuxer, `-c copy` → `joined.mp4`.
2. `FFMETADATA1` with `title` and one `[CHAPTER]` per chapter (TIMEBASE 1/1000).
3. Subtitles (`subtitles.go`): one cue per sentence, **timed from the real sentence times** (§4.2). Sentences
   > 95 chars split at commas into ≤ 90-char chunks, sharing that sentence's time by character count. Cues are
   clamped to their chapter. (Providers that can't give sentence times fall back to share-of-characters over the
   whole narration.)
4. Final mux: `-map 0:v -map 0:a -map 2:s -map_metadata 1 -map_chapters 1 -c:v copy -c:a copy -c:s mov_text
   -metadata:s:s:0 language=eng -movflags +faststart`.
5. `demo.vtt` and `chapters.json` are written from the same in-memory cue and chapter lists.

## 9. Package (FR-24, FR-25)

### 9.1 PPTX writer (`internal/pptx`)

Scope is deliberately small, just what the layouts need:

| Part | Implementation |
|---|---|
| Package | `[Content_Types].xml`, `_rels`, `ppt/presentation.xml`, one slide master + one blank layout, theme with Inter, `docProps` |
| Slide | `p:sld` with `p:spTree` of shapes; size 12192000 × 6858000 EMU (16:9) |
| Shapes | text box (`p:sp` + `a:txBody`, runs with size/bold/colour), rect / roundRect with fill, line, shadow, top-border via a thin rect, ellipse (step numbers) |
| Connectors | `p:cxnSp` with `a:tailEnd type="triangle"` for diagram edges |
| Pictures | `p:pic` + media part (PNG/JPEG) |
| Notes | notes master + `notesSlide` per slide with the written narration |

Units: 1600 px ↔ 12192000 EMU → 1 px = 7620 EMU. Each layout has a `pptx` builder producing the same positions as
its HTML. `html`/`image` layouts and browser chapters use the still PNG full-bleed (+ title strip for browser
chapters). Output is validated in tests by unzipping and checking XML against golden files, and in CI by
`soffice --headless --convert-to pdf`.

### 9.2 Player

`html/template` with chapters and cues inlined as JSON; `<video>` + `<track kind="subtitles" default>`; chapter list
highlighted on `timeupdate`; deep links `#t=` and `#chapter=`; no external requests; poster = first still.

## 10. Cache (FR-27)

- `<specDir>/.demoreel/cache/<chapterId>/<stage>-<key>/` with `manifest.json` (BS §4). Written to a temp dir in
  the same filesystem, then `os.Rename` → atomic.
- Key = sha256 of canonical JSON (sorted keys) of: stage, stage version, the chapter's spec subtree, the globals
  the stage depends on, tool fingerprints, upstream keys.
- Stages: `voice-sentence` (keyed per sentence → editing one sentence re-synthesises only it, and a paid cloud
  voice never pays twice), `narrate` (assembly), `slide-capture`, `slide-still`, `browser-record`,
  `chapter-encode`.
- Browser recordings are reused while their key matches; `--fresh` / `--fresh-chapter <id>` re-record.
- `demoreel cache prune` removes entries not referenced by the current spec.

## 11. Orchestration and concurrency

- `build.go` builds a per-chapter DAG: sentences → narrate → (slide-capture ∥ slide-still | browser-record) →
  chapter-encode; then join → package.
- Pools (errgroup with `SetLimit`): `cpu` (ffmpeg, voice) `max(1, NumCPU−1)`; `slides` 4; `browser` **1** by
  default (live apps, rate limits). Kokoro gets `--num-threads` so voice jobs × threads ≤ NumCPU.
- Ctrl-C → context cancel → children killed, pages closed, no partial cache commits.
- Exit codes: 0 ok, 1 build failed, 2 spec invalid, 3 tool missing, 130 cancelled.

## 12. MCP server (FR-31)

- `demoreel mcp` on stdio via the official Go SDK; tools and schemas in BS §8 (input structs carry
  `jsonschema` tags so the SDK derives schemas).
- `build` enqueues a job and returns `{jobId}` immediately; `build_status` returns state, stage, progress,
  warnings, errors, outputs. One running job per spec path; a second `build` returns it.
- Job records persist in `.demoreel/jobs/<jobId>.json`; on start, non-terminal jobs become `interrupted`.
- `preview_slide` returns an image content block (PNG) plus the path.

## 13. Serve (FR-26)

`net/http` + `http.ServeContent` (Range, `206`, `If-Range` handled by the standard library); `http.FileServerFS`
over `os.DirFS(root)` blocks path traversal; MIME types registered for `.mp4 .vtt .json .pptx`; binds `127.0.0.1`
by default; `ReadHeaderTimeout` set.

## 14. Errors, logging, observability

- `derr.Error{Code, Severity, Message, Hint, Chapter, Path, Step, Line, Column, File, Err}` implements `error`
  and `Unwrap`. CLI prints human form or `--json`. Anything else is wrapped as `INTERNAL`.
- `slog` with `build_id`, `chapter`, `stage` attributes; `--log-level`, `--log-format text|json`.
- `build-report.json` (BS §7) holds timings, cache hits, tool versions, warnings. That's the metrics surface for a
  CLI; no Prometheus endpoint in v1. The MCP server exposes the same data through `build_status`.

## 15. Security

- No password fields exist in the schema; `type.text` matching secret patterns → `SPEC_LOOKS_LIKE_SECRET`;
  `type.textFromEnv` reads from env instead.
- Storage state: `0600`, git-ignore check, never logged, hashed or copied into cache or outputs.
- Cloud voice key only from env (`ELEVENLABS_API_KEY`), never written to manifests or reports; only narration text
  is sent, and the docs say so.
- `exec.CommandContext` with argument slices, never a shell. `gosec` in lint.
- Player loads nothing external; `serve` defaults to loopback.

## 16. Testing and CI

| Layer | What | How |
|---|---|---|
| Unit | validation codes + hints, reveal timing, sentence split + pause markers, pronounce, segments + retime, subtitle timing, cache keys, ffmpeg arg builders, EMU conversion | table-driven, `-race` |
| Golden | slide HTML per layout, PPTX XML parts, player HTML | `testdata/*.golden`, `-update` flag |
| Integration | `examples/hello-world` build → ffprobe: duration ±1 frame of expected, chapters, subtitle stream, cue count, loudness −16 ±1 LUFS | `//go:build integration` |
| Browser | `testdata/site` fixture (served by `httptest`): element after 20 s → shown ≤ 2.5 s; iframe; hidden vs visible label; login redirect | `//go:build browser` |
| Visual | still PNG per layout vs golden (pixel diff ≤ 0.1 %) | |
| Voice | Kokoro smoke: one sentence → WAV > 0.5 s; fingerprint changes with voice | skipped when engine absent |

CI (GitHub Actions) in a container with Go, ffmpeg, Chromium, sherpa-onnx CLI, Kokoro int8 model, Inter:
`gofmt -l`, `golangci-lint run`, `go test -race -coverprofile=coverage.out ./...`, integration and browser tags,
hello-world build, artefact upload; coverage gate per NFR-9. Release via goreleaser on tags.

## 17. Distribution

- `go install github.com/<org>/demoreel/cmd/demoreel@latest` or release binaries.
- `demoreel doctor --install voice` downloads the sherpa-onnx CLI for the OS and the Kokoro model (int8 by default,
  `--full` for fp32) into the user data dir (`os.UserCacheDir()/demoreel`), verifying sha256. This is the only
  network use besides recording and the opt-in cloud voice, and it only happens when asked.
