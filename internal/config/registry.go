// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package config

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// Kind is the value type of a runtime setting.
type Kind string

// Kinds.
const (
	KindBool   Kind = "bool"
	KindInt    Kind = "int"
	KindString Kind = "string"
	KindEnum   Kind = "enum" // string from Enum
)

// Scope says where a runtime setting can additionally be overridden.
type Scope string

// Scopes.
const (
	ScopeInstance Scope = ""
	ScopeChannel  Scope = "channel" // per-channel override exists
	ScopeUser     Scope = "user"    // per-user override exists
)

// Setting describes one runtime setting.
type Setting struct {
	Key     string
	Kind    Kind
	Default any // bool, int64 or string
	Enum    []string
	Min     *int64
	Max     *int64
	// Strict is the value of the "compat-strict" profile (SPEC 1.6); nil =
	// the profile does not change it.
	Strict any
	Scope  Scope
	Secret bool   // never shown in clear after being set (encrypted at rest)
	Spec   string // SPEC or DESIGN reference
	Doc    string
}

func i64(v int64) *int64 { return &v }

// Registry lists every runtime setting (DESIGN 15.3 without the deferred
// keys of docs/ROADMAP.md), sorted by key.
var Registry = sortedRegistry([]Setting{
	{Key: KeyInstanceName, Kind: KindString, Default: "Tomoshibi", Spec: "DESIGN 15.3", Doc: "Instance name shown in the UI and in notifications."},
	{Key: KeyInstanceTimezone, Kind: KindString, Default: "Asia/Tokyo", Spec: "SPEC Terms, 1.6, C-16", Doc: "Instance time zone (IANA name): zone-less timestamps, date= reads, day counter."},
	{Key: KeyInstanceDefaultLocale, Kind: KindEnum, Default: "ja", Enum: []string{"ja", "en"}, Spec: "DESIGN 12.1", Doc: "Default UI language."},
	{Key: KeyIDsNativeStart, Kind: KindInt, Default: int64(1_000_000), Min: i64(1), Max: i64(1<<31 - 1), Spec: "SPEC 1.2, C-34", Doc: "First id allocated natively; everything below is reserved for imported legacy ids."},
	{Key: KeyIngestMaxBodyBytes, Kind: KindInt, Default: int64(2_097_152), Min: i64(1024), Strict: int64(102_400), Spec: "SPEC I3, C-09", Doc: "Largest accepted request body on /api/v2; larger is 413."},
	{Key: KeyIngestMinIntervalMs, Kind: KindInt, Default: int64(0), Min: i64(0), Strict: int64(5000), Scope: ScopeChannel, Spec: "SPEC 1.6, C-07", Doc: "Minimum time between accepted ingest requests of a channel; 0 = off."},
	{Key: KeyIngestDailyCap, Kind: KindInt, Default: int64(0), Min: i64(0), Strict: int64(3000), Scope: ScopeChannel, Spec: "SPEC 1.6, C-08", Doc: "Points accepted per channel and instance-zone day; 0 = unlimited."},
	{Key: KeyIngestMaxPointsPerRequest, Kind: KindInt, Default: int64(10_000), Min: i64(3000), Spec: "SPEC 1.4, A5 (hardening)", Doc: "Most points one ingest request may carry (bulk elements counted individually); more is 413, checked before the channel is looked up. At least 3000."},
	{Key: KeyIngestParseBudgetBytes, Kind: KindInt, Default: int64(32 << 20), Min: i64(0), Spec: "A5 (hardening)", Doc: "Bytes of /api/v2 request bodies read and processed at the same time across the server; further requests wait within the read timeout. 0 = no budget."},
	{Key: KeyIngestFailedKeyThrottle, Kind: KindInt, Default: int64(60), Min: i64(0), Spec: "SPEC S-14, A5 (hardening)", Doc: "Wrong-key requests (write, read or user key) one client address may make per minute for one channel (token bucket; the user-key calls count per address). Beyond it, exact repeats of a recent wrong key for that channel are answered 403 without a database lookup until the bucket refills; valid keys and other channels are always checked. 0 = off."},
	{Key: KeyReadMaxRows, Kind: KindInt, Default: int64(3000), Min: i64(1), Strict: int64(3000), Spec: "SPEC 1.7, C-11", Doc: "Row cap of an n= read."},
	{Key: KeyReadConcurrentLargeReads, Kind: KindInt, Default: int64(4), Min: i64(0), Spec: "SPEC 1.7, A5 (hardening)", Doc: "Day, range and days reads (up to read.max_rows_range rows) running at the same time; further ones wait while their client does. 0 = no limit."},
	{Key: KeyReadMaxRowsRange, Kind: KindInt, Default: int64(100_000), Min: i64(1), Spec: "SPEC 1.7, C-11", Doc: "Safety cap of day, range and days reads (keeps the newest rows)."},
	{Key: KeyCompatTrailingNewline, Kind: KindBool, Default: true, Strict: false, Spec: "SPEC T7, T8 (A1), C-17", Doc: "Append one LF to JSON success bodies and to error bodies on /api/v2 (never to \"OK\")."},
	{Key: KeyCompatZonelessT, Kind: KindEnum, Default: "utc", Enum: []string{"utc", "local"}, Spec: "SPEC C6, C-02", Doc: "Zone of zone-less timestamps with a T separator."},
	{Key: KeyCompatDailyCapStatus, Kind: KindEnum, Default: "429", Enum: []string{"429", "413"}, Spec: "SPEC 1.6, C-08", Doc: "Status answered when the daily cap is exceeded."},
	{Key: KeyCompatPublicBoardChannel, Kind: KindBool, Default: false, Spec: "SPEC 1.7", Doc: "A channel charted on a public board is readable without a key."},
	{Key: KeyQuotaMaxCh, Kind: KindInt, Default: int64(100), Min: i64(0), Strict: int64(8), Scope: ScopeUser, Spec: "SPEC 5.1", Doc: "Channels per user; 0 = unlimited."},
	{Key: KeyQuotaMaxBd, Kind: KindInt, Default: int64(100), Min: i64(0), Strict: int64(12), Scope: ScopeUser, Spec: "SPEC 5.1", Doc: "Boards per user (default boards excluded); 0 = unlimited."},
	{Key: KeyQuotaMaxCharts, Kind: KindInt, Default: int64(12), Min: i64(0), Strict: int64(12), Spec: "SPEC 5.1", Doc: "Charts per board; 0 = unlimited."},
	{Key: KeyQuotaMaxNtf, Kind: KindInt, Default: int64(20), Min: i64(0), Strict: int64(20), Scope: ScopeUser, Spec: "SPEC 5.1", Doc: "Notification targets per user; 0 = unlimited."},
	{Key: KeyQuotaDevkeysPerChannel, Kind: KindInt, Default: int64(4), Min: i64(1), Spec: "SPEC 2.3", Doc: "Device keys per channel."},
	{Key: KeyQuotaDevkeyMaxLength, Kind: KindInt, Default: int64(20), Min: i64(1), Spec: "SPEC 1.2, 2.3", Doc: "Maximum device key length in bytes."},
	{Key: KeyMonitorDataMaxN, Kind: KindInt, Default: int64(10), Min: i64(1), Spec: "SPEC 2.9, 5.1", Doc: "Largest N of a data monitor."},
	{Key: KeyMonitorAliveMinMinutes, Kind: KindInt, Default: int64(1), Min: i64(1), Spec: "SPEC 2.9", Doc: "Shortest receive-monitor interval."},
	{Key: KeyMonitorAliveMaxMinutes, Kind: KindInt, Default: int64(10080), Min: i64(1), Spec: "SPEC 2.9", Doc: "Longest receive-monitor interval."},
	{Key: KeyRetentionDays, Kind: KindInt, Default: int64(0), Min: i64(0), Scope: ScopeChannel, Spec: "SPEC 2.5", Doc: "Delete points older than this many days, nightly at 04:00 in the instance time zone (points created before 2000 by arrival time); a channel's own value takes precedence. 0 = keep forever."},
	{Key: KeyAuthSignup, Kind: KindEnum, Default: "closed", Enum: []string{"closed", "invite", "open"}, Spec: "DESIGN 11.2", Doc: "Who may create an account."},
	{Key: KeyAuthPasswordMin, Kind: KindInt, Default: int64(8), Min: i64(8), Spec: "SPEC 2.1", Doc: "Minimum password length."},
	{Key: KeyAuthSessionIdleH, Kind: KindInt, Default: int64(336), Min: i64(1), Spec: "DESIGN 11.2", Doc: "Session idle timeout in hours."},
	{Key: KeyAuthSessionMaxH, Kind: KindInt, Default: int64(2160), Min: i64(1), Spec: "DESIGN 11.2", Doc: "Absolute session lifetime in hours."},
	{Key: KeyPublicBoards, Kind: KindBool, Default: true, Spec: "SPEC 4.9", Doc: "Public boards are readable by link without login."},
	{Key: KeyPublicGallery, Kind: KindBool, Default: false, Spec: "SPEC 4.9", Doc: "List public boards in the gallery."},
	{Key: KeyPublicRequireLogin, Kind: KindBool, Default: false, Spec: "SPEC 4.9", Doc: "Intranet mode: viewing a public board needs a login."},
	{Key: KeyUITileFraming, Kind: KindEnum, Default: "public", Enum: []string{"public", "same-origin"}, Spec: "SPEC 4.1", Doc: "Whether stand-alone tiles of public boards may be framed by other sites."},
	{Key: KeyUIPollMinS, Kind: KindInt, Default: int64(5), Min: i64(1), Spec: "SPEC 4.6", Doc: "Shortest UI polling interval."},
	{Key: KeyUIPollMaxS, Kind: KindInt, Default: int64(300), Min: i64(1), Spec: "SPEC 4.6", Doc: "Longest UI polling interval."},
	{Key: KeyMapTiles, Kind: KindEnum, Default: "osm", Enum: []string{"osm", "custom", "none"}, Spec: "SPEC 4, DESIGN 12.5", Doc: "Map tile source; the setup wizard asks (osm needs internet access)."},
	{Key: KeyMapTileURL, Kind: KindString, Default: "https://tile.openstreetmap.org/{z}/{x}/{y}.png", Spec: "DESIGN 12.5", Doc: "Tile URL template for map.tiles = custom (osm uses this template)."},
	{Key: KeyMapAttribution, Kind: KindString, Default: "© OpenStreetMap contributors", Spec: "DESIGN 12.5", Doc: "Attribution shown on maps."},
	{Key: KeyMapMaxZoom, Kind: KindInt, Default: int64(19), Min: i64(1), Max: i64(22), Spec: "DESIGN 12.5", Doc: "Maximum map zoom."},
	{Key: KeyMapDefaultCenter, Kind: KindString, Default: "", Spec: "SPEC 4.4", Doc: "Default map centre \"lat,lng\"; empty = browser location or world view."},
	{Key: KeySMTPHost, Kind: KindString, Default: "", Spec: "DESIGN 13.2", Doc: "SMTP server for e-mail; empty = no e-mail."},
	{Key: KeySMTPPort, Kind: KindInt, Default: int64(587), Min: i64(1), Max: i64(65535), Spec: "DESIGN 13.2", Doc: "SMTP port."},
	{Key: KeySMTPUser, Kind: KindString, Default: "", Spec: "DESIGN 13.2", Doc: "SMTP user name."},
	{Key: KeySMTPPassword, Kind: KindString, Default: "", Secret: true, Spec: "DESIGN 11.4", Doc: "SMTP password (encrypted at rest)."},
	{Key: KeySMTPFrom, Kind: KindString, Default: "", Spec: "DESIGN 13.2", Doc: "Sender address."},
	{Key: KeySMTPTLS, Kind: KindEnum, Default: "starttls", Enum: []string{"starttls", "tls", "none"}, Spec: "DESIGN 13.2", Doc: "SMTP transport security."},
	{Key: KeyNotifyAllowPrivate, Kind: KindBool, Default: false, Spec: "SPEC S-12, DESIGN 13.3", Doc: "Allow notification targets in private address ranges (RFC 1918, unique local IPv6, the shared range 100.64.0.0/10), e.g. a webhook of Node-RED on the LAN. Loopback, link-local, cloud metadata, unspecified and multicast addresses are always refused."},
	{Key: KeyBackupSchedule, Kind: KindEnum, Default: "daily", Enum: []string{"off", "daily", "weekly"}, Spec: "SPEC S-15", Doc: "Automatic backups: daily at 03:30, or weekly on Sundays at 03:30, in the instance time zone; one missed while the server was off is made after an hour of uptime. off = none."},
	{Key: KeyBackupKeepDaily, Kind: KindInt, Default: int64(7), Min: i64(0), Spec: "DESIGN 17.1", Doc: "Daily snapshots kept."},
	{Key: KeyBackupKeepWeekly, Kind: KindInt, Default: int64(4), Min: i64(0), Spec: "DESIGN 17.1", Doc: "Weekly snapshots kept."},
	{Key: KeyBackupDir, Kind: KindString, Default: "", Spec: "DESIGN 17.1", Doc: "Snapshot directory; empty = <data>/backups. The admin settings accept only a directory within the data directory, outside its imports, acme and tls folders; other places are set in tomoshibi.toml or the environment."}, // fix-auth: confined; last-data: reserved folders
	{Key: KeyUpdateCheck, Kind: KindBool, Default: false, Spec: "DESIGN 15.3", Doc: "Check GitHub for new releases (the only outbound call besides notifications and tiles)."},
})

