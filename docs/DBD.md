# demoreel — Design Brief Document (DBD)

| | |
|---|---|
| Status | Draft v1, 2026-11-30 |
| Scope | Everything demoreel *draws*: slide layouts, title cards, cursor and highlight overlays, the player page, the deck, and the CLI's own output |
| Source | Visual language worked out in a private hand-built demo; neutral defaults here |

---

## 1. Design intent

Demos made with demoreel should look **calm, legible and engineered**: one idea per slide, large type, generous
space, colour used to mean something (one accent, a few semantic hues), motion only to pace the narration.
Viewers watch at 1x, often in a small window or a shared screen, so everything must read at 50 % size.

Principles:

1. **Narration leads, the screen follows.** Items appear as they're spoken; nothing moves without a reason.
2. **Readable at half size.** Minimum on-video text 17 px at 1600×900 (≈ 9 px at 800 wide).
3. **One accent.** The theme accent marks kickers, active states and the cursor ripple. Everything else is ink and
   neutrals plus up to four semantic colours.
4. **The same content, three surfaces.** Video slide, deck slide and preview PNG share layout, type scale and
   colours.
5. **Never fake the product.** Overlays (cursor, highlight) sit on top of the real page and are clearly overlays.

## 2. Canvas and grid

- Default canvas **1600 × 900** (16:9). All sizes below are in px at this canvas and scale linearly for other sizes.
- Safe area: padding **70 px top/bottom, 90 px left/right** → content box 1420 × 760.
- Grid: 12 columns, 24 px gutters inside the content box. Card layouts use 2, 3 or 4 equal columns.
- Bottom 120 px stays light when subtitles are likely to be burned in by a player; `foot` text sits above it.

## 3. Theme tokens

Spec input: `theme: { accent, font, mode? }`. Everything else is derived; authors can override any token under
`theme.tokens`.

| Token | Default (light) | Role |
|---|---|---|
| `--bg` | `#f5f7fb` | slide background |
| `--card` | `#ffffff` | card surface |
| `--ink` | `#0f172a` | headings, primary text |
| `--muted` | `#475569` | body text |
| `--line` | `#dbe2ee` | borders, dividers |
| `--accent` | `#7c3aed` (spec `theme.accent`) | kicker, active, ripple, highlight ring |
| `--accent-soft` | accent at 12 % on `--bg` | chips, active row background |
| `--accent-ink` | accent darkened to ≥ 4.5:1 on `--accent-soft` | chip text |
| `--c1` `--c2` `--c3` `--c4` | `#2563eb` `#15925a` `#64748b` `#b45309` | semantic series (diagram groups, card top borders, stats) |
| `--good` / `--warn` | `#15925a` / `#b45309` | "now:" lines, check / todo marks |
| `--code-bg` / `--code-ink` | `#0f172a` / `#e2e8f0` | code layout |
| `--card-shadow` | `0 6px 24px rgba(15,23,42,.06)` | card elevation |
| `--radius` | 18 px (cards), 14 px (code, images), 999 px (tags) | |

Derived values are computed in `theme.go` (OKLCH lightness steps) and checked for contrast at build time; a theme
accent that fails 3:1 against `--bg` triggers `THEME_LOW_CONTRAST` with a suggested darker shade.

`mode: dark` swaps to: `--bg #0b1220`, `--card #111a2c`, `--ink #e5ecf6`, `--muted #9fb0c8`, `--line #23314a`.

## 4. Typography

Font: **Inter** (bundled, OFL), fallbacks `"Noto Sans", "Liberation Sans", sans-serif`. Mono: **DejaVu Sans Mono**
→ `"Liberation Mono", monospace`. Tabular numbers on stats and timestamps.

| Style | Size / line-height | Weight | Tracking | Use |
|---|---|---|---|---|
| Display | 96 / 1.05 | 800 | −0.02em | `title` layout heading |
| H1 | 58 / 1.08 | 800 | −0.02em | slide heading |
| Kicker | 20 / 1.2, uppercase | 700 | 0.14em | above heading, accent colour |
| H2 | 26 / 1.25 | 700 | 0 | card title, step title |
| Body | 22 / 1.45 | 400 | 0 | bullets, card body (`--muted`) |
| Big number | 46–72 / 1.0 | 800 | −0.02em | `stats` layout |
| Code | 17 / 1.5 | 400 | 0 | `code` layout |
| Tag | 15, uppercase | 700 | 0.08em | pills |
| Foot | 18 / 1.4 | 400 | 0 | source, footnote |

