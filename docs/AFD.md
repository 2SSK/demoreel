# demoreel — App Flow Document (AFD)

| | |
|---|---|
| Status | Draft v1, 2026-11-30 |
| Related | [PRD](PRD.md) (stories US-x) · [TRD](TRD.md) (mechanics) · [BS](BS.md) (data) |

How each kind of user moves through demoreel, step by step, including the failure paths.

---

## 1. Entry points

| Entry | Who | Flow |
|---|---|---|
| `demoreel init` | developer, agent | §2 |
| Edit `demo.yaml` → `validate` / `preview` | agent, developer | §3 |
| `demoreel auth export` | developer (needs a human to sign in) | §4 |
| `demoreel build` | developer, agent via shell | §5 |
| MCP tools | agent | §6 |
| `demoreel serve` / static host → `index.html` | viewer | §7 |
| `demo.pptx` | presenter | §8 |

## 2. First run

```mermaid
flowchart TD
  A[demoreel init my-demo] --> B{binaries present?}
  B -- no --> B1[print what's missing + install command per OS<br/>exit 3] --> B
  B -- yes --> C[write my-demo/demo.yaml, assets/, .gitignore]
  C --> D[print next steps:<br/>validate → preview → build]
  D --> E[demoreel build my-demo/demo.yaml]
  E --> F[out/demo.mp4 + vtt + pptx + index.html + chapters.json]
```

- `init` refuses to overwrite a non-empty folder unless `--force`.
- The example is the slides-only hello-world (3 chapters: `title`, `bullets`, `cards`) so the first build works
  with no network and no auth.
- `.gitignore` covers `.demoreel/`, `out/`, `*.state.json`.

## 3. Authoring loop (the agent's main loop)

```mermaid
flowchart TD
  W[write / edit demo.yaml] --> V[validate]
  V -- errors --> R[read each error:<br/>chapter · path · hint] --> W
  V -- ok, warnings --> WR{warning matters?} -- yes --> W
  WR -- no --> P[preview chapter]
  V -- ok --> P
  P --> L[look at PNG]
  L -- overflow, wrong layout, typo --> W
  L -- good --> M{more chapters to check?} -- yes --> P
  M -- no --> BLD[build --chapter id  or full build]
  BLD --> RPT[read build-report warnings]
  RPT -- silent stretch / speed-up capped --> W
  RPT -- clean --> DONE[share out/]
```

Steps in detail:

1. **Write.** Chapter by chapter: `id`, `title`, `narration`, then exactly one of `slide` or `browser`.
2. **Validate.** All errors at once. Example output:

   ```
   ✗ chapters[2] (id: ask) › browser[3].click
     Unknown selector kind "css". Use one of: testId, role+name, text, label, selector.
   ⚠ chapters[4] (id: deploy) › browser[1].click.selector
     Raw CSS selectors break when the page changes. Prefer testId or role+name.
   2 problems (1 error, 1 warning)
   ```
3. **Preview.** `demoreel preview demo.yaml why` → `out/preview/why.png` (final state, all reveals on). For a
   browser chapter, preview runs steps up to the first `screenshot` step (or the first `waitFor`) and returns that
   frame; it needs auth and network.
4. **Build one chapter** with `--chapter id` to check timing; output is a short `out/preview/<id>.mp4`.
5. **Full build.** Only changed chapters are redone (§5.2).
6. **Read the report.** Warnings with numbers:

   ```
   ⚠ ask: clip is 41.2 s after compressing waits; narration is 18.0 s. Sped up 1.8x (cap) — 4.1 s still silent.
     Lengthen the narration by about 4 s or remove steps.
   ```

## 3a. Choosing a voice

```
demoreel voices                          # lists installed voices: kokoro af_heart (US, F), am_michael (US, M), bf_emma (UK, F)…
demoreel say "Here's how reports work." --voice kokoro:am_michael --speed 0.95   # writes out/say.wav and plays it if possible
```

1. Audition two or three voices with a sentence from the real narration.
2. Set `voice:` in the spec. Changing voice re-synthesises narration only; slides and recordings are reused
   unless their timing changes.
3. Fix odd words with `pronounce` (spoken → written) and listen again.
4. For a customer-facing cut, switch to `provider: elevenlabs` (needs `ELEVENLABS_API_KEY`), build once; each
   sentence is cached, so later edits only pay for changed sentences.

## 4. Auth export (human in the loop)

```mermaid
sequenceDiagram
  actor U as User
  participant D as demoreel
  participant C as Chrome (headed)
  U->>D: demoreel auth export --url https://app/… --out state.json
  D->>C: launch headed, open URL
  U->>C: sign in (password, SSO, 2FA)
  alt --wait-for-url given
    C-->>D: URL matches glob
  else
    U->>D: press Enter in terminal
  end
  D->>C: storageState()
  D->>D: write state.json (0600), check git-ignore
  D-->>U: ✓ saved · ⚠ not git-ignored (if so)
  U->>U: add auth.storageState: ./state.json to the spec
```

- An agent cannot do this step; the skill tells the agent to ask the user to run it
  (`! demoreel auth export …` in Claude Code).
- Session expiry: a browser chapter that lands on a login page fails a `waitFor` with `STEP_TIMEOUT`; the error
  hint says "the page may have redirected to sign-in; re-run auth export" when the final URL differs from the
  `goto` origin path.

## 5. Build

### 5.1 Stages as the user sees them

