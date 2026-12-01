<!-- SPDX-License-Identifier: MIT OR Apache-2.0 -->
# Store contract: methods and the rules that need them

`internal/store` is frozen in M0. This table maps each method to the SPEC rule or native-API
endpoint that needs it, so that coverage can be reviewed and nobody adds SQL outside the store.
"M0" marks methods implemented in the SQLite engine now; the rest return `store.ErrNotImplemented`
until M1 (W5). Atomicity: every method is one transaction; rules that span objects are single
methods (see the package documentation).

| Group.Method | Needed by | M0 |
|---|---|---|
| Users.Create / Get / ByEmail / Count | setup, accounts, admin (DESIGN 11.2), import with legacy uid (SPEC 2.11) | M0 |
| Users.ByUserKey | user-key auth of DELETE /data, channel list, getchannel (SPEC 1.7-1.10); found by the keyed lookup hash (HMAC-SHA-256 with the instance secret `<data>/secrets.key`, migration 0002) and confirmed with a constant-time comparison, never by an index on the key | M0 |
| Users.List / Update / Delete | admin users (S-10 plain substring search), profile, account deletion | |
| Users.CreateToken / ConsumeToken | activation, reset, invite, setup code (24 h, single use) | |
| Sessions.* | session cookie, session list and revocation, kiosk-link sessions (DESIGN 11.2, 11.5) | |
| Channels.Create | POST /channels, channel import with chosen id (C-34), default board in the same transaction (SPEC 2.2), maxCh quota | M0 |
| Channels.Get / State / ListByUser | getprop, channel list (id order), channel views, dataperday (SPEC 1.8, 2.2) | M0 |
| Channels.List / CountByUser | admin channel list, quotas | |
| Channels.Update | settings (2.2), createdZone (C5a), per-channel limits (1.6), key regeneration, bd repointing | |
| Channels.SetDeviceKeys / DeviceKeys | device keys (2.3), getchannel matching (1.8) | |
| Channels.Delete | channel deletion (charts survive) | |
| Channels.CountRejected | diagnostics counters (S-14, DESIGN 17.3) | |
| Points.Ingest | POST /data, /dataarray, /urldataarray: min interval, daily cap with partial store, day counter, lastpost, lastdata (SPEC 1.3-1.6, C-16) | |
| Points.Query | GET /data all modes, row caps, after_seq polling, monitor windows (SPEC 1.7, 4.11) | |
| Points.Each | the rows of Query streamed from the cursor, stopping when the context ends: GET /data encodes large reads without collecting them (security review M1) | |
| Points.Scan | CSV export oldest first (4.8), server-side aggregation (4.7) | |
| Points.Annotate | PUT /data: earliest-inserted row at a timestamp (1.9) | |
| Points.AnnotateRow | PATCH /api/t1/channels/{ch}/points/{ts}/{seq} (list chart edits) | |
| Points.DeleteAll | DELETE /data, keeps counter and lastpost (1.10) | |
| Points.Prune | retention by created, pre-2000 rows by arrival (2.5) | |
| Points.Count | admin statistics | |
| Boards.Create / Get / ListByUser / Update / Delete | board pages and settings (2.6, 3.3), maxBd excluding default boards | Get: M0 |
| Boards.ListByVisibility | gallery (score order, 16 per page), member boards | |
| Boards.EnsureDefault | idempotent POST /boards {name, ch}, recreating a deleted default board (3.3, C.18) | |
| Boards.GenerateDefaultCharts | first-time default charts at first data or first view (4.5) | |
| Boards.Repoint | importing a legacy board for a channel with an auto-created board (2.11) | |
| Boards.SetLayout | drag and resize: tile positions and the board's chartHeight in one gesture (4.5) | |
| Boards.TouchScore | gallery score = latest data arrival (C-20) | |
| Boards.ByViewToken / ChartsChannel / ChannelOnPublicBoard | view-token reads (S-07, 1.7 cond. 4; by the token's lookup hash like Users.ByUserKey), compat.public_board_implies_public_channel | |
| Boards.CreateChart / Chart / Charts / UpdateChart / DeleteChart | charts (2.7), id order, maxCharts, merge semantics | |
| Boards.CountChartsByChannel | channel object member "charts" (2.2) | |
| Boards.*KioskLink* | kiosk links (DESIGN 11.5) | |
| Monitors.* | receive and data monitors, latch (2.9, 4.11, C-24) | |
| Notify.*Target* | notification targets, maxNtf (2.8) | |
| Notify.Enqueue / Due / MarkSent / MarkFailed / Log | outbox delivery and log (DESIGN 13.3) | |
| Imports.* | CSV/JSON data import with idempotence and rollback (DESIGN 14.2) | |
| Settings.* | runtime settings (DESIGN 15.3) | M0 |
| Maintenance.SchemaVersion / Ping / SetNativeStart / QuickCheck | migrations, /healthz, ids.native_start, integrity check after unclean stop (9.5) | M0 |
| Maintenance.Snapshot / Vacuum / Stats / ReapSessions / ReapTokens | backups (17.1; Snapshot also takes an empty file created beforehand and keeps its mode), incremental vacuum, admin system page, housekeeping | |
| Maintenance.LastArrival | newest arrival over all channels (largest LastPost; imports do not count): the retention pruner's clock check | |
| Maintenance.JobMark / SetJobMark | marks of the background jobs kept across restarts (instance_meta rows `job:<name>`): the retention pruner's last trusted wall time and the cutoff base of its last run | |
| Maintenance.ReapPendingUsers | hourly purge of sign-ups never activated whose links have expired (pending, no live token, owning nothing; SPEC 2.1) | |

Deferred (no method yet, docs/ROADMAP.md): audit log, uploads, adopt-mode list, API tokens, OIDC
identities, PostgreSQL engine, in-memory engine.
