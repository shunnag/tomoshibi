// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
)

// Account flows of DESIGN 11.2 and SPEC 2.1: sign-up with activation,
// password reset, invitations, the own profile, password, user key and
// sessions. Links carry a single-use token; only its SHA-256 is stored.

// Lifetimes of single-use links.
const (
	// LinkTTL is the lifetime of activation and reset links (SPEC 5.1).
	LinkTTL = 24 * time.Hour
	// InviteTTL is the lifetime of an invitation link.
	InviteTTL = 7 * 24 * time.Hour
)

// Errors of the account flows.
var (
	// ErrLinkInvalid: the token is unknown, used or expired.
	ErrLinkInvalid = errors.New("auth: the link is not valid or has expired")
	// ErrWrongPassword: the current password given to confirm a change is
	// wrong.
	ErrWrongPassword = errors.New("auth: the current password is wrong")
	// ErrEmailTaken: an account with the address exists.
	ErrEmailTaken = errors.New("auth: the e-mail address is already registered")
)

// Issued is a single-use link token and its expiry.
type Issued struct {
	Token   string
	Expires time.Time
}

// newLinkToken returns 64 lower-case hex characters (256 random bits, SPEC
// 2.1 activation token format).
func newLinkToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b) // crypto/rand.Read never fails (Go 1.24+)
	return hex.EncodeToString(b)
}

