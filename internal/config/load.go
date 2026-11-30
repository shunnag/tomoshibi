// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package config

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"
	"github.com/pelletier/go-toml/v2/unstable"
)

// FileName is the name of the configuration file in the data directory.
const FileName = "tomoshibi.toml"

// EnvPrefix starts the name of every environment variable of a setting.
const EnvPrefix = "TOMOSHIBI_"

// Bootstrap keys that the loader and the command line treat specially.
const (
	KeyStorageDataDir = "storage.data_dir"
	KeyHTTPListen     = "http.listen"
	KeyHTTPTLSListen  = "http.tls_listen"
)

// Minimum timeouts of the bootstrap tier, in seconds: slow devices pause
// for seconds (SPEC T17), and every reply has a write deadline (SPEC A5).
// They equal wire.MinReadTimeout and wire.MinWriteTimeout.
const (
	MinReadTimeoutS  = 30
	MinWriteTimeoutS = 10
)

// nonSettingEnv are TOMOSHIBI_ variables that are not settings; the loader
// does not warn about them.
var nonSettingEnv = map[string]bool{
	"TOMOSHIBI_TEST_LOOPBACK_TARGETS": true, // app.LoopbackTargetsEnv (end-to-end tests only)
	"TOMOSHIBI_PERF":                  true, // performance tests
	"TOMOSHIBI_BIN":                   true, // end-to-end tests: the binary under test
	// Variables of the Compose files (deploy/compose/.env).
	"TOMOSHIBI_IMAGE": true, "TOMOSHIBI_DOMAIN": true, "TOMOSHIBI_EMAIL": true,
}

// EnvName is the environment variable of a setting key: TOMOSHIBI_ and the
// key upper-cased with "." replaced by "_" (http.listen:
// TOMOSHIBI_HTTP_LISTEN).
func EnvName(key string) string {
	return EnvPrefix + strings.ToUpper(strings.ReplaceAll(key, ".", "_"))
}

// field is one bootstrap setting: its key and its place in Bootstrap.
type field struct {
	key   string
	index []int
	kind  reflect.Kind // String, Int, Int64, Bool or Slice (of strings)
}

// bootstrapFields lists the bootstrap settings in the order of Bootstrap.
var bootstrapFields = func() []field {
	var out []field
	t := reflect.TypeFor[Bootstrap]()
	for i := range t.NumField() {
		sec := t.Field(i)
		for j := range sec.Type.NumField() {
			f := sec.Type.Field(j)
			out = append(out, field{key: sec.Tag.Get("toml") + "." + f.Tag.Get("toml"), index: []int{i, j}, kind: f.Type.Kind()})
		}
	}
	return out
}()

func bootstrapField(key string) (field, bool) {
	for _, f := range bootstrapFields {
		if f.key == key {
			return f, true
		}
	}
	return field{}, false
}

// BootstrapKeys returns the keys of every bootstrap setting.
func BootstrapKeys() []string {
	out := make([]string, len(bootstrapFields))
	for i, f := range bootstrapFields {
		out[i] = f.key
	}
	return out
}

// envKeys maps the environment variable of every setting, bootstrap and
// runtime, to its key.
var envKeys = func() map[string]string {
	m := map[string]string{}
	for _, f := range bootstrapFields {
		m[EnvName(f.key)] = f.key
	}
	for _, s := range Registry {
		m[EnvName(s.Key)] = s.Key
	}
	return m
}()

// FlagValue is a setting given on the command line.
type FlagValue struct {
	Key  string // setting key
	Flag string // the flag as written, with its dashes ("--listen")
	// Values are the values of the flag, one per occurrence; a list
	// setting takes all of them, any other setting the last one.
	Values []string
}

// LoadOptions are the inputs of Load.
type LoadOptions struct {
	// File is the configuration file named with --config; it must exist.
	// Empty: <data directory>/tomoshibi.toml when it exists.
	File string
	// Environ is the process environment as "NAME=value" entries
	// (os.Environ()). Only TOMOSHIBI_ variables are read.
	Environ []string
	// Flags are the settings given on the command line.
	Flags []FlagValue
}