// Runtime setting keys.
const (
	KeyInstanceName              = "instance.name"
	KeyInstanceTimezone          = "instance.timezone"
	KeyInstanceDefaultLocale     = "instance.default_locale"
	KeyIDsNativeStart            = "ids.native_start"
	KeyIngestMaxBodyBytes        = "ingest.max_body_bytes"
	KeyIngestMinIntervalMs       = "ingest.min_interval_ms"
	KeyIngestDailyCap            = "ingest.daily_cap"
	KeyIngestFailedKeyThrottle   = "ingest.failed_key_throttle"
	KeyIngestMaxPointsPerRequest = "ingest.max_points_per_request"
	KeyIngestParseBudgetBytes    = "ingest.parse_budget_bytes"
	KeyReadMaxRows               = "read.max_rows"
	KeyReadMaxRowsRange          = "read.max_rows_range"
	KeyReadConcurrentLargeReads  = "read.concurrent_large_reads"
	KeyCompatTrailingNewline     = "compat.trailing_newline"
	KeyCompatZonelessT           = "compat.zoneless_t"
	KeyCompatDailyCapStatus      = "compat.daily_cap_status"
	KeyCompatPublicBoardChannel  = "compat.public_board_implies_public_channel"
	KeyQuotaMaxCh                = "quota.max_ch"
	KeyQuotaMaxBd                = "quota.max_bd"
	KeyQuotaMaxCharts            = "quota.max_charts"
	KeyQuotaMaxNtf               = "quota.max_ntf"
	KeyQuotaDevkeysPerChannel    = "quota.devkeys_per_channel"
	KeyQuotaDevkeyMaxLength      = "quota.devkey_max_length"
	KeyMonitorDataMaxN           = "monitor.data_max_n"
	KeyMonitorAliveMinMinutes    = "monitor.alive_min_minutes"
	KeyMonitorAliveMaxMinutes    = "monitor.alive_max_minutes"
	KeyRetentionDays             = "retention.days"
	KeyAuthSignup                = "auth.signup"
	KeyAuthPasswordMin           = "auth.password_min"
	KeyAuthSessionIdleH          = "auth.session_idle_h"
	KeyAuthSessionMaxH           = "auth.session_max_h"
	KeyPublicBoards              = "public.boards"
	KeyPublicGallery             = "public.gallery"
	KeyPublicRequireLogin        = "public.require_login"
	KeyUITileFraming             = "ui.tile_framing"
	KeyUIPollMinS                = "ui.poll_min_s"
	KeyUIPollMaxS                = "ui.poll_max_s"
	KeyMapTiles                  = "map.tiles"
	KeyMapTileURL                = "map.tile_url"
	KeyMapAttribution            = "map.attribution"
	KeyMapMaxZoom                = "map.max_zoom"
	KeyMapDefaultCenter          = "map.default_center"
	KeySMTPHost                  = "smtp.host"
	KeySMTPPort                  = "smtp.port"
	KeySMTPUser                  = "smtp.user"
	KeySMTPPassword              = "smtp.password"
	KeySMTPFrom                  = "smtp.from"
	KeySMTPTLS                   = "smtp.tls"
	KeyNotifyAllowPrivate        = "notify.allow_private"
	KeyBackupSchedule            = "backup.schedule"
	KeyBackupKeepDaily           = "backup.keep_daily"
	KeyBackupKeepWeekly          = "backup.keep_weekly"
	KeyBackupDir                 = "backup.dir"
	KeyUpdateCheck               = "update.check"
)

