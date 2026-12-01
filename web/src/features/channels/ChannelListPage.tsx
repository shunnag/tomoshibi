// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useState } from "react";
import { Link, useNavigate } from "react-router";
import { Alert, errorMessage } from "../../app/forms";
import { Loading } from "../../app/Loading";
import { useDocumentTitle } from "../../app/useDocumentTitle";
import { fmt, useLocale, useT } from "../../i18n";
import { useMeta } from "../auth/hooks";
import { ExportDialog } from "./ExportDialog";
import { ImportDialog } from "./ImportDialog";
import { displayName, useChannels, useCreateChannel, type Channel } from "./hooks";
import { KeyField } from "./KeyField";
import styles from "./ChannelListPage.module.css";

/** ChannelListPage lists the user's channels (SPEC 4.4 "My channels"). */
export function ChannelListPage() {
  const t = useT();
  const [locale] = useLocale();
  useDocumentTitle(t.channels.title);
  const channels = useChannels();
  const meta = useMeta();
  const create = useCreateChannel();
  const navigate = useNavigate();
  const [exporting, setExporting] = useState<{ id: number; label: string } | null>(null);
  const [importing, setImporting] = useState<{ id: number; label: string } | null>(null);
  const dateFmt = new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeStyle: "medium" });

  const onCreate = () => {
    create.mutate(undefined, {
      onSuccess: (c) => void navigate("/channels/" + String(c.id) + "/created"),
    });
  };
  const label = (c: Channel) => displayName(c.name) || fmt(t.channels.untitled, { id: c.id });

  return (
    <section>
      <div className={styles.head}>
        <h1>{t.channels.title}</h1>
        <button type="button" className="primary" onClick={onCreate} disabled={create.isPending}>
          {create.isPending ? t.channels.creating : t.channels.create}
        </button>
      </div>
      <p className="muted">{t.channels.lead}</p>
      <p>
        <Link to="/device-keys">{t.channelSettings.deviceKeys}</Link>
      </p>
      {create.error && <Alert>{errorMessage(t, create.error)}</Alert>}
      {channels.isPending && <Loading />}
      {channels.isError && <Alert>{errorMessage(t, channels.error)}</Alert>}
      {channels.data?.length === 0 && <p>{t.channels.empty}</p>}
      {channels.data && channels.data.length > 0 && (
        <table className={styles.table}>
          <caption className="visually-hidden">{t.channels.tableCaption}</caption>
          <thead>
            <tr>
              <th scope="col">{t.channels.name}</th>
              <th scope="col">{t.channels.id}</th>
              <th scope="col">{t.channels.writeKey}</th>
              <th scope="col">{t.channels.readKey}</th>
              <th scope="col">{t.channels.lastPost}</th>
              <th scope="col">{t.channels.actions}</th>
            </tr>
          </thead>
          <tbody>
            {channels.data.map((c) => (
              <tr key={c.id}>
                <th scope="row" data-label={t.channels.name}>
                  {c.defaultBoard ? (
                    <Link to={"/boards/" + String(c.defaultBoard)} title={c.name || undefined}>
                      {label(c)}
                    </Link>
                  ) : (
                    label(c)
                  )}
                </th>
                <td data-label={t.channels.id}>
                  <code>{c.id}</code>
                </td>
                <td data-label={t.channels.writeKey}>
                  <KeyField
                    ch={c.id}
                    which="writeKey"
                    masked={c.keysMasked?.writeKey ?? ""}
                    label={t.channels.writeKey}
                  />
                </td>
                <td data-label={t.channels.readKey}>
                  <KeyField
                    ch={c.id}
                    which="readKey"
                    masked={c.keysMasked?.readKey ?? ""}
                    label={t.channels.readKey}
                  />
                </td>
                <td data-label={t.channels.lastPost}>
                  {c.lastPost ? (
                    <time dateTime={c.lastPost}>{dateFmt.format(new Date(c.lastPost))}</time>
                  ) : (
                    <span className="muted">{t.channels.never}</span>
                  )}
                </td>
                <td data-label={t.channels.actions}>
                  <button
                    type="button"
                    className="small"
                    aria-label={fmt(t.channels.exportLabel, { name: label(c) })}
                    onClick={() => {
                      setExporting({ id: c.id, label: label(c) });
                    }}
                  >
                    {t.channels.exportCsv}
                  </button>{" "}
                  <Link
                    to={"/channels/" + String(c.id) + "/settings"}
                    aria-label={fmt(t.channelSettings.settingsLabel, { name: label(c) })}
                  >
                    {t.channelSettings.settings}
                  </Link>{" "}
                  <button
                    type="button"
                    className="small"
                    aria-label={fmt(t.importDialog.openLabel, { name: label(c) })}
                    onClick={() => {
                      setImporting({ id: c.id, label: label(c) });
                    }}
                  >
                    {t.importDialog.open}
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {importing && (
        <ImportDialog
          channel={importing}
          timezone={meta.data?.timezone ?? "Asia/Tokyo"}
          onClose={() => {
            setImporting(null);
          }}
        />
      )}
      {exporting && (
        <ExportDialog
          channel={exporting}
          timezone={meta.data?.timezone ?? "Asia/Tokyo"}
          onClose={() => {
            setExporting(null);
          }}
        />
      )}
    </section>
  );
}
