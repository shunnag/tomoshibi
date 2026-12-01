// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package notifysvc

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/mail"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/shunnag/tomoshibi/internal/auth"
	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/core"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/notify"
	"github.com/shunnag/tomoshibi/internal/notify/target"
	"github.com/shunnag/tomoshibi/internal/store"
)

// Limits of target members (SPEC 2.8: name 32, parameter 2048).
const (
	maxName   = 32
	maxParam  = 2048
	maxSecret = 256
	maxRecip  = 128
	// LogSize is the number of delivery-log entries returned.
	LogSize = 50
)

// Service manages notification targets (see the package documentation).
type Service struct {
	store    store.Store
	settings core.SettingsSource
	clock    core.Clock
	log      *slog.Logger
	worker   *Worker
}

// NewService returns the target service; deliveries go through worker.
func NewService(st store.Store, settings core.SettingsSource, clock core.Clock, log *slog.Logger, worker *Worker) *Service {
	if log == nil {
		log = slog.Default()
	}
	return &Service{store: st, settings: settings, clock: clock, log: log, worker: worker}
}

// Input carries the members of NotifyTargetInput and NotifyTargetPatch;
// nil members are absent (Service only at creation).
type Input struct {
	Name, Service, Preset, Param, Recipient, Secret *string
}

// View is a target as the API shows it: the parameter masked, whether it
// can deliver, and a word on why not.
type View struct {
	Target domain.NotifyTarget
	Masked string
	Usable bool
	// Problem: "" | "discontinued" | "unreadable" | "smtp_off".
	Problem string
}

// Result is the outcome of a test delivery.
type Result struct {
	OK     bool
	Status int
	Detail string
}

func isUser(a domain.Actor) bool { return a.UserID != 0 && a.Session == domain.SessionFull }

func (s *Service) now() time.Time { return s.clock.Now().UTC().Truncate(time.Millisecond) }

// owned loads a target the actor manages: its owner or an administrator;
// for anyone else it does not exist.
func (s *Service) owned(ctx context.Context, a domain.Actor, id int64) (domain.NotifyTarget, error) {
	if !isUser(a) {
		return domain.NotifyTarget{}, core.ErrForbidden
	}
	t, err := s.store.Notify().Target(ctx, id)
	if errors.Is(err, store.ErrNotFound) || err == nil && t.UserID != a.UserID && a.Role != domain.RoleAdmin {
		return domain.NotifyTarget{}, core.ErrNotFound
	}
	return t, err
}

// changeable loads a target the actor may change, delete or test: as
// owned, and core.ErrForbidden for an account demoted to viewer (it keeps
// reading its targets and their logs).
func (s *Service) changeable(ctx context.Context, a domain.Actor, id int64) (domain.NotifyTarget, error) {
	t, err := s.owned(ctx, a, id)
	if err != nil {
		return t, err
	}
	if a.Role == domain.RoleViewer {
		return domain.NotifyTarget{}, core.ErrForbidden
	}
	return t, nil
}

func (s *Service) view(t domain.NotifyTarget) View {
	v := View{Target: t, Usable: true}
	p, err := target.Open(s.worker.key, t.ParamEnc)
	switch {
	case t.Service == domain.ServiceLINENotify:
		v.Usable, v.Problem, v.Masked = false, "discontinued", "…"
		if err == nil {
			v.Masked = target.Mask(t.Service, p)
		}
		return v
	case err != nil:
		v.Usable, v.Problem, v.Masked = false, "unreadable", "…"
		return v
	case t.Service == domain.ServiceEmail && !s.worker.mailer.Configured():
		v.Usable, v.Problem = false, "smtp_off"
	}
	v.Masked = target.Mask(t.Service, p)
	return v
}