// validLinkToken reports whether s has the shape of a link token.
func validLinkToken(s string) bool {
	if len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

func (s *Service) now() time.Time { return s.clock.Now().UTC().Truncate(time.Millisecond) }

// issue stores a new token of kind.
func (s *Service) issue(ctx context.Context, kind domain.TokenKind, userID int64, payload string, ttl time.Duration) (Issued, error) {
	tok := newLinkToken()
	exp := s.now().Add(ttl)
	if err := s.store.Users().CreateToken(ctx, domain.UserToken{TokenHash: HashToken(tok), Kind: kind, UserID: userID,
		Payload: payload, Expires: exp}); err != nil {
		return Issued{}, err
	}
	return Issued{Token: tok, Expires: exp}, nil
}

// peek returns the unused token without using it.
func (s *Service) peek(ctx context.Context, token string, kind domain.TokenKind) (domain.UserToken, error) {
	if !validLinkToken(token) {
		return domain.UserToken{}, ErrLinkInvalid
	}
	t, err := s.store.Users().PeekToken(ctx, HashToken(token), kind, s.clock.Now())
	if errors.Is(err, store.ErrNotFound) {
		return t, ErrLinkInvalid
	}
	return t, err
}

// consume uses the token once.
func (s *Service) consume(ctx context.Context, token string, kind domain.TokenKind) (domain.UserToken, error) {
	if !validLinkToken(token) {
		return domain.UserToken{}, ErrLinkInvalid
	}
	t, err := s.store.Users().ConsumeToken(ctx, HashToken(token), kind, s.clock.Now())
	if errors.Is(err, store.ErrNotFound) {
		return t, ErrLinkInvalid
	}
	return t, err
}

// mailThrottled limits sign-up requests per source prefix (the /64 of an
// IPv6 address) and per address; every request counts.
func (s *Service) mailThrottled(source, email string) error {
	src, acct := "mail-ip:"+sourcePrefix(source), "mail-acct:"+strings.ToLower(email) // --- last-auth ---
	if err := throttled(s.mails, src, s.mails, acct); err != nil {
		return err
	}
	s.mails.Fail(src)
	s.mails.Fail(acct)
	return nil
}

// ValidatePassword applies the password policy to a new password (member
// "password").
func (s *Service) ValidatePassword(password, email string) error {
	min := int(s.settings.Settings().Int(config.KeyAuthPasswordMin))
	if err := CheckPassword(password, email, min); err != nil {
		return &domain.InvalidError{Fields: []domain.FieldError{PasswordProblem("password", err)}}
	}
	return nil
}

// ValidName checks a display name (at most 32 characters, SPEC 2.1).
func ValidName(name string) bool {
	return utf8.ValidString(name) && utf8.RuneCountInString(name) <= maxUserName &&
		strings.IndexFunc(name, func(r rune) bool { return r < ' ' || r == 0x7f }) < 0
}

func nameProblem() error {
	return domain.Invalid("name", "too_long", "at most 32 characters without control characters")
}

func emailProblem() error {
	return domain.Invalid("email", "invalid", "not an e-mail address")
}

// Signup creates a pending account with an activation link (auth.signup
// = open). The request carries no password: whoever opens the mailed link
// chooses it at activation (Activate), so a person who asks for a sign-up
// with someone else's address gains nothing. For an address whose account
// is still pending a new activation link is made, so that the owner of the
// address can sign up after someone else asked for it. A registered
// address gives an empty Issued and no error, so that the caller answers
// identically (S-05). The caller checks the sign-up mode and that e-mail
// can be sent.
func (s *Service) Signup(ctx context.Context, email, locale, source string) (Issued, error) {
	email = strings.TrimSpace(email)
	if !ValidEmail(email) {
		return Issued{}, emailProblem()
	}
	if err := s.mailThrottled(source, email); err != nil {
		return Issued{}, err
	}
	if u, err := s.store.Users().ByEmail(ctx, email); err == nil {
		if u.State == domain.UserPending {
			return s.issue(ctx, domain.TokenActivation, u.ID, "", LinkTTL)
		}
		return Issued{}, nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return Issued{}, err
	}
	if locale != "en" {
		locale = "ja"
	}
	u, err := s.store.Users().Create(ctx, store.UserCreate{Email: email, Role: domain.RoleMember,
		State: domain.UserPending, Locale: locale, Now: s.now()})
	if errors.Is(err, store.ErrConflict) {
		return Issued{}, nil // registered meanwhile
	}
	if err != nil {
		return Issued{}, err
	}
	return s.issue(ctx, domain.TokenActivation, u.ID, "", LinkTTL)
}

// Activate uses an activation link: the pending account becomes active
// with the password chosen now (a password stored with the pending
// account, as earlier versions did, is replaced). The password is checked
// before the link is used; the account's other activation links end.
// source is the client address of the request.
func (s *Service) Activate(ctx context.Context, token, password, source string) (domain.User, error) {
	token = strings.TrimSpace(token)
	t, err := s.peek(ctx, token, domain.TokenActivation)
	if err != nil {
		return domain.User{}, err
	}
	u, err := s.store.Users().Get(ctx, t.UserID)
	if errors.Is(err, store.ErrNotFound) {
		return domain.User{}, ErrLinkInvalid
	}
	if err != nil {
		return domain.User{}, err
	}
	if u.State != domain.UserPending {
		return domain.User{}, ErrLinkInvalid // activated or disabled meanwhile
	}
	if err := s.ValidatePassword(password, u.Email); err != nil {
		return domain.User{}, err
	}
	hash, err := s.hash(ctx, password)
	if err != nil {
		return domain.User{}, err
	}
	if _, err := s.consume(ctx, token, domain.TokenActivation); err != nil {
		return domain.User{}, err
	}
	active := domain.UserActive
	u, err = s.store.Users().Update(ctx, u.ID, store.UserPatch{State: &active, PasswordHash: &hash})
	if err != nil {
		return domain.User{}, err
	}
	if _, err := s.store.Users().DeleteTokens(ctx, u.ID, domain.TokenActivation); err != nil {
		return domain.User{}, err
	}
	s.mailboxProven(u, source) // --- last-auth ---
	return u, nil
}

// RequestReset makes a reset link for the active account of email. An
// unknown or inactive address gives an empty Issued and no error (S-05).
// Requests are limited per source prefix (the /64 of an IPv6 address):
// every request counts and too many are refused. Per address, at most one
// link is made per wait of the throttle (none for the first five, then 1 s,
// 2 s ... up to 15 minutes); a request within a wait gives an empty Issued
// and no error as well, so that whoever asks for links of an address over
// and over cannot keep its owner from asking, and the owner finds a fresh
// link in the mailbox at least every 15 minutes. Only links made count, so
// the waits end.
func (s *Service) RequestReset(ctx context.Context, email, source string) (Issued, domain.User, error) {
	email = strings.TrimSpace(email)
	if !ValidEmail(email) {
		return Issued{}, domain.User{}, emailProblem()
	}
	// --- last-auth ---
	src := "mail-ip:" + sourcePrefix(source)
	if err := throttled(s.mails, src); err != nil {
		return Issued{}, domain.User{}, err
	}
	s.mails.Fail(src)
	// --- end last-auth ---
	u, err := s.store.Users().ByEmail(ctx, email)
	if errors.Is(err, store.ErrNotFound) || err == nil && u.State != domain.UserActive {
		return Issued{}, domain.User{}, nil
	}
	if err != nil {
		return Issued{}, domain.User{}, err
	}
	// --- last-auth ---
	acct := "mail-reset:" + strings.ToLower(email)
	if s.mails.Wait(acct) > 0 {
		return Issued{}, domain.User{}, nil
	}
	s.mails.Fail(acct)
	// --- end last-auth ---
	is, err := s.issue(ctx, domain.TokenReset, u.ID, "", LinkTTL)
	return is, u, err
}

// ResetLink makes a reset link for a user (administrators hand it over
// when no e-mail can be sent).
func (s *Service) ResetLink(ctx context.Context, userID int64) (Issued, error) {
	if _, err := s.store.Users().Get(ctx, userID); err != nil {
		return Issued{}, err
	}
	return s.issue(ctx, domain.TokenReset, userID, "", LinkTTL)
}

// ResetPassword sets a new password with a reset link. The password is
// checked before the link is used, so that a rejected password does not
// use it up. A pending account becomes active; every session and every
// other reset link of the user ends. source is the client address of the
// request.
func (s *Service) ResetPassword(ctx context.Context, token, password, source string) (domain.User, error) {
	token = strings.TrimSpace(token)
	t, err := s.peek(ctx, token, domain.TokenReset)
	if err != nil {
		return domain.User{}, err
	}
	u, err := s.store.Users().Get(ctx, t.UserID)
	if errors.Is(err, store.ErrNotFound) {
		return domain.User{}, ErrLinkInvalid
	}
	if err != nil {
		return domain.User{}, err
	}
	if err := s.ValidatePassword(password, u.Email); err != nil {
		return domain.User{}, err
	}
	hash, err := s.hash(ctx, password)
	if err != nil {
		return domain.User{}, err
	}
	if _, err := s.consume(ctx, token, domain.TokenReset); err != nil {
		return domain.User{}, err
	}
	p := store.UserPatch{PasswordHash: &hash}
	if u.State == domain.UserPending {
		active := domain.UserActive
		p.State = &active
	}
	u, err = s.store.Users().Update(ctx, u.ID, p)
	if err != nil {
		return domain.User{}, err
	}
	// The user's other reset links end with this one.
	if _, err := s.store.Users().DeleteTokens(ctx, u.ID, domain.TokenReset); err != nil {
		return domain.User{}, err
	}
	if _, err := s.store.Sessions().DeleteByUser(ctx, u.ID, nil); err != nil {
		return domain.User{}, err
	}
	s.mailboxProven(u, source) // --- last-auth ---
	return u, nil
}

// invitePayload is the payload of an invitation token.
type invitePayload struct {
	Email string      `json:"email"`
	Role  domain.Role `json:"role"`
}

// CreateInvite makes an invitation link for email with role.
// ErrEmailTaken when the address is registered; an account that was
// signed up for and never activated does not count (AcceptInvite takes it
// over).
func (s *Service) CreateInvite(ctx context.Context, email string, role domain.Role) (Issued, error) {
	email = strings.TrimSpace(email)
	if !ValidEmail(email) {
		return Issued{}, emailProblem()
	}
	if role == "" {
		role = domain.RoleMember
	}
	if !ValidRole(role) {
		return Issued{}, domain.Invalid("role", "invalid", "admin, member or viewer")
	}
	if u, err := s.store.Users().ByEmail(ctx, email); err == nil && u.State != domain.UserPending { // --- last-auth ---
		return Issued{}, ErrEmailTaken
	} else if err != nil && !errors.Is(err, store.ErrNotFound) {
		return Issued{}, err
	}
	b, _ := json.Marshal(invitePayload{Email: email, Role: role})
	return s.issue(ctx, domain.TokenInvite, 0, string(b), InviteTTL)
}

// ValidRole reports whether r is a role.
func ValidRole(r domain.Role) bool {
	return r == domain.RoleAdmin || r == domain.RoleMember || r == domain.RoleViewer
}

// AcceptInvite creates the invited account (active) with the chosen
// password and name. The input is checked before the link is used. A
// pending account of the address (someone asked for a sign-up with it and
// it was never activated) is taken over: it becomes the invited account,
// with the invited role, and its activation and reset links end, so a
// stranger's sign-up cannot block an invitation. source is the client
// address of the request.
func (s *Service) AcceptInvite(ctx context.Context, token, password, name, locale, source string) (domain.User, error) {
	token = strings.TrimSpace(token)
	t, err := s.peek(ctx, token, domain.TokenInvite)
	if err != nil {
		return domain.User{}, err
	}
	var p invitePayload
	if err := json.Unmarshal([]byte(t.Payload), &p); err != nil || !ValidEmail(p.Email) || !ValidRole(p.Role) {
		return domain.User{}, ErrLinkInvalid
	}
	name = strings.TrimSpace(name)
	if !ValidName(name) {
		return domain.User{}, nameProblem()
	}
	if err := s.ValidatePassword(password, p.Email); err != nil {
		return domain.User{}, err
	}
	existing, err := s.store.Users().ByEmail(ctx, p.Email)
	switch {
	case err == nil && existing.State != domain.UserPending: // --- last-auth ---
		return domain.User{}, ErrEmailTaken
	case err != nil && !errors.Is(err, store.ErrNotFound):
		return domain.User{}, err
	}
	pending := err == nil
	hash, err := s.hash(ctx, password)
	if err != nil {
		return domain.User{}, err
	}
	if _, err := s.consume(ctx, token, domain.TokenInvite); err != nil {
		return domain.User{}, err
	}
	if locale != "en" {
		locale = "ja"
	}
	if pending { // --- last-auth ---
		u, err := s.takeOverPending(ctx, existing.ID, p.Role, name, hash, locale)
		if err == nil {
			s.mailboxProven(u, source)
		}
		if !errors.Is(err, store.ErrNotFound) {
			return u, err
		}
		// The pending account was deleted meanwhile: create the account.
	}
	u, err := s.store.Users().Create(ctx, store.UserCreate{Email: p.Email, Name: name, PasswordHash: hash, Role: p.Role,
		State: domain.UserActive, Locale: locale, Now: s.now()})
	if errors.Is(err, store.ErrConflict) {
		return domain.User{}, ErrEmailTaken
	}
	if err == nil {
		s.mailboxProven(u, source) // --- last-auth ---
	}
	return u, err
}

// --- last-auth ---

// ReapPending deletes the accounts that were signed up for and never
// activated once their activation links have expired (LinkTTL after the
// newest one; one created by an administrator's reset link lives as long
// as that link), and returns how many were deleted. Accounts that own
// anything are kept (store.Maintenance.ReapPendingUsers). The jobs call it
// every hour.
func (s *Service) ReapPending(ctx context.Context) (int64, error) {
	now := s.clock.Now()
	return s.store.Maintenance().ReapPendingUsers(ctx, now.Add(-LinkTTL), now)
}

// takeOverPending turns the pending account id into the invited account:
// active, with the invited role, name, password and locale; its
// activation and reset links end. An account that was activated
// meanwhile is ErrEmailTaken, one that was deleted store.ErrNotFound.
func (s *Service) takeOverPending(ctx context.Context, id int64, role domain.Role, name, hash, locale string) (domain.User, error) {
	u, err := s.store.Users().Get(ctx, id)
	if err != nil {
		return domain.User{}, err
	}
	if u.State != domain.UserPending {
		return domain.User{}, ErrEmailTaken
	}
	active := domain.UserActive
	u, err = s.store.Users().Update(ctx, id, store.UserPatch{Name: &name, PasswordHash: &hash, Role: &role,
		State: &active, Locale: &locale})
	if err != nil {
		return domain.User{}, err
	}
	for _, kind := range []domain.TokenKind{domain.TokenActivation, domain.TokenReset} {
		if _, err := s.store.Users().DeleteTokens(ctx, id, kind); err != nil {
			return domain.User{}, err
		}
	}
	return u, nil
}

// --- end last-auth ---

// ConfirmPassword checks the current password of u before a sensitive
// change; failures are throttled like logins (ErrWrongPassword).
func (s *Service) ConfirmPassword(ctx context.Context, u domain.User, password string) error {
	acct := "acct:" + strings.ToLower(u.Email)
	if err := throttled(s.accounts, acct); err != nil {
		return err
	}
	if len(password) > MaxPasswordBytes {
		s.accounts.Fail(acct)
		return ErrWrongPassword
	}
	ok, err := s.verify(ctx, u.PasswordHash, password)
	if err != nil {
		return err
	}
	if !ok {
		s.accounts.Fail(acct)
		return ErrWrongPassword
	}
	s.accounts.Reset(acct)
	return nil
}

// ChangePassword replaces the password of u after confirming the current
// one; the user's other sessions and every outstanding reset link end
// (keep is the hash of the session to keep, nil = none).
func (s *Service) ChangePassword(ctx context.Context, u domain.User, current, next string, keep []byte) error {
	if err := s.ValidatePassword(next, u.Email); err != nil {
		return err
	}
	if err := s.ConfirmPassword(ctx, u, current); err != nil {
		return err
	}
	hash, err := s.hash(ctx, next)
	if err != nil {
		return err
	}
	if _, err := s.store.Users().Update(ctx, u.ID, store.UserPatch{PasswordHash: &hash}); err != nil {
		return err
	}
	if _, err := s.store.Users().DeleteTokens(ctx, u.ID, domain.TokenReset); err != nil {
		return err
	}
	_, err = s.store.Sessions().DeleteByUser(ctx, u.ID, keep)
	return err
}

// UpdateProfile changes the display name and the UI language.
func (s *Service) UpdateProfile(ctx context.Context, userID int64, name, locale *string) (domain.User, error) {
	var p store.UserPatch
	if name != nil {
		n := strings.TrimSpace(*name)
		if !ValidName(n) {
			return domain.User{}, nameProblem()
		}
		p.Name = &n
	}
	if locale != nil {
		if *locale != "ja" && *locale != "en" {
			return domain.User{}, domain.Invalid("locale", "invalid", "ja or en")
		}
		p.Locale = locale
	}
	return s.store.Users().Update(ctx, userID, p)
}

// SessionID is the identifier of a session in listings: derived from the
// stored hash, so that it can neither be used as a cookie nor be traced
// back to one.
func SessionID(idHash []byte) string {
	h := sha256.Sum256(append([]byte("tomoshibi session id\x00"), idHash...))
	return hex.EncodeToString(h[:16])
}

// Sessions lists the user's live sessions, newest first.
func (s *Service) Sessions(ctx context.Context, userID int64) ([]domain.Session, error) {
	list, err := s.store.Sessions().ListByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now()
	out := list[:0]
	for _, x := range list {
		if now.Before(x.Expires) && x.Kind == domain.SessionFull {
			out = append(out, x)
		}
	}
	for i := 1; i < len(out); i++ { // newest first; lists are short
		for j := i; j > 0 && out[j].Created.After(out[j-1].Created); j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out, nil
}

// RevokeSession ends the user's session with the listed id; another user's
// session or an unknown id is store.ErrNotFound.
func (s *Service) RevokeSession(ctx context.Context, userID int64, id string) error {
	list, err := s.store.Sessions().ListByUser(ctx, userID)
	if err != nil {
		return err
	}
	for _, x := range list {
		if subtle.ConstantTimeCompare([]byte(SessionID(x.IDHash)), []byte(id)) == 1 {
			return s.store.Sessions().Delete(ctx, x.IDHash)
		}
	}
	return store.ErrNotFound
}

// RegenerateUserKey gives the user a new generated user key (18 lower-case
// hex, SPEC 1.2); devices that use the old key stop working.
func (s *Service) RegenerateUserKey(ctx context.Context, userID int64) (string, error) {
	for range 3 {
		b := make([]byte, 9)
		_, _ = rand.Read(b)
		key := hex.EncodeToString(b)
		_, err := s.store.Users().Update(ctx, userID, store.UserPatch{UserKey: &key})
		if errors.Is(err, store.ErrConflict) {
			continue // practically impossible: 72 random bits
		}
		if err != nil {
			return "", err
		}
		return key, nil
	}
	return "", errors.New("auth: no unique user key")
}