func sortedRegistry(s []Setting) []Setting {
	sort.Slice(s, func(i, j int) bool { return s[i].Key < s[j].Key })
	return s
}

// Lookup returns the definition of key.
func Lookup(key string) (Setting, bool) {
	i := sort.Search(len(Registry), func(i int) bool { return Registry[i].Key >= key })
	if i < len(Registry) && Registry[i].Key == key {
		return Registry[i], true
	}
	return Setting{}, false
}

// Normalize checks v against the definition of key and returns it in its
// canonical Go type (bool, int64 or string). Integers may arrive as any Go
// integer or as a float64 without fraction (JSON, YAML).
func Normalize(key string, v any) (any, error) {
	s, ok := Lookup(key)
	if !ok {
		return nil, fmt.Errorf("config: unknown setting %q", key)
	}
	switch s.Kind {
	case KindBool:
		b, ok := v.(bool)
		if !ok {
			return nil, fmt.Errorf("config: %s: want a boolean, got %T", key, v)
		}
		return b, nil
	case KindInt:
		var n int64
		switch x := v.(type) {
		case int:
			n = int64(x)
		case int64:
			n = x
		case uint64:
			n = int64(x)
		case float64:
			if x != float64(int64(x)) {
				return nil, fmt.Errorf("config: %s: want an integer, got %v", key, x)
			}
			n = int64(x)
		case json.Number:
			var err error
			if n, err = x.Int64(); err != nil {
				return nil, fmt.Errorf("config: %s: %w", key, err)
			}
		default:
			return nil, fmt.Errorf("config: %s: want an integer, got %T", key, v)
		}
		if s.Min != nil && n < *s.Min || s.Max != nil && n > *s.Max {
			return nil, fmt.Errorf("config: %s: %d out of range", key, n)
		}
		return n, nil
	case KindString, KindEnum:
		var str string
		switch x := v.(type) {
		case string:
			str = x
		case int, int64, float64:
			str = fmt.Sprint(x) // enum values such as "429"
		default:
			return nil, fmt.Errorf("config: %s: want a string, got %T", key, v)
		}
		if s.Kind == KindEnum && !contains(s.Enum, str) {
			return nil, fmt.Errorf("config: %s: %q is not one of %s", key, str, strings.Join(s.Enum, ", "))
		}
		return str, nil
	}
	return nil, fmt.Errorf("config: %s: unknown kind %s", key, s.Kind)
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// Snapshot is an immutable set of runtime setting values: the defaults
// with overrides applied. The zero value is not usable; use Defaults or
// NewSnapshot.
type Snapshot struct {
	values map[string]any
}

// Defaults returns the snapshot of the default values.
func Defaults() Snapshot {
	m := make(map[string]any, len(Registry))
	for _, s := range Registry {
		m[s.Key] = s.Default
	}
	return Snapshot{values: m}
}

// StrictProfile returns the overrides of the "compat-strict" profile.
func StrictProfile() map[string]any {
	m := map[string]any{}
	for _, s := range Registry {
		if s.Strict != nil {
			m[s.Key] = s.Strict
		}
	}
	return m
}

// NewSnapshot applies overrides (validated with Normalize) to the defaults.
func NewSnapshot(overrides map[string]any) (Snapshot, error) {
	s := Defaults()
	for k, v := range overrides {
		n, err := Normalize(k, v)
		if err != nil {
			return Snapshot{}, err
		}
		s.values[k] = n
	}
	return s, nil
}

// With returns a copy of s with one more validated override.
func (s Snapshot) With(key string, v any) (Snapshot, error) {
	n, err := Normalize(key, v)
	if err != nil {
		return s, err
	}
	m := make(map[string]any, len(s.values))
	for k, x := range s.values {
		m[k] = x
	}
	m[key] = n
	return Snapshot{values: m}, nil
}

// Bool returns a boolean setting; it panics on an unknown key or a kind
// mismatch, which are programming errors.
func (s Snapshot) Bool(key string) bool { return s.get(key).(bool) }

// Int returns an integer setting.
func (s Snapshot) Int(key string) int64 { return s.get(key).(int64) }

// String returns a string or enum setting.
func (s Snapshot) String(key string) string { return s.get(key).(string) }

// Value returns any setting in its canonical type.
func (s Snapshot) Value(key string) any { return s.get(key) }

func (s Snapshot) get(key string) any {
	v, ok := s.values[key]
	if !ok {
		panic("config: unknown runtime setting " + key)
	}
	return v
}
