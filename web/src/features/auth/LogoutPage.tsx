// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useEffect, useRef } from "react";
import { useNavigate } from "react-router";
import { Loading } from "../../app/Loading";
import { useT } from "../../i18n";
import { useLogout } from "./hooks";

/** LogoutPage ends the session (the /logout route) and opens the login page. */
export function LogoutPage() {
  const t = useT();
  const logout = useLogout();
  const navigate = useNavigate();
  const started = useRef(false);
  useEffect(() => {
    if (started.current) {
      return;
    }
    started.current = true;
    logout.mutate(undefined, { onSettled: () => void navigate("/login", { replace: true }) });
  }, [logout, navigate]);
  return <Loading label={t.logout.inProgress} />;
}