// Pin is a runtime setting given in the file or the environment: it
// overrides the stored value and is read-only in the admin settings page.
type Pin struct {
	Value  any // canonical type (bool, int64 or string)
	Source Source
}

// Loaded is the configuration of a start: the bootstrap settings, the
// pinned runtime settings and where each value came from.
type Loaded struct {
	Bootstrap Bootstrap
	// Pinned are the runtime settings given in the file or the
	// environment, by key.
	Pinned map[string]Pin
	// Sources holds the source of every bootstrap setting that is not at
	// its default and of every pinned runtime setting.
	Sources map[string]Source
	// File is the configuration file that was read; "" when none was.
	File string
	// Searched is the default file that was looked for and did not exist
	// ("" when --config named the file or the default one was read).
	Searched string
	// Warnings are problems that did not stop the load: unknown keys and
	// settings without effect.
	Warnings []Issue
}

// Source returns where the value of key came from.
func (l *Loaded) Source(key string) Source {
	if s, ok := l.Sources[key]; ok {
		return s
	}
	return Source{Kind: SourceDefault}
}

// Explicit reports whether key was given in the file, the environment or
// a flag rather than left at its default.
func (l *Loaded) Explicit(key string) bool {
	_, ok := l.Sources[key]
	return ok
}

// Value returns the effective value of a bootstrap setting (string, int,
// int64, bool or []string) or of a runtime setting as far as the
// configuration knows it (the pin, else the default).
func (l *Loaded) Value(key string) any {
	if f, ok := bootstrapField(key); ok {
		return reflect.ValueOf(l.Bootstrap).FieldByIndex(f.index).Interface()
	}
	if p, ok := l.Pinned[key]; ok {
		return p.Value
	}
	if s, ok := Lookup(key); ok {
		return s.Default
	}
	return nil
}

// Invalid returns an error about the current value of key, for checks made
// outside this package (the TLS settings, for example).
func (l *Loaded) Invalid(key, en, ja string) Issue {
	return Issue{Key: key, Source: l.Source(key), Value: shown(key, l.Value(key)), En: en, Ja: ja}
}

// Load reads the configuration: flags over environment variables over the
// file over the defaults (DESIGN 15.1). The file is opts.File, or else
// tomoshibi.toml in the data directory given by flag, environment or
// default, when it exists. Runtime settings in the file or the environment
// become pins. Unknown keys and variables are warnings; any invalid value
// is an error, and every error is returned as Errors.
func Load(opts LoadOptions) (*Loaded, error) {
	ld := &loader{l: &Loaded{Bootstrap: DefaultBootstrap(), Pinned: map[string]Pin{}, Sources: map[string]Source{}}}
	env := map[string]string{}
	for _, kv := range opts.Environ {
		name, value, ok := strings.Cut(kv, "=")
		if ok && strings.HasPrefix(name, EnvPrefix) {
			env[name] = value
		}
	}
	// The data directory that the default file is looked for in.
	dataDir := ld.l.Bootstrap.Storage.DataDir
	if v := env[EnvName(KeyStorageDataDir)]; v != "" {
		dataDir = v
	}
	for _, f := range opts.Flags {
		if f.Key == KeyStorageDataDir && len(f.Values) > 0 {
			dataDir = f.Values[len(f.Values)-1]
		}
	}
	path, explicit := opts.File, opts.File != ""
	if !explicit {
		path = filepath.Join(dataDir, FileName)
	}
	switch data, err := os.ReadFile(path); {
	case err == nil:
		ld.l.File = path
		ld.file(path, data)
		if !explicit {
			ld.checkDataDir(dataDir)
		}
	case !explicit && errors.Is(err, fs.ErrNotExist):
		ld.l.Searched = path
	default:
		src := Source{Kind: SourceFile, Name: path}
		if explicit {
			src = Source{Kind: SourceFlag, Name: "--config"}
		}
		ld.fail(Issue{Source: src, Value: path, En: "cannot read the configuration file: " + err.Error(),
			Ja: "設定ファイルを読めません: " + err.Error()})
	}
	ld.env(env)
	for _, f := range opts.Flags {
		ld.flag(f)
	}
	ld.validate()
	if len(ld.errs) > 0 {
		return nil, ld.errs
	}
	return ld.l, nil
}

