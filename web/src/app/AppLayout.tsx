// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useEffect, useRef } from "react";
import { Link, NavLink, Navigate, Outlet, useLocation, useNavigate } from "react-router";
import { locales, useLocale, useT, type Locale } from "../i18n";
import { useLogout, useMeta, useSession } from "../features/auth/hooks";
import { setThemeChoice, useThemeChoice, type ThemeChoice } from "./theme";
import styles from "./AppLayout.module.css";

/**
 * AppLayout is the shell (SPEC 4.2): header navigation that depends on the
 * login state, the user menu, theme and language choices, and the page.
 * While the instance has no administrator every page leads to /setup.
 */
export function AppLayout() {
  const t = useT();
  const meta = useMeta();
  const session = useSession();
  const loc = useLocation();
  const user = session.data?.kind === "full" ? session.data.user : null;
  const gallery = meta.data?.features?.gallery === true;

  // A menu entry stays marked on every page of its section (the two
  // monitor pages, the admin pages).
  const section =
    (prefix: string) =>
    ({ isActive }: { isActive: boolean }) =>
      isActive || loc.pathname.startsWith(prefix) ? "active" : undefined;

  if (meta.data?.setupNeeded && loc.pathname !== "/setup") {
    return <Navigate to="/setup" replace />;
  }
  return (
    <div className={styles.shell}>
      <a href="#main" className={styles.skip}>
        {t.app.skipToContent}
      </a>
      <header className={styles.header}>
        <Link to="/" className={styles.brand}>
          {meta.data?.name ?? t.app.name}
        </Link>
        <nav aria-label={t.nav.label} className={styles.nav}>
          {user ? (
            <>
              <NavLink to="/channels">{t.nav.channels}</NavLink>
              <NavLink to="/monitors/data" className={section("/monitors/")}>
                {t.nav.monitors}
              </NavLink>
              <NavLink to="/notify">{t.nav.notify}</NavLink>
              <NavLink to="/boards" end>
                {t.nav.boards}
              </NavLink>
              {gallery && <NavLink to="/gallery">{t.nav.gallery}</NavLink>}
              {/* --- m3-admin --- */}
              {user.role === "admin" && (
                <NavLink to="/admin/users" className={section("/admin/")}>
                  {t.admin.nav}
                </NavLink>
              )}
              {/* --- end m3-admin --- */}
            </>
          ) : (
            <>
              {gallery && <NavLink to="/gallery">{t.nav.gallery}</NavLink>}
              {!meta.data?.setupNeeded && <NavLink to="/login">{t.nav.login}</NavLink>}
            </>
          )}
          <NavLink to="/help">{t.nav.help}</NavLink>
        </nav>
        <div className={styles.tools}>
          <Preferences />
          {user && <UserMenu label={user.name || user.email} />}
        </div>
      </header>
      <main id="main" tabIndex={-1} className={styles.main}>
        <Outlet />
      </main>
    </div>
  );
}

function Preferences() {
  const t = useT();
  const [locale, setLocale] = useLocale();
  const theme = useThemeChoice();
  return (
    <>
      <label className={styles.pref}>
        <span className="visually-hidden">{t.prefs.theme}</span>
        <select
          value={theme}
          onChange={(e) => {
            setThemeChoice(e.target.value as ThemeChoice);
          }}
        >
          <option value="system">{t.prefs.themeSystem}</option>
          <option value="light">{t.prefs.themeLight}</option>
          <option value="dark">{t.prefs.themeDark}</option>
        </select>
      </label>
      <label className={styles.pref}>
        <span className="visually-hidden">{t.prefs.language}</span>
        <select
          value={locale}
          onChange={(e) => {
            setLocale(e.target.value as Locale);
          }}
        >
          {locales.map((l) => (
            <option key={l} value={l} lang={l}>
              {l === "ja" ? "日本語" : "English"}
            </option>
          ))}
        </select>
      </label>
    </>
  );
}

function UserMenu({ label }: { label: string }) {
  const t = useT();
  const logout = useLogout();
  const navigate = useNavigate();
  const loc = useLocation();
  const menu = useRef<HTMLDetailsElement>(null);
  useEffect(() => {
    if (menu.current) {
      menu.current.open = false;
    }
  }, [loc.pathname]);
  return (
    <details ref={menu} className={styles.menu}>
      <summary aria-label={t.nav.userMenu + ": " + label}>{label}</summary>
      <ul>
        <li>
          <Link to="/profile">{t.nav.profile}</Link>
        </li>
        <li>
          <Link to="/device-keys">{t.deviceKeys.title}</Link>
        </li>
        <li>
          <button
            type="button"
            className="link"
            onClick={() => {
              logout.mutate(undefined, {
                onSettled: () => void navigate("/login", { replace: true }),
              });
            }}
          >
            {t.nav.logout}
          </button>
        </li>
      </ul>
    </details>
  );
}
