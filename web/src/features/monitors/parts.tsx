// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useEffect, useState } from "react";
import { Link, NavLink } from "react-router";
import { useT } from "../../i18n";
import { targetLabel, type Target } from "../notify/hooks";
import styles from "./ui.module.css";

/** MonitorTabs switches between the receive and the data monitor pages. */
export function MonitorTabs() {
  const t = useT();
  return (
    <nav aria-label={t.monitorsNav.label}>
      <ul className={styles.tabs}>
        <li>
          <NavLink to="/monitors/alive">{t.monitorsNav.alive}</NavLink>
        </li>
        <li>
          <NavLink to="/monitors/data">{t.monitorsNav.data}</NavLink>
        </li>
      </ul>
    </nav>
  );
}

/** TargetSelect chooses a notification target (or none) by id. */
export function TargetSelect({
  id,
  value,
  targets,
  onChange,
  describedBy,
}: {
  id: string;
  value: number | null;
  targets: readonly Target[];
  onChange: (v: number | null) => void;
  describedBy?: string;
}) {
  const t = useT();
  return (
    <select
      id={id}
      value={value === null ? "" : String(value)}
      aria-describedby={describedBy}
      onChange={(e) => {
        onChange(e.target.value === "" ? null : Number(e.target.value));
      }}
    >
      <option value="">{t.monitorForm.noTarget}</option>
      {targets
        .filter((x) => x.usable || x.id === value)
        .map((x) => (
          <option key={x.id} value={String(x.id)}>
            {targetLabel(x, t)}
          </option>
        ))}
    </select>
  );
}

/** NoTargetsNote points to the notification page when there is no target. */
export function NoTargetsNote({ targets }: { targets: readonly Target[] | undefined }) {
  const t = useT();
  if (!targets || targets.length > 0) {
    return null;
  }
  return (
    <p className={["muted", styles.note].join(" ")}>
      <Link to="/notify">{t.monitorForm.noTargets}</Link>
    </p>
  );
}

/** useNow re-renders every interval with the current time (late/ok colours). */
export function useNow(intervalMs: number): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const id = setInterval(() => {
      setNow(Date.now());
    }, intervalMs);
    return () => {
      clearInterval(id);
    };
  }, [intervalMs]);
  return now;
}
