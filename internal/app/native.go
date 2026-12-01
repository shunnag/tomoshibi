// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/shunnag/tomoshibi/internal/api"
	"github.com/shunnag/tomoshibi/internal/api/httpx"
	"github.com/shunnag/tomoshibi/internal/auth"
	"github.com/shunnag/tomoshibi/internal/core"
	"github.com/shunnag/tomoshibi/internal/wire"
)

// nativePrefix is the path of the native API.
const nativePrefix = api.Prefix

// SetupCodeFile is the file in the data directory that holds the one-time
// setup code while the instance has no administrator (DESIGN 11.2).
const SetupCodeFile = "setup-code.txt"

// nativeServices are the services behind /api/t1.
type nativeServices struct {
	dataDir  string
	auth     *auth.Service
	channels *core.ChannelService
	points   *core.PointService
	boards   *core.BoardService

	setupMu   sync.Mutex
	setupCode string

	defaultsDone sync.Map // channel id -> struct{}: default charts settled

	// --- fix-auth ---
	// guard holds the cookie rule (Guard.Secure) for requests outside
	// /api/t1 that read the session cookie (legacy redirects).
	guard httpx.Guard
	// publicURL is server.public_url ("" while unset); exposed records
	// that a listener other hosts can reach is served without it.
	publicURL  string
	exposed    atomic.Bool
	exposeWarn sync.Once
	// --- end fix-auth ---
}

// newNative builds the native-API services and their handler.
func (a *App) newNative(o Options) (http.Handler, error) {
	var guard httpx.Guard
	if o.PublicURL != "" {
		u, err := url.Parse(o.PublicURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return nil, fmt.Errorf("public URL %q: want http(s)://host[:port]", o.PublicURL)
		}
		guard.PublicURL = u
	}
	n := &a.native
	n.dataDir = o.DataDir
	n.guard, n.publicURL = guard, o.PublicURL // --- fix-auth ---
	n.auth = auth.New(a.Store, a, a.clock, auth.Options{Params: o.PasswordParams, Log: a.log, SetupDone: a.setupDone})
	n.channels = core.NewChannels(a.Store, a, a.clock, a.log)
	n.points = core.NewPoints(a.Store, a, a.clock, a.log)
	n.boards = core.NewBoards(a.Store, a, a.clock, a.log)
	deps := api.Deps{Auth: n.auth, Settings: a, Reload: a.ReloadSettings, Channels: n.channels,
		Export: n.points, Boards: n.boards, Guard: guard, Version: o.Version, Log: a.log,
		Points: n.points, // charts: series and point edits; boards: DELETE /channels/{ch}/points
	}
	// --- m3-admin ---
	adm := a.newAdmin(o, n)
	deps.Guard.Multipart = isImportUpload
	deps.Mailer, deps.Admin, deps.Imports = adm.mailer, adm.admin, adm.imports
	if o.PublicURL != "" {
		adm.admin.PublicURL = guard.PublicURL
	}
	// --- end m3-admin ---
	// --- m3-monitors ---
	a.mon = a.newMonitoring(o, adm.mailer)
	deps.Monitors, deps.Targets, deps.Shares = a.mon.monitors, a.mon.targets, a.mon.shares
	// --- end m3-monitors ---
	// --- fix-auth ---
	// The web throttles and the session list key on the client behind a
	// trusted reverse proxy, as the per-source limits of /api/v2 do.
	proxies, err := wire.ParseProxies(o.TrustedProxies)
	if err != nil {
		return nil, err
	}
	deps.ClientAddr = proxies.ClientAddr
	// --- end fix-auth ---
	return api.New(deps), nil
}

// --- fix-auth: public_url warning ---

// noteListener records a listener passed to Serve. While server.public_url
// is unset the origin rule compares Origin with the request's own Host, so
// a page on a DNS-rebinding domain is same-origin with the instance: when
// other hosts can reach a listener, a warning is logged once and the admin
// system page shows it (publicUrlWarning).
func (a *App) noteListener(addr net.Addr) {
	n := &a.native
	if n.publicURL != "" || addr == nil || !reachable(addr) {
		return
	}
	n.exposed.Store(true)
	n.exposeWarn.Do(func() {
		a.log.Warn("server.public_url is not set although other hosts can reach this server; set it to the URL people "+
			"open (until then the origin rule trusts the Host header, and the setup is accepted only at an IP address or localhost)",
			"listen", addr.String())
	})
}

