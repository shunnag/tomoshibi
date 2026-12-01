// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useQueryClient } from "@tanstack/react-query";
import {
  useEffect,
  useId,
  useRef,
  useState,
  type CSSProperties,
  type KeyboardEvent,
  type PointerEvent,
} from "react";
import { ConfirmDialog } from "../../app/ConfirmDialog";
import { Alert, errorMessage } from "../../app/forms";
import { fmt, useT } from "../../i18n";
import { useMeta } from "../auth/hooks";
import { chartLabel } from "../charts/labels";
import { ChartDialog, type ChartDialogMode } from "./ChartDialog";
import { specOf } from "./chartForm";
import {
  cells,
  clampHeight,
  defaultTileWidth,
  firstFree,
  keyGesture,
  maxChartHeight,
  minChartHeight,
  moveBy,
  pitchOf,
  resizeBy,
  sameRect,
  type Rect,
} from "./editor";
import { boardKeys, saveLayout, useDeleteChart, type Board, type LayoutInput } from "./hooks";
import {
  chartTitle,
  fieldLabel,
  shownFields,
  tileOrder,
  tilePlacement,
  type Chart,
} from "./layout";
import styles from "./BoardPage.module.css";
import ed from "./BoardEditor.module.css";

type TileID = number | "new";

interface Preview {
  id: TileID;
  rect: Rect;
  height: number;
}

interface Gesture extends Preview {
  resize: boolean;
  x: number;
  y: number;
  pitch: number;
  pointer: number;
}

const rectOf = (c: Chart): Rect => ({ left: c.left, top: c.top, width: c.width });

/** Delay of a keyboard or height change before it is saved (one request for a burst). */
const keyDelayMs = 400;

/**
 * BoardEditor is the editing mode of a board (SPEC 4.5): tiles are moved by
 * dragging their handle and resized from the bottom-right corner (snapped
 * to the grid, minimum 2 x 2 cells; a resize sets the board's one tile
 * height), or with the arrow keys on the handles. Each gesture is saved
 * with one layout request. "Add chart" places a placeholder tile in the
 * first free area that can be moved and resized before its settings are
 * entered.
 */
