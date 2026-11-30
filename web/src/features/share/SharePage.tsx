// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useEffect, useId, useState, type SubmitEvent } from "react";
import { Link, useParams } from "react-router";
import { ApiError, isStatus } from "../../api";
import { Alert, Field, errorMessage, fieldMessage, formStyles } from "../../app/forms";
import { Loading } from "../../app/Loading";
import { useDocumentTitle } from "../../app/useDocumentTitle";
import { fmt, useLocale, useT } from "../../i18n";
import { useMeta } from "../auth/hooks";
import { useBoard } from "../boards/hooks";
import { copyText } from "../channels/clipboard";
import { useNow } from "../monitors/parts";
import styles from "../monitors/ui.module.css";
import {
  absoluteUrl,
  kioskState,
  useCreateKioskLink,
  useKioskLinks,
  useRevokeKioskLink,
  useSetVisibility,
  useShare,
  type Share,
} from "./hooks";

/**
 * SharePage is the sharing page of a board (SPEC 4.9, DESIGN 11.5, 11.6):
 * who can see it, with the privacy warning when publishing, the public URL
 * and view token, and the board's kiosk links.
 */
export function SharePage() {
  const t = useT();
  const id = Number.parseInt(useParams().id ?? "", 10);
  const board = useBoard(id);
  const share = useShare(id);
  const boardName = board.data?.name ?? "";
  const name = boardName === "" ? fmt(t.board.untitled, { id }) : boardName;
  useDocumentTitle(fmt(t.sharePage.titleOf, { name }));

  if (share.isPending) {
    return <Loading />;
  }
  if (share.isError) {
    return (
      <Alert>
        {isStatus(share.error, 404, 403) ? t.sharePage.notFound : errorMessage(t, share.error)}
      </Alert>
    );
  }
  return (
    <section>
      <div className={styles.head}>
        <h1>{fmt(t.sharePage.titleOf, { name })}</h1>
        <Link to={"/boards/" + String(id)}>{t.sharePage.back}</Link>
      </div>
      <Visibility id={id} share={share.data} />
      <KioskLinks id={id} />
    </section>
  );
}

function CopyButton({ text, what }: { text: string; what: string }) {
  const t = useT();
  const [status, setStatus] = useState<"" | "copied" | "failed">("");
  useEffect(() => {
    if (status !== "copied") {
      return;
    }
    const timer = setTimeout(() => {
      setStatus("");
    }, 2500);
    return () => {
      clearTimeout(timer);
    };
  }, [status]);
  return (
    <>
      <button
        type="button"
        className="small"
        aria-label={fmt(t.sharePage.copyLabel, { what })}
        onClick={() => {
          void copyText(text).then((ok) => {
            setStatus(ok ? "copied" : "failed");
          });
        }}
      >
        {t.sharePage.copy}
      </button>
      <span
        role="status"
        aria-live="polite"
        className={status === "failed" ? "error-text" : styles.ok}
      >
        {status === "copied"
          ? t.sharePage.copied
          : status === "failed"
            ? t.sharePage.copyFailed
            : ""}
      </span>
    </>
  );
}

