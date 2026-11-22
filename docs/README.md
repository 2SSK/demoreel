# demoreel docs

Derived from [`../PLAN.md`](../PLAN.md). v2 (2026-11-30): Go implementation, Kokoro voice, confidential
reference content removed.

| Doc | What it answers |
|---|---|
| [PRD.md](PRD.md) — Product Requirements | Who it's for, what it must do (FR/NFR IDs), success metrics, milestones, decisions |
| [TRD.md](TRD.md) — Technical Requirements | Go stack, architecture, voice pipeline, frame-stepped slides, CDP screencast, wait compression, PPTX writer, cache, security, testing |
| [AFD.md](AFD.md) — App Flow | Step-by-step flows for init, authoring loop, choosing a voice, auth export, build, MCP jobs, player, deck — with failure paths |
| [DBD.md](DBD.md) — Design Brief | Theme tokens, type scale, the nine layouts, motion, overlays, player page and deck design |
| [BS.md](BS.md) — Background Schema | Every data structure as Go types: spec, cache manifests, marks and frames, chapters.json, build report, MCP I/O, jobs, error codes |
| [IP.md](IP.md) — Implementation Plan | Phased TDD task list with exit checks, estimates (~30 days), spikes, traceability |
