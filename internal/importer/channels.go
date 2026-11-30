// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package importer

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
)

// Channel import with chosen ids and keys (SPEC 2.11, C-34, DESIGN 14.1):
// conflicts are rejected, nothing is renumbered, a missing read key is
// generated and the default board is created with the channel.

// ChannelSpec is one channel to create, from the command line, the admin
// import or one manifest entry.
type ChannelSpec struct {
	At       *Problem // position in the manifest; nil for a single channel
	ID       int64    // 0 = allocate a native id
	Owner    string   // e-mail address of an existing user
	WriteKey string   // "" = generate
	ReadKey  string   // "" = generate
	Name     string
	Fields   [8]string
	DevKeys  []string
	Bad      bool // the manifest entry has syntax errors; not planned
}

// locate prefixes p with the manifest position of s.
func (s ChannelSpec) locate(p *Problem) *Problem { return Locate(s.At, p) }

// PlannedChannel is a validated ChannelSpec.
type PlannedChannel struct {
	Create            store.ChannelCreate
	Owner             domain.User
	GenWrite, GenRead bool // the key was generated
}

// Planner validates channel specs against the store and against each
// other before anything is written: duplicate ids and device keys within
// one manifest are found too.
type Planner struct {
	st       store.Store
	settings config.Snapshot
	now      time.Time
	ids      map[int64]bool
	owners   map[string]*domain.User          // by lower-case e-mail; nil = no such user
	devkeys  map[int64]map[string]devKeyOwner // by owner id
}

// devKeyOwner says where a device key is used: an existing channel, or an
// earlier manifest entry.
type devKeyOwner struct {
	ch int64
	at *Problem
}

// NewPlanner returns a planner over st with the runtime settings and the
// creation time of the channels.
func NewPlanner(st store.Store, settings config.Snapshot, now time.Time) *Planner {
	return &Planner{st: st, settings: settings, now: now, ids: map[int64]bool{},
		owners: map[string]*domain.User{}, devkeys: map[int64]map[string]devKeyOwner{}}
}

func (p *Planner) owner(ctx context.Context, email string) (*domain.User, error) {
	k := strings.ToLower(email)
	if u, ok := p.owners[k]; ok {
		return u, nil
	}
	u, err := p.st.Users().ByEmail(ctx, email)
	switch {
	case errors.Is(err, store.ErrNotFound):
		p.owners[k] = nil
		return nil, nil
	case err != nil:
		return nil, err
	}
	p.owners[k] = &u
	return &u, nil
}

func (p *Planner) ownerKeys(ctx context.Context, userID int64) (map[string]devKeyOwner, error) {
	if m, ok := p.devkeys[userID]; ok {
		return m, nil
	}
	keys, err := p.st.Channels().DeviceKeys(ctx, userID)
	if err != nil {
		return nil, err
	}
	m := map[string]devKeyOwner{}
	for _, k := range keys {
		m[k.Key] = devKeyOwner{ch: k.Channel}
	}
	p.devkeys[userID] = m
	return m, nil
}