function Visibility({ id, share }: { id: number; share: Share }) {
  const t = useT();
  const meta = useMeta();
  const set = useSetVisibility(id);
  const [choice, setChoice] = useState<Share["visibility"]>(share.visibility);
  const [saved, setSaved] = useState(false);
  const publicUrl = absoluteUrl("/boards/" + String(id), window.location.origin);
  const features = meta.data?.features;
  let now: string = t.sharePage.nowPrivate;
  if (share.visibility === "members") {
    now = t.sharePage.nowMembers;
  } else if (share.visibility === "public") {
    now = share.anonymous
      ? t.sharePage.nowPublic
      : features?.publicBoards === false
        ? t.sharePage.nowPublicOff
        : t.sharePage.nowPublicLogin;
  }
  const submit = (e: SubmitEvent<HTMLFormElement>) => {
    e.preventDefault();
    setSaved(false);
    set.mutate(choice, {
      onSuccess: () => {
        setSaved(true);
      },
    });
  };
  const options = [
    ["private", t.sharePage.private],
    ["members", t.sharePage.members],
    ["public", t.sharePage.public],
  ] as const;
  return (
    <section className={styles.section} aria-labelledby="share-visibility">
      <h2 id="share-visibility">{t.sharePage.visibility}</h2>
      <p data-visibility={share.visibility}>
        {now} {share.listed && t.sharePage.listed}
      </p>
      <form className={formStyles.form} onSubmit={submit}>
        <fieldset className={formStyles.fieldset}>
          <legend className={formStyles.legend}>{t.sharePage.visibility}</legend>
          {options.map(([v, label]) => (
            <label key={v} className={formStyles.choice}>
              <input
                type="radio"
                name="visibility"
                value={v}
                checked={choice === v}
                onChange={() => {
                  setChoice(v);
                  setSaved(false);
                }}
              />
              {label}
            </label>
          ))}
        </fieldset>
        {choice === "public" && share.visibility !== "public" && (
          <p role="note" className="alert">
            {t.sharePage.warning}
          </p>
        )}
        {set.error && <Alert>{errorMessage(t, set.error)}</Alert>}
        <div className={formStyles.actions}>
          <button
            type="submit"
            className="primary"
            disabled={set.isPending || choice === share.visibility}
          >
            {set.isPending ? t.sharePage.saving : t.sharePage.save}
          </button>
          <span role="status" className={styles.ok}>
            {saved ? t.sharePage.saved : ""}
          </span>
        </div>
      </form>
      {share.visibility === "public" && (
        <dl>
          <dt>{t.sharePage.publicUrl}</dt>
          <dd className={styles.actions}>
            <code className={styles.code} data-public-url>
              {publicUrl}
            </code>
            <CopyButton text={publicUrl} what={t.sharePage.publicUrl} />
          </dd>
          {share.viewToken && (
            <>
              <dt>{t.sharePage.viewToken}</dt>
              <dd>
                <span className={styles.actions}>
                  <code className={styles.code}>{share.viewToken}</code>
                  <CopyButton text={share.viewToken} what={t.sharePage.viewToken} />
                </span>
                <p className={["muted", styles.note].join(" ")}>{t.sharePage.viewTokenHelp}</p>
              </dd>
            </>
          )}
        </dl>
      )}
    </section>
  );
}