Text limits (validated as warnings, `SLIDE_TEXT_LONG`): heading ≤ 60 chars, bullet ≤ 110, card body ≤ 160,
≤ 6 bullets, ≤ 4 cards, ≤ 5 steps, ≤ 4 stats, code ≤ 18 lines × 80 cols. Overflow beyond the content box is
detected at render (element bounds) and reported as `SLIDE_OVERFLOW` with the offending item.

## 5. Layouts

Each layout: purpose, structure, reveal order. `K` = kicker, `H` = heading.

| Layout | Structure | Reveal order |
|---|---|---|
| `title` | vertically centred: optional bar-motif (5 rising bars in `--c1..c4` + accent), K, Display, subtitle (32 px), tag row | motif grows at 0; K 0.02, H 0.04, subtitle 0.25, tags 0.55 |
| `bullets` | K, H, list (left 7 cols) + optional image/aside (right 5 cols) | K+H, then bullets evenly |
| `cards` | K, H, 2–4 cards in a row; each: optional tag, H2, body, optional `then:` line under a dashed divider in `--good` | K+H, then each card; its `then` line 35 % of the gap later |
| `steps` | K, H, numbered horizontal steps (44 px ink circle with white numeral), connecting line | steps left to right, connector draws with each |
| `stats` | K, H, 2–4 big numbers with labels, optional delta chip | each stat counts up from 0 over 0.8 s when it appears |
| `code` | K, H, dark code block (≤ 18 lines), optional line highlights (accent bar at left) | block at once; highlighted lines step through |
| `diagram` | K, H, nodes (rounded boxes, group colour on top border) + edges (2 px, arrowheads; `flow: true` → animated dashes) laid out by rank (left→right, Dagre-like) | nodes by rank, then edges |
| `image` | K, H, image (contain, radius 14, shadow) + caption | image, then caption |
| `html` | author markup inside the safe area with theme CSS vars available | elements with `data-at` |

Layout visuals at a glance (1600 × 900):

```
title                         cards                            steps
┌──────────────────────────┐  ┌──────────────────────────┐     ┌──────────────────────────┐
│                          │  │ KICKER                   │     │ KICKER                   │
│   ▂▅▃█▆                  │  │ Heading on one line      │     │ Heading                  │
│   PRODUCT TOUR           │  │ ┌──────┐┌──────┐┌──────┐ │     │  ①────②────③────④        │
│   Big Display Title      │  │ │ Tag  ││      ││      │ │     │ Title Title Title Title  │
│   subtitle line          │  │ │ Head ││      ││      │ │     │ body  body  body  body   │
│   [tag] [tag]            │  │ │ body ││      ││      │ │     │                          │
│                          │  │ │┄┄┄┄┄┄││      ││      │ │     │                          │
│                          │  │ │Now: …││      ││      │ │     │ foot                     │
└──────────────────────────┘  └──────────────────────────┘     └──────────────────────────┘
```

## 6. Motion

| Element | Motion | Timing |
|---|---|---|
| Reveal (default) | opacity 0→1, translateY 18 px→0 | 0.7 s, `ease` |
| Reveal `pop` | opacity, scale 0.92→1 | 0.7 s, `cubic-bezier(.2,.8,.2,1)` |
| Title bars | height 0→final | 1.4 s, staggered 0.15 s |
| Diagram flow edge | dash offset loop | 1.1 s linear, infinite |
| Stat count-up | number tween | 0.8 s ease-out |
| Cursor move | ease-out along a slight arc | 250–700 ms by distance |
| Click ripple | accent ring 0→36 px, opacity 0.5→0 | 400 ms |
| Highlight | 3 px accent outline + 12 px soft glow, fade in/out 200 ms | default 1.5 s |
| Chapter card | title fades up; "LIVE" dot blinks for browser chapters | 3.0 s total |

No motion starts during the 0.4 s narration lead except the slide's first element. Nothing loops on a slide
except flow edges and the LIVE dot.

## 7. Title card (`card:`)