type loader struct {
	l    *Loaded
	errs Errors
}

func (ld *loader) fail(i Issue) { ld.errs = append(ld.errs, i) }

func (ld *loader) warn(i Issue) { ld.l.Warnings = append(ld.l.Warnings, i) }

// input is a value as it was given: a TOML value from the file, or text
// from the environment or a flag (list values from repeated flags).
type input struct {
	toml   any      // file
	text   string   // environment or flag
	list   []string // repeated flag
	isTOML bool
	isList bool
}

// file applies the settings of a TOML document.
func (ld *loader) file(path string, data []byte) {
	var doc map[string]any
	if err := toml.Unmarshal(data, &doc); err != nil {
		line := 0
		var de *toml.DecodeError
		if errors.As(err, &de) {
			line, _ = de.Position()
		}
		ld.fail(Issue{Source: Source{Kind: SourceFile, Name: path, Line: line},
			En: "not valid TOML: " + err.Error(), Ja: "TOML の書き方に誤りがあります: " + err.Error()})
		return
	}
	lines := keyLines(data)
	type entry struct {
		key   string
		value any
		line  int
	}
	var entries []entry
	for section, v := range doc {
		m, ok := v.(map[string]any)
		if !ok {
			entries = append(entries, entry{key: section, line: lineOf(lines, section)})
			continue
		}
		for k, value := range m {
			key := section + "." + k
			entries = append(entries, entry{key: key, value: value, line: lineOf(lines, key)})
		}
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].line != entries[j].line {
			return entries[i].line < entries[j].line
		}
		return entries[i].key < entries[j].key
	})
	for _, e := range entries {
		src := Source{Kind: SourceFile, Name: path, Line: e.line}
		_, table := e.value.(map[string]any)
		if e.value == nil || table || !known(e.key) {
			ld.warn(Issue{Key: e.key, Source: src, En: "unknown setting; ignored", Ja: "知らない設定です（無視します）"})
			continue
		}
		ld.apply(e.key, input{toml: e.value, isTOML: true}, src)
	}
}

// checkDataDir refuses storage.data_dir in the file of the data directory
// when it names another directory: the file was found through the data
// directory, so it cannot move it.
func (ld *loader) checkDataDir(dataDir string) {
	src := ld.l.Source(KeyStorageDataDir)
	if src.Kind != SourceFile || samePath(ld.l.Bootstrap.Storage.DataDir, dataDir) {
		return
	}
	ld.fail(ld.l.Invalid(KeyStorageDataDir,
		"the file in the data directory "+dataDir+" cannot move the data directory; use --data, "+EnvName(KeyStorageDataDir)+" or a file named with --config",
		"データディレクトリ "+dataDir+" にある設定ファイルでは、データディレクトリを変えられません。--data、"+EnvName(KeyStorageDataDir)+"、または --config で指定する設定ファイルを使ってください"))
}

func samePath(a, b string) bool {
	x, err1 := filepath.Abs(a)
	y, err2 := filepath.Abs(b)
	return err1 == nil && err2 == nil && x == y
}

// keyLines maps the dotted path of every key of a TOML document (table
// headers and keys) to the line it is written on.
func keyLines(data []byte) map[string]int {
	lines := map[string]int{}
	var p unstable.Parser
	p.Reset(data)
	var table []string
	for p.NextExpression() {
		e := p.Expression()
		var parts []string
		line := 0
		it := e.Key()
		for it.Next() {
			n := it.Node()
			if line == 0 {
				line = p.Shape(n.Raw).Start.Line
			}
			parts = append(parts, string(n.Data))
		}
		switch e.Kind {
		case unstable.Table, unstable.ArrayTable:
			table = parts
			parts = nil
		case unstable.KeyValue:
		default:
			continue
		}
		path := strings.Join(append(slices.Clone(table), parts...), ".")
		if _, ok := lines[path]; !ok && line > 0 {
			lines[path] = line
		}
	}
	return lines
}

