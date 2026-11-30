// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import { useNavigate, useParams } from "react-router";
import { call } from "../../api";
import { useDocumentTitle } from "../../app/useDocumentTitle";
import { useT } from "../../i18n";
import { authKeys } from "../auth/hooks";

/**
 * KioskPage opens a kiosk link (/k/:token, DESIGN 11.5): the token is
 * exchanged for a view-only session bound to one board, and the address
 * bar is replaced by the board's address so that the token does not stay
 * in the history.
 */
export function KioskPage() {
  const t = useT();
  useDocumentTitle(t.kioskPage.title);
  const { token = "" } = useParams();
  const navigate = useNavigate();
  const qc = useQueryClient();
  const started = useRef(false);
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    if (started.current) {
      return; // one exchange per page view (development renders twice)
    }
    started.current = true;
    call("post", "/kiosk/{token}/session", { path: { token } })
      .then((s) => {
        qc.removeQueries();
        qc.setQueryData(authKeys.session, s);
        void navigate("/boards/" + String(s.board ?? ""), { replace: true });
      })
      .catch(() => {
        setFailed(true);
        window.history.replaceState(null, "", "/k/");
      });
  }, [token, navigate, qc]);
  return (
    <section>
      <h1>{t.kioskPage.title}</h1>
      {failed ? (
        <p role="alert" className="alert">
          {t.kioskPage.invalid}
        </p>
      ) : (
        <p role="status" className="muted">
          {t.kioskPage.opening}
        </p>
      )}
    </section>
  );
}
