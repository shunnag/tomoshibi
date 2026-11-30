// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag
import { useId, useState, type SubmitEvent } from "react";
import { Link, useNavigate, useParams } from "react-router";
import { ApiError, isStatus, type Schemas } from "../../api";
import { ConfirmDialog } from "../../app/ConfirmDialog";
import { Alert, errorMessage, Field, fieldMessage, formStyles } from "../../app/forms";
import { Loading } from "../../app/Loading";
import { useTheme } from "../../app/theme";
import { useDocumentTitle } from "../../app/useDocumentTitle";
import { fmt, useT } from "../../i18n";
import type { Messages } from "../../i18n/ja";
import { useMeta, useSession } from "../auth/hooks";
import { fieldColor } from "../charts/palette";
import {
  displayName,
  useChannel,
  useDeleteChannel,
  useDeleteData,
  usePatchChannel,
  useRegenerateKey,
  type Channel,
} from "./hooks";
import { KeyField } from "./KeyField";
import { LocationPicker } from "./LocationPicker";
import styles from "./ChannelSettingsPage.module.css";

type Zone = Channel["createdZone"];

interface Draft {
  name: string;
  description: string;
  fields: { name: string; color: string }[];
  thresholds: string[];
  lat: string;
  lng: string;
  photo: string;
  public: boolean;
  createdZone: Zone;
  limits: { minIntervalMs: string; dailyCap: string; retentionDays: string };
}

const colours = ["1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12"] as const;
const limitKeys = ["minIntervalMs", "dailyCap", "retentionDays"] as const;

function draftOf(c: Channel): Draft {
  const loc = c.location;
  const num = (v: number | null | undefined) => (v === null || v === undefined ? "" : String(v));
  return {
    name: c.name,
    description: c.description,
    fields: c.fields.map((f) => ({ name: f.name, color: f.color })),
    thresholds: c.fields.map((_, i) => num(c.thresholds?.["d" + String(i + 1)])),
    lat: loc?.length === 2 ? String(loc[1]) : "",
    lng: loc?.length === 2 ? String(loc[0]) : "",
    photo: c.photo ?? "",
    public: c.public,
    createdZone: c.createdZone,
    limits: {
      minIntervalMs: num(c.limits?.minIntervalMs),
      dailyCap: num(c.limits?.dailyCap),
      retentionDays: num(c.limits?.retentionDays),
    },
  };
}

function numberOrNull(s: string): number | null {
  if (s.trim() === "") {
    return null;
  }
  const n = Number(s);
  return Number.isFinite(n) ? n : NaN;
}

