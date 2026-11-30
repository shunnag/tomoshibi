// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { Link, useParams } from "react-router";
import { Alert, errorMessage } from "../../app/forms";
import { Loading } from "../../app/Loading";
import { useDocumentTitle } from "../../app/useDocumentTitle";
import { useT } from "../../i18n";
import { useChannel, useChannelKeys } from "./hooks";
import { KeyField } from "./KeyField";
import styles from "./ChannelCreatedPage.module.css";

/**
 * ChannelCreatedPage is the result page after "create channel": the id and
 * both keys (masked until revealed) and a ready-to-run example of a data
 * post to the device API.
 */
export function ChannelCreatedPage() {
  const t = useT();
  useDocumentTitle(t.created.title);
  const ch = Number.parseInt(useParams().ch ?? "", 10);
  const channel = useChannel(ch);
  const keys = useChannelKeys(ch);
  if (channel.isPending) {
    return <Loading />;
  }
  if (channel.isError) {
    return <Alert>{errorMessage(t, channel.error)}</Alert>;
  }
  const c = channel.data;
  const key = keys.data?.writeKey ?? "<" + t.created.writeKeyPlaceholder + ">";
  const example =
    "curl -X POST " +
    window.location.origin +
    "/api/v2/channels/" +
    String(c.id) +
    "/data \\\n  -H 'Content-Type: application/json' \\\n  -d '" +
    JSON.stringify({ writeKey: key, d1: 23.5, d2: 60 }) +
    "'";
  return (
    <section className={styles.page}>
      <h1>{t.created.title}</h1>
      <p>{t.created.lead}</p>
      <dl className={styles.facts}>
        <dt>{t.created.id}</dt>
        <dd>
          <code className={styles.id}>{c.id}</code>
        </dd>
        <dt>{t.channels.writeKey}</dt>
        <dd>
          <KeyField
            ch={c.id}
            which="writeKey"
            masked={c.keysMasked?.writeKey ?? ""}
            label={t.channels.writeKey}
          />
        </dd>
        <dt>{t.channels.readKey}</dt>
        <dd>
          <KeyField
            ch={c.id}
            which="readKey"
            masked={c.keysMasked?.readKey ?? ""}
            label={t.channels.readKey}
          />
        </dd>
      </dl>
      <p className="muted">{t.created.keyWarning}</p>
      <h2>{t.created.example}</h2>
      <pre>
        <code>{example}</code>
      </pre>
      <p className="muted">{t.created.exampleHelp}</p>
      <p className={styles.links}>
        {c.defaultBoard ? (
          <Link to={"/boards/" + String(c.defaultBoard)}>{t.created.openBoard}</Link>
        ) : null}
        <Link to="/channels">{t.created.backToList}</Link>
      </p>
    </section>
  );
}