// lineOf returns the line of key, or of its nearest written parent (keys
// inside inline tables).
func lineOf(lines map[string]int, key string) int {
	for {
		if n, ok := lines[key]; ok {
			return n
		}
		i := strings.LastIndexByte(key, '.')
		if i < 0 {
			return 0
		}
		key = key[:i]
	}
}

func known(key string) bool {
	if _, ok := bootstrapField(key); ok {
		return true
	}
	_, ok := Lookup(key)
	return ok
}

// env applies the TOMOSHIBI_ variables. An empty value counts as unset
// (Compose turns an unset ${VAR} into an empty one).
func (ld *loader) env(env map[string]string) {
	names := make([]string, 0, len(env))
	for name := range env {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		src := Source{Kind: SourceEnv, Name: name}
		key, ok := envKeys[name]
		if !ok {
			if !nonSettingEnv[name] {
				ld.warn(Issue{Source: src, En: "not a Tomoshibi setting; ignored", Ja: "Tomoshibi の設定ではありません（無視します）"})
			}
			continue
		}
		if env[name] == "" {
			continue
		}
		ld.apply(key, input{text: env[name]}, src)
	}
}

// flag applies a command-line flag.
func (ld *loader) flag(f FlagValue) {
	src := Source{Kind: SourceFlag, Name: f.Flag}
	if !known(f.Key) {
		ld.fail(Issue{Key: f.Key, Source: src, En: "unknown setting", Ja: "知らない設定です"})
		return
	}
	if bf, ok := bootstrapField(f.Key); ok && bf.kind == reflect.Slice {
		ld.apply(f.Key, input{list: f.Values, isList: true}, src)
		return
	}
	if len(f.Values) == 0 {
		return
	}
	ld.apply(f.Key, input{text: f.Values[len(f.Values)-1]}, src)
}

// apply converts and checks one value and records it with its source.
func (ld *loader) apply(key string, in input, src Source) {
	if f, ok := bootstrapField(key); ok {
		v, en, ja := bootstrapValue(f, in)
		if en != "" {
			ld.fail(Issue{Key: key, Source: src, Value: given(key, in), En: en, Ja: ja})
			return
		}
		reflect.ValueOf(&ld.l.Bootstrap).Elem().FieldByIndex(f.index).Set(reflect.ValueOf(v))
		ld.l.Sources[key] = src
		return
	}
	def, _ := Lookup(key)
	v, en, ja := runtimeValue(def, in)
	if en != "" {
		ld.fail(Issue{Key: key, Source: src, Value: given(key, in), En: en, Ja: ja})
		return
	}
	ld.l.Pinned[key] = Pin{Value: v, Source: src}
	ld.l.Sources[key] = src
}

// given is the value as written, for messages; secrets are never shown.
func given(key string, in input) string {
	switch {
	case secret(key):
		return ""
	case in.isTOML:
		if s, ok := in.toml.(string); ok {
			return s
		}
		return fmt.Sprint(in.toml)
	case in.isList:
		return strings.Join(in.list, ",")
	}
	return in.text
}

// shown formats an effective value for messages; secrets are never shown.
func shown(key string, v any) string {
	if secret(key) {
		return ""
	}
	if l, ok := v.([]string); ok {
		return strings.Join(l, ",")
	}
	return fmt.Sprint(v)
}

func secret(key string) bool {
	s, ok := Lookup(key)
	return ok && s.Secret
}

// Messages of conversion errors.
const (
	wantString   = "a string in quotes"
	wantStringJa = "引用符で囲んだ文字列にしてください"
	wantInt      = "an integer"
	wantIntJa    = "整数にしてください"
	wantBool     = "true or false"
	wantBoolJa   = "true か false にしてください"
	wantList     = "a list of strings, e.g. [\"a\", \"b\"]"
	wantListJa   = "文字列のリストにしてください（例: [\"a\", \"b\"]）"
)