// List returns the actor's own targets in id order.
func (s *Service) List(ctx context.Context, a domain.Actor) ([]View, error) {
	if !isUser(a) {
		return nil, core.ErrForbidden
	}
	ts, err := s.store.Notify().Targets(ctx, a.UserID)
	if err != nil {
		return nil, err
	}
	out := make([]View, 0, len(ts))
	for _, t := range ts {
		out = append(out, s.view(t))
	}
	return out, nil
}

// validate checks a complete target and its parameters; the request a
// delivery would send is built once to apply the outbound policy and the
// service's own rules.
func (s *Service) validate(ctx context.Context, t domain.NotifyTarget, p target.Params) error {
	var bad []domain.FieldError
	add := func(field, code, msg string) {
		bad = append(bad, domain.FieldError{Field: field, Code: code, Message: msg})
	}
	if !utf8.ValidString(t.Name) || utf8.RuneCountInString(t.Name) > maxName || strings.IndexFunc(t.Name, unicode.IsControl) >= 0 {
		add("name", "too_long", "at most 32 characters")
	}
	if p.Param == "" {
		add("param", "required", "required")
	} else if len(p.Param) > maxParam {
		add("param", "too_long", "at most 2048 bytes")
	}
	if len(p.Secret) > maxSecret {
		add("secret", "too_long", "at most 256 bytes")
	}
	if len(p.Recipient) > maxRecip {
		add("recipient", "too_long", "at most 128 bytes")
	}
	switch t.Service {
	case domain.ServiceSlack, domain.ServiceLine, domain.ServiceEmail:
		if t.Preset != "" && t.Preset != "generic" {
			add("preset", "invalid", "only webhook targets have a preset")
		}
	case domain.ServiceWebhook:
		switch t.Preset {
		case "generic", "discord", "teams", "ntfy":
		default:
			add("preset", "invalid", "generic, discord, teams or ntfy")
		}
	default:
		add("service", "invalid", "slack, webhook, email or line")
	}
	if p.Secret != "" && (t.Service != domain.ServiceWebhook || t.Preset != "generic") {
		add("secret", "invalid", "only generic webhooks are signed")
	}
	if p.Recipient != "" && t.Service != domain.ServiceLine {
		add("recipient", "invalid", "only LINE targets have a recipient")
	}
	if t.Service == domain.ServiceLine && strings.TrimSpace(p.Recipient) == "" {
		add("recipient", "required", "the user, group or room id that receives the messages")
	}
	if len(bad) > 0 {
		return &domain.InvalidError{Fields: bad}
	}
	switch t.Service {
	case domain.ServiceEmail:
		if !s.worker.mailer.Configured() {
			return domain.Invalid("service", "smtp_off", "e-mail is not configured on this server")
		}
		if a, err := mail.ParseAddress(p.Param); err != nil || a.Address != p.Param {
			return domain.Invalid("param", "invalid", "an e-mail address")
		}
	default:
		ev := notify.TestEvent(s.clock.Now(), "en")
		policy := s.worker.policy()
		if _, err := target.Build(ctx, t, p, ev, policy, ""); err != nil {
			if errors.Is(err, notify.ErrPrivateTarget) {
				return domain.Invalid("param", "private_target",
					"a private (LAN) address: this server sends to those only when the administrator allows them (notify.allow_private)")
			}
			field, msg := "param", "not a URL this server may send to (http or https, no address of this server or its network)"
			if t.Service == domain.ServiceLine {
				msg = "a channel access token of the LINE Messaging API"
				if strings.IndexFunc(p.Recipient, unicode.IsControl) >= 0 {
					field, msg = "recipient", "invalid characters"
				}
			} else if t.Preset == "ntfy" {
				msg = "the URL of an ntfy topic (https://server/topic)"
			}
			return domain.Invalid(field, "invalid", msg)
		}
	}
	return nil
}

// --- fix-auth: e-mail recipients ---

