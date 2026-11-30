// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import {
  useEffect,
  useMemo,
  useRef,
  useState,
  type CSSProperties,
  type KeyboardEvent,
} from "react";
import { fmt, useT } from "../../i18n";
import { formatDateTime, formatValue } from "./format";
import type { ChartData, ChartRow, RowPatch } from "./types";
import styles from "./Tiles.module.css";

/** Row height in pixels (header and rows); the window arithmetic needs it fixed. */
const rowHeight = 32;
/** Lists longer than this render only the rows in view (plus overscan). */
const windowFrom = 200;
const overscan = 12;

const rowKey = (r: ChartRow) => String(r.ts) + ":" + String(r.seq);

/** Override is an edit shown before the rows carry it. */
interface Override {
  patch: RowPatch;
  /** The rows (data.rows) the edit was made on. */
  base: readonly ChartRow[] | undefined;
}

/** listWindow returns the rows [start, end) to render for a scroll position. */
export function listWindow(total: number, scrollTop: number, height: number) {
  if (total <= windowFrom) {
    return { start: 0, end: total };
  }
  const first = Math.floor(Math.max(0, scrollTop - rowHeight) / rowHeight);
  const visible = Math.ceil(height / rowHeight) + 1;
  return {
    start: Math.max(0, first - overscan),
    end: Math.min(total, first + visible + overscan),
  };
}

/** Columns: the selected fields, or every field present when none is selected. */
function columns(data: ChartData, rows: readonly ChartRow[]) {
  if (data.series.length > 0) {
    return data.series.map((s) => ({ key: s.key, name: s.name }));
  }
  const present = new Set(rows.flatMap((r) => Object.keys(r.values)));
  return Array.from({ length: 8 }, (_, i) => "d" + String(i + 1))
    .filter((k) => present.has(k))
    .map((k) => ({ key: k, name: data.fields?.[Number(k.slice(1)) - 1]?.name ?? k }));
}

function CommentEditor({
  row,
  label,
  onSave,
  onCancel,
}: {
  row: ChartRow;
  label: string;
  onSave: (text: string) => void;
  onCancel: () => void;
}) {
  const t = useT();
  const [text, setText] = useState(row.comment ?? "");
  const too = Array.from(text).length > 64;
  const key = (e: KeyboardEvent) => {
    // preventDefault: the key must not also activate the edit button that
    // takes the focus when the editor closes.
    if (e.key === "Enter" && !too) {
      e.preventDefault();
      onSave(text);
    } else if (e.key === "Escape") {
      e.preventDefault();
      onCancel();
    }
  };
  return (
    <span className={styles.commentCell}>
      <input
        aria-label={label}
        value={text}
        autoFocus
        maxLength={128}
        aria-invalid={too}
        onChange={(e) => {
          setText(e.target.value);
        }}
        onKeyDown={key}
      />
      <button
        type="button"
        className={["small", styles.iconButton].join(" ")}
        disabled={too}
        onClick={() => {
          onSave(text);
        }}
      >
        {t.charts.save}
      </button>
      <button type="button" className={["small", styles.iconButton].join(" ")} onClick={onCancel}>
        {t.charts.cancel}
      </button>
    </span>
  );
}

/**
 * ListChart is the list chart (SPEC 4.7, DESIGN 12.2): a table of the rows,
 * newest first, with the time, the visible flag, the fields, the location
 * and the comment. With an editor (the channel's owner) the visible flag
 * is a checkbox and the comment can be edited inline (at most 64
 * characters, empty deletes); edits show at once and are saved through the
 * editor. Long lists render only the rows in view.
 */