// bootstrapValue converts in to the type of a bootstrap field; en and ja
// describe what is wrong ("" when nothing is).
func bootstrapValue(f field, in input) (v any, en, ja string) {
	switch f.kind {
	case reflect.String:
		if in.isTOML {
			s, ok := in.toml.(string)
			if !ok {
				return nil, wantString, wantStringJa
			}
			return s, "", ""
		}
		return in.text, "", ""
	case reflect.Int, reflect.Int64:
		n, ok := intOf(in)
		if !ok {
			return nil, wantInt, wantIntJa
		}
		if f.kind == reflect.Int {
			return int(n), "", ""
		}
		return n, "", ""
	case reflect.Bool:
		b, ok := boolOf(in)
		if !ok {
			return nil, wantBool, wantBoolJa
		}
		return b, "", ""
	case reflect.Slice:
		var items []string
		switch {
		case in.isList:
			items = in.list
		case in.isTOML:
			switch x := in.toml.(type) {
			case string:
				items = []string{x}
			case []any:
				for _, e := range x {
					s, ok := e.(string)
					if !ok {
						return nil, wantList, wantListJa
					}
					items = append(items, s)
				}
			default:
				return nil, wantList, wantListJa
			}
		default:
			items = strings.Split(in.text, ",")
		}
		out := []string{}
		for _, s := range items {
			if s = strings.TrimSpace(s); s != "" {
				out = append(out, s)
			}
		}
		return out, "", ""
	}
	return nil, "unsupported setting type", "扱えない種類の設定です"
}

// runtimeValue converts in to the canonical value of a runtime setting and
// checks it against the registry.
func runtimeValue(def Setting, in input) (v any, en, ja string) {
	switch def.Kind {
	case KindBool:
		b, ok := boolOf(in)
		if !ok {
			return nil, wantBool, wantBoolJa
		}
		v = b
	case KindInt:
		n, ok := intOf(in)
		if !ok {
			return nil, wantInt, wantIntJa
		}
		if def.Min != nil && n < *def.Min {
			return nil, fmt.Sprintf("must be at least %d", *def.Min), fmt.Sprintf("%d 以上にしてください", *def.Min)
		}
		if def.Max != nil && n > *def.Max {
			return nil, fmt.Sprintf("must be at most %d", *def.Max), fmt.Sprintf("%d 以下にしてください", *def.Max)
		}
		v = n
	case KindString, KindEnum:
		s := in.text
		if in.isTOML {
			switch x := in.toml.(type) {
			case string:
				s = x
			case int64:
				if def.Kind != KindEnum {
					return nil, wantString, wantStringJa
				}
				s = strconv.FormatInt(x, 10) // enum values such as "429"
			default:
				return nil, wantString, wantStringJa
			}
		}
		if def.Kind == KindEnum && !contains(def.Enum, s) {
			list := strings.Join(def.Enum, ", ")
			return nil, "one of " + list, list + " のどれかにしてください"
		}
		if def.Key == KeyInstanceTimezone {
			if _, err := time.LoadLocation(s); err != nil || s == "" || s == "Local" {
				return nil, "an IANA time zone name such as Asia/Tokyo", "Asia/Tokyo のような IANA のタイムゾーン名にしてください"
			}
		}
		v = s
	default:
		return nil, "unsupported setting type", "扱えない種類の設定です"
	}
	n, err := Normalize(def.Key, v)
	if err != nil {
		return nil, strings.TrimPrefix(err.Error(), "config: "), "値が正しくありません"
	}
	return n, "", ""
}

func intOf(in input) (int64, bool) {
	if in.isTOML {
		n, ok := in.toml.(int64)
		return n, ok
	}
	n, err := strconv.ParseInt(strings.TrimSpace(in.text), 10, 64)
	return n, err == nil
}

func boolOf(in input) (bool, bool) {
	if in.isTOML {
		b, ok := in.toml.(bool)
		return b, ok
	}
	switch strings.ToLower(strings.TrimSpace(in.text)) {
	case "true", "1", "yes", "on":
		return true, true
	case "false", "0", "no", "off":
		return false, true
	}
	return false, false
}

