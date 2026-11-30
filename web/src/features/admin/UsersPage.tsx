// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useState, type SubmitEvent } from "react";
import { ApiError, isStatus } from "../../api";
import { Alert, Field, errorMessage, fieldMessage, formStyles } from "../../app/forms";
import { Loading } from "../../app/Loading";
import { useDocumentTitle } from "../../app/useDocumentTitle";
import { fmt, useLocale, useT } from "../../i18n";
import type { Messages } from "../../i18n/ja";
import { useSession } from "../auth/hooks";
import { AdminPage, cx, LinkBox, Modal } from "./AdminParts";
import {
  useAdminUsers,
  useCreateInvite,
  useCreateUser,
  useDeleteUser,
  usePatchUser,
  useResetLink,
  type AdminUser,
} from "./hooks";
import styles from "./admin.module.css";

type Role = "admin" | "member" | "viewer";

function roleName(t: Messages, r: string): string {
  return r === "admin"
    ? t.admin.roleAdmin
    : r === "viewer"
      ? t.admin.roleViewer
      : t.admin.roleMember;
}

function stateName(t: Messages, s: string): string {
  return s === "active"
    ? t.admin.stateActive
    : s === "disabled"
      ? t.admin.stateDisabled
      : t.admin.statePending;
}

function conflictText(t: Messages, err: unknown, fallback: string): string {
  if (err instanceof ApiError && err.status === 409) {
    return err.detail?.includes("administrator") ? t.admin.lastAdmin : fallback;
  }
  return errorMessage(t, err);
}

