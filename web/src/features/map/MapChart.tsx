// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useEffect, useMemo, useRef, useState, type CSSProperties } from "react";
import { fmt, useT } from "../../i18n";
import type { Messages } from "../../i18n/ja";
import { useMeta } from "../auth/hooks";
import { formatDateTime, formatValue } from "../charts/format";
import { heatPalette } from "../charts/palette";
import type { ChartData, FieldLabel } from "../charts/types";
import { heatColors, heatFieldOf, located, type Located } from "./heat";
import { createMap, defaultCenter, dotIcon, L, paint } from "./leaflet";
import styles from "./Map.module.css";

/** Above this many points the markers are drawn on a canvas. */
const canvasFrom = 500;

/** popup builds the popup of a point with DOM nodes (never HTML strings). */
function popup(p: Located, fields: readonly FieldLabel[] | undefined, t: Messages): HTMLElement {
  const root = document.createElement("div");
  root.className = "tm-popup";
  const time = document.createElement("strong");
  time.textContent = formatDateTime(p.ts);
  root.append(time);
  const dl = document.createElement("dl");
  for (let n = 1; n <= 8; n++) {
    const v = p.values["d" + String(n)];
    if (v === undefined) {
      continue;
    }
    const dt = document.createElement("dt");
    dt.textContent = fields?.[n - 1]?.name ?? "d" + String(n);
    const dd = document.createElement("dd");
    dd.textContent = formatValue(v);
    dl.append(dt, dd);
  }
  root.append(dl);
  if (p.comment) {
    const c = document.createElement("p");
    c.textContent = t.charts.comment + ": " + p.comment;
    root.append(c);
  }
  return root;
}

/**
 * MapChart is the map chart (SPEC 4.7): a marker for every visible row with
 * a location, coloured by the ten-step heat scale of the heat field, with
 * a popup of the local time, the labelled values and the comment. The
 * view fits the markers; a refresh without located points keeps the last
 * view and says so.
 */
export function MapChart({ data, ariaLabel }: { data: ChartData; ariaLabel: string }) {
  const t = useT();
  const meta = useMeta();
  const el = useRef<HTMLDivElement>(null);
  const map = useRef<L.Map | null>(null);
  const layer = useRef<L.LayerGroup | null>(null);
  const [ready, setReady] = useState(false);
  const settings = meta.data?.map;
  const pts = useMemo(() => located(data.rows ?? []), [data.rows]);
  const field = heatFieldOf(pts, data.heatField);
  const fieldName = field ? (data.fields?.[Number(field.slice(1)) - 1]?.name ?? field) : "";

  useEffect(() => {
    const node = el.current;
    if (!node || meta.isPending) {
      return;
    }
    const m = createMap(node, settings, ariaLabel);
    map.current = m.map;
    layer.current = L.layerGroup().addTo(m.map);
    const c = defaultCenter(settings);
    m.map.setView(c ?? [20, 0], c ? 10 : 2);
    setReady(true);
    return () => {
      setReady(false);
      layer.current = null;
      map.current = null;
      m.dispose();
    };
    // ariaLabel changes with every refresh; the label is updated below.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [meta.isPending, settings]);

  useEffect(() => {
    el.current?.setAttribute("aria-label", ariaLabel);
  }, [ariaLabel]);

  useEffect(() => {
    const m = map.current;
    const g = layer.current;
    if (!ready || !m || !g) {
      return;
    }
    g.clearLayers();
    if (pts.length === 0) {
      return; // keep the last view (SPEC 4.7)
    }
    const colors = heatColors(pts, field);
    const icon = dotIcon("tm-dot");
    // Many points: one canvas instead of a DOM element per marker, so that
    // panning and zooming stay smooth (keyboard focus per marker is given
    // up there; the map itself stays keyboard operable).
    const renderer = pts.length > canvasFrom ? L.canvas({ padding: 0.5 }) : undefined;
    pts.forEach((p, i) => {
      const v = field ? p.values[field] : undefined;
      const title =
        formatDateTime(p.ts) + (v !== undefined ? " " + fieldName + " " + formatValue(v) : "");
      if (renderer) {
        // Dense: smaller dots with a thin outline, so that overlapping
        // dots keep their colours.
        L.circleMarker([p.location[1], p.location[0]], {
          renderer,
          radius: 5,
          color: "#000000",
          opacity: 0.35,
          weight: 0.75,
          fillColor: colors[i] ?? "#888888",
          fillOpacity: 0.95,
        })
          .bindPopup(() => popup(p, data.fields, t))
          .addTo(g);
        return;
      }
      const mk = L.marker([p.location[1], p.location[0]], {
        icon,
        title,
        alt: title,
        keyboard: true,
        riseOnHover: true,
      })
        .bindPopup(() => popup(p, data.fields, t))
        .addTo(g);
      paint(mk, colors[i] ?? "#888888");
    });
    const bounds = L.latLngBounds(
      pts.map((p) => [p.location[1], p.location[0]] as [number, number]),
    );
    m.fitBounds(bounds.pad(0.1), { maxZoom: 15, animate: false });
    el.current?.setAttribute("data-markers", String(pts.length));
  }, [ready, pts, field, fieldName, data.fields, t]);

  return (
    <div className={styles.wrap}>
      <div ref={el} className={styles.map} role="region" />
      {pts.length === 0 ? (
        <p className={styles.overlay} role="status">
          {t.charts.mapNoPoints}
        </p>
      ) : (
        field && (
          <div className={styles.legend} aria-label={fmt(t.charts.heatLegend, { name: fieldName })}>
            <span className={styles.legendName}>{fieldName}</span>
            <span className={styles.scale} aria-hidden="true">
              {heatPalette.map((c) => (
                <span key={c} style={{ "--dot": c } as CSSProperties} />
              ))}
            </span>
          </div>
        )
      )}
    </div>
  );
}