// reachable reports whether a listener on addr can be reached from other
// hosts: any address but a loopback one (an unspecified address listens
// on every interface).
func reachable(addr net.Addr) bool {
	if t, ok := addr.(*net.TCPAddr); ok {
		return !t.IP.IsLoopback()
	}
	ap, err := netip.ParseAddrPort(addr.String())
	return err == nil && !ap.Addr().IsLoopback()
}

// publicURLWarning reports whether the admin system page warns that
// server.public_url is unset on a listener other hosts can reach.
func (a *App) publicURLWarning() bool { return a.native.exposed.Load() }

// --- end fix-auth ---

// SetupCode returns the one-time setup code while the instance has no
// active administrator (needed = true), and arms it for POST /setup. The
// code is kept in <data>/setup-code.txt (mode 0600) so that it stays the
// same across restarts until it is used; when that file cannot be written
// the code still works for this process and a warning is logged. Once an
// administrator exists (also one made with "tomoshibi user create
// --admin"), the file is removed and needed is false.
func (a *App) SetupCode(ctx context.Context) (code string, needed bool, err error) {
	n := &a.native
	needed, err = n.auth.SetupNeeded(ctx)
	if err != nil || !needed {
		if err == nil {
			a.removeSetupFile()
		}
		return "", false, err
	}
	n.setupMu.Lock()
	defer n.setupMu.Unlock()
	if n.setupCode != "" {
		return n.setupCode, true, nil
	}
	path := filepath.Join(n.dataDir, SetupCodeFile)
	if b, err := os.ReadFile(path); err == nil {
		if c := strings.TrimSpace(string(b)); auth.NormalizeSetupCode(c) != "" {
			code = c
		}
	}
	if code == "" {
		code = auth.NewSetupCode()
		if err := os.WriteFile(path, []byte(code+"\n"), 0o600); err != nil {
			a.log.Warn("cannot write the setup code file; the code below still works until the server stops", "file", path, "err", err)
		}
	}
	n.auth.ArmSetup(code)
	n.setupCode = code
	return code, true, nil
}

// setupDone runs after the instance owner was created.
func (a *App) setupDone() {
	a.native.setupMu.Lock()
	a.native.setupCode = ""
	a.native.setupMu.Unlock()
	a.removeSetupFile()
}

func (a *App) removeSetupFile() {
	path := filepath.Join(a.native.dataDir, SetupCodeFile)
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		a.log.Warn("cannot remove the setup code file", "file", path, "err", err)
	}
}

// defaultChartsDevice wraps the device service so that the first accepted
// data of a channel creates the default charts of its default board
// (SPEC 4.5: "first data arrival or first view, whichever comes first").
// It never changes a device response: failures are logged, and channels
// whose charts are settled are remembered so that later requests cost
// nothing.
type defaultChartsDevice struct {
	core.Device
	a *App
}

func (a *App) withDefaultCharts(d core.Device) core.Device {
	return &defaultChartsDevice{Device: d, a: a}
}

// Ingest implements core.Device.
func (d *defaultChartsDevice) Ingest(ctx context.Context, r core.IngestRequest) (core.IngestResult, error) {
	res, err := d.Device.Ingest(ctx, r)
	if err == nil && res.Stored > 0 {
		d.a.ensureDefaultCharts(ctx, r.Channel)
	}
	return res, err
}

func (a *App) ensureDefaultCharts(ctx context.Context, ch int64) {
	n := &a.native
	if _, done := n.defaultsDone.Load(ch); done {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	settled, err := n.boards.GenerateDefaultCharts(ctx, ch)
	if err != nil {
		a.log.Warn("default charts not generated at data arrival", "channel", ch, "err", err)
		return
	}
	if settled {
		n.defaultsDone.Store(ch, struct{}{})
	}
}
