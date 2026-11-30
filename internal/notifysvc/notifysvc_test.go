// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package notifysvc_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shunnag/tomoshibi/internal/auth"
	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/core"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/mailer"
	"github.com/shunnag/tomoshibi/internal/notify"
	"github.com/shunnag/tomoshibi/internal/notifysvc"
	"github.com/shunnag/tomoshibi/internal/store"
	"github.com/shunnag/tomoshibi/internal/store/sqlite"
)

var t0 = time.Date(2026, 11, 30, 3, 0, 0, 0, time.UTC)

type fakeMailer struct {
	mu   sync.Mutex
	sent []mailer.Message
}

func (m *fakeMailer) Configured() bool { return true }

func (m *fakeMailer) Send(_ context.Context, msg mailer.Message) error {
	m.mu.Lock()
	m.sent = append(m.sent, msg)
	m.mu.Unlock()
	return nil
}

type fixture struct {
	t      *testing.T
	st     *sqlite.DB
	clock  *core.FakeClock
	worker *notifysvc.Worker
	svc    *notifysvc.Service
	mail   *fakeMailer
	owner  domain.Actor

	mu       sync.Mutex
	statuses []int // answers of the fake receiver, in order; then 200
	bodies   []string
}

func newFixture(t *testing.T, key []byte, settings map[string]any) *fixture {
	t.Helper()
	st, err := sqlite.Open(t.Context(), sqlite.Options{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	snap, err := config.NewSnapshot(settings)
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{t: t, st: st, clock: core.NewFakeClock(t0), mail: &fakeMailer{}}
	src := core.StaticSettings{S: snap}
	f.worker = notifysvc.NewWorker(st, src, f.clock, nil, key, f.mail)
	f.worker.Transport = func(notify.URLPolicy) http.RoundTripper { return f }
	f.svc = notifysvc.NewService(st, src, f.clock, nil, f.worker)
	u, err := st.Users().Create(t.Context(), store.UserCreate{Email: "o@example.invalid", Role: domain.RoleMember, State: domain.UserActive, Locale: "en", Now: t0})
	if err != nil {
		t.Fatal(err)
	}
	f.owner = domain.Actor{UserID: u.ID, Role: domain.RoleMember, Session: domain.SessionFull}
	return f
}

// RoundTrip is the fake receiver.
func (f *fixture) RoundTrip(req *http.Request) (*http.Response, error) {
	b, _ := io.ReadAll(req.Body)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.bodies = append(f.bodies, string(b))
	status := 200
	if len(f.statuses) > 0 {
		status, f.statuses = f.statuses[0], f.statuses[1:]
	}
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader("")), Header: http.Header{}}, nil
}

func (f *fixture) delivered() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.bodies)
}

func str(s string) *string { return &s }

func (f *fixture) create(in notifysvc.Input) notifysvc.View {
	f.t.Helper()
	v, err := f.svc.Create(f.t.Context(), f.owner, in)
	if err != nil {
		f.t.Fatal(err)
	}
	return v
}

var key = bytes.Repeat([]byte{3}, 32)

func TestOutboxRetriesWithBackoff(t *testing.T) {
	f := newFixture(t, key, nil)
	ctx := t.Context()
	v := f.create(notifysvc.Input{Service: str("slack"), Param: str("https://hooks.example.invalid/services/secret")})
	f.statuses = []int{500, 503}
	e := notify.Event{Kind: "data", Time: f.clock.Now(), Title: "t", Message: "m"}
	if err := f.worker.Enqueue(ctx, v.Target.ID, e); err != nil {
		t.Fatal(err)
	}
	f.worker.RunOnce(ctx)
	if f.delivered() != 0 {
		t.Fatal("delivered before the first delay")
	}
	f.clock.Advance(10 * time.Second)
	f.worker.RunOnce(ctx) // attempt 1: 500
	f.clock.Advance(59 * time.Second)
	f.worker.RunOnce(ctx)
	if f.delivered() != 1 {
		t.Fatalf("attempts after 69 s: %d", f.delivered())
	}
	f.clock.Advance(time.Second)
	f.worker.RunOnce(ctx) // attempt 2: 503
	f.clock.Advance(5 * time.Minute)
	f.worker.RunOnce(ctx) // attempt 3: 200
	log, err := f.svc.Log(ctx, f.owner, v.Target.ID)
	if err != nil || len(log) != 1 || log[0].State != domain.OutboxSent || log[0].Attempts != 3 || f.delivered() != 3 {
		t.Fatalf("log %+v %v, %d attempts", log, err, f.delivered())
	}
	if !strings.Contains(f.bodies[0], `"text":"t\nm"`) {
		t.Fatalf("slack body %s", f.bodies[0])
	}
}