// validate checks the merged bootstrap settings and warns about settings
// that have no effect in this version.
func (ld *loader) validate() {
	b := ld.l.Bootstrap
	check := func(key string, ok bool, en, ja string) {
		if !ok {
			ld.fail(ld.l.Invalid(key, en, ja))
		}
	}
	atLeast := func(key string, v, minimum int64) {
		check(key, v >= minimum, fmt.Sprintf("must be at least %d", minimum), fmt.Sprintf("%d 以上にしてください", minimum))
	}
	check(KeyStorageDataDir, strings.TrimSpace(b.Storage.DataDir) != "", "must not be empty", "空にはできません")
	check("storage.engine", b.Storage.Engine == "sqlite", "only sqlite is available", "sqlite だけが使えます")
	check("storage.sqlite_synchronous", b.Storage.SQLiteSynchronous == "normal" || b.Storage.SQLiteSynchronous == "full",
		"one of normal, full", "normal か full にしてください")
	atLeast("storage.sqlite_readers", int64(b.Storage.SQLiteReaders), 1)
	atLeast("storage.min_free_bytes", b.Storage.MinFreeBytes, 0)
	check(KeyHTTPListen, len(b.HTTP.Listen) > 0, "needs at least one address", "アドレスを 1 つ以上指定してください")
	for _, a := range b.HTTP.Listen {
		if !hostPort(a) {
			check(KeyHTTPListen, false, "addresses are host:port, e.g. :8080 or 127.0.0.1:8080", "アドレスは :8080 や 127.0.0.1:8080 のような ホスト:ポート の形にしてください")
			break
		}
	}
	check(KeyHTTPTLSListen, hostPort(b.HTTP.TLSListen), "an address host:port, e.g. :8443", "アドレスは :8443 のような ホスト:ポート の形にしてください")
	atLeast("http.read_timeout_s", int64(b.HTTP.ReadTimeoutS), MinReadTimeoutS)
	atLeast("http.write_timeout_s", int64(b.HTTP.WriteTimeoutS), MinWriteTimeoutS)
	atLeast("http.max_connections", int64(b.HTTP.MaxConnections), 1)
	atLeast("http.max_connections_per_ip", int64(b.HTTP.MaxConnsPerIP), 0)
	atLeast("http.idle_timeout_s", int64(b.HTTP.IdleTimeoutS), 1)
	for _, p := range b.HTTP.TrustedProxies {
		if _, err := netip.ParsePrefix(p); err != nil {
			if _, err := netip.ParseAddr(p); err != nil {
				check("http.trusted_proxies", false, "\""+p+"\" is not an address or CIDR prefix", "\""+p+"\" はアドレスでも CIDR でもありません")
				break
			}
		}
	}
	check("tls.mode", contains([]string{"off", "acme", "files", "selfsigned"}, b.TLS.Mode),
		"one of off, acme, files, selfsigned", "off, acme, files, selfsigned のどれかにしてください")
	if u := b.Server.PublicURL; u != "" {
		p, err := url.Parse(u)
		check("server.public_url", err == nil && (p.Scheme == "http" || p.Scheme == "https") && p.Host != "",
			"an origin such as https://tomoshibi.example.org", "https://tomoshibi.example.org のような URL にしてください")
	}
	check("log.level", contains([]string{"debug", "info", "warn", "error"}, b.Log.Level),
		"one of debug, info, warn, error", "debug, info, warn, error のどれかにしてください")
	check("log.format", b.Log.Format == "text" || b.Log.Format == "json", "one of text, json", "text か json にしてください")
	noEffect := func(key string, set bool) {
		if set {
			ld.warn(ld.l.Invalid(key, "not available in this version; ignored", "このバージョンでは使えません（無視します）"))
		}
	}
	noEffect("admin.listen", b.Admin.Listen != "")
	noEffect("log.access", ld.l.Explicit("log.access"))
	noEffect("setup.admin_email", b.Setup.AdminEmail != "")
	noEffect("setup.admin_password_file", b.Setup.AdminPasswordFile != "")
}

// hostPort reports whether addr has the form host:port (the host may be
// empty; the port may be a number or a service name, as net.Listen takes).
func hostPort(addr string) bool {
	_, port, err := net.SplitHostPort(addr)
	return err == nil && port != ""
}
