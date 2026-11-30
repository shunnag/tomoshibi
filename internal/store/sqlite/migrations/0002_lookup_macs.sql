-- SPDX-License-Identifier: MIT OR Apache-2.0
-- Copyright (c) 2026 shunnag
--
-- 0002: keyed lookup hashes of user keys and board view tokens (security
-- review M1). Lookups go through a unique index on HMAC-SHA-256(instance
-- secret in <data>/secrets.key, value) and confirm the row with a
-- constant-time comparison; the plain columns stay (the owner can still
-- reveal the user key). The hashes are filled by the Go step of this
-- migration (reconcileMACs), which also records in instance_meta which
-- secret they were made with.

ALTER TABLE users ADD COLUMN user_key_mac BLOB;
CREATE UNIQUE INDEX users_user_key_mac ON users(user_key_mac) WHERE user_key_mac IS NOT NULL;

ALTER TABLE boards ADD COLUMN view_token_mac BLOB;
CREATE UNIQUE INDEX boards_view_token_mac ON boards(view_token_mac) WHERE view_token_mac IS NOT NULL;

CREATE TABLE instance_meta (
  name TEXT PRIMARY KEY,
  value BLOB NOT NULL
);
