// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { fmt, useT } from "../../i18n";
import { copyText } from "./clipboard";
import { keysQuery, useChannelKeys } from "./hooks";
import styles from "./KeyField.module.css";

/**
 * KeyField shows a channel key masked (S-02) with buttons to reveal it and
 * to copy it; both fetch the key only when asked.
 */
export function KeyField({
  ch,
  which,
  masked,
  label,
}: {
  ch: number;
  which: "readKey" | "writeKey";
  masked: string;
  label: string;
}) {
  const t = useT();
  const qc = useQueryClient();
  const keys = useChannelKeys(ch);
  const [shown, setShown] = useState(false);
  const [status, setStatus] = useState<"" | "copied" | "failed">("");
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    if (status !== "copied") {
      return;
    }
    const id = setTimeout(() => {
      setStatus("");
    }, 2500);
    return () => {
      clearTimeout(id);
    };
  }, [status]);

  const load = async () => {
    setBusy(true);
    try {
      return (await qc.query(keysQuery(ch)))[which];
    } finally {
      setBusy(false);
    }
  };
  const toggle = async () => {
    if (shown) {
      setShown(false);
      return;
    }
    try {
      await load();
      setShown(true);
    } catch {
      setStatus("failed");
    }
  };
  const copy = async () => {
    try {
      const value = await load();
      setStatus((await copyText(value)) ? "copied" : "failed");
    } catch {
      setStatus("failed");
    }
  };
  const value = shown && keys.data ? keys.data[which] : masked;
  return (
    <span className={styles.key}>
      <code className={styles.value} data-revealed={shown ? "true" : "false"}>
        {value}
      </code>
      <button
        type="button"
        className="small"
        aria-label={fmt(shown ? t.keys.hideLabel : t.keys.showLabel, { key: label })}
        aria-pressed={shown}
        disabled={busy}
        onClick={() => void toggle()}
      >
        {shown ? t.keys.hide : t.keys.show}
      </button>
      <button
        type="button"
        className="small"
        aria-label={fmt(t.keys.copyLabel, { key: label })}
        disabled={busy}
        onClick={() => void copy()}
      >
        {t.keys.copy}
      </button>
      <span
        role="status"
        aria-live="polite"
        className={status === "failed" ? "error-text" : styles.ok}
      >
        {status === "copied" ? t.keys.copied : status === "failed" ? t.keys.copyFailed : ""}
      </span>
    </span>
  );
}
