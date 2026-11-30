-- SPDX-License-Identifier: MIT OR Apache-2.0
-- Copyright (c) 2026 shunnag
--
-- Migration 0001: initial schema (DESIGN 9.2 and 9.3) without the deferred
-- items of docs/ROADMAP.md: no audit_log and uploads tables, no
-- users.weak_password / users.kiosk_url_login, no channels.photo_upload /
-- boards.bg_upload, no 'kiosk_view' session kind. Later features arrive as
-- new forward-only migrations; this file never changes once released.
-- All timestamps are INTEGER epoch milliseconds UTC.

CREATE TABLE settings (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL,                       -- JSON-encoded value
  updated_at INTEGER NOT NULL,
  updated_by INTEGER                         -- NULL = system / CLI
);

CREATE TABLE id_alloc (
  kind TEXT PRIMARY KEY,                     -- 'channel','board','chart','user','notify'
  next INTEGER NOT NULL
);

CREATE TABLE users (
  id INTEGER PRIMARY KEY,                    -- native ids from ids.native_start
  email TEXT NOT NULL COLLATE NOCASE UNIQUE,
  name TEXT NOT NULL DEFAULT '',             -- display name, at most 32
  password_hash TEXT,                        -- argon2id PHC string; NULL = no password login
  role TEXT NOT NULL DEFAULT 'member',       -- 'admin' | 'member' | 'viewer'
  state TEXT NOT NULL DEFAULT 'active',      -- 'pending' | 'active' | 'disabled'
  user_key TEXT UNIQUE,                      -- NULL until generated or imported
  paid INTEGER NOT NULL DEFAULT 0,           -- imported metadata only
  prop TEXT NOT NULL DEFAULT '[]',
  max_ch INTEGER, max_bd INTEGER, max_ntf INTEGER,   -- NULL = instance default; 0 = unlimited
  locale TEXT NOT NULL DEFAULT 'ja',
  created INTEGER NOT NULL,
  last_login INTEGER
);

CREATE TABLE user_tokens (                   -- activation, reset, invite, e-mail change, setup; single use
  token_hash BLOB PRIMARY KEY,
  kind TEXT NOT NULL,
  user_id INTEGER REFERENCES users(id) ON DELETE CASCADE,
  payload TEXT,
  expires INTEGER NOT NULL,
  used_at INTEGER
);

CREATE TABLE sessions (
  id_hash BLOB PRIMARY KEY,
  user_id INTEGER REFERENCES users(id) ON DELETE CASCADE,   -- NULL for kiosk_link sessions
  kind TEXT NOT NULL DEFAULT 'full',                         -- 'full' | 'kiosk_link'
  board_id INTEGER REFERENCES boards(id) ON DELETE CASCADE,  -- kiosk_link: the only readable board
  created INTEGER NOT NULL,
  last_seen INTEGER NOT NULL,
  expires INTEGER NOT NULL,
  ip TEXT,
  ua TEXT
);
CREATE INDEX sessions_user ON sessions(user_id);

CREATE TABLE channels (
  id INTEGER PRIMARY KEY,
  user_id INTEGER NOT NULL REFERENCES users(id),
  write_key TEXT NOT NULL,
  read_key TEXT NOT NULL,
  name TEXT NOT NULL DEFAULT '',             -- at most 80
  descr TEXT NOT NULL DEFAULT '',            -- at most 256
  fields TEXT NOT NULL,                      -- JSON array of 8 {name,color}; color "1".."12"
  thresh TEXT NOT NULL DEFAULT '{}',         -- {dN: number}; timeline threshold, default 0.5
  public INTEGER NOT NULL DEFAULT 0,         -- key-less API read (SPEC 1.7 condition 3)
  showlocation INTEGER NOT NULL DEFAULT 0,
  lat REAL NOT NULL DEFAULT 0,
  lng REAL NOT NULL DEFAULT 0,               -- [0,0] = unset
  photoid TEXT NOT NULL DEFAULT '',
  phototitle TEXT NOT NULL DEFAULT '',
  bd INTEGER,                                -- default board; NULL only after the owner deleted it
  prop TEXT NOT NULL DEFAULT '[]',
  created_zone TEXT NOT NULL DEFAULT 'auto', -- 'auto' | 'local' | 'utc' (SPEC C5a)
  min_interval_ms INTEGER,
  daily_cap INTEGER,
  retention_days INTEGER,                    -- NULL = instance value
  created INTEGER NOT NULL,
  modified INTEGER NOT NULL
);
CREATE INDEX channels_user ON channels(user_id);