// checkRecipient refuses an e-mail target that would mail someone other
// than its owner, so that members cannot make the instance's SMTP sender
// mail third parties: a member may send only to the own account address
// (the address of the login, confirmed by the activation link of a
// sign-up or set by an administrator); administrators may add any address,
// also to a member's target.
func (s *Service) checkRecipient(ctx context.Context, a domain.Actor, owner int64, to string) error {
	if a.Role == domain.RoleAdmin {
		return nil
	}
	u, err := s.store.Users().Get(ctx, owner)
	if err != nil {
		return err
	}
	if !strings.EqualFold(strings.TrimSpace(u.Email), to) {
		return domain.Invalid("param", "not_own_address",
			"e-mail notifications go only to your own account address; an administrator can add other addresses")
	}
	return nil
}

// --- end fix-auth ---

// unique checks that name is not used by another target of the owner.
func (s *Service) unique(ctx context.Context, owner, self int64, name string) error {
	if name == "" {
		return nil
	}
	ts, err := s.store.Notify().Targets(ctx, owner)
	if err != nil {
		return err
	}
	for _, t := range ts {
		if t.ID != self && t.Name == name {
			return domain.Invalid("name", "duplicate", "another notification target has this name")
		}
	}
	return nil
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// Create adds a target of the actor (members and administrators; viewers
// own nothing). The quota is quota.max_ntf or the user's override.
func (s *Service) Create(ctx context.Context, a domain.Actor, in Input) (View, error) {
	if !isUser(a) || a.Role == domain.RoleViewer {
		return View{}, core.ErrForbidden
	}
	t := domain.NotifyTarget{UserID: a.UserID, Name: strings.TrimSpace(str(in.Name)),
		Service: domain.NotifyService(str(in.Service)), Preset: str(in.Preset)}
	if t.Service == domain.ServiceWebhook && t.Preset == "" {
		t.Preset = "generic"
	}
	p := target.Params{Param: strings.TrimSpace(str(in.Param)), Recipient: strings.TrimSpace(str(in.Recipient)), Secret: str(in.Secret)}
	if err := s.validate(ctx, t, p); err != nil {
		return View{}, err
	}
	if t.Service == domain.ServiceEmail { // --- fix-auth ---
		if err := s.checkRecipient(ctx, a, a.UserID, p.Param); err != nil {
			return View{}, err
		}
	}
	if err := s.unique(ctx, a.UserID, 0, t.Name); err != nil {
		return View{}, err
	}
	enc, err := target.Seal(s.worker.key, p)
	if err != nil {
		return View{}, err
	}
	u, err := s.store.Users().Get(ctx, a.UserID)
	if err != nil {
		return View{}, err
	}
	quota := s.settings.Settings().Int(config.KeyQuotaMaxNtf)
	if u.MaxNtf != nil {
		quota = *u.MaxNtf
	}
	created, err := s.store.Notify().CreateTarget(ctx, store.TargetCreate{UserID: a.UserID, Name: t.Name, Service: t.Service,
		Preset: t.Preset, ParamEnc: enc, MaxPerUser: quota, Now: s.now()})
	if err != nil {
		return View{}, err
	}
	s.log.Info("notification target created", "target", created.ID, "service", string(created.Service), "by", a.UserID)
	return s.view(created), nil
}

// Update changes a target (merge; the service is immutable).
func (s *Service) Update(ctx context.Context, a domain.Actor, id int64, in Input) (View, error) {
	t, err := s.changeable(ctx, a, id)
	if err != nil {
		return View{}, err
	}
	if in.Service != nil && *in.Service != string(t.Service) {
		return View{}, domain.Invalid("service", "immutable", "the method of a target cannot be changed")
	}
	if t.Service == domain.ServiceLINENotify {
		return View{}, domain.Invalid("service", "discontinued", "LINE Notify has been discontinued; add a new target")
	}
	p, err := target.Open(s.worker.key, t.ParamEnc)
	if err != nil {
		if in.Param == nil {
			return View{}, domain.Invalid("param", "required", "the stored settings cannot be read; enter the parameter again")
		}
		p = target.Params{}
	}
	if in.Name != nil {
		t.Name = strings.TrimSpace(*in.Name)
	}
	if in.Preset != nil {
		t.Preset = *in.Preset
	}
	if in.Param != nil {
		p.Param = strings.TrimSpace(*in.Param)
	}
	if in.Recipient != nil {
		p.Recipient = strings.TrimSpace(*in.Recipient)
	}
	if in.Secret != nil {
		p.Secret = *in.Secret
	}
	if t.Preset != "generic" {
		p.Secret = "" // only generic webhooks are signed
	}
	if err := s.validate(ctx, t, p); err != nil {
		return View{}, err
	}
	if t.Service == domain.ServiceEmail && in.Param != nil { // --- fix-auth ---
		if err := s.checkRecipient(ctx, a, t.UserID, p.Param); err != nil {
			return View{}, err
		}
	}
	if err := s.unique(ctx, t.UserID, t.ID, t.Name); err != nil {
		return View{}, err
	}
	enc, err := target.Seal(s.worker.key, p)
	if err != nil {
		return View{}, err
	}
	updated, err := s.store.Notify().UpdateTarget(ctx, t.ID, store.TargetPatch{Name: &t.Name, Preset: &t.Preset, ParamEnc: enc})
	if err != nil {
		return View{}, err
	}
	return s.view(updated), nil
}

// Delete removes a target with its delivery log; monitors that used it
// are left without a target.
func (s *Service) Delete(ctx context.Context, a domain.Actor, id int64) error {
	t, err := s.changeable(ctx, a, id)
	if err != nil {
		return err
	}
	if err := s.store.Notify().DeleteTarget(ctx, t.ID); err != nil {
		return err
	}
	s.log.Info("notification target deleted", "target", t.ID, "by", a.UserID)
	return nil
}

// Test delivers the fixed test message now (in the owner's language) and
// records the attempt in the delivery log. It shares the per-target cap
// of one dispatch every ten seconds (*auth.ThrottledError).
func (s *Service) Test(ctx context.Context, a domain.Actor, id int64) (Result, error) {
	t, err := s.changeable(ctx, a, id)
	if err != nil {
		return Result{}, err
	}
	now := s.clock.Now()
	if d := s.worker.reserve(t.ID, now); d > 0 {
		return Result{}, &auth.ThrottledError{RetryAfter: d}
	}
	locale := s.settings.Settings().String(config.KeyInstanceDefaultLocale)
	if u, err := s.store.Users().Get(ctx, t.UserID); err == nil && u.Locale != "" {
		locale = u.Locale
	}
	ev := notify.TestEvent(now.UTC().Truncate(time.Millisecond), locale)
	status, derr := s.worker.deliver(ctx, t, ev)
	res := Result{OK: derr == nil && status >= 200 && status < 300, Status: status}
	item := domain.OutboxItem{TargetID: t.ID, Kind: "test", Attempts: 1, Created: ev.Time, NextTry: ev.Time}
	payload, _ := json.Marshal(ev)
	item.Payload = string(payload)
	switch {
	case res.OK:
		at := s.now()
		item.State, item.SentAt = domain.OutboxSent, &at
	case derr != nil:
		item.State, res.Detail = domain.OutboxFailed, derr.Error()
	default:
		item.State, res.Detail = domain.OutboxFailed, notify.StatusText(status)
	}
	item.LastError = res.Detail
	if _, err := s.store.Notify().Enqueue(ctx, item); err != nil {
		s.log.Warn("test notification not logged", "target", t.ID, "err", err)
	}
	return res, nil
}

// Log returns the newest delivery-log entries of a target.
func (s *Service) Log(ctx context.Context, a domain.Actor, id int64) ([]domain.OutboxItem, error) {
	t, err := s.owned(ctx, a, id)
	if err != nil {
		return nil, err
	}
	return s.store.Notify().Log(ctx, t.ID, LogSize)
}
