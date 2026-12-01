<!-- SPDX-License-Identifier: MIT OR Apache-2.0 -->

# Chart components (`src/features/charts`)

Every board tile draws its data through one component contract, so that the board, the polling and
the tiles do not depend on the chart types (SPEC 4.7, DESIGN 12.2). All twelve types of SPEC 4.7,
the number tile and the location and photo tiles are drawn here (map, location and photo in
`src/features/map`). `/help/charts` shows every type with built-in sample data.

## Contract

```tsx
import { ChartView, chartKindOf, isChartKind, type ChartData } from "../charts";

<ChartView
  kind="line"
  data={data}
  ariaLabel="気温: 折れ線グラフ。300 件のデータ。最新値 23.5（…）"
/>;
```

| Prop        | Meaning                                                                                                                                                                                                                  |
| ----------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `kind`      | A `ChartKind` (`registry.ts`): a key of `chartKinds` (drawn on one ECharts canvas) or of `tileKinds` (`gauge`, `number`, `list`, `map`, `loc`, `photo`). Test stored types with `isChartKind(chartKindOf(chart))` first. |
| `data`      | `ChartData` (`types.ts`). Only `series` is required: every kind draws something sensible from series alone; optional members add what a kind needs besides (below).                                                      |
| `ariaLabel` | Text for assistive technology. Name the fields, the number of points and the latest values.                                                                                                                              |

`SeriesInput` is one shown field: `key` (`"d1"`), `name` (field name or `dN`), `color` (from `fieldColor`),
`axis` (0 left / x, 1 right / y) and `points` (`[epoch ms, value]`, **oldest first**, hidden rows left
out). Optional `ChartData` members:

| Member      | Used by                                    | Meaning                                                                      |
| ----------- | ------------------------------------------ | ---------------------------------------------------------------------------- |
| `axes`      | time series, scatter, gauge, bar, box plot | `left` (v0\*) and `right` (v1\*) min, max, log; scatter: left = x, right = y |
| `comments`  | time series, box plot                      | `[ms, text]` marked on the lowest-numbered series that has a value           |
| `bucketMin` | time series                                | the points are aggregation buckets: no comment markers                       |
| `threshold` | timeline (a member of each `SeriesInput`)  | on/off threshold, default 0.5                                                |
| `zones`     | gauge                                      | green / yellow / red arcs in percent of the range                            |
| `rows`      | list, map                                  | whole rows oldest first (`ChartRow`: values, location, comment, hidden)      |
| `fields`    | list, map                                  | names and colours of d1..d8 (popups, columns)                                |
| `heatField` | map                                        | the field that colours the markers (falls back per SPEC 4.7)                 |
| `location`  | loc                                        | `[lng, lat]` or `null` (unset: the tile says so)                             |
| `photo`     | photo                                      | the stored photo link; share links are converted (`map/photoUrl.ts`)         |
| `edit`      | list                                       | a `RowEditor` (`pointEditor(ch)` for the owner); absent = read-only list     |

## Board tiles

`data.ts` converts a stored chart (`Schemas["Chart"]`) and its read (`Schemas["Series"]`) into
`ChartData`, so the board needs no knowledge of the types:

```ts
const kind = chartKindOf(chart); // loc and photo tiles by infotype
const params = seriesParams(chart, Intl.DateTimeFormat().resolvedOptions().timeZone);
// GET /charts/{id}/data with n/skip/date plus params: tz, bucket_min + agg (stored
// aggregation), fields=1..8 for the map.
const data = toChartData(chart, series, {
  theme, // useTheme()
  fieldName: (n) => fieldLabel(chart, n, t),
  ...(board.editable && kind === "list" ? { edit: pointEditor(chart.channel, refetch) } : {}),
});
<ChartView kind={kind} data={data} ariaLabel={...} />;
```

- An aggregated read (`bucket_min` + `agg`) answers `buckets` instead of `rows` and cannot be polled
  with `after_seq` (400): poll without the aggregation parameters and read the window again when
  rows arrive.
- Location and photo tiles have no rows: their read carries `location` or `photo`; do not show "no
  data" for them. A timeline read carries `thresholds`.
- Gauge, bar and number tiles need only the newest points.

## Adding a chart type

1. **Builder.** Write a pure function `(data: ChartData, theme: ChartTheme) => ChartOption` in its own
   file with a unit test of the option it returns (`timeseries.test.ts`, `builders.test.ts`). Builders
   never touch the DOM, so they run under Vitest without a canvas.
2. **ECharts parts.** Register the series and components it needs in `echarts.ts` (the only module
   that imports ECharts at run time) and add their option types to `ChartOption`.
3. **Registry.** Add the type to `chartKinds` in `registry.ts`, or to `tileKinds` with a component that
   `ChartView` renders. Add its option descriptors to `options.ts` (orchestrator-owned contract) and
   the labels of every `labelKey` to `chartType` / `chartOpt` in the i18n dictionaries
   (`labels.test.ts` checks them), and a sample to `samples/samples.ts`.

## Rules

- **Content Security Policy.** The server sends `style-src 'self'` without `'unsafe-inline'`
  (DESIGN 11.4). ECharts and Leaflet set element styles through the CSSOM, which the policy allows;
  HTML strings with `style` attributes are blocked. Tooltips use `renderMode: "richText"` (drawn on
  the canvas); map popups and markers are built with DOM nodes, colours set with
  `style.setProperty`. The end-to-end tests fail on any CSP violation.
- **No animation** on data updates: tiles poll and append rows, and animations would make every poll
  redraw visibly.
- **Times** are epoch milliseconds shown in the viewer's zone; the date is added when the span exceeds
  a day (`format.ts`).
- **Performance.** Point symbols are hidden above 60 points; series hold at most `read.max_rows` rows;
  the list renders only the rows in view above 200 rows. The speed check
  `/help/charts?bench=12x3000` (e2e/charts.spec.ts) draws 12 tiles of 3000 points.
- **Palettes.** `palette.ts` copies `internal/palette/{field,state,heat}.json`; `palette.test.ts` keeps
  them in step.
- `EChart` owns the instance: it is created on mount, resized with its container
  (`ResizeObserver`), updated with `setOption(option, { notMerge: true })` and disposed on unmount;
  it stamps `data-rendered-at` when a drawing finished. Do not keep references to the instance
  elsewhere.
