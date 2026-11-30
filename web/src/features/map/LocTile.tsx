// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useEffect, useRef } from "react";
import { useT } from "../../i18n";
import { useMeta } from "../auth/hooks";
import type { ChartData } from "../charts/types";
import { createMap, dotIcon, L, paint } from "./leaflet";
import styles from "./Map.module.css";

/** Zoom of the location tile (SPEC 4.7 (REF): 12). */
const zoom = 12;

/**
 * LocTile shows the channel's location on a small map with one marker
 * (SPEC 4.7 location tile); a message when the channel has none.
 */
export function LocTile({ data, ariaLabel }: { data: ChartData; ariaLabel: string }) {
  const t = useT();
  const meta = useMeta();
  const el = useRef<HTMLDivElement>(null);
  const loc = data.location;
  const lng = loc?.[0];
  const lat = loc?.[1];
  const settings = meta.data?.map;

  useEffect(() => {
    const node = el.current;
    if (!node || meta.isPending || lat === undefined || lng === undefined) {
      return;
    }
    const m = createMap(node, settings, ariaLabel);
    m.map.setView([lat, lng], zoom);
    const mk = L.marker([lat, lng], {
      icon: dotIcon("tm-dot tm-dot-loc"),
      title: ariaLabel,
      alt: ariaLabel,
      keyboard: false,
    }).addTo(m.map);
    paint(mk, "var(--accent)");
    return () => {
      m.dispose();
    };
  }, [meta.isPending, settings, lat, lng, ariaLabel]);

  if (lat === undefined || lng === undefined) {
    return <p className={styles.note}>{t.charts.noLocation}</p>;
  }
  return (
    <div className={styles.wrap}>
      <div ref={el} className={styles.map} role="region" />
    </div>
  );
}
