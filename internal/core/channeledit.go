// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package core

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
)

// Channel management of the native API beyond the settings (M3): deletion,
// key regeneration, device keys and the deletion of all data. Owners and
// administrators only; other callers get ErrNotFound (channelsvc.go), an
// owner demoted to viewer gets ErrForbidden.

// Delete removes a channel the actor manages together with its data,
// device keys and monitors (SPEC 2.2). Boards and charts that reference it
// remain and show the "no channel" state.
func (s *ChannelService) Delete(ctx context.Context, a domain.Actor, ch int64) error {
	if _, err := s.writable(ctx, a, ch); err != nil {
		return err
	}
	err := s.store.Channels().Delete(ctx, ch)
	if errors.Is(err, store.ErrNotFound) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	s.log.Info("channel deleted", "channel", ch, "user", a.UserID)
	return nil
}

// RegenerateKey replaces the read ("read") or write ("write") key of a
// channel the actor manages with a new generated key; the old key stops
// working at once (SPEC 2.4). The log names the channel and which key,
// never a key.
func (s *ChannelService) RegenerateKey(ctx context.Context, a domain.Actor, ch int64, which string) (domain.Channel, error) {
	if which != "read" && which != "write" {
		return domain.Channel{}, domain.Invalid("which", "invalid", "read or write")
	}
	c, err := s.writable(ctx, a, ch)
	if err != nil {
		return domain.Channel{}, err
	}
	key := newKey()
	for key == c.ReadKey || key == c.WriteKey {
		key = newKey()
	}
	p := store.ChannelPatch{Now: s.clock.Now().UTC().Truncate(time.Millisecond)}
	if which == "read" {
		p.ReadKey = &key
	} else {
		p.WriteKey = &key
	}
	c, err = s.store.Channels().Update(ctx, ch, p)
	if errors.Is(err, store.ErrNotFound) {
		return domain.Channel{}, ErrNotFound
	}
	if err != nil {
		return domain.Channel{}, err
	}
	s.log.Info("channel key regenerated", "channel", ch, "key", which, "user", a.UserID)
	return c, nil
}

// SetDeviceKeys replaces the ordered device-key list of a channel the actor
// manages (SPEC 2.3): at most quota.devkeys_per_channel keys of 1 to
// quota.devkey_max_length bytes, valid UTF-8 without control characters,
// no duplicates. A key that another channel of the same owner uses is a
// conflict (store.ErrConflict).
func (s *ChannelService) SetDeviceKeys(ctx context.Context, a domain.Actor, ch int64, keys []string) error {
	if _, err := s.writable(ctx, a, ch); err != nil {
		return err
	}
	if err := validateDeviceKeys(s.settings.Settings(), keys); err != nil {
		return err
	}
	err := s.store.Channels().SetDeviceKeys(ctx, ch, keys)
	if errors.Is(err, store.ErrNotFound) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	s.log.Info("device keys changed", "channel", ch, "keys", len(keys), "user", a.UserID)
	return nil
}

// validateDeviceKeys applies the limits of SPEC 2.3 to a device-key list.
func validateDeviceKeys(set config.Snapshot, keys []string) error {
	maxKeys := int(set.Int(config.KeyQuotaDevkeysPerChannel))
	maxLen := int(set.Int(config.KeyQuotaDevkeyMaxLength))
	var bad []domain.FieldError
	add := func(field, code, msg string) {
		bad = append(bad, domain.FieldError{Field: field, Code: code, Message: msg})
	}
	if len(keys) > maxKeys {
		add("deviceKeys", "too_many", fmt.Sprintf("at most %d device keys per channel", maxKeys))
	}
	seen := make(map[string]bool, len(keys))
	for i, k := range keys {
		field := fmt.Sprintf("deviceKeys/%d", i)
		switch {
		case k == "":
			add(field, "required", "a device key has at least one character")
		case len(k) > maxLen:
			add(field, "too_long", fmt.Sprintf("at most %d bytes", maxLen))
		case !utf8.ValidString(k) || strings.IndexFunc(k, unicode.IsControl) >= 0:
			add(field, "invalid", "control characters are not allowed")
		case seen[k]:
			add(field, "duplicate", "the list has this key twice")
		}
		seen[k] = true
	}
	if len(bad) > 0 {
		return &domain.InvalidError{Fields: bad}
	}
	return nil
}

// DeleteAll removes every data point of a channel the actor manages; the
// day counter and lastpost are kept (SPEC 1.10). Irreversible.
func (s *PointService) DeleteAll(ctx context.Context, a domain.Actor, ch int64) error {
	c, err := changeable(ctx, s.store, a, ch)
	if err != nil {
		return err
	}
	n, err := s.store.Points().DeleteAll(ctx, c.ID)
	if errors.Is(err, store.ErrNotFound) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	s.log.Info("channel data deleted", "channel", c.ID, "points", n, "user", a.UserID)
	return nil
}
