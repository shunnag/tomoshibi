// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useState, type CSSProperties } from "react";
import { Link, Navigate, useLocation, useParams } from "react-router";
import { isStatus } from "../../api";
import { ErrorBoundary } from "../../app/ErrorBoundary";
import { Alert, errorMessage } from "../../app/forms";
import { Loading } from "../../app/Loading";
import { useDocumentTitle } from "../../app/useDocumentTitle";
import { fmt, useT } from "../../i18n";
import type { Messages } from "../../i18n/ja";
import { useMeta, useSession } from "../auth/hooks";
import { BoardEditor } from "./BoardEditor";
import { ChartTile } from "./ChartTile";
import { useBoard, useBoardCharts } from "./hooks";
import { tileOrder, tilePlacement, type Chart } from "./layout";
import { useMediaQuery } from "./useMediaQuery";
import styles from "./BoardPage.module.css";

function boardTitle(
  b: { id: number; name: string; channel?: number | null },
  charts: readonly Chart[] | undefined,
  t: Messages,
): string {
  if (b.name) {
    return b.name;
  }
  const channelName = charts?.find((c) => c.channel === b.channel)?.channelName ?? "";
  if (b.channel) {
    return fmt(t.board.channelBoard, {
      name: channelName === "" ? fmt(t.channels.untitled, { id: b.channel }) : channelName,
    });
  }
  return fmt(t.board.untitled, { id: b.id });
}

/**
 * BoardPage shows a board (SPEC 4.5): a 12-column grid of square cells, each
 * tile at its stored position and width with the board's one tile height;
 * one column ordered by (top, left) below 430 px of width.
 */
export function BoardPage() {
  const t = useT();
  const id = Number.parseInt(useParams().id ?? "", 10);
  const loc = useLocation();
  const meta = useMeta();
  const session = useSession();
  const board = useBoard(id);
  const pollMinS = meta.data?.limits?.pollMinS ?? 5;
  const pollMaxS = meta.data?.limits?.pollMaxS ?? 300;
  const charts = useBoardCharts(id, pollMinS, pollMaxS);
  const title = board.data ? boardTitle(board.data, charts.data, t) : undefined;
  useDocumentTitle(title);
  // Editing needs a wide screen (SPEC 4.5); "?edit" opens it at once.
  const wide = useMediaQuery("(min-width: 720px)");
  const [editing, setEditing] = useState(() => new URLSearchParams(loc.search).has("edit"));

  if (board.isPending || session.isPending) {
    return <Loading />;
  }
  if (board.isError) {
    if (isStatus(board.error, 404, 403, 401)) {
      if (!session.data) {
        // Anonymous visitors log in and come back (SPEC 4.5).
        return <Navigate to={"/login?next=" + encodeURIComponent(loc.pathname)} replace />;
      }
      return <Alert>{t.board.notFound}</Alert>;
    }
    return <Alert>{errorMessage(t, board.error)}</Alert>;
  }
  const b = board.data;
  const poll = { minS: pollMinS, maxS: pollMaxS };
  const tiles = charts.data ? tileOrder(charts.data) : [];
  const edit = editing && wide && b.editable;
  return (
    <section>
      <div className={styles.head}>
        <h1>{title}</h1>
        {!b.editable && <span className={styles.badge}>{t.board.readOnly}</span>}
        {b.editable && (
          <nav className={styles.ownerNav} aria-label={t.boardPage.ownerMenu}>
            {wide && (
              <button
                type="button"
                className={edit ? "primary" : undefined}
                aria-pressed={edit}
                onClick={() => {
                  setEditing(!edit);
                }}
              >
                {edit ? t.boardPage.doneEditing : t.boardPage.edit}
              </button>
            )}
            <Link to={"/boards/" + String(b.id) + "/settings"}>{t.boardPage.settings}</Link>
            <Link to={"/boards/" + String(b.id) + "/share"}>{t.boardPage.share}</Link>
          </nav>
        )}
      </div>
      {b.description && (
        <details className={styles.info}>
          <summary>{t.board.info}</summary>
          <p className={styles.desc}>{b.description}</p>
        </details>
      )}
      {charts.isPending && <Loading />}
      {charts.isError && <Alert>{errorMessage(t, charts.error)}</Alert>}
      {edit && charts.data && <BoardEditor board={b} charts={charts.data} />}
      {!edit && charts.data?.length === 0 && (
        <div className="card">
          <p>{t.board.empty}</p>
          {b.editable && <p className="muted">{t.board.emptyOwner}</p>}
        </div>
      )}
      {!edit && tiles.length > 0 && (
        <div className={styles.gridWrap}>
          {b.background && (
            <img
              className={styles.background}
              src={b.background}
              alt=""
              referrerPolicy="no-referrer"
            />
          )}
          <ul className={styles.grid} aria-label={t.board.gridLabel}>
            {tiles.map((c) => {
              const p = tilePlacement(c, b.chartHeight);
              return (
                <li
                  key={c.id}
                  className={styles.tile}
                  data-chart={c.id}
                  data-left={c.left}
                  data-top={c.top}
                  data-width={c.width}
                  data-height={b.chartHeight}
                  style={
                    {
                      "--col": p.column,
                      "--span": p.span,
                      "--row": p.row,
                      "--rows": p.rows,
                      "--z": p.z,
                      "--alpha": p.opacity,
                    } as CSSProperties
                  }
                >
                  <ErrorBoundary
                    fallback={(retry) => (
                      <p className={styles.tileNote} role="alert">
                        {t.chart.error}{" "}
                        <button type="button" className="small" onClick={retry}>
                          {t.app.retry}
                        </button>
                      </p>
                    )}
                  >
                    <ChartTile
                      chart={c}
                      poll={poll}
                      editable={b.editable}
                      expandHref={"/boards/" + String(b.id) + "/tiles/" + String(c.id)}
                    />
                  </ErrorBoundary>
                </li>
              );
            })}
          </ul>
        </div>
      )}
    </section>
  );
}
