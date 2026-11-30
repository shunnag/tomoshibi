// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useState, type SubmitEvent } from "react";
import { Link, Navigate, useLocation, useNavigate, useParams } from "react-router";
import { ApiError, isStatus } from "../../api";
import { ConfirmDialog } from "../../app/ConfirmDialog";
import { Alert, errorMessage, Field, fieldMessage, formStyles } from "../../app/forms";
import { Loading } from "../../app/Loading";
import { useDocumentTitle } from "../../app/useDocumentTitle";
import { fmt, useT } from "../../i18n";
import { useSession } from "../auth/hooks";
import { boardLabel } from "./BoardListPage";
import { useBoard, useDeleteBoard, usePatchBoard, type Board } from "./hooks";
import styles from "./BoardSettingsPage.module.css";

interface Draft {
  name: string;
  description: string;
  visibility: Board["visibility"];
  background: string;
}

/**
 * BoardSettingsPage changes a board's name, description, visibility and
 * background image (SPEC 4.9) and deletes the board. The public view link
 * is managed on the share page (/boards/:id/share).
 */
export function BoardSettingsPage() {
  const t = useT();
  const id = Number.parseInt(useParams().id ?? "", 10);
  const loc = useLocation();
  const session = useSession();
  const board = useBoard(id);
  useDocumentTitle(t.boardSettings.title);

  if (board.isPending || session.isPending) {
    return <Loading />;
  }
  if (board.isError) {
    if (isStatus(board.error, 401, 403, 404) && !session.data) {
      return <Navigate to={"/login?next=" + encodeURIComponent(loc.pathname)} replace />;
    }
    return (
      <Alert>{isStatus(board.error, 404) ? t.board.notFound : errorMessage(t, board.error)}</Alert>
    );
  }
  if (!board.data.editable) {
    return <Alert>{t.boardSettings.notEditable}</Alert>;
  }
  return <BoardSettingsForm key={board.data.id} board={board.data} />;
}

function BoardSettingsForm({ board }: { board: Board }) {
  const t = useT();
  const id = board.id;
  const patch = usePatchBoard(id);
  const remove = useDeleteBoard(id);
  const navigate = useNavigate();
  const [draft, setDraft] = useState<Draft>(() => ({
    name: board.name,
    description: board.description,
    visibility: board.visibility,
    background: board.background ?? "",
  }));
  // The visibility the form was opened with: a save that leaves it alone
  // does not send it, so it never undoes a change made on the share page
  // meanwhile (a visibility change issues or revokes the view token).
  const [openedWith] = useState(board.visibility);
  const [saved, setSaved] = useState(false);
  const [confirm, setConfirm] = useState(false);
  const fieldErrors = patch.error instanceof ApiError ? patch.error.fieldCodes() : {};
  const err = (f: string) => fieldMessage(t, f, fieldErrors[f]);
  const submit = (e: SubmitEvent<HTMLFormElement>) => {
    e.preventDefault();
    setSaved(false);
    patch.mutate(
      {
        name: draft.name.trim(),
        description: draft.description,
        ...(draft.visibility === openedWith ? {} : { visibility: draft.visibility }),
        background: draft.background.trim(),
      },
      {
        onSuccess: () => {
          setSaved(true);
        },
      },
    );
  };
  const label = boardLabel(t, board);
  return (
    <section className={styles.page}>
      <p>
        <Link to={"/boards/" + String(id)}>{fmt(t.boardSettings.back, { name: label })}</Link>
      </p>
      <h1>{t.boardSettings.title}</h1>
      <form className={[formStyles.form, styles.form].join(" ")} onSubmit={submit} noValidate>
        <Field label={t.boardSettings.name} help={t.boardSettings.nameHelp} error={err("name")}>
          {(p) => (
            <input
              {...p}
              type="text"
              maxLength={80}
              value={draft.name}
              onChange={(e) => {
                setDraft({ ...draft, name: e.target.value });
              }}
            />
          )}
        </Field>
        <Field
          label={t.boardSettings.description}
          help={t.boardSettings.descriptionHelp}
          error={err("description")}
        >
          {(p) => (
            <textarea
              {...p}
              rows={4}
              maxLength={256}
              value={draft.description}
              onChange={(e) => {
                setDraft({ ...draft, description: e.target.value });
              }}
            />
          )}
        </Field>
        <fieldset className={formStyles.fieldset}>
          <legend className={formStyles.legend}>{t.boardSettings.visibility}</legend>
          {(["private", "members", "public"] as const).map((v) => (
            <label key={v} className={formStyles.choice}>
              <input
                type="radio"
                name="visibility"
                value={v}
                checked={draft.visibility === v}
                onChange={() => {
                  setDraft({ ...draft, visibility: v });
                }}
              />
              <span>
                <strong>{t.boardSettings.vis[v]}</strong>
                <br />
                <span className="muted">{t.boardSettings.visHelp[v]}</span>
              </span>
            </label>
          ))}
          {draft.visibility === "public" && (
            <p className={styles.warning} role="note">
              {t.boardSettings.publicWarning}
            </p>
          )}
          <p className={formStyles.help}>
            {t.boardSettings.shareHint}{" "}
            <Link to={"/boards/" + String(id) + "/share"}>{t.boardPage.share}</Link>
          </p>
        </fieldset>
        <Field
          label={t.boardSettings.background}
          help={t.boardSettings.backgroundHelp}
          error={err("background")}
        >
          {(p) => (
            <input
              {...p}
              type="url"
              inputMode="url"
              maxLength={2048}
              placeholder="https://"
              value={draft.background}
              onChange={(e) => {
                setDraft({ ...draft, background: e.target.value });
              }}
            />
          )}
        </Field>
        {patch.error && !(patch.error instanceof ApiError && patch.error.errors.length > 0) && (
          <Alert>{errorMessage(t, patch.error)}</Alert>
        )}
        <div className={formStyles.actions}>
          <button type="submit" className="primary" disabled={patch.isPending}>
            {patch.isPending ? t.boardSettings.saving : t.boardSettings.save}
          </button>
          <span role="status" aria-live="polite" className={styles.ok}>
            {saved && !patch.isPending ? t.boardSettings.saved : ""}
          </span>
        </div>
      </form>

      <section className={styles.danger} aria-labelledby="board-danger">
        <h2 id="board-danger">{t.boardSettings.danger}</h2>
        <p>{t.boardSettings.deleteHelp}</p>
        <button
          type="button"
          className={styles.dangerButton}
          onClick={() => {
            setConfirm(true);
          }}
        >
          {t.boardSettings.delete}
        </button>
      </section>
      {confirm && (
        <ConfirmDialog
          title={t.boardSettings.deleteTitle}
          confirmLabel={t.boardSettings.deleteConfirm}
          cancelLabel={t.chartDialog.cancel}
          busy={remove.isPending}
          error={remove.error ? errorMessage(t, remove.error) : undefined}
          onConfirm={() => {
            remove.mutate(undefined, {
              onSuccess: () => {
                void navigate("/boards", { replace: true });
              },
            });
          }}
          onClose={() => {
            remove.reset();
            setConfirm(false);
          }}
        >
          <p>{fmt(t.boardSettings.deleteBody, { name: label })}</p>
        </ConfirmDialog>
      )}
    </section>
  );
}
