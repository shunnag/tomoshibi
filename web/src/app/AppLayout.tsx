// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { NavLink, Outlet } from "react-router";
import { useT } from "../i18n";
import styles from "./AppLayout.module.css";

export function AppLayout() {
  const t = useT();
  return (
    <div className={styles.shell}>
      <header className={styles.header}>
        <NavLink to="/" className={styles.brand}>
          {t.app.name}
        </NavLink>
        <nav aria-label={t.nav.label} className={styles.nav}>
          <NavLink to="/channels">{t.nav.channels}</NavLink>
          <NavLink to="/boards">{t.nav.boards}</NavLink>
          <NavLink to="/gallery">{t.nav.gallery}</NavLink>
          <NavLink to="/help">{t.nav.help}</NavLink>
        </nav>
      </header>
      <main className={styles.main}>
        <Outlet />
      </main>
    </div>
  );
}