func TestOutboxGivesUpAndCapsPerTarget(t *testing.T) {
	f := newFixture(t, key, nil)
	ctx := t.Context()
	v := f.create(notifysvc.Input{Service: str("webhook"), Param: str("https://hooks.example.invalid/h")})
	f.statuses = []int{500, 404, 500, 500}
	for i := 0; i < 2; i++ {
		if err := f.worker.Enqueue(ctx, v.Target.ID, notify.Event{Kind: "data", Time: f.clock.Now(), Title: "t", Message: "m"}); err != nil {
			t.Fatal(err)
		}
	}
	f.clock.Advance(10 * time.Second)
	f.worker.RunOnce(ctx)
	if f.delivered() != 1 {
		t.Fatalf("one dispatch per target every ten seconds; got %d", f.delivered())
	}
	for i := 0; i < 40; i++ {
		f.clock.Advance(10 * time.Second)
		f.worker.RunOnce(ctx)
	}
	log, _ := f.svc.Log(ctx, f.owner, v.Target.ID)
	if len(log) != 2 || f.delivered() != 4 {
		t.Fatalf("log %+v, %d attempts", log, f.delivered())
	}
	for _, it := range log {
		if it.State != domain.OutboxFailed {
			t.Fatalf("not given up: %+v", it)
		}
	}
	if log[0].Attempts != 1 || log[0].LastError != "HTTP 404" || log[1].Attempts != 3 || log[1].LastError != "HTTP 500" {
		t.Fatalf("log %+v", log)
	}
}

func TestTestDeliveryAndPolicy(t *testing.T) {
	f := newFixture(t, key, nil)
	ctx := t.Context()
	// Literal private addresses are refused at creation by default
	// (notify.allow_private is off).
	for _, u := range []string{"http://10.0.0.5/hook", "http://100.64.1.2/hook", "http://[fd12::1]/hook", "http://[::ffff:192.168.1.2]/hook",
		"http://127.0.0.1/hook", "http://169.254.169.254/"} {
		_, err := f.svc.Create(ctx, f.owner, notifysvc.Input{Service: str("webhook"), Param: str(u)})
		var inv *domain.InvalidError
		if !errors.As(err, &inv) || len(inv.Fields) != 1 || inv.Fields[0].Field != "param" {
			t.Fatalf("%s: %v", u, err)
		}
		// A private address gets its own code (the UI explains the
		// setting); loopback and metadata are plainly invalid.
		private := !strings.Contains(u, "127.0.0.1") && !strings.Contains(u, "169.254")
		if want := map[bool]string{true: "private_target", false: "invalid"}[private]; inv.Fields[0].Code != want {
			t.Errorf("%s: code %s, want %s", u, inv.Fields[0].Code, want)
		}
	}
	v := f.create(notifysvc.Input{Name: str("Team"), Service: str("webhook"), Preset: str("discord"), Param: str("https://chat.example.invalid/api/webhooks/1/secret")})
	if v.Masked != "https://chat.example.invalid/…cret" || !v.Usable {
		t.Fatalf("view %+v", v)
	}
	enc, _ := f.st.Notify().Target(ctx, v.Target.ID)
	if bytes.Contains(enc.ParamEnc, []byte("secret")) {
		t.Fatal("parameters stored in the clear")
	}
	f.statuses = []int{500}
	res, err := f.svc.Test(ctx, f.owner, v.Target.ID)
	if err != nil || res.OK || res.Status != 500 || res.Detail != "HTTP 500" {
		t.Fatalf("test %+v %v", res, err)
	}
	var thr *auth.ThrottledError
	if _, err := f.svc.Test(ctx, f.owner, v.Target.ID); !errors.As(err, &thr) {
		t.Fatalf("second test within ten seconds: %v", err)
	}
	f.clock.Advance(10 * time.Second)
	res, err = f.svc.Test(ctx, f.owner, v.Target.ID)
	if err != nil || !res.OK || !strings.Contains(f.bodies[1], `"content":"[Tomoshibi] Test notification`) {
		t.Fatalf("test %+v %v %v", res, err, f.bodies)
	}
	log, _ := f.svc.Log(ctx, f.owner, v.Target.ID)
	if len(log) != 2 || log[0].State != domain.OutboxSent || log[1].State != domain.OutboxFailed || log[1].LastError != "HTTP 500" {
		t.Fatalf("log %+v", log)
	}
	// The pinned transport refuses a name that resolves to a private
	// address while private targets are off.
	f.worker.Transport = func(p notify.URLPolicy) http.RoundTripper {
		return notify.PinnedTransport{Policy: p, Resolver: resolver{}}
	}
	f.clock.Advance(10 * time.Second)
	res, err = f.svc.Test(ctx, f.owner, v.Target.ID)
	if err != nil || res.OK || !strings.Contains(res.Detail, "disallowed") || !strings.Contains(res.Detail, "notify.allow_private") {
		t.Fatalf("private resolution %+v %v", res, err)
	}
}