function KioskLinks({ id }: { id: number }) {
  const t = useT();
  const [locale] = useLocale();
  const links = useKioskLinks(id);
  const create = useCreateKioskLink(id);
  const revoke = useRevokeKioskLink(id);
  const [label, setLabel] = useState("");
  const [expires, setExpires] = useState("");
  const [createdUrl, setCreatedUrl] = useState("");
  const headId = useId();
  const codes = create.error instanceof ApiError ? create.error.fieldCodes() : {};
  const dateFmt = new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeStyle: "short" });
  const now = useNow(30_000);
  const submit = (e: SubmitEvent<HTMLFormElement>) => {
    e.preventDefault();
    setCreatedUrl("");
    create.mutate(
      { label: label.trim(), ...(expires ? { expires: new Date(expires).toISOString() } : {}) },
      {
        onSuccess: (r) => {
          setCreatedUrl(absoluteUrl(r.url, window.location.origin));
          setLabel("");
          setExpires("");
        },
      },
    );
  };
  return (
    <section className={styles.section} aria-labelledby={headId}>
      <h2 id={headId}>{t.sharePage.kiosk}</h2>
      <p className="muted">{t.sharePage.kioskLead}</p>
      <form className={formStyles.form} onSubmit={submit} noValidate>
        <Field
          label={t.sharePage.kioskLabel}
          help={t.sharePage.kioskLabelHelp}
          error={fieldMessage(t, "label", codes.label)}
        >
          {(p) => (
            <input
              {...p}
              type="text"
              maxLength={80}
              value={label}
              onChange={(e) => {
                setLabel(e.target.value);
              }}
            />
          )}
        </Field>
        <Field label={t.sharePage.kioskExpires} error={fieldMessage(t, "expires", codes.expires)}>
          {(p) => (
            <input
              {...p}
              type="datetime-local"
              value={expires}
              onChange={(e) => {
                setExpires(e.target.value);
              }}
            />
          )}
        </Field>
        {create.error && !(create.error instanceof ApiError && create.error.errors.length > 0) && (
          <Alert>{errorMessage(t, create.error)}</Alert>
        )}
        <div className={formStyles.actions}>
          <button type="submit" className="primary" disabled={create.isPending}>
            {create.isPending ? t.sharePage.kioskCreating : t.sharePage.kioskCreate}
          </button>
        </div>
      </form>
      {createdUrl && (
        <div className="card" role="status">
          <p className={styles.note}>{t.sharePage.kioskCreated}</p>
          <p className={styles.actions}>
            <code className={styles.code} data-kiosk-url>
              {createdUrl}
            </code>
            <CopyButton text={createdUrl} what={t.sharePage.kioskUrl} />
          </p>
          <p className={["muted", styles.note].join(" ")}>{t.sharePage.kioskOpenHint}</p>
        </div>
      )}
      {revoke.error && <Alert>{errorMessage(t, revoke.error)}</Alert>}
      {links.isPending && <Loading />}
      {links.isError && <Alert>{errorMessage(t, links.error)}</Alert>}
      {links.data?.length === 0 && <p>{t.sharePage.kioskEmpty}</p>}
      {links.data && links.data.length > 0 && (
        <table className={styles.table}>
          <caption className="visually-hidden">{t.sharePage.kioskCaption}</caption>
          <thead>
            <tr>
              <th scope="col">{t.sharePage.kioskName}</th>
              <th scope="col">{t.sharePage.kioskCreatedAt}</th>
              <th scope="col">{t.sharePage.kioskExpiresAt}</th>
              <th scope="col">{t.sharePage.kioskState}</th>
              <th scope="col">
                <span className="visually-hidden">{t.sharePage.kioskRevoke}</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {links.data.map((k) => {
              const state = kioskState(k, now);
              const shown = k.label || t.sharePage.kioskUnlabelled;
              return (
                <tr key={k.id} data-kiosk={k.id} data-state={state}>
                  <th scope="row">{shown}</th>
                  <td data-label={t.sharePage.kioskCreatedAt}>
                    <time dateTime={k.created}>{dateFmt.format(new Date(k.created))}</time>
                  </td>
                  <td data-label={t.sharePage.kioskExpiresAt}>
                    {k.expires ? (
                      <time dateTime={k.expires}>{dateFmt.format(new Date(k.expires))}</time>
                    ) : (
                      t.sharePage.kioskNoExpiry
                    )}
                  </td>
                  <td data-label={t.sharePage.kioskState}>
                    <span className={state === "active" ? styles.ok : styles.badge}>
                      {state === "active"
                        ? t.sharePage.kioskActive
                        : state === "revoked"
                          ? t.sharePage.kioskRevoked
                          : t.sharePage.kioskExpired}
                    </span>
                  </td>
                  <td>
                    {state === "active" && (
                      <button
                        type="button"
                        className="small"
                        aria-label={fmt(t.sharePage.kioskRevokeLabel, { label: shown })}
                        disabled={revoke.isPending}
                        onClick={() => {
                          if (window.confirm(t.sharePage.kioskRevokeConfirm)) {
                            revoke.mutate(k.id);
                          }
                        }}
                      >
                        {t.sharePage.kioskRevoke}
                      </button>
                    )}
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      )}
    </section>
  );
}
