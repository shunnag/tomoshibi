// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useT } from "../i18n";

export function PlaceholderPage({ feature }: { feature: string }) {
  const t = useT();
  return (
    <section>
      <h1>{t.placeholder.title}</h1>
      <p>{t.placeholder.body}</p>
      <p>
        <code>{feature}</code>
      </p>
    </section>
  );
}
