// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useT } from "../i18n";
import styles from "./HomePage.module.css";

export function HomePage() {
  const t = useT();
  return (
    <section className={styles.hello}>
      <h1>{t.home.title}</h1>
      <p>{t.home.lead}</p>
      <p className={styles.note}>{t.home.status}</p>
    </section>
  );
}
