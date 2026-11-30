// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package app

import (
	"context"
	"net/http"
	"os"

	"github.com/shunnag/tomoshibi/internal/api/httpx"
	"github.com/shunnag/tomoshibi/internal/core"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/legacyurl"
	"github.com/shunnag/tomoshibi/internal/mailer"
	"github.com/shunnag/tomoshibi/internal/monitorsvc"
	"github.com/shunnag/tomoshibi/internal/notifysvc"
)

// Monitoring, notifications, public sharing and legacy URLs (SPEC 4.1,
// 4.9, 4.11; DESIGN 10.4, 11.5, 11.6, 13).

// LoopbackTargetsEnv names the environment variable that admits
// notification targets on this machine's loopback address when it is
// "1". It exists for the end-to-end test, whose mock receiver listens on
// 127.0.0.1; production instances never set it (DESIGN 13.3 refuses
// loopback targets).
const LoopbackTargetsEnv = "TOMOSHIBI_TEST_LOOPBACK_TARGETS"

// notifyKeyPurpose derives the key that encrypts notification target
// parameters from the instance secret (<data>/secrets.key).
const notifyKeyPurpose = "notify-target-params"

// monitoring holds the services of this part and their workers.
type monitoring struct {
	runner   *monitorsvc.Runner
	worker   *notifysvc.Worker
	monitors *monitorsvc.Service
	targets  *notifysvc.Service
	shares   *core.ShareService
}

// newMonitoring builds the services; startMonitoring starts the workers.
// mail is the instance mailer (the SMTP mailer of the smtp.* settings or
// Options.Mailer); nil = no e-mail (mailer.Disabled).
func (a *App) newMonitoring(o Options, mail mailer.Mailer) *monitoring {
	m := &monitoring{}
	if mail == nil {
		mail = mailer.Disabled{}
	}
	m.worker = notifysvc.NewWorker(a.Store, a, a.clock, a.log, a.Store.SubKey(notifyKeyPurpose), mail)
	if os.Getenv(LoopbackTargetsEnv) == "1" {
		m.worker.AllowLoopback = true
		a.log.Warn("notification targets on the loopback address are allowed (" + LoopbackTargetsEnv + "=1, for tests only)")
	}
	m.runner = monitorsvc.NewRunner(a.Store, a, a.clock, a.log)
	m.runner.Enqueue = m.worker.Enqueue
	m.runner.PublicURL = o.PublicURL
	m.monitors = monitorsvc.NewService(a.Store, a, a.clock, a.log, m.runner)
	m.targets = notifysvc.NewService(a.Store, a, a.clock, a.log, m.worker)
	m.shares = core.NewShares(a.Store, a, a.clock, a.log, o.PublicURL)
	return m
}

func (a *App) startMonitoring() {
	a.mon.runner.Start()
	a.mon.worker.Start()
}

// stopMonitoring ends the scheduler, waits for evaluations in progress and
// ends the delivery worker; queued notifications stay in the outbox.
func (a *App) stopMonitoring() {
	a.mon.runner.Stop()
	a.mon.worker.Stop()
}

// monitoredDevice evaluates the monitors of a channel after every accepted
// ingest request that stored points (SPEC 4.11, C-24). The points are
// committed when Ingest returns; the device reply waits for the evaluation
// at most monitorsvc.DefaultEvalBound and is never changed by it.
type monitoredDevice struct {
	core.Device
	runner *monitorsvc.Runner
}

func (a *App) withMonitors(d core.Device) core.Device {
	return &monitoredDevice{Device: d, runner: a.mon.runner}
}

// Ingest implements core.Device.
func (d *monitoredDevice) Ingest(ctx context.Context, r core.IngestRequest) (core.IngestResult, error) {
	res, err := d.Device.Ingest(ctx, r)
	if err == nil && res.Stored > 0 {
		d.runner.AfterIngest(ctx, r.Channel)
	}
	return res, err
}

// actorOf resolves the session cookie of a request outside /api/t1 (the
// legacy redirects); anonymous when there is none or it is not valid.
func (a *App) actorOf(r *http.Request) domain.Actor {
	token := httpx.SessionToken(r, a.native.guard.Secure(r)) // --- fix-auth: the cookie rule of /api/t1 ---
	if token == "" {
		return domain.Actor{}
	}
	sess, u, err := a.native.auth.Resolve(r.Context(), token)
	if err != nil {
		return domain.Actor{}
	}
	return domain.Actor{UserID: u.ID, Role: u.Role, Session: sess.Kind, BoardID: sess.BoardID}
}

// registerLegacy adds the URL shapes of the original service (DESIGN 10.4).
func (a *App) registerLegacy(mux *http.ServeMux) {
	legacyurl.Register(mux, legacyurl.Deps{
		Actor:   a.actorOf,
		Channel: a.Store.Channels().Get,
		Board:   a.native.boards.Get,
	})
}