CREATE TABLE channel_state (                 -- derived, rebuildable; updated in the ingest transaction
  ch INTEGER PRIMARY KEY REFERENCES channels(id) ON DELETE CASCADE,
  lastpost INTEGER NOT NULL DEFAULT 0,       -- arrival of the last accepted ingest; 0 = never
  last_point TEXT,                           -- JSON of the newest-arrived point; NULL = no data
  day TEXT NOT NULL DEFAULT '',              -- instance-zone date of day_count (SPEC C-16)
  day_count INTEGER NOT NULL DEFAULT 0,
  bad_created INTEGER NOT NULL DEFAULT 0,    -- C9 diagnostics counter
  rejected TEXT NOT NULL DEFAULT '{}'        -- counts by reason
);

CREATE TABLE device_keys (
  user_id INTEGER NOT NULL,
  dev_key TEXT NOT NULL,
  ch INTEGER NOT NULL REFERENCES channels(id) ON DELETE CASCADE,
  pos INTEGER NOT NULL,
  PRIMARY KEY (user_id, dev_key)
);
CREATE INDEX device_keys_ch ON device_keys(ch);

CREATE TABLE points (
  ch INTEGER NOT NULL,                       -- channel id
  ts INTEGER NOT NULL,                       -- "created", epoch ms UTC, years 0001..9999
  seq INTEGER NOT NULL,                      -- instance-wide insertion counter
  rcv INTEGER NOT NULL,                      -- arrival, epoch ms
  d1 REAL, d2 REAL, d3 REAL, d4 REAL, d5 REAL, d6 REAL, d7 REAL, d8 REAL,   -- NULL = not sent
  lat REAL, lng REAL,                        -- both or neither
  cmnt TEXT,                                 -- NULL = none; at most 64 code points
  hide INTEGER,                              -- NULL = never set; 0 / 1 once set (SPEC R6, C-15)
  batch INTEGER,                             -- NULL = device or UI; else import_batches.id
  PRIMARY KEY (ch, ts, seq)
) WITHOUT ROWID;

CREATE TABLE boards (
  id INTEGER PRIMARY KEY,
  user_id INTEGER NOT NULL REFERENCES users(id),
  ch INTEGER,                                -- channel the board was auto-created for
  name TEXT NOT NULL DEFAULT '',
  descr TEXT NOT NULL DEFAULT '',
  visibility TEXT NOT NULL DEFAULT 'private',-- 'private' | 'members' | 'public'
  view_token TEXT,                           -- S-07; set while public
  bgimage TEXT NOT NULL DEFAULT '',
  chart_height INTEGER NOT NULL DEFAULT 3,   -- one height per board, minimum 2
  first_time INTEGER NOT NULL DEFAULT 0,     -- default charts not generated yet
  auto_untouched INTEGER NOT NULL DEFAULT 0, -- auto-created default board without manual edits (SPEC 2.11)
  score INTEGER NOT NULL DEFAULT 0,          -- epoch seconds of the latest data arrival (C-20)
  created INTEGER NOT NULL,
  modified INTEGER NOT NULL
);
CREATE INDEX boards_user ON boards(user_id);
CREATE INDEX boards_gallery ON boards(visibility, score DESC);
CREATE UNIQUE INDEX boards_view_token ON boards(view_token) WHERE view_token IS NOT NULL;

