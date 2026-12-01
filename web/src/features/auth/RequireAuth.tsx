// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import type { ReactNode } from "react";
import { Navigate, useLocation } from "react-router";
import { Alert, errorMessage } from "../../app/forms";
import { Loading } from "../../app/Loading";
import { useT } from "../../i18n";
import { useSession } from "./hooks";

/** RequireAuth shows its children to logged-in users and sends others to the login page. */
export function RequireAuth({ children }: { children: ReactNode }) {
  const t = useT();
  const session = useSession();
  const loc = useLocation();
  if (session.isPending) {
    return <Loading />;
  }
  if (session.isError) {
    return <Alert>{errorMessage(t, session.error)}</Alert>;
  }
  if (session.data?.kind !== "full") {
    const next = encodeURIComponent(loc.pathname + loc.search);
    return <Navigate to={"/login?next=" + next} replace />;
  }
  return children;
}
