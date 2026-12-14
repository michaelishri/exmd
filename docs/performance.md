# Performance

How exmd's hot paths were measured, what they cost before the optimisation
pass recorded here, and where the remaining costs sit. Numbers are from a
6-core VM (i5-9500T), so treat absolutes as ±20 % and ratios as the signal.

## Running the benchmarks

Benchmarks use generated fixtures (no large testdata in the repo) mirroring
the shapes that dominate cost: a ~460 KB prose document (200 sections), a
29 KB document with 300 executable blocks, and ~230 KB of code in two
5,000-line blocks.

```sh
go test ./internal/render/ -run '^$' -bench . -benchmem
go test ./internal/tui/    -run '^$' -bench . -benchmem
go test ./internal/session/ -run '^$' -bench . -benchtime 3x -benchmem
go test ./internal/exec/   -run '^$' -bench . -benchmem
```

For a CPU profile of the colour render path:

```sh
go test -c -o /tmp/render.test ./internal/render/
/tmp/render.test -test.run '^$' -test.bench RenderBigProseDark \
   -test.benchtime 3x -test.cpuprofile /tmp/render.cpu
go tool pprof -top /tmp/render.cpu
```

## Baseline found by the audit, and what changed

| Path | Before | After | Change |
|---|---|---|---|
| `Render` dark, 460 KB prose | 919 ms, 254 MB allocs | ~234–282 ms, 254 MB | chunks render in parallel (per-worker renderers, sequential assembly; output byte-identical — guarded by `TestRenderParallelMatchesSequential`) |
| `Render` notty, same | 286 ms | ~84–93 ms | same |
| `Render` dark, 300 exec blocks (29 KB) | 247 ms, 80 MB | 58 ms, 51 MB | parallel + selected-shade rows rendered lazily for the selected block only (`render.SelectedRows`, memoised in the TUI) instead of twice per block |
| `Render` dark, 10k lines of code | 2019 ms, 2.43 GB | ~1380 ms, 1.50 GB | lazy selected rows; parallel is bounded by the two giant single chunks |
| `PaintCanvas`, 887 KB output | 705 ms, 318 MB, 4.2M allocs | 125 ms, 36 MB, 12.6k allocs | hand-rolled SGR scanner replaces the per-line regexp + parameter splits |
| TUI `View()` @140×40 | 5.6 ms, 2.7 MB/frame | ~3.3 ms, 1.6 MB/frame | footer styles derived once per theme, outline blank row rendered once, pane assembly by concatenation, canvas paint memoised on unchanged frames |
| TUI `setContent()` (11.6k lines) | 88 ms, 15.5 MB | 61 ms, 0.44 MB | `SetContentLines` instead of join+split; remaining time is the bubbles viewport rescanning every line's width per call (see below) |
| TUI relayout, geometry unchanged | 271 ms (full re-render) | 13.5 ms | render memoised on (document, width, effective theme); duplicate resize reports and same-theme settings closes skip the relayout |
| Session save while streaming | 22 ms on the UI goroutine per save | ~8 ms capture+enqueue on the UI goroutine, marshal+write in the background | `sessionWriter`: coalescing single-writer goroutine; synchronous saves at transitions flush it first so ordering holds |
| Startup orphan prune, 200 sessions | 158 ms, 48 MB | 4.6 ms, 3.4 MB (all-recent case) | the top-level `updated_at:` timestamp is scanned directly, so snapshots inside the 30-day grace skip the full decode; files without a parseable timestamp (and all candidates for removal) are still decoded exactly as before |
| `doc.Load`, 460 KB | 13.8 ms | unchanged | — |
| Exec session staging per block run | 0.11 ms of a 3.7 ms bash block | unchanged | measured negligible; left alone |
| Binary size (release) | 19 MB | 14 MB | `-s -w` added to the release `ldflags` |

## What the profiles showed (and ruled out)

- Glamour does ~81 % of `Render` time; exmd's own code (chunk splitting,
  sanitising, joining) is noise. Rendering the whole document as *one*
  glamour chunk was measured and is **not** faster (947 ms vs 911 ms) —
  glamour's cost is per content node, not per chunk — which is why the fix
  was parallelism over chunks, not fewer chunks.
- Theme colour adjustment (`AdjustForSurface` loops) and renderer
  construction are below profile noise at document scale.
- ~19 ms of the ~25 ms startup is chroma's lexer/style registry init,
  pulled in transitively by glamour (`glamour/ansi → chroma/quick` →
  all lexers). Trimming it requires replacing glamour or splitting a
  headless binary; not worth it at current startup times.

## Known remaining costs (deliberately deferred)

- **Viewport width rescan.** `setContent` still pays the bubbles
  viewport's full-document `maxLineWidth` scan on every call (~61 ms at
  11.6k lines, called per spinner tick/output batch). The fix is a small
  internal viewport that splices changed boxes and highlights selections
  at draw time; `scroll_test.go` is the safety net for its semantics.
- **`session.List`** (the `exmd resume` listing) still fully decodes every
  snapshot (~169 ms at 200) because the picker needs only counts, dates
  and cursor. Decoding a summary struct without `Lines` is the obvious
  next step.
- **Resize drags** re-render at each distinct width (now parallel, and
  duplicates are skipped, but a trailing debounce would still help on
  very large documents).
- **Theme preview** re-renders per keypress by design (live preview);
  parallel rendering bounds this, a per-chunk cache keyed by theme would
  bound it further if large documents still feel sticky.
