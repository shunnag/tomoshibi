// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
)

// Clock supplies the current time (core.Clock satisfies it).
type Clock interface {
	Now() time.Time
}

// SettingsSource returns the current runtime settings.
type SettingsSource interface {
	Settings() config.Snapshot
}

// Errors of the account and session operations.
var (
	// ErrInvalidCredentials is the one answer to every failed login,
	// whatever the reason (S-05).
	ErrInvalidCredentials = errors.New("auth: invalid e-mail address or password")
	// ErrNoSession: the token names no live session.
	ErrNoSession = errors.New("auth: no valid session")
	// ErrSetupDone: the instance already has an administrator.
	ErrSetupDone = errors.New("auth: setup already done")
	// ErrBadSetupCode: the setup code is wrong (or none was issued).
	ErrBadSetupCode = errors.New("auth: wrong setup code")
)

// ThrottledError asks the caller to wait before the next attempt.
type ThrottledError struct {
	RetryAfter time.Duration
}

func (e *ThrottledError) Error() string {
	return fmt.Sprintf("auth: too many attempts; retry after %v", e.RetryAfter)
}

// Options configure New.
type Options struct {
	// Params are the cost parameters of new password hashes (zero value:
	// DefaultParams). Tests use cheap parameters.
	Params Params
	// HashConcurrency bounds simultaneous password hashes (each needs
	// Params.MemoryKiB of memory); 0 means 4.
	HashConcurrency int
	// SetupDone is called once after the instance owner was created.
	SetupDone func()
	Log       *slog.Logger
}

// Service implements logins, sessions and the first-run setup over a store
// (DESIGN 11.2).
type Service struct {
	store    store.Store
	settings SettingsSource
	clock    Clock
	params   Params
	sem      chan struct{}
	log      *slog.Logger
	onSetup  func()

	// The source throttles key on the client's prefix (sourcePrefix: the
	// /64 of an IPv6 address, the full IPv4 address).
	accounts *Throttle // per (e-mail address, source prefix); "acct:" keys: per account (ConfirmPassword)
	sources  *Throttle // per source prefix
	setups   *Throttle // setup-code attempts per source prefix
	mails    *Throttle // sign-up and reset requests per source prefix and address (account.go)
	// --- last-auth: account-wide login throttle ---
	// failed counts the failed logins of each existing account from every
	// client, by id; failedNames those of addresses without an account, by
	// address, in a table of their own, so that a flood of made-up
	// addresses cannot push a real account's count out. Past
	// accountFreeFailures failures not yet forgotten, a client that has
	// not started a session of the account before waits (knownClient);
	// the owner's networks are never delayed by someone else's failures.
	failed      *Throttle
	failedNames *Throttle
	known       knownClients
	// Kiosk-link exchanges (kiosk.go): per link and per source prefix.
	// kioskMu serialises the checks, the new session and the counts, so
	// that exchanges sent at once cannot all pass the checks.
	kioskLinks   *rate
	kioskSources *rate
	kioskMu      sync.Mutex
	// --- end last-auth ---

	dummyOnce sync.Once
	dummy     string

	setupMu   sync.Mutex
	setupHash atomic.Pointer[[]byte]
	setupDone atomic.Bool
}

