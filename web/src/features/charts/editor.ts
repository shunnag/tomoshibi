// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { call } from "../../api";
import type { RowEditor } from "./types";

/**
 * pointEditor saves list edits of channel ch through
 * PATCH /channels/{ch}/points/{ts}/{seq} (owner or administrator) and then
 * calls onSaved, e.g. to read the tile again.
 */
export function pointEditor(ch: number, onSaved?: () => void): RowEditor {
  return {
    save: async (row, patch) => {
      await call("patch", "/channels/{ch}/points/{ts}/{seq}", {
        path: { ch, ts: row.ts, seq: row.seq },
        body: patch,
      });
      onSaved?.();
    },
  };
}
