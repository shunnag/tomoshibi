// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import type { CSSProperties } from "react";
import { fmt, useT } from "../../i18n";
import { formatDateTime, formatValue } from "./format";
import { latest } from "./latest";
import type { ChartData } from "./types";
import styles from "./Tiles.module.css";

/**
 * NumberTile shows the latest value of each selected field in large text
 * (SPEC 4.7 number), with the field name, its colour and the time of the
 * value.
 */
export function NumberTile({ data, ariaLabel }: { data: ChartData; ariaLabel: string }) {
  const t = useT();
  return (
    <ul
      className={styles.numbers}
      aria-label={ariaLabel}
      data-count={Math.min(data.series.length, 4)}
    >
      {data.series.map((s) => {
        const l = latest(s);
        return (
          <li key={s.key} className={styles.number}>
            <span className={styles.numberName}>
              <span
                className={styles.swatch}
                aria-hidden="true"
                style={{ "--swatch": s.color } as CSSProperties}
              />
              {s.name}
            </span>
            <span className={styles.numberValue}>{l ? formatValue(l.value) : "–"}</span>
            {l && (
              <span className={styles.numberTime}>
                {fmt(t.charts.asOf, { time: formatDateTime(l.ts) })}
              </span>
            )}
          </li>
        );
      })}
    </ul>
  );
}
