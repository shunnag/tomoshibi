// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package config

// Bootstrap holds the settings needed before the database opens
// (DESIGN 15.2). Field tags give the TOML section and key.
type Bootstrap struct {
	Storage StorageConfig `toml:"storage"`
	HTTP    HTTPConfig    `toml:"http"`
	TLS     TLSConfig     `toml:"tls"`
	Server  ServerConfig  `toml:"server"`
	Admin   AdminConfig   `toml:"admin"`
	Log     LogConfig     `toml:"log"`
	Setup   SetupConfig   `toml:"setup"`
}

// StorageConfig is the [storage] section.
type StorageConfig struct {
	DataDir           string `toml:"data_dir"`
	Engine            string `toml:"engine"`             // sqlite (postgres is deferred)
	SQLiteSynchronous string `toml:"sqlite_synchronous"` // normal | full
	SQLiteReaders     int    `toml:"sqlite_readers"`
	MinFreeBytes      int64  `toml:"min_free_bytes"` // disk guard: below it ingest answers 507 (DESIGN 9.5); 0 = off
}

// HTTPConfig is the [http] section.
type HTTPConfig struct {
	Listen         []string `toml:"listen"`
	TLSListen      string   `toml:"tls_listen"`      // HTTPS listener while tls.mode is not off (DESIGN 4.2)
	ReadTimeoutS   int      `toml:"read_timeout_s"`  // minimum 30 (SPEC T17)
	WriteTimeoutS  int      `toml:"write_timeout_s"` // minimum 10 (SPEC A5)
	MaxConnections int      `toml:"max_connections"`
	MaxConnsPerIP  int      `toml:"max_connections_per_ip"` // 0 = no limit; trusted proxies exempt
	IdleTimeoutS   int      `toml:"idle_timeout_s"`         // keep-alive idle timeout (web UI)
	TrustedProxies []string `toml:"trusted_proxies"`        // CIDR prefixes or addresses (docs/dev/reverse-proxy.md)
}

// TLSConfig is the [tls] section (internal/tlsx, docs/dev/settings.md).
type TLSConfig struct {
	Mode          string   `toml:"mode"`           // off | acme | files | selfsigned
	Domains       []string `toml:"domains"`        // acme: certificate names; selfsigned: names and addresses
	Email         string   `toml:"email"`          // ACME account contact (optional)
	Cert          string   `toml:"cert"`           // files: PEM certificate chain
	Key           string   `toml:"key"`            // files: PEM private key
	ACMEDirectory string   `toml:"acme_directory"` // "" = Let's Encrypt production
	RedirectUI    bool     `toml:"redirect_ui"`    // plain-HTTP web UI requests get 308 to https (never /api/)
	HSTS          bool     `toml:"hsts"`           // HSTS on HTTPS web UI responses (SPEC S-08: off unless enabled)
}

// ServerConfig is the [server] section.
type ServerConfig struct {
	// PublicURL is the canonical origin for links, cookie scope and Origin
	// checks (DESIGN 11.2); "" until set.
	PublicURL string `toml:"public_url"`
}

// AdminConfig is the [admin] section.
type AdminConfig struct {
	Listen string `toml:"listen"` // metrics and pprof; "" = off
}

// LogConfig is the [log] section.
type LogConfig struct {
	Level  string `toml:"level"`  // debug | info | warn | error
	Format string `toml:"format"` // text | json
	Access bool   `toml:"access"`
}

// SetupConfig is the [setup] section (unattended bootstrap).
type SetupConfig struct {
	AdminEmail        string `toml:"admin_email"`
	AdminPasswordFile string `toml:"admin_password_file"`
}

// DefaultBootstrap returns the defaults of a bare binary.
func DefaultBootstrap() Bootstrap {
	return Bootstrap{
		Storage: StorageConfig{DataDir: "./tomoshibi-data", Engine: "sqlite", SQLiteSynchronous: "normal", SQLiteReaders: 4, MinFreeBytes: DefaultMinFreeBytes},
		HTTP:    HTTPConfig{Listen: []string{":80"}, TLSListen: ":443", ReadTimeoutS: 60, WriteTimeoutS: 60, MaxConnections: 2048, MaxConnsPerIP: 64, IdleTimeoutS: 30, TrustedProxies: []string{}},
		TLS:     TLSConfig{Mode: "off", Domains: []string{}, RedirectUI: true},
		Log:     LogConfig{Level: "info", Format: "text", Access: true},
	}
}

// DefaultMinFreeBytes is the default of storage.min_free_bytes (256 MiB).
const DefaultMinFreeBytes = 256 << 20

// FallbackListen is used when the default port 80 cannot be bound
// (DESIGN 4.2), with a prominent warning.
const FallbackListen = ":8080"
