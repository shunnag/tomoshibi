<!-- SPDX-License-Identifier: MIT OR Apache-2.0 -->

# Chart components (`src/features/charts`)

Every board tile draws its data through one component contract, so that later packages add chart
types (SPEC 4.7, DESIGN 12.2) without touching the board, the polling or the tiles.

## Contract

```tsx
import { ChartView, isChartKind, type ChartData } from "../charts";

<ChartView
  kind="line"
  data={data}
  ariaLabel="気温: 折れ線グラフ。300 件のデータ。最新値 23.5（…）"
/>;
```

| Prop        | Meaning                                                                                                                                                                                                                                                                                                                 |
| ----------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `kind`      | A key of `chartKinds` (`registry.ts`); test unknown chart types with `isChartKind(type)` first. A tile whose type is not registered says so instead of failing.                                                                                                                                                         |
| `data`      | `ChartData` (`types.ts`): one `SeriesInput` per shown field with `key` (`"d1"`), `name` (field name or `dN`), `color` (from `fieldColor`), `axis` (0 left, 1 right) and `points` (`[epoch ms, value]`, **oldest first**). Hidden rows are already removed by the server; the tile reverses the API's newest-first rows. |
| `ariaLabel` | Text for assistive technology: the chart is an image (`role="img"`) and the canvas has no other text. Name the fields, the number of points and the latest values.                                                                                                                                                      |

The component reads the chrome colours of the active theme (`useChartTheme`: CSS custom properties
`--text`, `--chart-axis`, `--chart-grid`, `--surface`, plus `mode`) and rebuilds the option when the
theme, the data or the kind changes. Field colours come from `fieldColor(index, n, theme)` in
`palette.ts`, a copy of `internal/palette/field.json` that `palette.test.ts` keeps in step; colour 12
(black) is drawn light on the dark theme.

## Adding a chart type

1. **Builder.** Write a pure function `(data: ChartData, theme: ChartTheme) => ChartOption` in its own
   file (for example `column.ts`) with a unit test of the option it returns (`line.test.ts` is the
   model). Builders never touch the DOM, so they run under Vitest without a canvas.
2. **ECharts parts.** Register the series and components it needs in `echarts.ts` (the only module
   that imports ECharts, so that the bundle contains only what is registered) and add their option
   types to `ChartOption`.
3. **Registry.** Add the type to `chartKinds` in `registry.ts`. The key is the stored chart `type`
   (SPEC 2.7).
4. If the type needs inputs other than series (gauge zones, thresholds, state colours), extend
   `ChartData` with optional members rather than adding props to `ChartView`.

Types that are not drawn with ECharts (`list`, `map`, `number`, location and photo tiles) get their
own component next to `ChartView` and the tile chooses between them; they share `ChartData` where
that fits.

## Rules

- **Content Security Policy.** The server sends `style-src 'self'` without `'unsafe-inline'`
  (DESIGN 11.4). ECharts sets element styles through the CSSOM, which the policy allows, but HTML
  tooltips would insert `style` attributes, which it blocks. Use `tooltip.renderMode: "richText"`
  (drawn on the canvas). The end-to-end test fails on any CSP violation.
- **No animation** on data updates: tiles poll and append rows, and animations would make every poll
  redraw visibly.
- **Times** are epoch milliseconds; ECharts formats the time axis in the viewer's zone.
- **Performance.** Point symbols are hidden above 60 points; series hold at most `read.max_rows` rows.
- `EChart` owns the instance: it is created on mount, resized with its container
  (`ResizeObserver`), updated with `setOption(option, { notMerge: true })` and disposed on unmount.
  Do not keep references to the instance elsewhere.
