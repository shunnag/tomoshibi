// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { Link, Navigate, useLocation, useParams, useSearchParams } from "react-router";
import { isStatus } from "../../api";
import { ErrorBoundary } from "../../app/ErrorBoundary";
import { Alert, errorMessage } from "../../app/forms";
import { Loading } from "../../app/Loading";
import { useDocumentTitle } from "../../app/useDocumentTitle";
import { useT } from "../../i18n";
import { useMeta, useSession } from "../auth/hooks";
import { ChartTile } from "../boards/ChartTile";
import { useBoard, useBoardCharts } from "../boards/hooks";
import { chartTitle, type Chart } from "../boards/layout";
import styles from "./TilePage.module.css";

/**
 * TilePage shows one tile of a board on its own (SPEC 4.1 single-tile
 * URLs; also the view of kiosk displays). Access is the board's: a public
 * board, its owner or a kiosk session; otherwise the "private" message.
 * The legacy n= parameter sets the initial count.
 */
export function TilePage() {
  const t = useT();
  const params = useParams();
  const [query] = useSearchParams();
  const loc = useLocation();
  const id = Number.parseInt(params.id ?? "", 10);
  const chartId = Number.parseInt(params.chart ?? "", 10);
  const meta = useMeta();
  const session = useSession();
  const board = useBoard(id);
  const pollMinS = meta.data?.limits?.pollMinS ?? 5;
  const pollMaxS = meta.data?.limits?.pollMaxS ?? 300;
  const charts = useBoardCharts(id, pollMinS, pollMaxS);
  const found = charts.data?.find((c) => c.id === chartId);
  const n = Number.parseInt(query.get("n") ?? "", 10);
  const chart: Chart | undefined =
    found && Number.isInteger(n) && n >= 1 ? { ...found, options: { ...found.options, n } } : found;
  useDocumentTitle(chart ? chartTitle(chart, t) : t.tilePage.title);

  if (board.isPending || session.isPending || (board.isSuccess && charts.isPending)) {
    return <Loading />;
  }
  if (board.isError) {
    if (isStatus(board.error, 404, 403, 401)) {
      if (!session.data) {
        return (
          <Navigate to={"/login?next=" + encodeURIComponent(loc.pathname + loc.search)} replace />
        );
      }
      return <Alert>{t.tilePage.notFound}</Alert>;
    }
    return <Alert>{errorMessage(t, board.error)}</Alert>;
  }
  if (charts.isError) {
    return <Alert>{errorMessage(t, charts.error)}</Alert>;
  }
  if (!chart) {
    return <Alert>{t.tilePage.notFound}</Alert>;
  }
  return (
    <section className={styles.page}>
      <div className={styles.tile} data-chart={chart.id}>
        <ErrorBoundary
          fallback={(retry) => (
            <p role="alert">
              {t.chart.error}{" "}
              <button type="button" className="small" onClick={retry}>
                {t.app.retry}
              </button>
            </p>
          )}
        >
          <ChartTile
            chart={chart}
            poll={{ minS: pollMinS, maxS: pollMaxS }}
            editable={board.data.editable}
          />
        </ErrorBoundary>
      </div>
      <p className={styles.back}>
        <Link to={"/boards/" + String(id)}>{t.tilePage.board}</Link>
      </p>
    </section>
  );
}
