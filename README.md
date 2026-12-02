# demoreel

Turn one spec file into a **narrated demo video**, an **editable slide deck** and a **shareable player page**.

You (or an AI agent) write *what to show and say*. demoreel does everything that has to be exact: a natural-sounding
voice, timing, recording the browser, cutting long waits, subtitles, chapters and packaging.

![demoreel: write a spec in nvim, validate, build, and play the narrated video it produced](docs/demo.gif)

<sub>Recorded with demoreel's own CLI: a spec written in nvim, validated, built with the draft voice, and the resulting
video (shown at 1.8x). The build is sped up in the recording.</sub>

```
demo.yaml ──► demoreel build ──► out/demo.mp4       H.264 + AAC, chapter markers, English subtitle track
                                 out/demo.vtt       subtitles for the web
                                 out/demo.pptx      editable slides, narration as speaker notes
                                 out/index.html     player with a clickable chapter list
                                 out/chapters.json  chapter start times
```

## Install

```sh
go install github.com/2SSK/demoreel/cmd/demoreel@latest
demoreel doctor                    # checks ffmpeg, Chrome and the voice engine
demoreel doctor --install voice    # downloads the Kokoro voice (≈ 350 MB, once)
```

Needs **ffmpeg 6+** and **Google Chrome or Chromium**. The default voice, Kokoro, runs offline through
[sherpa-onnx](https://github.com/k2-fsa/sherpa-onnx); `piper` works as a fast draft voice and ElevenLabs as an opt-in
cloud voice (`ELEVENLABS_API_KEY`).

## Quick start

```sh
demoreel init my-demo
demoreel validate my-demo/demo.yaml
demoreel preview my-demo/demo.yaml why        # PNG of one slide
demoreel build my-demo/demo.yaml --draft      # fast voice while iterating
demoreel build my-demo/demo.yaml              # final voice (-j N caps CPU cores; default half)
demoreel serve my-demo/out                    # open the player (Range support, so the video seeks)
```

A full example that records a (fictional) web app is in [`examples/product-tour`](examples/product-tour).

## The spec in one screen

```yaml
title: Acme Reports — product tour
voice: kokoro:af_heart
theme: { accent: "#7c3aed" }
pronounce: { "S Q L": SQL }          # what the voice says → what subtitles show
browser: { baseUrl: https://app.example.com/ }
auth: { storageState: ./state.json } # signed-in apps: `demoreel auth export --url … --out state.json`
chapters:
  - id: why
    title: Why we built it
    narration: "Why did we build it? Three things kept going wrong."
    slide:
      layout: cards                  # title, bullets, cards, steps, stats, code, diagram, image, html
      heading: Three problems
      cards: [{ title: Slow }, { title: Inconsistent }, { title: Untrusted }]
  - id: ask
    title: Ask a question
    card: { subtitle: "Plain words in, a chart out" }
    narration: "Click New report and type what you want to know…"
    browser:
      - goto: reports
      - click: { testId: new-report }
      - type: { testId: report-prompt, text: "Revenue by region", submit: true }
      - waitFor: { text: Report ready, timeout: 90 }   # shown for ~2 s in the video
      - pause: 2
```

`demoreel schema` prints the JSON Schema. The full reference, layouts and narration tips are in
[`skills/demoreel/SKILL.md`](skills/demoreel/SKILL.md); the design documents are in [`docs/`](docs/README.md).

## For agents

- **MCP server:** `claude mcp add demoreel -- demoreel mcp` gives `validate_spec`, `preview_slide` (returns the
  image), `list_layouts`, `list_voices`, `build` (background job), `build_status`, `cancel_build`.
- **Skill:** copy `skills/demoreel` into `~/.claude/skills/` so Claude knows the spec and the preview–fix–build loop.
- Every command takes `--json`. Every problem is structured: `code`, `chapter`, `path`, `message`, `hint`.

## How it works

| Stage | What happens |
|---|---|
| Voice | Narration is split into sentences; each is voiced, trimmed and joined with natural pauses, then loudness-normalised (−16 LUFS). Real sentence times drive subtitles and `at: {sentence: n}` reveals. |
| Slides | Rendered as HTML and captured **frame by frame** with every animation paused and seeked, so output is exact and deterministic. |
| Browser | Headless Chrome runs the steps with a visible cursor; CDP screencast frames carry browser timestamps on the same clock as the step marks, so waits are cut precisely. |
| Edit | Waits shrink to ~2 s, long clips speed up (≤ 1.8x), short ones hold their last frame; title cards and narration are laid in. |
| Join | Chapters are joined by stream copy with chapter markers, a mov_text subtitle track and faststart. |
| Package | The deck is built from the rendered slides' real geometry as native PowerPoint shapes; the player page loads nothing external. |

Everything is cached per chapter and stage under `.demoreel/`: editing one sentence re-voices only that sentence.

## Development

```sh
make check            # gofmt, golangci-lint, go test -race with coverage
make test-integration # needs ffmpeg + Chrome (+ piper)
make test-browser     # records the fixture app headless
```

## Licence

MIT (see `LICENSE`). Inter is bundled under the SIL Open Font License (`internal/slides/assets/fonts/OFL.txt`).