export function BoardEditor({ board, charts }: { board: Board; charts: readonly Chart[] }) {
  const t = useT();
  const qc = useQueryClient();
  const meta = useMeta();
  const keysHelp = useId();
  const grid = useRef<HTMLUListElement>(null);
  const gesture = useRef<Gesture | null>(null);
  const pending = useRef<{ tiles: Map<number, Rect>; height?: number; timer?: number }>({
    tiles: new Map(),
  });
  const chain = useRef<Promise<unknown>>(Promise.resolve());
  const [drag, setDrag] = useState<Preview | null>(null);
  const [placeholder, setPlaceholderState] = useState<{ rect: Rect; height: number } | null>(null);
  const placeholderNow = useRef<{ rect: Rect; height: number } | null>(null);
  const setPlaceholder = (p: { rect: Rect; height: number } | null) => {
    placeholderNow.current = p;
    setPlaceholderState(p);
  };
  const [dialog, setDialog] = useState<ChartDialogMode | null>(null);
  const [deleting, setDeleting] = useState<Chart | null>(null);
  const [status, setStatus] = useState("");
  const [error, setError] = useState("");
  // The text of the height input while it is being edited; null shows the board's height.
  const [heightDraft, setHeightDraft] = useState<string | null>(null);
  const del = useDeleteChart(board.id);
  const height = board.chartHeight;
  const maxCharts = meta.data?.limits?.maxCharts ?? 12;
  const full = maxCharts > 0 && charts.length >= maxCharts;
  const tiles = tileOrder(charts);

  const flush = () => {
    const p = pending.current;
    clearTimeout(p.timer);
    if (p.tiles.size === 0 && p.height === undefined) {
      return;
    }
    const body: LayoutInput = {};
    if (p.tiles.size > 0) {
      body.tiles = [...p.tiles].map(([chart, r]) => ({ chart, ...r }));
    }
    if (p.height !== undefined) {
      body.chartHeight = p.height;
    }
    pending.current = { tiles: new Map() };
    const id = board.id;
    chain.current = chain.current
      .then(() => saveLayout(id, body))
      .then(
        (b) => {
          qc.setQueryData(boardKeys.board(id), b);
        },
        (err: unknown) => {
          setError(errorMessage(t, err));
          void qc.invalidateQueries({ queryKey: boardKeys.board(id) });
          void qc.invalidateQueries({ queryKey: boardKeys.charts(id) });
        },
      );
  };
  // Leaving the editor saves what is still waiting.
  const flushRef = useRef(flush);
  useEffect(() => {
    flushRef.current = flush;
  });
  useEffect(
    () => () => {
      flushRef.current();
    },
    [],
  );

  const announce = (r: Rect, h: number) => {
    setStatus(
      fmt(t.boardEdit.position, { col: r.left + 1, row: r.top + 1, width: r.width, height: h }),
    );
  };

  /** commit applies a gesture at once and saves it after delay ms. */
  const commit = (id: TileID, rect: Rect, h: number, delay: number) => {
    setError("");
    announce(rect, h);
    if (id === "new") {
      setPlaceholder({ rect, height: h });
      return;
    }
    qc.setQueryData<Chart[]>(boardKeys.charts(board.id), (old) =>
      old?.map((c) => (c.id === id ? { ...c, ...rect } : c)),
    );
    const p = pending.current;
    p.tiles.set(id, rect);
    // Compare with the height not saved yet: renders can lag behind key presses.
    if (h !== (p.height ?? height)) {
      p.height = h;
      qc.setQueryData<Board>(boardKeys.board(board.id), (old) =>
        old ? { ...old, chartHeight: h } : old,
      );
    }
    clearTimeout(p.timer);
    p.timer = window.setTimeout(flush, delay);
  };

  const commitHeight = (h: number) => {
    const v = clampHeight(h);
    if (v === (pending.current.height ?? height)) {
      return;
    }
    setError("");
    const p = pending.current;
    p.height = v;
    qc.setQueryData<Board>(boardKeys.board(board.id), (old) =>
      old ? { ...old, chartHeight: v } : old,
    );
    clearTimeout(p.timer);
    p.timer = window.setTimeout(flush, keyDelayMs);
  };

  const pitch = (): number => {
    const g = grid.current;
    if (!g) {
      return 0;
    }
    return pitchOf(g.clientWidth, Number.parseFloat(getComputedStyle(g).columnGap) || 0);
  };

  const preview = (g: Gesture, e: PointerEvent): Preview => {
    const dx = cells(e.clientX - g.x, g.pitch);
    const dy = cells(e.clientY - g.y, g.pitch);
    if (g.resize) {
      return { id: g.id, ...resizeBy(g.rect, g.height, dx, dy) };
    }
    return { id: g.id, rect: moveBy(g.rect, dx, dy), height: g.height };
  };

  /** current returns the stored position of a tile (or the placeholder) and its height. */
  const current = (id: TileID): { rect: Rect; height: number } | null => {
    // Changes not saved yet win over the rendered state: key presses can
    // arrive faster than the page renders.
    if (id === "new") {
      return placeholderNow.current ?? placeholder;
    }
    const c = charts.find((x) => x.id === id);
    const h = pending.current.height ?? height;
    return c ? { rect: pending.current.tiles.get(id) ?? rectOf(c), height: h } : null;
  };
  /** target reads which tile a handle belongs to (data-tile) and whether it resizes (data-resize). */
  const target = (el: HTMLElement): { id: TileID; resize: boolean } | null => {
    const raw = el.dataset.tile;
    if (raw === undefined) {
      return null;
    }
    return { id: raw === "new" ? "new" : Number(raw), resize: el.dataset.resize === "true" };
  };
  const handlers: Handlers = {
    onPointerDown: (e) => {
      const tg = target(e.currentTarget);
      const cur = tg && current(tg.id);
      if (!tg || !cur || e.button !== 0) {
        return;
      }
      e.preventDefault();
      e.currentTarget.setPointerCapture(e.pointerId);
      gesture.current = {
        id: tg.id,
        resize: tg.resize,
        ...cur,
        x: e.clientX,
        y: e.clientY,
        pitch: pitch(),
        pointer: e.pointerId,
      };
    },
    onPointerMove: (e) => {
      const g = gesture.current;
      if (g?.pointer === e.pointerId) {
        setDrag(preview(g, e));
      }
    },
    onPointerUp: (e) => {
      const g = gesture.current;
      if (g?.pointer !== e.pointerId) {
        return;
      }
      gesture.current = null;
      setDrag(null);
      const p = preview(g, e);
      if (!sameRect(p.rect, g.rect) || p.height !== g.height) {
        commit(g.id, p.rect, p.height, 0);
      }
    },
    onPointerCancel: () => {
      gesture.current = null;
      setDrag(null);
    },
    onKeyDown: (e) => {
      const tg = target(e.currentTarget);
      const cur = tg && current(tg.id);
      const k = tg && cur && keyGesture(e.key, tg.resize || e.shiftKey, cur.rect, cur.height);
      if (!tg || !k) {
        return;
      }
      e.preventDefault();
      commit(tg.id, k.rect, k.height, keyDelayMs);
    },
  };

  const addPlaceholder = () => {
    const rect = firstFree(tiles.map(rectOf), defaultTileWidth, height);
    setPlaceholder({ rect, height });
    announce(rect, height);
  };

  const onSaved = (c: Chart) => {
    if (dialog?.kind === "create" && placeholder && placeholder.height !== height) {
      // The board takes the height of the placeholder (SPEC 4.5).
      commit(c.id, { left: c.left, top: c.top, width: c.width }, placeholder.height, 0);
    }
    if (dialog?.kind === "create") {
      setPlaceholder(null);
    }
    setDialog(null);
    setStatus(t.boardEdit.saved);
  };

  const bottom = Math.max(
    0,
    ...tiles.map((c) => c.top + height),
    placeholder ? placeholder.rect.top + placeholder.height : 0,
    drag ? drag.rect.top + drag.height : 0,
  );

  return (
    <div className={ed.editor}>
      <div className={ed.toolbar}>
        <button
          type="button"
          className="primary"
          onClick={addPlaceholder}
          disabled={full || placeholder !== null}
        >
          {t.boardEdit.addChart}
        </button>
        <label className={ed.height}>
          {t.boardEdit.chartHeight}
          <input
            type="number"
            min={minChartHeight}
            max={maxChartHeight}
            step={1}
            value={heightDraft ?? String(height)}
            onChange={(e) => {
              setHeightDraft(e.target.value);
              const v = Number.parseInt(e.target.value, 10);
              if (Number.isInteger(v) && v >= minChartHeight && v <= maxChartHeight) {
                commitHeight(v);
              }
            }}
            onBlur={() => {
              const v = Number.parseInt(heightDraft ?? "", 10);
              if (Number.isInteger(v)) {
                commitHeight(v);
              }
              setHeightDraft(null);
            }}
          />
        </label>
        {full && <span className="muted">{fmt(t.boardEdit.full, { max: maxCharts })}</span>}
      </div>
      <p id={keysHelp} className={ed.help}>
        {t.boardEdit.keysHelp}
      </p>
      <p role="status" aria-live="polite" className="visually-hidden">
        {status}
      </p>
      {error && <Alert>{error}</Alert>}
      <div className={styles.gridWrap}>
        {board.background && (
          <img
            className={styles.background}
            src={board.background}
            alt=""
            referrerPolicy="no-referrer"
          />
        )}
        <ul
          ref={grid}
          className={cx(styles.grid, ed.grid)}
          aria-label={t.boardEdit.gridLabel}
          style={{ "--bottom": bottom + 2 } as CSSProperties}
        >
          {tiles.map((c) => {
            const live = drag?.id === c.id ? drag : null;
            const rect = live?.rect ?? rectOf(c);
            const h = drag && drag.id !== "new" ? drag.height : height;
            const title = chartTitle(c, t);
            const spec = specOf(c);
            const fields = shownFields(c)
              .map((f) => fieldLabel(c, f.n, t))
              .join(", ");
            return (
              <EditTile
                key={c.id}
                id={c.id}
                rect={rect}
                rows={h}
                chart={c}
                title={title}
                dragging={live !== null}
                describedBy={keysHelp}
                handlers={handlers}
                onSettings={() => {
                  setDialog({ kind: "edit", chart: c });
                }}
                onDelete={() => {
                  setDeleting(c);
                }}
              >
                <p className={ed.kind}>{chartLabel(t, spec.labelKey)}</p>
                <p className="muted">
                  {c.channelMissing
                    ? t.chart.noChannel
                    : (c.channelName ?? "") + (fields ? " · " + fields : "")}
                </p>
              </EditTile>
            );
          })}
          {placeholder && (
            <EditTile
              id="new"
              rect={drag?.id === "new" ? drag.rect : placeholder.rect}
              rows={drag?.id === "new" ? drag.height : placeholder.height}
              title={t.boardEdit.newChart}
              dragging={drag?.id === "new"}
              describedBy={keysHelp}
              handlers={handlers}
              onSettings={() => {
                setDialog({ kind: "create", ...placeholder.rect });
              }}
              onDelete={() => {
                setPlaceholder(null);
              }}
              settingsLabel={t.boardEdit.configure}
              deleteLabel={t.boardEdit.discard}
            >
              <p className="muted">{t.boardEdit.placeholderHelp}</p>
            </EditTile>
          )}
        </ul>
      </div>
      {dialog && (
        <ChartDialog
          board={board.id}
          owner={{
            id: board.owner,
            name: board.ownerName ?? "",
            channels: [
              ...new Set([
                ...(board.channel ? [board.channel] : []),
                ...charts.filter((c) => !c.channelMissing).map((c) => c.channel),
              ]),
            ],
          }}
          mode={dialog}
          onSaved={onSaved}
          onClose={() => {
            setDialog(null);
          }}
        />
      )}
      {deleting && (
        <ConfirmDialog
          title={t.boardEdit.deleteTitle}
          confirmLabel={t.boardEdit.deleteConfirm}
          cancelLabel={t.chartDialog.cancel}
          busy={del.isPending}
          error={del.error ? errorMessage(t, del.error) : undefined}
          onConfirm={() => {
            del.mutate(deleting.id, {
              onSuccess: () => {
                setDeleting(null);
                setStatus(t.boardEdit.deleted);
              },
            });
          }}
          onClose={() => {
            del.reset();
            setDeleting(null);
          }}
        >
          <p>{fmt(t.boardEdit.deleteBody, { title: chartTitle(deleting, t) })}</p>
        </ConfirmDialog>
      )}
    </div>
  );
}

