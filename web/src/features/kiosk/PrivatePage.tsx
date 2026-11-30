// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { Link } from "react-router";
import { useDocumentTitle } from "../../app/useDocumentTitle";
import { useT } from "../../i18n";
import { useSession } from "../auth/hooks";

/** PrivatePage is where legacy links to private or unknown pages land (DESIGN 10.4). */
export function PrivatePage() {
  const t = useT();
  useDocumentTitle(t.privatePage.title);
  const session = useSession();
  return (
    <section>
      <h1>{t.privatePage.title}</h1>
      <p>{t.privatePage.body}</p>
      {session.data === null && (
        <p>
          <Link to="/login">{t.privatePage.login}</Link>
        </p>
      )}
    </section>
  );
}
