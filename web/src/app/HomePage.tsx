// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { Navigate } from "react-router";
import { useSession } from "../features/auth/hooks";
import { Loading } from "./Loading";

/** HomePage sends logged-in users to their channels and others to the login page (SPEC 4.3). */
export function HomePage() {
  const session = useSession();
  if (session.isPending) {
    return <Loading />;
  }
  return <Navigate to={session.data?.kind === "full" ? "/channels" : "/login"} replace />;
}