```
demoreel build demo.yaml
✓ validate                         0.1 s
✓ narrate      6/6   (4 cached)    3.2 s
✓ slides       4/4   (3 cached)    9.8 s
✓ browser      2/2   (2 cached)    0.0 s
✓ edit         6/6   (4 cached)    7.5 s
✓ join                             1.1 s
✓ package      mp4 vtt pptx html   2.4 s
out/demo.mp4  2:41  14.2 MB  ·  6 chapters  ·  38 subtitles
⚠ 1 warning (see out/build-report.json)
```

With `--json`, one JSON line per event (stage start/end, chapter done, warning) and a final summary.

### 5.2 Incremental rebuild decision per chapter

```mermaid
flowchart TD
  A[chapter] --> N{narrate key cached?}
  N -- no --> N1[synthesise] --> K
  N -- yes --> K{kind}
  K -- slide --> S{slide key cached?}
  S -- no --> S1[record slide + still] --> E
  S -- yes --> E
  K -- browser --> BR{recording cached and not --fresh?}
  BR -- no --> B1[run steps + record] --> E
  BR -- yes --> E
  E{chapter-encode key cached?} -- no --> E1[encode chapter] --> J
  E -- yes --> J[to join]
```

Join and package always run (they're seconds) unless `--chapter` is set, in which case only the chapter preview
MP4 is written.

### 5.3 Failure paths

| Failure | What the user sees | State after |
|---|---|---|
| Spec invalid | error list, exit 2 | nothing written |
| Tool missing | which tool, install hint, exit 3 | nothing written |
| Voice engine fails on a sentence | chapter id, the sentence, stderr tail | other sentences and chapters stay cached |
| Cloud voice key missing / quota hit | `VOICE_AUTH` / `VOICE_QUOTA` + hint (set env var, or switch to `kokoro`) | nothing paid twice: finished sentences are cached |
| Browser step fails | chapter, step index, the step as written, `error.png` path, last marks | chapters finished so far are cached; rerun resumes |
| Screencast dropped frames (> 20 % gap) | `REC_FRAMES_DROPPED` warning with the gap | recording kept; suggests lowering parallelism |
| ffmpeg fails | command summary + stderr tail | partial entry not committed |
| Ctrl-C | "cancelled", exit 130 | children killed, no partial cache |

## 6. Agent over MCP

```mermaid
sequenceDiagram
  participant A as Agent
  participant M as demoreel mcp
  participant Q as Job queue
  A->>M: list_layouts
  M-->>A: layouts + fields + example per layout
  A->>A: write demo.yaml
  A->>M: validate_spec {path}
  M-->>A: {ok:false, errors:[…]}
  A->>A: fix spec
  A->>M: validate_spec {path}
  M-->>A: {ok:true, warnings:[]}
  A->>M: preview_slide {path, chapter:"why"}
  M-->>A: image/png + path
  A->>M: build {path}
  M->>Q: enqueue
  M-->>A: {jobId}
  loop until done
    A->>M: build_status {jobId}
    M-->>A: {state:"running", stage:"edit", done:4, total:6}
  end
  M-->>A: {state:"succeeded", outputs:{mp4,vtt,pptx,html}, warnings:[…]}
```

- Agents are told (in the skill) to wait between polls (e.g. 10–20 s) rather than poll in a tight loop.
- `build` on a spec with a running job returns that job's id (no duplicate builds).
- `build_status` for a failed job returns the same structured error as the CLI.
- A job interrupted by a server restart reports `interrupted`; the agent calls `build` again and the cache makes
  it cheap.

## 7. Viewer: player page

```mermaid
flowchart LR
  O[open index.html<br/>via serve or static host] --> P[poster + chapter list]
  P --> PL[press play]
  PL --> T[timeupdate → highlight current chapter,<br/>scroll it into view]
  P --> CH[click chapter] --> SEEK[seek to start, play] --> T
  P --> CC[toggle CC] --> SUB[subtitles on/off, remembered]
  P --> LINK[copy link to chapter] --> URL["…/index.html#chapter=ask"]
  URL --> O
```

- Opening `index.html` from `file://` works in Chrome/Firefox for playback; seeking needs Range support, so the
  page shows a one-line notice when served without it (detected by a failed seek on `file:` / no
  `Accept-Ranges`).
- Keyboard: Space play/pause, ←/→ 5 s, `[`/`]` previous/next chapter, `c` subtitles.
- Narrow screens: chapter list moves below the video.

## 8. Presenter: deck

1. Open `out/demo.pptx` in PowerPoint, Keynote, LibreOffice or Google Slides.
2. Slide chapters: native text boxes and shapes in theme colours, editable.
3. Browser chapters: full-bleed screenshot with the chapter title; optional title-card slide before it when the
   chapter has `card:`.
4. Presenter view shows the written narration (acronyms written normally) as notes.

## 9. Serve

```
demoreel serve out/ [--port 4173] [--host 127.0.0.1]
→ Serving out/ at http://127.0.0.1:4173/  (Range: on)
```

Ctrl-C stops it. Used by the viewer flow and by the agent to hand the user a link.

## 10. State summary

| Thing | Where | Lifetime |
|---|---|---|
| Spec | `demo.yaml` (user's repo) | user-owned |
| Auth | `state.json` (user-chosen, git-ignored) | until session expiry |
| Cache | `.demoreel/cache/` next to the spec | until `cache prune` / deleted |
| Jobs | `.demoreel/jobs/` | 7 days, pruned on server start |
| Outputs | `out/` (or `--out`) | overwritten per build |