- Full-bleed gradient `linear-gradient(135deg, #0f172a, #1e293b)` (fixed dark regardless of theme mode).
- Centred: chapter number line (24 px, uppercase, 0.2em, accent lightened to 75 % OKLCH lightness),
  title (72 px, 800, white), subtitle (26 px, `#cbd5e1`).
- Browser chapters add a **LIVE** badge: 14 px red dot (`#ef4444`, blinking 1 s) + "LIVE DEMO" (20 px, 0.12em,
  `#fca5a5`).

## 8. Overlays on recorded pages

- **Cursor:** 28 px macOS-style arrow, white fill, 1.5 px `#0f172a` stroke, soft drop shadow; always above page
  content, never intercepts events. Hidden until the first pointer action.
- **Click ripple:** accent ring (§6).
- **Typing:** no overlay; the real input shows the text. Typing cadence 35–60 ms per character.
- **Highlight:** accent ring with 6 px offset from the element's box and 10 px radius; dims nothing else (no
  spotlight in v1).
- **No sync flash:** frame timing comes from CDP screencast timestamps, so nothing extra is ever drawn on the page.

## 9. Player page (`index.html`)

Layout (≥ 900 px): header (kicker, title, description, tag row) → two-column player: video (fluid, radius 14,
shadow `0 10px 30px rgba(15,23,42,.18)`) + chapter list (320 px, scrollable, max 70vh). < 900 px: one column, chapter
list below the video.

| Part | Design |
|---|---|
| Header | kicker in accent, uppercase 13 px; title `clamp(28px, 4vw, 42px)`, −0.02em; description `--muted`; tags: total length, chapter count, "Subtitles: CC" |
| Chapter row | grid `52px 1fr`: start time (tabular, muted, 14 px) + title; LIVE marker for browser chapters (11 px red, bold) |
| Row states | hover: `--accent-soft` bg; current: `--accent-soft` + 2 px accent outline; focus-visible: same outline + offset |
| Controls | native `<video controls>`; CC via native track menu plus a page-level toggle that persists in `localStorage` (wrapped in try/catch) |
| Footer | "Made with demoreel", links to `demo.pptx` and `demo.vtt` downloads |
| Theming | tokens on `:root`; dark mode via `prefers-color-scheme` guarded by `:root:not([data-theme="light"])` and again for `[data-theme="dark"]`; explicit `body` background |
| Responsive | 16 px side gutter, no horizontal scroll at 360 px |

Accessibility: chapter list is a `<nav aria-label="Chapters">` of `<button>`s; current chapter has
`aria-current="true"`; all colours meet 4.5:1 for text; keyboard shortcuts listed in a `<details>` under the
video.

## 10. Deck (`demo.pptx`)

- 16:9 (13.333 × 7.5 in). Same tokens: px → in at 1/120.
- Master: `--bg` background, small footer with demo title and slide number (12 pt, muted).
- Slide chapters: native text boxes per element in the same positions; card borders as shapes; diagram edges as
  connectors. Reveal timing is **not** exported as PowerPoint animations in v1 (keeps slides editable and
  predictable); everything shows at once.
- Browser chapters: full-bleed screenshot, a translucent ink strip at the bottom with the chapter title (white,
  24 pt), optional card slide before it.
- Notes: written narration, then a line "Chapter n of N · mm:ss in video".
- Font set to Inter; if not installed the viewer falls back — the doc and the skill say to install Inter for
  pixel-faithful decks.

## 11. CLI output

- Symbols: `✓` success (green), `✗` error (red), `⚠` warning (yellow), `·` separators; colour off when not a TTY or
  `NO_COLOR` is set.
- One line per stage with counts, cache hits and seconds, aligned (see AFD §5.1). Spinner only on TTY.
- Errors: first line `✗ chapters[i] (id: x) › path`, second line message, third line hint, indented 2 spaces.
- `--json`: no colour, no spinner, one object per line.

## 12. Deliverables for design sign-off

1. `examples/hello-world` rendered previews for all nine layouts, light and dark.
2. A title card (slide and live variants) still.
3. A 10 s browser clip from the fixture page showing cursor, ripple, typing and highlight.
4. Player page screenshots at 1440 px and 375 px, light and dark.
5. The hello-world deck opened in PowerPoint and Google Slides (screenshots).
