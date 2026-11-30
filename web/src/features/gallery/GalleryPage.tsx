// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useQuery } from "@tanstack/react-query";
import { Link, useSearchParams } from "react-router";
import { call, isStatus } from "../../api";
import { Alert, errorMessage } from "../../app/forms";
import { Loading } from "../../app/Loading";
import { useDocumentTitle } from "../../app/useDocumentTitle";
import { fmt, useT } from "../../i18n";
import styles from "../monitors/ui.module.css";

/**
 * GalleryPage lists the public boards (SPEC 4.9): 16 per page, ordered by
 * the most recent data, with previous/next paging.
 */
export function GalleryPage() {
  const t = useT();
  useDocumentTitle(t.galleryPage.title);
  const [params, setParams] = useSearchParams();
  const page = Math.max(1, Number.parseInt(params.get("page") ?? "1", 10) || 1);
  const gallery = useQuery({
    queryKey: ["gallery", page],
    queryFn: ({ signal }) => call("get", "/gallery", { query: { page }, signal }),
    retry: (n, err) => !isStatus(err, 403, 400) && n < 2,
  });
  const pages = gallery.data
    ? Math.max(1, Math.ceil(gallery.data.total / gallery.data.perPage))
    : 1;
  const go = (p: number) => {
    setParams(p === 1 ? {} : { page: String(p) });
  };

  return (
    <section>
      <h1>{t.galleryPage.title}</h1>
      <p className="muted">{t.galleryPage.lead}</p>
      {gallery.isPending && <Loading />}
      {gallery.isError &&
        (isStatus(gallery.error, 403) ? (
          <p>{t.galleryPage.disabled}</p>
        ) : (
          <Alert>{errorMessage(t, gallery.error)}</Alert>
        ))}
      {gallery.data?.boards.length === 0 && <p>{t.galleryPage.empty}</p>}
      {gallery.data && gallery.data.boards.length > 0 && (
        <>
          <ul className={styles.cards}>
            {gallery.data.boards.map((b) => (
              <li key={b.id} className="card" data-board={b.id}>
                {b.photo && <img className={styles.thumb} src={b.photo} alt="" loading="lazy" />}
                <h2 className={styles.dialogTitle}>
                  <Link to={"/boards/" + String(b.id)}>
                    {b.name || fmt(t.galleryPage.untitled, { id: b.id })}
                  </Link>
                </h2>
                <p className={["muted", styles.note].join(" ")}>
                  {b.ownerName
                    ? fmt(t.galleryPage.owner, { name: b.ownerName })
                    : t.galleryPage.ownerUnknown}
                </p>
                {b.excerpt && <p className={styles.note}>{b.excerpt}</p>}
              </li>
            ))}
          </ul>
          <nav aria-label={t.galleryPage.pages} className={styles.pager}>
            <button
              type="button"
              disabled={page <= 1}
              onClick={() => {
                go(page - 1);
              }}
            >
              {t.galleryPage.previous}
            </button>
            <span>{fmt(t.galleryPage.page, { page, pages })}</span>
            <button
              type="button"
              disabled={page >= pages}
              onClick={() => {
                go(page + 1);
              }}
            >
              {t.galleryPage.next}
            </button>
          </nav>
        </>
      )}
    </section>
  );
}