// TestAllowPrivateTargets: with notify.allow_private on, LAN targets are
// accepted; loopback, link-local and metadata addresses still are not.
func TestAllowPrivateTargets(t *testing.T) {
	f := newFixture(t, key, map[string]any{config.KeyNotifyAllowPrivate: true})
	ctx := t.Context()
	for _, u := range []string{"http://10.0.0.5:1880/hook", "http://192.168.1.20/node-red", "http://100.64.1.2/hook", "http://[fd12::1]/hook"} {
		if _, err := f.svc.Create(ctx, f.owner, notifysvc.Input{Service: str("webhook"), Param: str(u)}); err != nil {
			t.Errorf("LAN target %s refused: %v", u, err)
		}
	}
	for _, u := range []string{"http://127.0.0.1/hook", "http://[::1]/hook", "http://169.254.169.254/latest/meta-data/",
		"http://[fe80::1]/hook", "http://100.100.100.200/", "http://[fd00:ec2::254]/", "http://0.0.0.0/", "http://224.0.0.1/",
		"http://[::ffff:169.254.169.254]/", "http://metadata.google.internal/", "http://localhost/hook"} {
		if _, err := f.svc.Create(ctx, f.owner, notifysvc.Input{Service: str("webhook"), Param: str(u)}); err == nil {
			t.Errorf("%s accepted", u)
		}
	}
}

type resolver struct{}

func (resolver) LookupNetIP(context.Context, string, string) ([]netip.Addr, error) {
	return []netip.Addr{netip.MustParseAddr("192.168.1.10")}, nil
}

func TestEmailAndLineTargets(t *testing.T) {
	f := newFixture(t, key, nil)
	ctx := t.Context()
	mail := f.create(notifysvc.Input{Service: str("email"), Param: str("o@example.invalid")}) // the member's own address
	if res, err := f.svc.Test(ctx, f.owner, mail.Target.ID); err != nil || !res.OK || len(f.mail.sent) != 1 ||
		f.mail.sent[0].To[0] != "o@example.invalid" || f.mail.sent[0].Subject != "[Tomoshibi] Test notification" {
		t.Fatalf("mail %+v %v %+v", res, err, f.mail.sent)
	}
	if _, err := f.svc.Create(ctx, f.owner, notifysvc.Input{Service: str("line"), Param: str("token")}); err == nil {
		t.Fatal("LINE target without a recipient accepted")
	}
	line := f.create(notifysvc.Input{Service: str("line"), Param: str("channelaccesstoken"), Recipient: str("U0123456789")})
	if line.Masked != "…oken" {
		t.Fatalf("line %+v", line)
	}
	if _, err := f.svc.Update(ctx, f.owner, line.Target.ID, notifysvc.Input{Service: str("slack")}); err == nil {
		t.Fatal("service changed")
	}
	// Another instance key cannot read the parameters.
	other := notifysvc.NewService(f.st, core.StaticSettings{S: config.Defaults()}, f.clock, nil,
		notifysvc.NewWorker(f.st, core.StaticSettings{S: config.Defaults()}, f.clock, nil, bytes.Repeat([]byte{9}, 32), nil))
	views, err := other.List(ctx, f.owner)
	if err != nil || len(views) != 2 || views[0].Usable || views[0].Problem != "unreadable" {
		t.Fatalf("views with another key %+v %v", views, err)
	}
	// Viewers own no targets; other users' targets do not exist for them.
	viewer := domain.Actor{UserID: 99, Role: domain.RoleViewer, Session: domain.SessionFull}
	if _, err := f.svc.Create(ctx, viewer, notifysvc.Input{Service: str("slack"), Param: str("https://x.example.invalid/")}); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("viewer create: %v", err)
	}
	if err := f.svc.Delete(ctx, viewer, line.Target.ID); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("viewer delete: %v", err)
	}
}

func TestOutboxIsFairAcrossTargets(t *testing.T) {
	f := newFixture(t, key, nil)
	ctx := t.Context()
	busy := f.create(notifysvc.Input{Service: str("slack"), Param: str("https://hooks.example.invalid/busy")})
	quiet := f.create(notifysvc.Input{Service: str("slack"), Param: str("https://hooks.example.invalid/quiet")})
	for i := 0; i < 150; i++ {
		if err := f.worker.Enqueue(ctx, busy.Target.ID, notify.Event{Kind: "data", Time: f.clock.Now(), Title: "busy", Message: "m"}); err != nil {
			t.Fatal(err)
		}
	}
	f.clock.Advance(time.Second)
	if err := f.worker.Enqueue(ctx, quiet.Target.ID, notify.Event{Kind: "data", Time: f.clock.Now(), Title: "quiet", Message: "m"}); err != nil {
		t.Fatal(err)
	}
	f.clock.Advance(10 * time.Second)
	for i := 0; i < 3; i++ {
		f.worker.RunOnce(ctx)
	}
	f.mu.Lock()
	bodies := strings.Join(f.bodies, "\n")
	n := len(f.bodies)
	f.mu.Unlock()
	if n != 2 || !strings.Contains(bodies, "quiet") {
		t.Fatalf("%d deliveries: %s", n, bodies)
	}
	// The busy target keeps its pace of one message every ten seconds.
	f.clock.Advance(10 * time.Second)
	f.worker.RunOnce(ctx)
	if f.delivered() != 3 {
		t.Fatalf("deliveries after ten seconds: %d", f.delivered())
	}
}