// New returns the service.
func New(st store.Store, settings SettingsSource, clock Clock, o Options) *Service {
	if o.Params == (Params{}) {
		o.Params = DefaultParams
	}
	if o.HashConcurrency <= 0 {
		o.HashConcurrency = 4
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	return &Service{
		store: st, settings: settings, clock: clock, params: o.Params,
		sem: make(chan struct{}, o.HashConcurrency), log: o.Log, onSetup: o.SetupDone,
		accounts: NewThrottle(clock, 5),
		sources:  NewThrottle(clock, 20),
		setups:   NewThrottle(clock, 5),
		mails:    NewThrottle(clock, 5),
		// --- last-auth ---
		failed:       newAccountThrottle(clock, math.MaxInt),
		failedNames:  newAccountThrottle(clock, 10000),
		kioskLinks:   newRate(clock, MaxKioskSessionsPerLink, time.Hour),
		kioskSources: newRate(clock, kioskExchangesPerSource, time.Hour),
		// --- end last-auth ---
	}
}

// --- last-auth ---

// accountFreeFailures is the number of failed logins of one account, from
// any client and not yet forgotten, after which clients that have not
// started a session of the account before wait: 1 s, 2 s, 4 s ... up to
// accountMaxWait per attempt. The count fades by one failure per
// accountMaxWait, also while failures go on (an attacker who keeps the
// longest wait armed gets no more guesses than the wait lets through), and
// never grows beyond what the longest wait needs, so it falls below
// accountFreeFailures within minutes of the last failure.
const accountFreeFailures = 100

// accountMaxWait is the longest account-wide wait, far below the 15 minutes
// of one client: whoever re-arms the wait with a guess after each one keeps
// the owner of a new network out for at most this long at a time.
const accountMaxWait = time.Minute

// newAccountThrottle returns an account-wide throttle (accountFreeFailures,
// accountMaxWait) with at most limit keys. The throttles of accounts
// (keyed by id, bounded by the accounts themselves: no limit of their own)
// and of addresses without an account use the same numbers, so that both
// are answered alike (S-05).
func newAccountThrottle(clock Clock, limit int) *Throttle {
	t := NewThrottle(clock, accountFreeFailures)
	t.max, t.limit = accountMaxWait, limit
	t.leak = accountMaxWait
	t.ceiling = accountFreeFailures + 1
	for t.base<<(t.ceiling-accountFreeFailures-1) < t.max {
		t.ceiling++
	}
	return t
}

// accountCounter returns the account-wide throttle and key of a login of
// email (u is the account, zero when there is none).
func (s *Service) accountCounter(u domain.User, lower string) (*Throttle, string) {
	if u.ID != 0 {
		return s.failed, "user:" + strconv.FormatInt(u.ID, 10)
	}
	return s.failedNames, "name:" + lower
}

// loginGate refuses a login while the account-wide count holds and the
// client prefix is not known to the account (*ThrottledError).
func (s *Service) loginGate(ctx context.Context, counter *Throttle, key string, userID int64, prefix string) error {
	wait := counter.Wait(key)
	if wait <= 0 {
		return nil
	}
	known, err := s.knownClient(ctx, userID, prefix)
	if err != nil {
		return err
	}
	if !known {
		return &ThrottledError{RetryAfter: wait}
	}
	return nil
}

// knownClient reports whether the client prefix started a session of the
// account before: remembered in memory (knownClients), or the address of
// one of the account's live sessions. An address without an account
// (userID 0) takes the same path and is never known (S-05).
func (s *Service) knownClient(ctx context.Context, userID int64, prefix string) (bool, error) {
	now := s.clock.Now()
	if s.known.knows(userID, prefix, now) {
		return true, nil
	}
	list, err := s.store.Sessions().ListByUser(ctx, userID)
	if err != nil {
		return false, err
	}
	for _, x := range list {
		if x.Kind == domain.SessionFull && now.Before(x.Expires) && x.IP != "" && sourcePrefix(x.IP) == prefix {
			return true, nil
		}
	}
	return false, nil
}

// clientKey is the key of the logins of the address lower (lower case) from
// the client prefix in the throttle accounts.
func clientKey(lower, prefix string) string { return "acct-ip:" + lower + "\x00" + prefix }

// mailboxProven records that whoever holds a link mailed to (or handed over
// for) the account u, and redeemed it, came from source: a reset, an
// activation and an accepted invitation prove the mailbox. The client
// prefix is known to the account from now on, and the account-wide count
// and the count of that client for the account are forgotten, so that the
// owner kept out by someone else's guesses gets in this way.
func (s *Service) mailboxProven(u domain.User, source string) {
	prefix := sourcePrefix(source)
	s.known.remember(u.ID, prefix, s.clock.Now())
	counter, key := s.accountCounter(u, "")
	counter.Reset(key)
	s.accounts.Reset(clientKey(strings.ToLower(u.Email), prefix))
}

// --- end last-auth ---

// acquire takes a hashing slot, or fails when ctx ends first.
func (s *Service) acquire(ctx context.Context) error {
	select {
	case s.sem <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Service) release() { <-s.sem }

// hash returns the PHC string of password, bounded by the hashing slots.
func (s *Service) hash(ctx context.Context, password string) (string, error) {
	if err := s.acquire(ctx); err != nil {
		return "", err
	}
	defer s.release()
	return HashPassword(password, s.params), nil
}

// verify checks password against phc; an empty or unreadable hash is
// verified against a dummy hash so that the time taken does not reveal it.
func (s *Service) verify(ctx context.Context, phc, password string) (bool, error) {
	if err := s.acquire(ctx); err != nil {
		return false, err
	}
	defer s.release()
	return s.verifyHeld(phc, password), nil
}

// verifyHeld is verify for a caller that holds a hashing slot.
func (s *Service) verifyHeld(phc, password string) bool {
	if phc != "" {
		ok, err := VerifyPassword(phc, password)
		if err == nil {
			return ok
		}
		s.log.Warn("unreadable password hash in the database", "err", err)
	}
	s.dummyOnce.Do(func() { s.dummy = HashPassword("tomoshibi dummy password", s.params) })
	_, _ = VerifyPassword(s.dummy, password)
	return false
}

// HashPassword hashes password with the service's parameters (for
// administrator-created accounts).
func (s *Service) HashPassword(ctx context.Context, password string) (string, error) {
	return s.hash(ctx, password)
}

// throttled returns a *ThrottledError when any key must still wait.
func throttled(pairs ...any) error {
	var wait time.Duration
	for i := 0; i+1 < len(pairs); i += 2 {
		th, key := pairs[i].(*Throttle), pairs[i+1].(string)
		wait = max(wait, th.Wait(key))
	}
	if wait > 0 {
		return &ThrottledError{RetryAfter: wait}
	}
	return nil
}

// failedLoginReport is the number of failed logins of one account (from
// any client, forgotten an hour after the last) at which, and at every
// multiple of which, a warning is logged.
const failedLoginReport = 50

// Login checks an e-mail address and password. Every failure, including an
// unknown address and an account that is not active, is
// ErrInvalidCredentials and takes the time of one password verification
// (S-05). Repeated failures are throttled per (account, source prefix) and
// per source prefix (*ThrottledError), the prefix being the /64 of an IPv6
// address. Past accountFreeFailures failures of the account from any
// client, a client that has not started a session of the account before
// waits as well; the owner's own networks are never delayed by someone
// else's failures, so a third party who knows an address cannot lock its
// owner out.
func (s *Service) Login(ctx context.Context, email, password, source string) (domain.User, error) {
	email = strings.TrimSpace(email)
	lower := strings.ToLower(email)
	prefix := sourcePrefix(source) // --- last-auth ---
	acct, src := clientKey(lower, prefix), "ip:"+prefix
	if err := throttled(s.accounts, acct, s.sources, src); err != nil {
		return domain.User{}, err
	}
	if len(password) > MaxPasswordBytes || len(email) > maxEmail {
		s.accounts.Fail(acct)
		s.sources.Fail(src)
		return domain.User{}, ErrInvalidCredentials
	}
	u, err := s.store.Users().ByEmail(ctx, email)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return domain.User{}, err
	}
	// --- last-auth: account-wide throttle, before the verification ---
	// The throttles are checked again, and the failure counted, while a
	// hashing slot is held: attempts sent at once cannot all pass the
	// checks before the first failures are counted (at most the slots
	// overshoot a limit).
	counter, key := s.accountCounter(u, lower)
	if err := s.loginGate(ctx, counter, key, u.ID, prefix); err != nil {
		return domain.User{}, err
	}
	if err := s.acquire(ctx); err != nil {
		return domain.User{}, err
	}
	gerr := throttled(s.accounts, acct, s.sources, src)
	if gerr == nil {
		gerr = s.loginGate(ctx, counter, key, u.ID, prefix)
	}
	if gerr != nil {
		s.release()
		return domain.User{}, gerr
	}
	ok := s.verifyHeld(u.PasswordHash, password)
	// --- end last-auth ---
	if err != nil || !ok || u.State != domain.UserActive {
		defer s.release() // --- last-auth ---
		s.accounts.Fail(acct)
		s.sources.Fail(src)
		if n := counter.Fail(key); u.ID != 0 && n%failedLoginReport == 0 {
			msg := "many failed logins for one account; logins from its known networks are not delayed"
			if n >= accountFreeFailures {
				msg = "many failed logins for one account; clients that have not logged in to it before now wait"
			}
			s.log.Warn(msg, "user", u.ID, "failures", n)
		}
		return domain.User{}, ErrInvalidCredentials
	}
	s.accounts.Reset(acct)
	s.release() // --- last-auth ---
	now := s.clock.Now()
	s.known.remember(u.ID, prefix, now) // --- last-auth ---
	if u2, err := s.store.Users().Update(ctx, u.ID, store.UserPatch{LastLogin: &now}); err == nil {
		u = u2
	}
	return u, nil
}

// Session tokens: 256-bit random values, sent as base64url (43 characters)
// and stored as their SHA-256 (DESIGN 11.2).
const (
	sessionTokenBytes = 32
	sessionTokenLen   = 43
	// touchEvery limits session writes: last_seen moves at most this often.
	touchEvery = time.Minute
	maxUALen   = 256
)

// HashToken returns the stored form of a secret token.
func HashToken(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

func randomToken(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b) // crypto/rand.Read never fails (Go 1.24+)
	return base64.RawURLEncoding.EncodeToString(b)
}

// lifetimes returns the idle and absolute session lifetimes.
func (s *Service) lifetimes() (idle, abs time.Duration) {
	st := s.settings.Settings()
	return time.Duration(st.Int(config.KeyAuthSessionIdleH)) * time.Hour,
		time.Duration(st.Int(config.KeyAuthSessionMaxH)) * time.Hour
}

// expiry is the end of a session last seen at seen: the idle limit, but
// never after the absolute limit.
func expiry(created, seen time.Time, idle, abs time.Duration) time.Time {
	e := seen.Add(idle)
	if hard := created.Add(abs); hard.Before(e) {
		return hard
	}
	return e
}

// StartSession creates a full session for the user and returns its token
// (rotation at login: callers end the previous session of the browser).
func (s *Service) StartSession(ctx context.Context, userID int64, source, userAgent string) (string, domain.Session, error) {
	now := s.clock.Now().UTC().Truncate(time.Millisecond)
	idle, abs := s.lifetimes()
	if len(userAgent) > maxUALen {
		userAgent = strings.ToValidUTF8(userAgent[:maxUALen], "")
	}
	token := randomToken(sessionTokenBytes)
	sess := domain.Session{IDHash: HashToken(token), UserID: userID, Kind: domain.SessionFull,
		Created: now, LastSeen: now, Expires: expiry(now, now, idle, abs), IP: source, UA: userAgent}
	if err := s.store.Sessions().Create(ctx, sess); err != nil {
		return "", domain.Session{}, err
	}
	s.known.remember(userID, sourcePrefix(source), now) // --- last-auth ---
	return token, sess, nil
}

// Resolve returns the live session of token and, for full sessions, its
// active user. Expired sessions and sessions of accounts that are no longer
// active are removed. It slides the idle expiry at most once a minute.
func (s *Service) Resolve(ctx context.Context, token string) (domain.Session, domain.User, error) {
	if len(token) != sessionTokenLen {
		return domain.Session{}, domain.User{}, ErrNoSession
	}
	h := HashToken(token)
	sess, err := s.store.Sessions().Get(ctx, h)
	if errors.Is(err, store.ErrNotFound) {
		return domain.Session{}, domain.User{}, ErrNoSession
	}
	if err != nil {
		return domain.Session{}, domain.User{}, err
	}
	now := s.clock.Now()
	idle, abs := s.lifetimes()
	if !now.Before(sess.Expires) || !now.Before(sess.Created.Add(abs)) {
		_ = s.store.Sessions().Delete(ctx, h)
		return domain.Session{}, domain.User{}, ErrNoSession
	}
	if sess.Kind == domain.SessionKioskLink {
		// A revoked or expired kiosk link ends its sessions (DESIGN 11.5).
		live, err := s.kioskLinkLive(ctx, sess, now)
		if err != nil {
			return domain.Session{}, domain.User{}, err
		}
		if !live {
			_ = s.store.Sessions().Delete(ctx, h)
			return domain.Session{}, domain.User{}, ErrNoSession
		}
	}
	var u domain.User
	if sess.Kind == domain.SessionFull {
		u, err = s.store.Users().Get(ctx, sess.UserID)
		if errors.Is(err, store.ErrNotFound) || err == nil && u.State != domain.UserActive {
			_ = s.store.Sessions().Delete(ctx, h)
			return domain.Session{}, domain.User{}, ErrNoSession
		}
		if err != nil {
			return domain.Session{}, domain.User{}, err
		}
	}
	if now.Sub(sess.LastSeen) >= touchEvery {
		seen := now.UTC().Truncate(time.Millisecond)
		exp := expiry(sess.Created, seen, idle, abs)
		if err := s.store.Sessions().Touch(ctx, h, seen, exp); err == nil {
			sess.LastSeen, sess.Expires = seen, exp
		}
	}
	return sess, u, nil
}

// AbsoluteExpiry is the latest instant the session can live (the cookie
// expiry; the idle limit is enforced by Resolve).
func (s *Service) AbsoluteExpiry(sess domain.Session) time.Time {
	_, abs := s.lifetimes()
	return sess.Created.Add(abs)
}

// Now returns the service clock's time.
func (s *Service) Now() time.Time { return s.clock.Now() }

// EndSession deletes the session of token; an unknown token is not an
// error.
func (s *Service) EndSession(ctx context.Context, token string) error {
	if len(token) != sessionTokenLen {
		return nil
	}
	return s.store.Sessions().Delete(ctx, HashToken(token))
}

// SetupNeeded reports whether the instance still lacks an active
// administrator (first run). An administrator made with
// "tomoshibi user create --admin" completes the setup as well.
func (s *Service) SetupNeeded(ctx context.Context) (bool, error) {
	if s.setupDone.Load() {
		return false, nil
	}
	users, _, err := s.store.Users().List(ctx, store.UserQuery{})
	if err != nil {
		return false, err
	}
	for _, u := range users {
		if u.Role == domain.RoleAdmin && u.State == domain.UserActive {
			s.setupDone.Store(true)
			return false, nil
		}
	}
	return true, nil
}

// Setup codes are 20 characters of Crockford's base32 (100 bits), shown in
// groups of four; reading ignores case, separators and the look-alikes
// I, L (1) and O (0).
const (
	setupAlphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
	setupCodeLen  = 20
)

// NewSetupCode returns a fresh one-time setup code.
func NewSetupCode() string {
	b := make([]byte, setupCodeLen)
	_, _ = rand.Read(b)
	var sb strings.Builder
	for i, c := range b {
		if i > 0 && i%4 == 0 {
			sb.WriteByte('-')
		}
		sb.WriteByte(setupAlphabet[int(c)%len(setupAlphabet)])
	}
	return sb.String()
}

// NormalizeSetupCode returns the canonical form of a typed code, or "" when
// it cannot be one.
func NormalizeSetupCode(s string) string {
	var sb strings.Builder
	for _, r := range strings.ToUpper(s) {
		switch r {
		case '-', ' ', '\t':
			continue
		case 'I', 'L':
			r = '1'
		case 'O':
			r = '0'
		}
		if !strings.ContainsRune(setupAlphabet, r) {
			return ""
		}
		sb.WriteRune(r)
	}
	if sb.Len() != setupCodeLen {
		return ""
	}
	return sb.String()
}

// ArmSetup makes code the valid setup code of this process (the server
// prints it at start, DESIGN 11.2). It reports false for a malformed code.
func (s *Service) ArmSetup(code string) bool {
	n := NormalizeSetupCode(code)
	if n == "" {
		return false
	}
	h := HashToken("setup:" + n)
	s.setupHash.Store(&h)
	return true
}

// SetupInput is the body of POST /setup.
type SetupInput struct {
	Code, Email, Password, Name, Timezone, MapTiles string
}

const (
	maxEmail    = 254
	maxUserName = 32
)

// ValidEmail is the minimal syntax check of an e-mail address.
func ValidEmail(e string) bool {
	local, domainPart, ok := strings.Cut(e, "@")
	return ok && local != "" && domainPart != "" && !strings.Contains(domainPart, "@") && len(e) <= maxEmail &&
		strings.IndexFunc(e, func(r rune) bool { return r <= ' ' || r == 0x7f }) < 0
}

// PasswordProblem returns the field error for a policy violation.
func PasswordProblem(field string, err error) domain.FieldError {
	code := "invalid"
	switch {
	case errors.Is(err, ErrPasswordTooShort):
		code = "too_short"
	case errors.Is(err, ErrPasswordTooLong):
		code = "too_long"
	case errors.Is(err, ErrPasswordIsEmail):
		code = "equals_email"
	case errors.Is(err, ErrPasswordCommon):
		code = "too_common"
	}
	return domain.FieldError{Field: field, Code: code, Message: err.Error()}
}

// CompleteSetup creates the instance owner (an active administrator) with
// the one-time setup code and stores the chosen time zone and map tile
// source. The input is validated before the code is checked, so a typing
// mistake never uses up the code; wrong codes are throttled per source.
func (s *Service) CompleteSetup(ctx context.Context, in SetupInput, source string) (domain.User, error) {
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	needed, err := s.SetupNeeded(ctx)
	if err != nil {
		return domain.User{}, err
	}
	if !needed {
		return domain.User{}, ErrSetupDone
	}
	st := s.settings.Settings()
	in.Email = strings.TrimSpace(in.Email)
	in.Name = strings.TrimSpace(in.Name)
	var bad []domain.FieldError
	if !ValidEmail(in.Email) {
		bad = append(bad, domain.FieldError{Field: "email", Code: "invalid", Message: "not an e-mail address"})
	}
	if err := CheckPassword(in.Password, in.Email, int(st.Int(config.KeyAuthPasswordMin))); err != nil {
		bad = append(bad, PasswordProblem("password", err))
	}
	if !utf8.ValidString(in.Name) || utf8.RuneCountInString(in.Name) > maxUserName {
		bad = append(bad, domain.FieldError{Field: "name", Code: "too_long", Message: "at most 32 characters"})
	}
	if in.Timezone != "" {
		if _, err := time.LoadLocation(in.Timezone); err != nil || in.Timezone == "Local" {
			bad = append(bad, domain.FieldError{Field: "timezone", Code: "invalid", Message: "unknown IANA time zone"})
		}
	}
	if in.MapTiles != "" && in.MapTiles != "osm" && in.MapTiles != "none" {
		bad = append(bad, domain.FieldError{Field: "mapTiles", Code: "invalid", Message: "osm or none"})
	}
	if len(bad) > 0 {
		return domain.User{}, &domain.InvalidError{Fields: bad}
	}
	key := "setup:" + sourcePrefix(source) // --- last-auth ---
	if err := throttled(s.setups, key); err != nil {
		return domain.User{}, err
	}
	want := s.setupHash.Load()
	n := NormalizeSetupCode(in.Code)
	if want == nil || n == "" || subtle.ConstantTimeCompare(HashToken("setup:"+n), *want) != 1 {
		s.setups.Fail(key)
		return domain.User{}, ErrBadSetupCode
	}
	s.setups.Reset(key)
	hash, err := s.hash(ctx, in.Password)
	if err != nil {
		return domain.User{}, err
	}
	now := s.clock.Now().UTC().Truncate(time.Millisecond)
	settings := map[string]string{}
	if in.Timezone != "" {
		settings[config.KeyInstanceTimezone] = in.Timezone
	}
	if in.MapTiles != "" {
		settings[config.KeyMapTiles] = in.MapTiles
	}
	for k, v := range settings {
		if _, err := config.Normalize(k, v); err != nil {
			return domain.User{}, err
		}
		b, _ := json.Marshal(v)
		if err := s.store.Settings().Set(ctx, k, string(b), 0, now); err != nil {
			return domain.User{}, err
		}
	}
	u, err := s.store.Users().Create(ctx, store.UserCreate{
		Email: in.Email, Name: in.Name, PasswordHash: hash, Role: domain.RoleAdmin, State: domain.UserActive,
		Locale: st.String(config.KeyInstanceDefaultLocale), Now: now,
	})
	if err != nil {
		return domain.User{}, err
	}
	s.setupDone.Store(true)
	s.setupHash.Store(nil)
	if s.onSetup != nil {
		s.onSetup()
	}
	s.log.Info("first-run setup completed; the instance owner was created", "user", u.ID)
	return u, nil
}
