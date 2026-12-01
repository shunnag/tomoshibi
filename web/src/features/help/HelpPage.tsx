// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { Link } from "react-router";
import { useDocumentTitle } from "../../app/useDocumentTitle";
import { useT } from "../../i18n";
import styles from "./HelpPage.module.css";

/**
 * HelpPage is the start page of the help (/help): the help topics that
 * exist so far. The user guide (docs/ja, DESIGN 18) joins them later.
 */
export function HelpPage() {
  const t = useT();
  useDocumentTitle(t.help.title);
  return (
    <section className={styles.page}>
      <h1>{t.help.title}</h1>
      <p className="muted">{t.help.lead}</p>
      <ul className={styles.topics}>
        <li>
          <Link to="/help/charts">{t.help.charts}</Link>
          <p className="muted">{t.help.chartsDesc}</p>
        </li>
      </ul>
      <p className="muted">{t.help.more}</p>
    </section>
  );
}
