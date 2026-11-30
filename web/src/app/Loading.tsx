// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useT } from "../i18n";

/** Loading is the polite busy indicator of a page or tile. */
export function Loading({ label }: { label?: string }) {
  const t = useT();
  return (
    <p role="status" className="muted">
      {label ?? t.app.loading}
    </p>
  );
}