/** check validates the draft before it is sent; keys are the API member names. */
function check(d: Draft, t: Messages): Record<string, string> {
  const out: Record<string, string> = {};
  const lat = numberOrNull(d.lat);
  const lng = numberOrNull(d.lng);
  if ((lat === null) !== (lng === null)) {
    out.location = t.channelSettings.locationBoth;
  } else if (lat !== null && lng !== null && (!(Math.abs(lat) <= 90) || !(Math.abs(lng) <= 180))) {
    out.location = t.channelSettings.locationRange;
  }
  d.thresholds.forEach((v, i) => {
    if (Number.isNaN(numberOrNull(v))) {
      out["thresholds/d" + String(i + 1)] = t.channelSettings.number;
    }
  });
  if (d.photo.trim() !== "" && !/^https:\/\/[^\s<>"]+$/.test(d.photo.trim())) {
    out.photo = t.channelSettings.httpsOnly;
  }
  for (const k of limitKeys) {
    const v = numberOrNull(d.limits[k]);
    if (v !== null && (!Number.isInteger(v) || v < 0)) {
      out["limits/" + k] = t.channelSettings.wholeNumber;
    }
  }
  return out;
}

function bodyOf(d: Draft, admin: boolean): Schemas["ChannelInput"] {
  const thresholds: Record<string, number> = {};
  d.thresholds.forEach((v, i) => {
    const n = numberOrNull(v);
    if (n !== null) {
      thresholds["d" + String(i + 1)] = n;
    }
  });
  const lat = numberOrNull(d.lat);
  const lng = numberOrNull(d.lng);
  const body: Schemas["ChannelInput"] = {
    name: d.name.trim(),
    description: d.description,
    fields: d.fields.map((f) => ({
      name: f.name.trim(),
      color: f.color as Schemas["Field"]["color"],
    })),
    thresholds,
    location: lat !== null && lng !== null ? [lng, lat] : null,
    photo: d.photo.trim(),
    public: d.public,
    createdZone: d.createdZone,
  };
  if (admin) {
    body.limits = {
      minIntervalMs: numberOrNull(d.limits.minIntervalMs),
      dailyCap: numberOrNull(d.limits.dailyCap),
      retentionDays: numberOrNull(d.limits.retentionDays),
    };
  }
  return body;
}

type Danger = "write" | "read" | "data" | "channel";

/**
 * ChannelSettingsPage edits every setting of a channel (SPEC 2.2, 4.4):
 * name, description, field names and colours, timeline thresholds, the
 * location (inputs and a map), the photo link, key-less reading, the zone
 * of zone-less timestamps and, for administrators, the limit overrides.
 * The danger zone regenerates keys and deletes the data or the channel,
 * each after a confirmation.
 */
export function ChannelSettingsPage() {
  const t = useT();
  const ch = Number.parseInt(useParams().ch ?? "", 10);
  const channel = useChannel(ch);
  useDocumentTitle(t.channelSettings.title);
  if (channel.isPending) {
    return <Loading />;
  }
  if (channel.isError) {
    return (
      <Alert>
        {isStatus(channel.error, 404) ? t.channelSettings.notFound : errorMessage(t, channel.error)}
      </Alert>
    );
  }
  return <ChannelSettingsForm key={ch} channel={channel.data} />;
}

function ChannelSettingsForm({ channel: c }: { channel: Channel }) {
  const t = useT();
  const theme = useTheme();
  const ch = c.id;
  const meta = useMeta();
  const session = useSession();
  const patch = usePatchChannel(ch);
  const regen = useRegenerateKey(ch);
  const delData = useDeleteData(ch);
  const delChannel = useDeleteChannel(ch);
  const navigate = useNavigate();
  const id = useId();
  const [draft, setDraft] = useState<Draft>(() => draftOf(c));
  const [problems, setProblems] = useState<Record<string, string>>({});
  const [saved, setSaved] = useState(false);
  const [danger, setDanger] = useState<Danger | null>(null);
  const [done, setDone] = useState<{ kind: Danger; key?: string } | null>(null);
  const [center, setCenter] = useState<[number, number] | null>(null);
  const [geoError, setGeoError] = useState("");
  const admin = session.data?.user?.role === "admin";
  const label = displayName(c.name) || fmt(t.channels.untitled, { id: ch });
  const server = patch.error instanceof ApiError ? patch.error.fieldCodes() : {};
  const msg = (key: string) => problems[key] ?? fieldMessage(t, key, server[key]);
  const lat = numberOrNull(draft.lat);
  const lng = numberOrNull(draft.lng);
  const valid = (v: number | null): v is number => v !== null && !Number.isNaN(v);

  const submit = (e: SubmitEvent<HTMLFormElement>) => {
    e.preventDefault();
    setSaved(false);
    const found = check(draft, t);
    setProblems(found);
    if (Object.keys(found).length > 0) {
      return;
    }
    patch.mutate(bodyOf(draft, admin), {
      onSuccess: (next) => {
        setDraft(draftOf(next));
        setSaved(true);
      },
    });
  };
  const locate = () => {
    setGeoError("");
    if (!("geolocation" in navigator)) {
      setGeoError(t.channelSettings.geoUnavailable);
      return;
    }
    navigator.geolocation.getCurrentPosition(
      (p) => {
        setCenter([p.coords.latitude, p.coords.longitude]);
      },
      () => {
        setGeoError(t.channelSettings.geoUnavailable);
      },
      { timeout: 10_000 },
    );
  };
  const runDanger = () => {
    const close = (kind: Danger, key?: string) => {
      setDanger(null);
      setDone(key === undefined ? { kind } : { kind, key });
    };
    switch (danger) {
      case "write":
      case "read":
        regen.mutate(danger, {
          onSuccess: (k) => {
            close(danger, danger === "write" ? k.writeKey : k.readKey);
          },
        });
        break;
      case "data":
        delData.mutate(undefined, {
          onSuccess: () => {
            close("data");
          },
        });
        break;
      case "channel":
        delChannel.mutate(undefined, {
          onSuccess: () => {
            void navigate("/channels", { replace: true });
          },
        });
        break;
      case null:
        break;
    }
  };
  const dangerError = [regen.error, delData.error, delChannel.error].find((x) => x !== null);
  const dangerText: Record<Danger, { title: string; body: string; confirm: string }> = {
    write: {
      title: t.channelSettings.regenWriteTitle,
      body: t.channelSettings.regenBody,
      confirm: t.channelSettings.regenConfirm,
    },
    read: {
      title: t.channelSettings.regenReadTitle,
      body: t.channelSettings.regenReadBody,
      confirm: t.channelSettings.regenConfirm,
    },
    data: {
      title: t.channelSettings.deleteDataTitle,
      body: t.channelSettings.deleteDataBody,
      confirm: t.channelSettings.deleteDataConfirm,
    },
    channel: {
      title: t.channelSettings.deleteChannelTitle,
      body: t.channelSettings.deleteChannelBody,
      confirm: t.channelSettings.deleteChannelConfirm,
    },
  };

  return (
    <section className={styles.page}>
      <p className={styles.crumbs}>
        <Link to="/channels">{t.channelSettings.backToList}</Link>
        {c.defaultBoard ? (
          <Link to={"/boards/" + String(c.defaultBoard)}>{t.channelSettings.openBoard}</Link>
        ) : null}
        <Link to="/device-keys">{t.channelSettings.deviceKeys}</Link>
      </p>
      <h1>{t.channelSettings.title}</h1>
      <p className="muted">{fmt(t.channelSettings.subtitle, { name: label, id: ch })}</p>
      <form className={styles.form} onSubmit={submit} noValidate>
        <fieldset className={formStyles.fieldset}>
          <legend className={formStyles.legend}>{t.channelSettings.basics}</legend>
          <Field
            label={t.channelSettings.name}
            help={t.channelSettings.nameHelp}
            error={msg("name")}
          >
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
          <Field label={t.channelSettings.description} error={msg("description")}>
            {(p) => (
              <textarea
                {...p}
                rows={3}
                maxLength={256}
                value={draft.description}
                onChange={(e) => {
                  setDraft({ ...draft, description: e.target.value });
                }}
              />
            )}
          </Field>
        </fieldset>

        <fieldset className={formStyles.fieldset}>
          <legend className={formStyles.legend}>{t.channelSettings.fields}</legend>
          <p className={formStyles.help}>{t.channelSettings.fieldsHelp}</p>
          <div className={styles.fieldRows}>
            {draft.fields.map((f, i) => {
              const n = i + 1;
              const key = "d" + String(n);
              const setField = (next: Partial<{ name: string; color: string }>) => {
                setDraft({
                  ...draft,
                  fields: draft.fields.map((x, k) => (k === i ? { ...x, ...next } : x)),
                });
              };
              return (
                <div key={key} className={styles.fieldRow}>
                  <div className={formStyles.field}>
                    <label htmlFor={id + key}>{fmt(t.channelSettings.fieldName, { key })}</label>
                    <input
                      id={id + key}
                      type="text"
                      maxLength={80}
                      value={f.name}
                      placeholder={key}
                      onChange={(e) => {
                        setField({ name: e.target.value });
                      }}
                    />
                    {msg("fields/" + String(i) + "/name") && (
                      <p className={formStyles.error}>{msg("fields/" + String(i) + "/name")}</p>
                    )}
                  </div>
                  <fieldset className={styles.colours}>
                    <legend>{fmt(t.channelSettings.fieldColour, { key })}</legend>
                    {colours.map((col) => (
                      <label key={col} className={styles.swatch}>
                        <input
                          type="radio"
                          name={id + key + "-colour"}
                          value={col}
                          checked={f.color === col}
                          onChange={() => {
                            setField({ color: col });
                          }}
                        />
                        <span
                          style={{ background: fieldColor(col, n, theme) }}
                          aria-hidden="true"
                        />
                        <span className="visually-hidden">
                          {fmt(t.channelSettings.colour, { n: col })}
                        </span>
                      </label>
                    ))}
                  </fieldset>
                  <div className={formStyles.field}>
                    <label htmlFor={id + key + "-th"}>{t.channelSettings.threshold}</label>
                    <input
                      id={id + key + "-th"}
                      type="number"
                      step="any"
                      inputMode="decimal"
                      className={styles.small}
                      value={draft.thresholds[i] ?? ""}
                      placeholder="0.5"
                      aria-describedby={id + "-th-help"}
                      onChange={(e) => {
                        setDraft({
                          ...draft,
                          thresholds: draft.thresholds.map((x, k) =>
                            k === i ? e.target.value : x,
                          ),
                        });
                      }}
                    />
                    {msg("thresholds/" + key) && (
                      <p className={formStyles.error}>{msg("thresholds/" + key)}</p>
                    )}
                  </div>
                </div>
              );
            })}
          </div>
          <p id={id + "-th-help"} className={formStyles.help}>
            {t.channelSettings.thresholdHelp}
          </p>
        </fieldset>

        <fieldset className={formStyles.fieldset}>
          <legend className={formStyles.legend}>{t.channelSettings.location}</legend>
          <p className={formStyles.help}>{t.channelSettings.locationHelp}</p>
          <div className={styles.coords}>
            <div className={formStyles.field}>
              <label htmlFor={id + "-lat"}>{t.channelSettings.latitude}</label>
              <input
                id={id + "-lat"}
                type="number"
                step="any"
                inputMode="decimal"
                min={-90}
                max={90}
                value={draft.lat}
                onChange={(e) => {
                  setDraft({ ...draft, lat: e.target.value });
                }}
              />
            </div>
            <div className={formStyles.field}>
              <label htmlFor={id + "-lng"}>{t.channelSettings.longitude}</label>
              <input
                id={id + "-lng"}
                type="number"
                step="any"
                inputMode="decimal"
                min={-180}
                max={180}
                value={draft.lng}
                onChange={(e) => {
                  setDraft({ ...draft, lng: e.target.value });
                }}
              />
            </div>
            <button
              type="button"
              onClick={() => {
                setDraft({ ...draft, lat: "", lng: "" });
              }}
            >
              {t.channelSettings.clearLocation}
            </button>
            <button type="button" onClick={locate}>
              {t.channelSettings.locate}
            </button>
          </div>
          {msg("location") && <p className={formStyles.error}>{msg("location")}</p>}
          {geoError && <p className={formStyles.help}>{geoError}</p>}
          <LocationPicker
            lat={valid(lat) && valid(lng) ? lat : null}
            lng={valid(lat) && valid(lng) ? lng : null}
            settings={meta.data?.map}
            label={t.channelSettings.mapLabel}
            center={center}
            onPick={(la, ln) => {
              setDraft((d) => ({ ...d, lat: la.toFixed(6), lng: ln.toFixed(6) }));
            }}
          />
        </fieldset>

        <fieldset className={formStyles.fieldset}>
          <legend className={formStyles.legend}>{t.channelSettings.more}</legend>
          <Field
            label={t.channelSettings.photo}
            help={t.channelSettings.photoHelp}
            error={msg("photo")}
          >
            {(p) => (
              <input
                {...p}
                type="url"
                inputMode="url"
                maxLength={2048}
                placeholder="https://"
                value={draft.photo}
                onChange={(e) => {
                  setDraft({ ...draft, photo: e.target.value });
                }}
              />
            )}
          </Field>
          <label className={formStyles.choice}>
            <input
              type="checkbox"
              checked={draft.public}
              onChange={(e) => {
                setDraft({ ...draft, public: e.target.checked });
              }}
            />
            <span>
              {t.channelSettings.public}
              <br />
              <span className="muted">{t.channelSettings.publicHelp}</span>
            </span>
          </label>
        </fieldset>

        <fieldset className={formStyles.fieldset}>
          <legend className={formStyles.legend}>{t.channelSettings.zone}</legend>
          <p className={formStyles.help}>{t.channelSettings.zoneHelp}</p>
          {(["auto", "local", "utc"] as const).map((z) => (
            <label key={z} className={formStyles.choice}>
              <input
                type="radio"
                name="created-zone"
                value={z}
                checked={draft.createdZone === z}
                onChange={() => {
                  setDraft({ ...draft, createdZone: z });
                }}
              />
              <span>
                {fmt(t.channelSettings.zones[z], { zone: meta.data?.timezone ?? "Asia/Tokyo" })}
              </span>
            </label>
          ))}
        </fieldset>

        {admin && (
          <fieldset className={formStyles.fieldset}>
            <legend className={formStyles.legend}>{t.channelSettings.limits}</legend>
            <p className={formStyles.help}>{t.channelSettings.limitsHelp}</p>
            <div className={styles.coords}>
              {limitKeys.map((k) => (
                <div key={k} className={formStyles.field}>
                  <label htmlFor={id + k}>{t.channelSettings.limit[k]}</label>
                  <input
                    id={id + k}
                    type="number"
                    min={0}
                    step={1}
                    value={draft.limits[k]}
                    placeholder={t.channelSettings.instanceValue}
                    onChange={(e) => {
                      setDraft({ ...draft, limits: { ...draft.limits, [k]: e.target.value } });
                    }}
                  />
                  {msg("limits/" + k) && <p className={formStyles.error}>{msg("limits/" + k)}</p>}
                </div>
              ))}
            </div>
          </fieldset>
        )}

        {(Object.keys(problems).length > 0 || patch.error) && (
          <Alert>
            {Object.keys(problems).length > 0 ||
            (patch.error instanceof ApiError && patch.error.errors.length > 0)
              ? t.errors.invalid
              : errorMessage(t, patch.error)}
          </Alert>
        )}
        <div className={formStyles.actions}>
          <button type="submit" className="primary" disabled={patch.isPending}>
            {patch.isPending ? t.channelSettings.saving : t.channelSettings.save}
          </button>
          <span role="status" aria-live="polite" className={styles.ok}>
            {saved && !patch.isPending ? t.channelSettings.saved : ""}
          </span>
        </div>
      </form>

      <section className={styles.danger} aria-labelledby={id + "-danger"}>
        <h2 id={id + "-danger"}>{t.channelSettings.danger}</h2>
        <div className={styles.keys}>
          <span>{t.channels.writeKey}</span>
          <KeyField
            ch={ch}
            which="writeKey"
            masked={c.keysMasked?.writeKey ?? ""}
            label={t.channels.writeKey}
          />
          <span>{t.channels.readKey}</span>
          <KeyField
            ch={ch}
            which="readKey"
            masked={c.keysMasked?.readKey ?? ""}
            label={t.channels.readKey}
          />
        </div>
        <p role="status" aria-live="polite">
          {done?.kind === "write" || done?.kind === "read" ? (
            <>
              {done.kind === "write"
                ? t.channelSettings.regenWriteDone
                : t.channelSettings.regenReadDone}{" "}
              <code data-testid="new-key">{done.key}</code>
            </>
          ) : done?.kind === "data" ? (
            t.channelSettings.deleteDataDone
          ) : (
            ""
          )}
        </p>
        <ul className={styles.dangerList}>
          {(
            [
              ["write", t.channelSettings.regenWrite, t.channelSettings.regenWriteHelp],
              ["read", t.channelSettings.regenRead, t.channelSettings.regenReadHelp],
              ["data", t.channelSettings.deleteData, t.channelSettings.deleteDataHelp],
              ["channel", t.channelSettings.deleteChannel, t.channelSettings.deleteChannelHelp],
            ] as const
          ).map(([kind, text, help]) => (
            <li key={kind}>
              <button
                type="button"
                className={styles.dangerButton}
                onClick={() => {
                  regen.reset();
                  delData.reset();
                  delChannel.reset();
                  setDanger(kind);
                }}
              >
                {text}
              </button>
              <span className="muted">{help}</span>
            </li>
          ))}
        </ul>
      </section>
      {danger && (
        <ConfirmDialog
          title={dangerText[danger].title}
          confirmLabel={dangerText[danger].confirm}
          cancelLabel={t.chartDialog.cancel}
          busy={regen.isPending || delData.isPending || delChannel.isPending}
          error={dangerError ? errorMessage(t, dangerError) : undefined}
          onConfirm={runDanger}
          onClose={() => {
            setDanger(null);
          }}
        >
          <p>{fmt(dangerText[danger].body, { name: label })}</p>
        </ConfirmDialog>
      )}
    </section>
  );
}
