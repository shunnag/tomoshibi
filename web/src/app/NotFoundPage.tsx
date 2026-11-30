// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { Link } from "react-router";
import { useT } from "../i18n";

export function NotFoundPage() {
  const t = useT();
  return (
    <section>
      <h1>{t.notFound.title}</h1>
      <p>{t.notFound.body}</p>
      <Link to="/">{t.notFound.home}</Link>
    </section>
  );
}
