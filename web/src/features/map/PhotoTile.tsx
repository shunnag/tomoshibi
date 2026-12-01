// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useState } from "react";
import { useT } from "../../i18n";
import type { ChartData } from "../charts/types";
import { photoSrc } from "./photoUrl";
import styles from "./Map.module.css";

/**
 * PhotoTile shows the channel photo centred and scaled to cover the tile
 * (SPEC 4.7, 4.10), loaded without a referrer; a message when no photo is
 * set or it cannot be loaded.
 */
export function PhotoTile({ data, ariaLabel }: { data: ChartData; ariaLabel: string }) {
  const t = useT();
  const src = photoSrc(data.photo);
  const [failed, setFailed] = useState<string | null>(null);
  if (!src) {
    return <p className={styles.note}>{t.charts.noPhoto}</p>;
  }
  if (failed === src) {
    return (
      <p className={styles.note} role="alert">
        {t.charts.photoError}
      </p>
    );
  }
  return (
    <img
      className={styles.photo}
      src={src}
      alt={ariaLabel}
      referrerPolicy="no-referrer"
      decoding="async"
      onError={() => {
        setFailed(src);
      }}
    />
  );
}