/** UsersPage lists, creates, changes and removes accounts (SPEC 4.12 admin). */
export function UsersPage() {
  const t = useT();
  const [locale] = useLocale();
  useDocumentTitle(t.admin.usersTitle);
  const session = useSession();
  const myId = session.data?.user?.id ?? 0;
  const [q, setQ] = useState("");
  const [search, setSearch] = useState("");
  const [page, setPage] = useState(1);
  const users = useAdminUsers(search, page);
  const [dialog, setDialog] = useState<
    | { kind: "create" }
    | { kind: "invite" }
    | { kind: "edit"; user: AdminUser }
    | { kind: "link"; user: AdminUser }
    | null
  >(null);
  const del = useDeleteUser();
  const dateFmt = new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeStyle: "short" });
  const pages = users.data ? Math.max(1, Math.ceil(users.data.total / users.data.perPage)) : 1;
  const close = () => {
    setDialog(null);
  };

  return (
    <AdminPage title={t.admin.usersTitle} lead={t.admin.usersLead}>
      <div className={styles.toolbar}>
        <button
          type="button"
          className="primary"
          onClick={() => {
            setDialog({ kind: "create" });
          }}
        >
          {t.admin.addUser}
        </button>
        <button
          type="button"
          onClick={() => {
            setDialog({ kind: "invite" });
          }}
        >
          {t.admin.invite}
        </button>
        <form
          role="search"
          onSubmit={(e) => {
            e.preventDefault();
            setPage(1);
            setSearch(q.trim());
          }}
        >
          <label>
            {t.admin.search}
            <input
              type="search"
              value={q}
              onChange={(e) => {
                setQ(e.target.value);
              }}
            />
          </label>
          <button type="submit">{t.admin.searchSubmit}</button>
        </form>
      </div>
      {users.isPending && <Loading />}
      {users.isError && <Alert>{errorMessage(t, users.error)}</Alert>}
      {del.isError && <Alert>{conflictText(t, del.error, t.admin.cannotDeleteSelf)}</Alert>}
      {users.data && (
        <>
          <p className="muted" role="status">
            {fmt(t.admin.userCount, { count: users.data.total })}
          </p>
          <table className={styles.table}>
            <caption className="visually-hidden">{t.admin.usersTitle}</caption>
            <thead>
              <tr>
                <th scope="col">{t.admin.colUser}</th>
                <th scope="col">{t.admin.colRole}</th>
                <th scope="col">{t.admin.colState}</th>
                <th scope="col">{t.admin.colChannels}</th>
                <th scope="col">{t.admin.colLastLogin}</th>
                <th scope="col">{t.admin.colActions}</th>
              </tr>
            </thead>
            <tbody>
              {users.data.users.map((u) => (
                <tr key={u.id}>
                  <th scope="row" data-label={t.admin.colUser}>
                    {u.name || u.email}
                    {u.name && <div className="muted">{u.email}</div>}
                    {!u.hasPassword && <div className="muted">{t.admin.noPassword}</div>}
                  </th>
                  <td data-label={t.admin.colRole}>{roleName(t, u.role)}</td>
                  <td data-label={t.admin.colState}>{stateName(t, u.state)}</td>
                  <td data-label={t.admin.colChannels}>{u.channels}</td>
                  <td data-label={t.admin.colLastLogin}>
                    {u.lastLogin ? (
                      <time dateTime={u.lastLogin}>{dateFmt.format(new Date(u.lastLogin))}</time>
                    ) : (
                      <span className="muted">{t.admin.never}</span>
                    )}
                  </td>
                  <td data-label={t.admin.colActions}>
                    <div className={styles.actions}>
                      <button
                        type="button"
                        className="small"
                        aria-label={fmt(t.admin.editLabel, { user: u.email })}
                        onClick={() => {
                          setDialog({ kind: "edit", user: u });
                        }}
                      >
                        {t.admin.edit}
                      </button>
                      <button
                        type="button"
                        className="small"
                        aria-label={fmt(t.admin.resetLinkLabel, { user: u.email })}
                        onClick={() => {
                          setDialog({ kind: "link", user: u });
                        }}
                      >
                        {t.admin.resetLink}
                      </button>
                      {u.id !== myId && (
                        <button
                          type="button"
                          className={cx("small", styles.danger)}
                          aria-label={fmt(t.admin.deleteLabel, { user: u.email })}
                          disabled={del.isPending}
                          onClick={() => {
                            if (
                              window.confirm(
                                fmt(t.admin.deleteConfirm, { user: u.email, channels: u.channels }),
                              )
                            ) {
                              del.mutate(u.id);
                            }
                          }}
                        >
                          {t.admin.delete}
                        </button>
                      )}
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          {pages > 1 && (
            <nav aria-label={t.admin.pagesLabel} className={styles.actions}>
              <button
                type="button"
                disabled={page <= 1}
                onClick={() => {
                  setPage(page - 1);
                }}
              >
                {t.admin.prevPage}
              </button>
              <span>{fmt(t.admin.pageOf, { page, pages })}</span>
              <button
                type="button"
                disabled={page >= pages}
                onClick={() => {
                  setPage(page + 1);
                }}
              >
                {t.admin.nextPage}
              </button>
            </nav>
          )}
        </>
      )}
      {dialog?.kind === "create" && <CreateUserDialog onClose={close} />}
      {dialog?.kind === "invite" && <InviteDialog onClose={close} />}
      {dialog?.kind === "edit" && (
        <EditUserDialog user={dialog.user} self={dialog.user.id === myId} onClose={close} />
      )}
      {dialog?.kind === "link" && <ResetLinkDialog user={dialog.user} onClose={close} />}
    </AdminPage>
  );
}

function RoleSelect({ value, onChange }: { value: Role; onChange: (r: Role) => void }) {
  const t = useT();
  return (
    <Field label={t.admin.colRole} help={t.admin.roleHelp}>
      {(p) => (
        <select
          {...p}
          value={value}
          onChange={(e) => {
            onChange(e.target.value as Role);
          }}
        >
          <option value="member">{t.admin.roleMember}</option>
          <option value="viewer">{t.admin.roleViewer}</option>
          <option value="admin">{t.admin.roleAdmin}</option>
        </select>
      )}
    </Field>
  );
}

function CreateUserDialog({ onClose }: { onClose: () => void }) {
  const t = useT();
  const create = useCreateUser();
  const [f, setF] = useState({
    email: "",
    name: "",
    password: "",
    role: "member" as Role,
    userKey: "",
  });
  const fields = create.error instanceof ApiError ? create.error.fieldCodes() : {};
  const submit = (e: SubmitEvent<HTMLFormElement>) => {
    e.preventDefault();
    create.mutate(
      {
        email: f.email.trim(),
        name: f.name.trim(),
        role: f.role,
        ...(f.password ? { password: f.password } : {}),
        ...(f.userKey.trim() ? { userKey: f.userKey.trim() } : {}),
      },
      { onSuccess: onClose },
    );
  };
  let alert: string | undefined;
  if (isStatus(create.error, 409)) {
    alert = t.admin.userExists;
  } else if (create.error && Object.keys(fields).length === 0) {
    alert = errorMessage(t, create.error);
  }
  return (
    <Modal title={t.admin.addUser} onClose={onClose}>
      <form className={formStyles.form} onSubmit={submit} noValidate>
        {alert && <Alert>{alert}</Alert>}
        <Field label={t.account.email} error={fieldMessage(t, "email", fields.email)}>
          {(p) => (
            <input
              {...p}
              type="email"
              autoComplete="off"
              required
              value={f.email}
              onChange={(e) => {
                setF({ ...f, email: e.target.value });
              }}
            />
          )}
        </Field>
        <Field label={t.account.displayName} error={fieldMessage(t, "name", fields.name)}>
          {(p) => (
            <input
              {...p}
              maxLength={32}
              value={f.name}
              onChange={(e) => {
                setF({ ...f, name: e.target.value });
              }}
            />
          )}
        </Field>
        <Field
          label={t.admin.initialPassword}
          help={t.admin.initialPasswordHelp}
          error={fieldMessage(t, "password", fields.password)}
        >
          {(p) => (
            <input
              {...p}
              type="password"
              autoComplete="new-password"
              value={f.password}
              onChange={(e) => {
                setF({ ...f, password: e.target.value });
              }}
            />
          )}
        </Field>
        <RoleSelect
          value={f.role}
          onChange={(role) => {
            setF({ ...f, role });
          }}
        />
        <Field
          label={t.admin.importUserKey}
          help={t.admin.importUserKeyHelp}
          error={fieldMessage(t, "userKey", fields.userKey)}
        >
          {(p) => (
            <input
              {...p}
              autoComplete="off"
              spellCheck={false}
              value={f.userKey}
              onChange={(e) => {
                setF({ ...f, userKey: e.target.value });
              }}
            />
          )}
        </Field>
        <div className={formStyles.actions}>
          <button type="submit" className="primary" disabled={create.isPending}>
            {t.admin.create}
          </button>
          <button type="button" onClick={onClose}>
            {t.admin.cancel}
          </button>
        </div>
      </form>
    </Modal>
  );
}

function InviteDialog({ onClose }: { onClose: () => void }) {
  const t = useT();
  const invite = useCreateInvite();
  const [email, setEmail] = useState("");
  const [role, setRole] = useState<Role>("member");
  const fields = invite.error instanceof ApiError ? invite.error.fieldCodes() : {};
  const submit = (e: SubmitEvent<HTMLFormElement>) => {
    e.preventDefault();
    invite.mutate({ email: email.trim(), role });
  };
  return (
    <Modal title={t.admin.invite} onClose={onClose}>
      {invite.data ? (
        <div className={formStyles.form}>
          <p role="status">{invite.data.mailed ? t.admin.inviteMailed : t.admin.inviteShown}</p>
          <LinkBox label={t.admin.inviteLink} url={invite.data.url} />
          <p className="muted">{t.admin.linkOnce}</p>
          <div className={formStyles.actions}>
            <button type="button" className="primary" onClick={onClose}>
              {t.app.close}
            </button>
          </div>
        </div>
      ) : (
        <form className={formStyles.form} onSubmit={submit} noValidate>
          <p className="muted">{t.admin.inviteLead}</p>
          {isStatus(invite.error, 409) && <Alert>{t.admin.userExists}</Alert>}
          {invite.error && !isStatus(invite.error, 409) && !fields.email && (
            <Alert>{errorMessage(t, invite.error)}</Alert>
          )}
          <Field label={t.account.email} error={fieldMessage(t, "email", fields.email)}>
            {(p) => (
              <input
                {...p}
                type="email"
                autoComplete="off"
                required
                value={email}
                onChange={(e) => {
                  setEmail(e.target.value);
                }}
              />
            )}
          </Field>
          <RoleSelect value={role} onChange={setRole} />
          <div className={formStyles.actions}>
            <button type="submit" className="primary" disabled={invite.isPending}>
              {t.admin.makeInvite}
            </button>
            <button type="button" onClick={onClose}>
              {t.admin.cancel}
            </button>
          </div>
        </form>
      )}
    </Modal>
  );
}

function quotaText(v: number | null | undefined): string {
  return v === null || v === undefined ? "" : String(v);
}

function EditUserDialog({
  user,
  self,
  onClose,
}: {
  user: AdminUser;
  self: boolean;
  onClose: () => void;
}) {
  const t = useT();
  const patch = usePatchUser();
  const [f, setF] = useState({
    name: user.name,
    role: user.role,
    state: user.state === "disabled" ? "disabled" : "active",
    maxCh: quotaText(user.quotas?.maxCh),
    maxBd: quotaText(user.quotas?.maxBd),
    maxNtf: quotaText(user.quotas?.maxNtf),
  });
  const fields = patch.error instanceof ApiError ? patch.error.fieldCodes() : {};
  const quota = (v: string) => (v.trim() === "" ? null : Number(v));
  const submit = (e: SubmitEvent<HTMLFormElement>) => {
    e.preventDefault();
    patch.mutate(
      {
        id: user.id,
        body: {
          name: f.name.trim(),
          role: f.role,
          state: f.state as "active" | "disabled",
          quotas: { maxCh: quota(f.maxCh), maxBd: quota(f.maxBd), maxNtf: quota(f.maxNtf) },
        },
      },
      { onSuccess: onClose },
    );
  };
  return (
    <Modal title={fmt(t.admin.editTitle, { user: user.email })} onClose={onClose}>
      <form className={formStyles.form} onSubmit={submit} noValidate>
        {patch.error && Object.keys(fields).length === 0 && (
          <Alert>{conflictText(t, patch.error, t.admin.userExists)}</Alert>
        )}
        {self && <p className="muted">{t.admin.selfNote}</p>}
        <Field label={t.account.displayName} error={fieldMessage(t, "name", fields.name)}>
          {(p) => (
            <input
              {...p}
              maxLength={32}
              value={f.name}
              onChange={(e) => {
                setF({ ...f, name: e.target.value });
              }}
            />
          )}
        </Field>
        <RoleSelect
          value={f.role}
          onChange={(role) => {
            setF({ ...f, role });
          }}
        />
        <Field label={t.admin.colState} help={t.admin.stateHelp}>
          {(p) => (
            <select
              {...p}
              value={f.state}
              onChange={(e) => {
                setF({ ...f, state: e.target.value });
              }}
            >
              <option value="active">{t.admin.stateActive}</option>
              <option value="disabled">{t.admin.stateDisabled}</option>
            </select>
          )}
        </Field>
        <fieldset className={formStyles.fieldset}>
          <legend className={formStyles.legend}>{t.admin.quotas}</legend>
          <p className="muted">{t.admin.quotasHelp}</p>
          <div className={styles.grid}>
            {(
              [
                ["maxCh", t.admin.quotaCh],
                ["maxBd", t.admin.quotaBd],
                ["maxNtf", t.admin.quotaNtf],
              ] as const
            ).map(([k, label]) => (
              <label key={k}>
                {label}
                <input
                  type="number"
                  min={0}
                  inputMode="numeric"
                  value={f[k]}
                  aria-invalid={fields["quotas." + k] ? true : undefined}
                  onChange={(e) => {
                    setF({ ...f, [k]: e.target.value });
                  }}
                />
              </label>
            ))}
          </div>
        </fieldset>
        <div className={formStyles.actions}>
          <button type="submit" className="primary" disabled={patch.isPending}>
            {t.account.save}
          </button>
          <button type="button" onClick={onClose}>
            {t.admin.cancel}
          </button>
        </div>
      </form>
    </Modal>
  );
}

function ResetLinkDialog({ user, onClose }: { user: AdminUser; onClose: () => void }) {
  const t = useT();
  const link = useResetLink();
  return (
    <Modal title={fmt(t.admin.resetLinkTitle, { user: user.email })} onClose={onClose}>
      <div className={formStyles.form}>
        {link.data ? (
          <>
            <LinkBox label={t.admin.resetLinkField} url={link.data.url} />
            <p className="muted">{t.admin.resetLinkNote}</p>
          </>
        ) : (
          <>
            <p>{t.admin.resetLinkLead}</p>
            {link.error && <Alert>{errorMessage(t, link.error)}</Alert>}
            <button
              type="button"
              className="primary"
              disabled={link.isPending}
              onClick={() => {
                link.mutate(user.id);
              }}
            >
              {t.admin.makeResetLink}
            </button>
          </>
        )}
        <div className={formStyles.actions}>
          <button type="button" onClick={onClose}>
            {t.app.close}
          </button>
        </div>
      </div>
    </Modal>
  );
}