CREATE TABLE charts (
  id INTEGER PRIMARY KEY,
  board_id INTEGER NOT NULL REFERENCES boards(id) ON DELETE CASCADE,
  user_id INTEGER NOT NULL,
  ch INTEGER NOT NULL,                       -- no FK: charts survive channel deletion
  infotype TEXT NOT NULL,                    -- 'data' | 'loc' | 'photo'
  type TEXT NOT NULL DEFAULT 'line',
  name TEXT NOT NULL DEFAULT '',
  left_ INTEGER NOT NULL DEFAULT 0,
  top_ INTEGER NOT NULL DEFAULT 0,
  width INTEGER NOT NULL DEFAULT 4,
  opts TEXT NOT NULL DEFAULT '{}',           -- superset of type options (SPEC 2.7)
  created INTEGER NOT NULL,
  modified INTEGER NOT NULL
);
CREATE INDEX charts_board ON charts(board_id);
CREATE INDEX charts_ch ON charts(ch);

CREATE TABLE kiosk_links (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  token_hash BLOB NOT NULL UNIQUE,
  board_id INTEGER NOT NULL REFERENCES boards(id) ON DELETE CASCADE,
  label TEXT NOT NULL DEFAULT '',
  created INTEGER NOT NULL,
  expires INTEGER,
  revoked_at INTEGER
);

CREATE TABLE notify_targets (
  id INTEGER PRIMARY KEY,
  user_id INTEGER NOT NULL REFERENCES users(id),
  name TEXT NOT NULL DEFAULT '',
  service TEXT NOT NULL,                     -- 'slack' | 'webhook' | 'email' | 'line' | 'LINE' (imported, unusable)
  preset TEXT NOT NULL DEFAULT 'generic',    -- webhook payload preset
  param_enc BLOB NOT NULL,                   -- encrypted with <data>/secrets.key
  created INTEGER NOT NULL
);
CREATE INDEX notify_targets_user ON notify_targets(user_id);

CREATE TABLE monitors (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  ch INTEGER NOT NULL REFERENCES channels(id) ON DELETE CASCADE,
  kind TEXT NOT NULL,                        -- 'alive' (at most one per channel) | 'data'
  pos INTEGER NOT NULL DEFAULT 0,            -- index within the data rules
  cfg TEXT NOT NULL,                         -- alive: {alive}; data: {field,num,calc,eval,val1,val2}
  notify_id INTEGER,
  active INTEGER NOT NULL DEFAULT 0,
  notified INTEGER NOT NULL DEFAULT 0,
  armed_at INTEGER,
  updated INTEGER NOT NULL
);
CREATE INDEX monitors_ch ON monitors(ch);
CREATE UNIQUE INDEX monitors_alive ON monitors(ch) WHERE kind = 'alive';

CREATE TABLE outbox (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  target_id INTEGER NOT NULL,
  ch INTEGER,
  kind TEXT NOT NULL,
  payload TEXT NOT NULL,
  attempts INTEGER NOT NULL DEFAULT 0,
  next_try INTEGER NOT NULL,
  state TEXT NOT NULL DEFAULT 'pending',     -- pending | sent | failed
  last_error TEXT,
  created INTEGER NOT NULL,
  sent_at INTEGER
);
CREATE INDEX outbox_due ON outbox(state, next_try);
CREATE INDEX outbox_target ON outbox(target_id, id);

CREATE TABLE import_batches (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id INTEGER NOT NULL,
  ch INTEGER NOT NULL,
  sha256 BLOB NOT NULL,
  filename TEXT NOT NULL,
  rows INTEGER NOT NULL DEFAULT 0,
  state TEXT NOT NULL,                       -- preview | committed | rolled_back
  created INTEGER NOT NULL,
  UNIQUE (ch, sha256)
);