// Plan validates s. Problems in s are returned in errs (all of them, so a
// manifest can be fixed in one go); warnings do not stop the import.
func (p *Planner) Plan(ctx context.Context, s ChannelSpec) (pc PlannedChannel, warnings []*Problem, errs []error) {
	bad := func(q *Problem) { errs = append(errs, s.locate(q)) }
	if s.Owner == "" {
		bad(NewProblem("持ち主（owner）のメールアドレスを指定してください。", "the owner's e-mail address is required"))
	}
	var owner *domain.User
	if s.Owner != "" {
		u, err := p.owner(ctx, s.Owner)
		if err != nil {
			return pc, nil, []error{err}
		}
		if u == nil {
			bad(NewProblem("ユーザー %s がいません。先に tomoshibi user create で作ってください。", "there is no user %s: create the user first with tomoshibi user create", s.Owner))
		}
		owner = u
	}
	switch {
	case s.ID < 0 || s.ID > MaxChannelID:
		bad(NewProblem("チャネル番号 %d は使えません（1 から %d まで）。", "channel id %d is out of range (1 to %d)", s.ID, int64(MaxChannelID)))
	case s.ID > 0 && p.ids[s.ID]:
		bad(NewProblem("チャネル番号 %d が 2 回出てきます。", "channel id %d appears twice", s.ID))
	case s.ID > 0:
		p.ids[s.ID] = true
		if _, err := p.st.Channels().Get(ctx, s.ID); err == nil {
			bad(NewProblem("チャネル番号 %d はすでに使われています。取り込みでは番号を変えないので、この番号には取り込めません。",
				"channel id %d is already in use; an import keeps its id and is never renumbered", s.ID))
		} else if !errors.Is(err, store.ErrNotFound) {
			return pc, nil, []error{err}
		}
	}
	pc.Create = store.ChannelCreate{ID: s.ID, WriteKey: s.WriteKey, ReadKey: s.ReadKey, Name: s.Name, Now: p.now,
		DefaultBoard: &store.BoardCreate{FirstTime: true, AutoUntouched: true, Now: p.now}}
	for _, k := range []struct {
		name string
		v    *string
		gen  *bool
	}{{"writeKey", &pc.Create.WriteKey, &pc.GenWrite}, {"readKey", &pc.Create.ReadKey, &pc.GenRead}} {
		if *k.v == "" {
			*k.v, *k.gen = NewChannelKey(), true
			continue
		}
		w, e := CheckChannelKey(k.name, *k.v)
		if e != nil {
			bad(e)
		}
		if w != nil {
			warnings = append(warnings, s.locate(w))
		}
	}
	if q := CheckText("name", "チャネル名", s.Name, MaxChannelName); q != nil {
		bad(q)
	}
	fields := domain.DefaultFields()
	for i, name := range s.Fields {
		if q := CheckText(fmt.Sprintf("d%d", i+1), fmt.Sprintf("d%d の名前", i+1), name, MaxFieldName); q != nil {
			bad(q)
		}
		fields[i].Name = name
	}
	pc.Create.Fields = &fields

	maxKeys := p.settings.Int(config.KeyQuotaDevkeysPerChannel)
	maxLen := p.settings.Int(config.KeyQuotaDevkeyMaxLength)
	if int64(len(s.DevKeys)) > maxKeys {
		bad(NewProblem("デバイスキーは 1 チャネルに %d 個までです。", "a channel has at most %d device keys", maxKeys))
	}
	var used map[string]devKeyOwner
	if owner != nil {
		m, err := p.ownerKeys(ctx, owner.ID)
		if err != nil {
			return pc, nil, []error{err}
		}
		used = m
	}
	seen := map[string]bool{}
	for _, k := range s.DevKeys {
		if q := CheckDeviceKey(k, maxLen); q != nil {
			bad(q)
			continue
		}
		if seen[k] {
			bad(NewProblem("デバイスキー %q が 2 回出てきます。", "device key %q appears twice", k))
			continue
		}
		seen[k] = true
		if prev, ok := used[k]; ok {
			if prev.at != nil {
				bad(&Problem{
					Ja: fmt.Sprintf("デバイスキー %q は、%s のチャネルでも使われています（同じユーザーの中で重ならないようにします）。", k, prev.at.Ja),
					En: fmt.Sprintf("device key %q is also used by the channel of %s (device keys are unique per user)", k, prev.at.En),
				})
			} else {
				bad(NewProblem("デバイスキー %q は、同じユーザーのチャネル %d ですでに使われています。",
					"device key %q is already used by channel %d of the same user", k, prev.ch))
			}
			continue
		}
		if used != nil {
			at := s.At
			if at == nil {
				at = NewProblem("このコマンド", "this command")
			}
			used[k] = devKeyOwner{ch: s.ID, at: at}
		}
	}
	pc.Create.DevKeys = s.DevKeys

	if owner != nil {
		pc.Owner = *owner
		pc.Create.UserID = owner.ID
		id := s.ID
		if id == 0 {
			id = p.settings.Int(config.KeyIDsNativeStart)
		}
		if w := UserKeyWarning(owner.UserKey, id); w != nil {
			warnings = append(warnings, s.locate(w))
		}
	}
	return pc, warnings, errs
}

// CreateAll creates the planned channels in order. When one fails, the
// channels created before it are deleted again together with their default
// boards (Channels.Delete keeps boards), so the import changes all or
// nothing. The store has no transaction across channels; this compensation
// is safe while nothing else creates channels with the same ids (the
// offline command holds the directory lock), but a process killed in the
// middle can leave the channels created so far.
func CreateAll(ctx context.Context, st store.Store, plans []PlannedChannel) ([]domain.Channel, error) {
	var done []domain.Channel
	var boards []int64
	for _, pc := range plans {
		ch, b, err := st.Channels().Create(ctx, pc.Create)
		if err != nil {
			what := NewProblem("チャネル %d を作れませんでした: %v", "cannot create channel %d: %v", pc.Create.ID, err)
			if pc.Create.ID == 0 {
				what = NewProblem("チャネルを作れませんでした: %v", "cannot create the channel: %v", err)
			}
			if rbErr := rollback(context.WithoutCancel(ctx), st, done, boards); rbErr != nil {
				return nil, &Problem{
					Ja: what.Ja + "。取り消しにも失敗しました。tomoshibi channel list で残ったチャネルを確かめてください: " + rbErr.Error(),
					En: what.En + "; the rollback failed as well, check the remaining channels with tomoshibi channel list: " + rbErr.Error(),
				}
			}
			if len(done) > 0 {
				return nil, &Problem{Ja: what.Ja + "。それまでに作ったチャネルは取り消しました。", En: what.En + "; the channels created before it were removed again"}
			}
			return nil, what
		}
		done = append(done, ch)
		id := int64(0)
		if b != nil {
			id = b.ID
		}
		boards = append(boards, id)
	}
	return done, nil
}

func rollback(ctx context.Context, st store.Store, done []domain.Channel, boards []int64) error {
	var errs []error
	for i := len(done) - 1; i >= 0; i-- {
		if err := st.Channels().Delete(ctx, done[i].ID); err != nil {
			errs = append(errs, fmt.Errorf("channel %d: %w", done[i].ID, err))
		}
		if boards[i] != 0 {
			if err := st.Boards().Delete(ctx, boards[i]); err != nil && !errors.Is(err, store.ErrNotFound) {
				errs = append(errs, fmt.Errorf("board %d: %w", boards[i], err))
			}
		}
	}
	return errors.Join(errs...)
}
