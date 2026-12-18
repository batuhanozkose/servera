Refs #153 (PR 2 of 2: frontend `LogsPage` rendering optimization without virtualization; backend session debouncing is a separate PR).

Implements the two non-virtualizing steps requested on #153 before considering list virtualization:

1. **`React.memo` on `LogRow` + stable `useCallback` selection handler.** Replaces the per-row inline `onClick={() => setSelected(...)}` closure with a stable `toggleSelect(id)` callback so appending a live-tail batch only renders the newly arrived rows, and switching the selected line while the detail drawer is open only re-renders the two affected rows.
2. **`content-visibility: auto` with `contain-intrinsic-block-size: auto 18px`.** Lets the browser skip style recalculation, layout, and paint for off-screen rows while keeping every row in the DOM. Using `18px` content-box height (+ `py-1.5` 12 px padding = `30px` border-box, matching the measured `29.4px` single-line height) and the `auto` keyword preserves rendered heights for wrapped multi-line rows once visited.

## Before / After Performance Profile at 5,000 Lines

Measured in headless Google Chrome 159 (`1440×900`) against a production Vite build (`react-dom/profiling` + Chrome DevTools Protocol `Performance.getMetrics`) rendering 5,000 realistic `LogRecord` rows (~85,036 DOM nodes, including 14% multi-line wrapped rows and structured attributes):

| Scenario (5,000 lines / ~85k DOM nodes) | Metric | Before | After | Improvement |
| :--- | :--- | :--- | :--- | :--- |
| Initial 5,000-line mount | `RecalcStyleDuration` | **699.59 ms** | **47.40 ms** | **-93.2% (14.8× faster)** |
| Initial 5,000-line mount | `LayoutDuration` | **1,226.13 ms** | **299.63 ms** | **-75.6% (4.1× faster)** |
| Initial 5,000-line mount | Wall time to first paint | **5,102.5 ms** | **2,325.6 ms** | **-54.4% (2.2× faster)** |
| Live-tail append (+50 lines, avg of 2 ticks) | React `<Profiler>` commit | **590.65 ms** | **8.70 ms** | **-98.5% (67.9× faster)** |
| Live-tail append (+50 lines, 2 ticks total) | Chrome `ScriptDuration` | **3,225.03 ms** | **41.34 ms** | **-98.7% (78.0× faster)** |
| Live-tail append (+50 lines, 2 ticks total) | Chrome `LayoutDuration` | **69.23 ms** | **48.79 ms** | **-29.5%** |
| Row selection toggle (10 clicks, detail open) | React `<Profiler>` commit avg | **656.72 ms** | **6.47 ms** | **-99.0% (101× faster)** |
| Row selection toggle (10 clicks, detail open) | Chrome `ScriptDuration` | **9,383.82 ms** | **122.45 ms** | **-98.7% (76.6× faster)** |
| Row selection toggle (10 clicks, detail open) | Total wall time (10 clicks) | **20,161.3 ms** (`2.02 s/click`) | **493.0 ms** (`49 ms/click`) | **-97.6% (40.9× faster)** |
| Scroll across 5,000 rows (20 jumps) | Total wall time | **835.0 ms** | **840.1 ms** | Neutral (~42 ms/jump) |

### List Behaviors Verified in Chrome 159 (All Preserved)

- **Browser find (`⌘F` / `window.find`)**: off-screen line `#106` remains in the DOM and is matched by `window.find`.
- **Multi-line text selection**: selecting across rows `#2500`–`#2504` returns the full multi-line text.
- **Permalink `scrollIntoView({ block: 'center' })`**: jumping to `#log-2500` positions the row cleanly inside the viewport.
- **Load older lines scroll anchoring**: prepending 300 older lines preserves `scrollHeight - scrollTop` within **1 px**.
- **Variable-height rows & compact split-pane**: wrapped stack traces and the side-by-side detail view render cleanly with zero clipping or overlap.

## What Changed

- `web/src/features/logs/LogsPage.tsx`: wrapped `LogRow` in `React.memo`, stabilized selection toggling with `useCallback`, and added `[content-visibility:auto] [contain-intrinsic-block-size:auto_18px]`.
- `web/src/features/logs/LogRow.test.ts`: Vitest coverage confirming `LogRow` is memoized and emits the `content-visibility` and `contain-intrinsic-block-size` classes.
- `CHANGELOG.md`: added entry under `Unreleased → Changed`.

## Verification

- `npm run lint` — 0 errors (clean on modified files)
- `npm run typecheck` — **PASS**
- `npm run test` — **PASS** (17 files, 87 tests)
- `npm run build` — **PASS**
- Chrome 159 5,000-line before/after profile and visual check — **PASS**
