// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useState, type SubmitEvent } from "react";
import { Link, useNavigate } from "react-router";
import { ApiError } from "../../api";
import { Alert, errorMessage, formStyles } from "../../app/forms";
import { Loading } from "../../app/Loading";
import { useDocumentTitle } from "../../app/useDocumentTitle";
import { fmt, useT } from "../../i18n";
import type { Messages } from "../../i18n/ja";
import { displayName, useChannels } from "../channels/hooks";
import { useBoards, useCreateBoard, type Board } from "./hooks";
import styles from "./BoardListPage.module.css";

/**
 * boardLabel is the name of a board in lists (20 characters, SPEC 2.6). An
 * unnamed default board is named after its channel when the channel's name
 * is known (the user's own channels), else after the channel id.
 */
export function boardLabel(
  t: Messages,
  b: Pick<Board, "id" | "name" | "channel">,
  channelNames?: ReadonlyMap<number, string>,
): string {
  if (b.name) {
    return displayName(b.name);
  }
  const channelName = b.channel ? channelNames?.get(b.channel) : undefined;
  if (channelName) {
    return displayName(fmt(t.board.channelBoard, { name: channelName }));
  }
  return b.channel
    ? fmt(t.boardList.channelBoard, { id: b.channel })
    : fmt(t.board.untitled, { id: b.id });
}

export function visibilityLabel(t: Messages, v: Board["visibility"]): string {
  return v === "public"
    ? t.boardList.public
    : v === "members"
      ? t.boardList.members
      : t.boardList.private;
}

/**
 * BoardListPage lists my boards and the boards other users share with
 * members, and creates boards (SPEC 4.5; DESIGN 10.2 scope my | members).
 */
export function BoardListPage() {
  const t = useT();
  useDocumentTitle(t.boardList.title);
  const mine = useBoards("my");
  const shared = useBoards("members");
  const create = useCreateBoard();
  const navigate = useNavigate();
  const [name, setName] = useState("");

  const submit = (e: SubmitEvent<HTMLFormElement>) => {
    e.preventDefault();
    create.mutate(
      { name: name.trim() },
      {
        onSuccess: (b) => {
          void navigate("/boards/" + String(b.id) + "?edit");
        },
      },
    );
  };
  const createError =
    create.error instanceof ApiError && create.error.code === "quota_exceeded"
      ? fmt(t.boardList.quota, { max: create.error.max ?? 0 })
      : create.error
        ? errorMessage(t, create.error)
        : "";

  return (
    <section>
      <h1>{t.boardList.title}</h1>
      <p className="muted">{t.boardList.lead}</p>
      <form className={styles.create} onSubmit={submit}>
        <div className={formStyles.field}>
          <label htmlFor="new-board-name">{t.boardList.newName}</label>
          <input
            id="new-board-name"
            type="text"
            maxLength={80}
            value={name}
            placeholder={t.boardList.newNamePlaceholder}
            onChange={(e) => {
              setName(e.target.value);
            }}
          />
        </div>
        <button type="submit" className="primary" disabled={create.isPending}>
          {create.isPending ? t.boardList.creating : t.boardList.create}
        </button>
      </form>
      {createError && <Alert>{createError}</Alert>}

      <h2>{t.boardList.mine}</h2>
      {mine.isPending && <Loading />}
      {mine.isError && <Alert>{errorMessage(t, mine.error)}</Alert>}
      {mine.data?.length === 0 && <p>{t.boardList.emptyMine}</p>}
      {mine.data && mine.data.length > 0 && (
        <BoardTable boards={mine.data} own caption={t.boardList.mine} />
      )}

      <h2>{t.boardList.shared}</h2>
      <p className="muted">{t.boardList.sharedLead}</p>
      {shared.isPending && <Loading />}
      {shared.isError && <Alert>{errorMessage(t, shared.error)}</Alert>}
      {shared.data?.length === 0 && <p>{t.boardList.emptyShared}</p>}
      {shared.data && shared.data.length > 0 && (
        <BoardTable boards={shared.data} own={false} caption={t.boardList.shared} />
      )}
    </section>
  );
}

function BoardTable({ boards, own, caption }: { boards: Board[]; own: boolean; caption: string }) {
  const t = useT();
  const channels = useChannels();
  const channelNames = new Map((channels.data ?? []).map((c) => [c.id, c.name] as const));
  return (
    <table className={styles.table}>
      <caption className="visually-hidden">{caption}</caption>
      <thead>
        <tr>
          <th scope="col">{t.boardList.name}</th>
          {!own && <th scope="col">{t.boardList.owner}</th>}
          <th scope="col">{t.boardList.visibility}</th>
          <th scope="col">{t.boardList.charts}</th>
          {own && <th scope="col">{t.boardList.actions}</th>}
        </tr>
      </thead>
      <tbody>
        {boards.map((b) => (
          <tr key={b.id}>
            <th scope="row" data-label={t.boardList.name}>
              <Link to={"/boards/" + String(b.id)} title={b.name || undefined}>
                {boardLabel(t, b, channelNames)}
              </Link>
            </th>
            {!own && (
              <td data-label={t.boardList.owner}>
                {(b.ownerName ?? "") || t.boardList.noOwnerName}
              </td>
            )}
            <td data-label={t.boardList.visibility}>{visibilityLabel(t, b.visibility)}</td>
            <td data-label={t.boardList.charts}>{b.charts}</td>
            {own && (
              <td data-label={t.boardList.actions}>
                <Link
                  to={"/boards/" + String(b.id) + "/settings"}
                  aria-label={fmt(t.boardList.settingsLabel, {
                    name: boardLabel(t, b, channelNames),
                  })}
                >
                  {t.boardList.settings}
                </Link>
              </td>
            )}
          </tr>
        ))}
      </tbody>
    </table>
  );
}