interface Handlers {
  onPointerDown: (e: PointerEvent<HTMLElement>) => void;
  onPointerMove: (e: PointerEvent<HTMLElement>) => void;
  onPointerUp: (e: PointerEvent<HTMLElement>) => void;
  onPointerCancel: () => void;
  onKeyDown: (e: KeyboardEvent<HTMLElement>) => void;
}

function cx(...names: (string | undefined | false)[]): string {
  return names.filter(Boolean).join(" ");
}

function EditTile({
  id,
  rect,
  rows,
  chart,
  title,
  dragging,
  describedBy,
  handlers,
  onSettings,
  onDelete,
  settingsLabel,
  deleteLabel,
  children,
}: {
  id: TileID;
  rect: Rect;
  rows: number;
  chart?: Chart;
  title: string;
  dragging: boolean;
  describedBy: string;
  handlers: Handlers;
  onSettings: () => void;
  onDelete: () => void;
  settingsLabel?: string;
  deleteLabel?: string;
  children: React.ReactNode;
}) {
  const t = useT();
  const p = tilePlacement(
    { ...(chart ?? placeholderChart), left: rect.left, top: rect.top, width: rect.width },
    rows,
  );
  return (
    <li
      className={cx(styles.tile, ed.tile, id === "new" && ed.placeholder, dragging && ed.dragging)}
      data-chart={id}
      data-left={rect.left}
      data-top={rect.top}
      data-width={rect.width}
      data-height={rows}
      style={
        {
          "--col": p.column,
          "--span": p.span,
          "--row": p.row,
          "--rows": p.rows,
          "--z": dragging ? 99 : p.z,
          "--alpha": p.opacity,
        } as CSSProperties
      }
    >
      <div className={ed.frame}>
        <div className={ed.bar}>
          <button
            type="button"
            className={ed.handle}
            aria-label={fmt(t.boardEdit.moveLabel, { title })}
            aria-describedby={describedBy}
            data-tile={id}
            data-resize="false"
            {...handlers}
          >
            <span aria-hidden="true" className={ed.grip}>
              ⠿
            </span>
            <span className={ed.handleTitle}>{title}</span>
          </button>
          <button
            type="button"
            className="small"
            aria-label={fmt(t.boardEdit.settingsLabel, { title })}
            onClick={onSettings}
          >
            {settingsLabel ?? t.boardEdit.settings}
          </button>
          <button
            type="button"
            className="small"
            aria-label={fmt(t.boardEdit.deleteLabel, { title })}
            onClick={onDelete}
          >
            {deleteLabel ?? t.boardEdit.delete}
          </button>
        </div>
        <div className={ed.body}>{children}</div>
        <button
          type="button"
          className={ed.resize}
          aria-label={fmt(t.boardEdit.resizeLabel, { title })}
          aria-describedby={describedBy}
          data-tile={id}
          data-resize="true"
          {...handlers}
        />
      </div>
    </li>
  );
}

const placeholderChart: Chart = {
  id: 0,
  board: 0,
  channel: 0,
  infotype: "data",
  type: "line",
  name: "",
  left: 0,
  top: 0,
  width: defaultTileWidth,
  options: {},
};