export function ListChart({ data, ariaLabel }: { data: ChartData; ariaLabel: string }) {
  const t = useT();
  const rows = useMemo(() => [...(data.rows ?? [])].reverse(), [data.rows]);
  const cols = useMemo(() => columns(data, rows), [data, rows]);
  const hasLoc = rows.some((r) => r.location);
  const edit = data.edit;
  // Edits show at once, over the rows they were made on; the next read of
  // the rows (which carries them once stored) decides again.
  const [overrides, setOverrides] = useState<ReadonlyMap<string, Override>>(new Map());
  const [editing, setEditing] = useState<string | null>(null);
  const [saving, setSaving] = useState<string | null>(null);
  const [error, setError] = useState("");
  const wrap = useRef<HTMLDivElement>(null);
  const [view, setView] = useState({ top: 0, height: 600 });
  // The row whose edit button takes the focus when the comment editor closes.
  const focusAfter = useRef<string | null>(null);

  useEffect(() => {
    const el = wrap.current;
    if (!el) {
      return;
    }
    const update = () => {
      setView({ top: el.scrollTop, height: el.clientHeight || 600 });
    };
    update();
    el.addEventListener("scroll", update, { passive: true });
    const ro = new ResizeObserver(update);
    ro.observe(el);
    return () => {
      el.removeEventListener("scroll", update);
      ro.disconnect();
    };
  }, []);

  const save = async (row: ChartRow, patch: RowPatch) => {
    if (!edit) {
      return;
    }
    const k = rowKey(row);
    const before = overrides.get(k);
    const base = data.rows;
    // Shown at once; put back when the save fails.
    setOverrides((m) => {
      const prev = m.get(k);
      const merged = prev !== undefined && prev.base === base ? { ...prev.patch, ...patch } : patch;
      return new Map(m).set(k, { patch: merged, base });
    });
    if (editing === k) {
      focusAfter.current = k;
      setEditing(null);
    }
    setSaving(k);
    setError("");
    try {
      await edit.save(row, patch);
    } catch {
      setOverrides((m) => {
        const next = new Map(m);
        if (before) {
          next.set(k, before);
        } else {
          next.delete(k);
        }
        return next;
      });
      setError(t.charts.saveFailed);
    } finally {
      setSaving(null);
    }
  };

  const { start, end } = listWindow(rows.length, view.top, view.height);
  const shown = rows.slice(start, end);
  const span = 2 + cols.length + (hasLoc ? 2 : 0) + 1;
  return (
    <div
      ref={wrap}
      className={styles.listWrap}
      role="region"
      aria-label={ariaLabel}
      tabIndex={0}
      style={{ "--row-h": String(rowHeight) + "px" } as CSSProperties}
    >
      {error && (
        <p className={styles.listError} role="alert">
          {error}
        </p>
      )}
      <table className={styles.list} aria-rowcount={rows.length + 1}>
        <thead>
          <tr aria-rowindex={1}>
            <th scope="col">{t.charts.time}</th>
            <th scope="col">{t.charts.visible}</th>
            {cols.map((c) => (
              <th scope="col" key={c.key}>
                {c.name}
              </th>
            ))}
            {hasLoc && <th scope="col">{t.charts.latitude}</th>}
            {hasLoc && <th scope="col">{t.charts.longitude}</th>}
            <th scope="col">{t.charts.comment}</th>
          </tr>
        </thead>
        <tbody>
          {start > 0 && (
            <tr className={styles.spacer} aria-hidden="true">
              <td colSpan={span} style={{ height: String(start * rowHeight) + "px" }} />
            </tr>
          )}
          {shown.map((r, i) => {
            const k = rowKey(r);
            const ov = overrides.get(k);
            const o = ov !== undefined && ov.base === data.rows ? ov.patch : undefined;
            const hidden = o?.hidden ?? r.hidden === true;
            const comment = o?.comment ?? r.comment ?? "";
            const time = formatDateTime(r.ts);
            const busy = saving === k;
            return (
              <tr
                key={k}
                aria-rowindex={start + i + 2}
                className={hidden ? styles.hiddenRow : undefined}
              >
                <th scope="row" className={styles.text}>
                  {time}
                </th>
                <td className={styles.flag}>
                  {edit ? (
                    <input
                      type="checkbox"
                      checked={!hidden}
                      disabled={busy}
                      aria-label={fmt(t.charts.showRow, { time })}
                      onChange={(e) => void save(r, { hidden: !e.target.checked })}
                    />
                  ) : hidden ? (
                    t.charts.hidden
                  ) : (
                    t.charts.visible
                  )}
                </td>
                {cols.map((c) => (
                  <td key={c.key}>{formatValue(r.values[c.key])}</td>
                ))}
                {hasLoc && <td>{r.location ? formatValue(r.location[1]) : ""}</td>}
                {hasLoc && <td>{r.location ? formatValue(r.location[0]) : ""}</td>}
                <td className={styles.text}>
                  {edit && editing === k ? (
                    <CommentEditor
                      row={{ ...r, comment }}
                      label={fmt(t.charts.editComment, { time })}
                      onSave={(text) => void save(r, { comment: text })}
                      onCancel={() => {
                        focusAfter.current = k;
                        setEditing(null);
                      }}
                    />
                  ) : (
                    <span className={styles.commentCell}>
                      <span className={styles.commentText} title={comment || undefined}>
                        {comment}
                      </span>
                      {edit && (
                        <button
                          type="button"
                          className={["small", styles.iconButton].join(" ")}
                          aria-label={fmt(t.charts.editComment, { time })}
                          ref={(el) => {
                            if (el && focusAfter.current === k) {
                              focusAfter.current = null;
                              el.focus();
                            }
                          }}
                          onClick={() => {
                            setEditing(k);
                          }}
                        >
                          ✎
                        </button>
                      )}
                    </span>
                  )}
                </td>
              </tr>
            );
          })}
          {end < rows.length && (
            <tr className={styles.spacer} aria-hidden="true">
              <td
                colSpan={span}
                style={{ height: String((rows.length - end) * rowHeight) + "px" }}
              />
            </tr>
          )}
        </tbody>
      </table>
    </div>
  );
}
