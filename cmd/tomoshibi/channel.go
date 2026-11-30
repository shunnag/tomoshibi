// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/shunnag/tomoshibi/internal/config"
	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
)

const channelUsage = `usage:
  tomoshibi channel create --owner E [--id N --write-key K [--read-key K]] [--name S] [--field dN=S]... [--data DIR]
  tomoshibi channel import --file F|- [--dry-run] [--data DIR]
  tomoshibi channel list [--owner E] [--data DIR]`

func cmdChannel(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		switch args[0] {
		case "create":
			return cmdChannelCreate(ctx, args[1:], stdout, stderr)
		case "import":
			return cmdChannelImport(ctx, args[1:], stdin, stdout, stderr)
		case "list":
			return cmdChannelList(ctx, args[1:], stdout, stderr)
		}
	}
	fmt.Fprintln(stderr, channelUsage)
	return 2
}

// fieldFlag collects repeated --field dN=name flags.
type fieldFlag map[int]string

func (f fieldFlag) String() string { return "" }

func (f fieldFlag) Set(s string) error {
	key, name, ok := strings.Cut(s, "=")
	n := fieldIndex(key)
	if !ok || n == 0 {
		return errors.New("want dN=name with N from 1 to 8")
	}
	if _, dup := f[n]; dup {
		return fmt.Errorf("d%d given twice", n)
	}
	f[n] = name
	return nil
}

// channelSpec is one channel to create, from the command line or from one
// manifest entry.
type channelSpec struct {
	at       *problem // position in the manifest; nil on the command line
	ID       int64    // 0 = allocate a native id
	Owner    string
	WriteKey string // "" = generate
	ReadKey  string // "" = generate
	Name     string
	Fields   [8]string
	DevKeys  []string
	bad      bool // the manifest entry has syntax errors; not planned
}

// locate prefixes p with the manifest position of s.
func (s channelSpec) locate(p *problem) *problem {
	if s.at == nil {
		return p
	}
	return &problem{ja: s.at.ja + ": " + p.ja, en: s.at.en + ": " + p.en}
}

// plannedChannel is a validated channelSpec.
type plannedChannel struct {
	create            store.ChannelCreate
	owner             domain.User
	genWrite, genRead bool
}

// planner validates channel specs against the store and against each other
// before anything is written, so that one command or one manifest changes
// all or nothing.
type planner struct {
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
	at *problem
}

func newPlanner(st store.Store, settings config.Snapshot, now time.Time) *planner {
	return &planner{st: st, settings: settings, now: now, ids: map[int64]bool{},
		owners: map[string]*domain.User{}, devkeys: map[int64]map[string]devKeyOwner{}}
}

func (p *planner) owner(ctx context.Context, email string) (*domain.User, error) {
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

func (p *planner) ownerKeys(ctx context.Context, userID int64) (map[string]devKeyOwner, error) {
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

// plan validates s. Problems in s are returned in errs (all of them, so a
// manifest can be fixed in one go); warnings do not stop the command.
func (p *planner) plan(ctx context.Context, s channelSpec) (pc plannedChannel, warnings []*problem, errs []error) {
	bad := func(q *problem) { errs = append(errs, s.locate(q)) }
	if s.Owner == "" {
		bad(newProblem("持ち主（owner）のメールアドレスを指定してください。", "the owner's e-mail address is required"))
	}
	var owner *domain.User
	if s.Owner != "" {
		u, err := p.owner(ctx, s.Owner)
		if err != nil {
			return pc, nil, []error{err}
		}
		if u == nil {
			bad(newProblem("ユーザー %s がいません。先に tomoshibi user create で作ってください。", "there is no user %s: create the user first with tomoshibi user create", s.Owner))
		}
		owner = u
	}
	switch {
	case s.ID < 0 || s.ID > maxChannelID:
		bad(newProblem("チャネル番号 %d は使えません（1 から %d まで）。", "channel id %d is out of range (1 to %d)", s.ID, int64(maxChannelID)))
	case s.ID > 0 && p.ids[s.ID]:
		bad(newProblem("チャネル番号 %d が 2 回出てきます。", "channel id %d appears twice", s.ID))
	case s.ID > 0:
		p.ids[s.ID] = true
		if _, err := p.st.Channels().Get(ctx, s.ID); err == nil {
			bad(newProblem("チャネル番号 %d はすでに使われています。取り込みでは番号を変えないので、この番号には取り込めません。",
				"channel id %d is already in use; an import keeps its id and is never renumbered", s.ID))
		} else if !errors.Is(err, store.ErrNotFound) {
			return pc, nil, []error{err}
		}
	}
	pc.create = store.ChannelCreate{ID: s.ID, WriteKey: s.WriteKey, ReadKey: s.ReadKey, Name: s.Name, Now: p.now,
		DefaultBoard: &store.BoardCreate{FirstTime: true, AutoUntouched: true, Now: p.now}}
	for _, k := range []struct {
		name string
		v    *string
		gen  *bool
	}{{"writeKey", &pc.create.WriteKey, &pc.genWrite}, {"readKey", &pc.create.ReadKey, &pc.genRead}} {
		if *k.v == "" {
			*k.v, *k.gen = newChannelKey(), true
			continue
		}
		w, e := checkChannelKey(k.name, *k.v)
		if e != nil {
			bad(e)
		}
		if w != nil {
			warnings = append(warnings, s.locate(w))
		}
	}
	if q := checkText("name", "チャネル名", s.Name, maxChannelName); q != nil {
		bad(q)
	}
	fields := domain.DefaultFields()
	for i, name := range s.Fields {
		if q := checkText(fmt.Sprintf("d%d", i+1), fmt.Sprintf("d%d の名前", i+1), name, maxFieldName); q != nil {
			bad(q)
		}
		fields[i].Name = name
	}
	pc.create.Fields = &fields

	maxKeys := p.settings.Int(config.KeyQuotaDevkeysPerChannel)
	maxLen := p.settings.Int(config.KeyQuotaDevkeyMaxLength)
	if int64(len(s.DevKeys)) > maxKeys {
		bad(newProblem("デバイスキーは 1 チャネルに %d 個までです。", "a channel has at most %d device keys", maxKeys))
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
		if q := checkDeviceKey(k, maxLen); q != nil {
			bad(q)
			continue
		}
		if seen[k] {
			bad(newProblem("デバイスキー %q が 2 回出てきます。", "device key %q appears twice", k))
			continue
		}
		seen[k] = true
		if prev, ok := used[k]; ok {
			if prev.at != nil {
				bad(&problem{
					ja: fmt.Sprintf("デバイスキー %q は、%s のチャネルでも使われています（同じユーザーの中で重ならないようにします）。", k, prev.at.ja),
					en: fmt.Sprintf("device key %q is also used by the channel of %s (device keys are unique per user)", k, prev.at.en),
				})
			} else {
				bad(newProblem("デバイスキー %q は、同じユーザーのチャネル %d ですでに使われています。",
					"device key %q is already used by channel %d of the same user", k, prev.ch))
			}
			continue
		}
		if used != nil {
			at := s.at
			if at == nil {
				at = newProblem("このコマンド", "this command")
			}
			used[k] = devKeyOwner{ch: s.ID, at: at}
		}
	}
	pc.create.DevKeys = s.DevKeys

	if owner != nil {
		pc.owner = *owner
		pc.create.UserID = owner.ID
		id := s.ID
		if id == 0 {
			id = p.settings.Int(config.KeyIDsNativeStart)
		}
		if w := userKeyWarning(owner.UserKey, id); w != nil {
			warnings = append(warnings, s.locate(w))
		}
	}
	return pc, warnings, errs
}

// createAll creates the planned channels in order. When one fails, the
// channels created before it are deleted again together with their default
// boards (Channels.Delete keeps boards), so the command changes all or
// nothing. The store has no transaction across channels; this compensation
// is safe because the offline command holds the directory lock, but a
// process killed in the middle can leave the channels created so far.
func createAll(ctx context.Context, st store.Store, plans []plannedChannel) ([]domain.Channel, error) {
	var done []domain.Channel
	var boards []int64
	for _, pc := range plans {
		ch, b, err := st.Channels().Create(ctx, pc.create)
		if err != nil {
			what := newProblem("チャネル %d を作れませんでした: %v", "cannot create channel %d: %v", pc.create.ID, err)
			if pc.create.ID == 0 {
				what = newProblem("チャネルを作れませんでした: %v", "cannot create the channel: %v", err)
			}
			if rbErr := rollback(context.WithoutCancel(ctx), st, done, boards); rbErr != nil {
				return nil, &problem{
					ja: what.ja + "。取り消しにも失敗しました。tomoshibi channel list で残ったチャネルを確かめてください: " + rbErr.Error(),
					en: what.en + "; the rollback failed as well, check the remaining channels with tomoshibi channel list: " + rbErr.Error(),
				}
			}
			if len(done) > 0 {
				return nil, &problem{ja: what.ja + "。それまでに作ったチャネルは取り消しました。", en: what.en + "; the channels created before it were removed again"}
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

// printErrors reports every error and returns exit status 1.
func printErrors(stderr io.Writer, errs []error) int {
	for _, err := range errs {
		report(stderr, err)
	}
	return 1
}

func cmdChannelCreate(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("channel create", stderr)
	data := dataFlag(fs)
	owner := fs.String("owner", "", "e-mail address of the owner (required)")
	id := fs.Int64("id", 0, "existing channel id to import; needs --write-key (default: a new id)")
	writeKey := fs.String("write-key", "", "existing write key to import (default: generated)")
	readKey := fs.String("read-key", "", "existing read key to import (default: generated)")
	name := fs.String("name", "", "channel name")
	fields := fieldFlag{}
	fs.Var(fields, "field", "name of a data field as dN=name, for example d1=temperature (repeatable)")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return parseStatus(err)
	}
	if len(pos) > 0 {
		return usageProblem(stderr, newProblem("余分な引数があります: %q", "unexpected argument %q", pos[0]))
	}
	set := setFlags(fs)
	switch {
	case strings.TrimSpace(*owner) == "":
		return usageProblem(stderr, newProblem("--owner で持ち主のメールアドレスを指定してください。", "--owner is required"))
	case set["id"] && *id <= 0:
		return usageProblem(stderr, newProblem("--id には 1 以上の番号を指定してください。", "--id must be a positive channel id"))
	case set["id"] && *writeKey == "":
		return usageProblem(stderr, newProblem("今までのチャネル番号を取り込むときは、--write-key でライトキーも指定してください。",
			"importing an existing channel id needs its write key (--write-key)"))
	case set["write-key"] && *writeKey == "", set["read-key"] && *readKey == "":
		return usageProblem(stderr, newProblem("空のキーは指定できません。", "an empty key is not allowed"))
	}
	s := channelSpec{ID: *id, Owner: strings.TrimSpace(*owner), WriteKey: *writeKey, ReadKey: *readKey, Name: *name}
	for n, v := range fields {
		s.Fields[n-1] = v
	}

	o, err := openOffline(ctx, *data, false)
	if err != nil {
		return report(stderr, err)
	}
	defer func() { _ = o.close() }()
	p := newPlanner(o.db, o.settings, time.Now())
	pc, warnings, errs := p.plan(ctx, s)
	if len(errs) > 0 {
		return printErrors(stderr, errs)
	}
	for _, w := range warnings {
		warn(stderr, w)
	}
	chans, err := createAll(ctx, o.db, []plannedChannel{pc})
	if err != nil {
		return report(stderr, err)
	}
	c := chans[0]
	fmt.Fprintf(stdout, "チャネルを作りました / channel created\n  ch:       %d\n  owner:    %s\n  name:     %s\n  writeKey: %s%s\n  readKey:  %s%s\n",
		c.ID, pc.owner.Email, c.Name, c.WriteKey, generated(pc.genWrite), c.ReadKey, generated(pc.genRead))
	return 0
}

func generated(g bool) string {
	if g {
		return "  (新しく作成 / generated)"
	}
	return ""
}

func cmdChannelImport(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := newFlagSet("channel import", stderr)
	data := dataFlag(fs)
	file := fs.String("file", "", "manifest: a CSV file with a header row or a JSON array; - reads standard input (required)")
	dryRun := fs.Bool("dry-run", false, "check the manifest against the data and show what would be imported, without changing anything")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return parseStatus(err)
	}
	if len(pos) > 0 {
		return usageProblem(stderr, newProblem("余分な引数があります: %q", "unexpected argument %q", pos[0]))
	}
	if *file == "" {
		return usageProblem(stderr, newProblem("--file で取り込むファイルを指定してください。", "--file is required"))
	}
	var in io.Reader = stdin
	if *file != "-" {
		f, err := os.Open(*file)
		if err != nil {
			return report(stderr, newProblem("ファイル %s を開けません: %v", "cannot open %s: %v", *file, err))
		}
		defer func() { _ = f.Close() }()
		in = f
	}
	specs, errs := readManifest(in)
	if len(specs) == 0 {
		printErrors(stderr, errs)
		fmt.Fprintln(stderr, "何も取り込んでいません。 / nothing was imported.")
		return 1
	}

	o, err := openOffline(ctx, *data, false)
	if err != nil {
		return report(stderr, err)
	}
	defer func() { _ = o.close() }()
	p := newPlanner(o.db, o.settings, time.Now())
	plans := make([]plannedChannel, 0, len(specs))
	for _, s := range specs {
		if s.bad {
			continue
		}
		pc, warnings, perrs := p.plan(ctx, s)
		errs = append(errs, perrs...)
		for _, w := range warnings {
			warn(stderr, w)
		}
		plans = append(plans, pc)
	}
	if len(errs) > 0 {
		printErrors(stderr, errs)
		fmt.Fprintln(stderr, "何も取り込んでいません。 / nothing was imported.")
		return 1
	}
	if *dryRun {
		chans := make([]domain.Channel, len(plans))
		emails := map[int64]string{}
		for i, pc := range plans {
			chans[i] = domain.Channel{ID: pc.create.ID, Name: pc.create.Name, WriteKey: pc.create.WriteKey, DevKeys: pc.create.DevKeys,
				ReadKey: pc.create.ReadKey, UserID: pc.owner.ID}
			if pc.genRead {
				chans[i].ReadKey = "(generated)"
			}
			emails[pc.owner.ID] = pc.owner.Email
		}
		fmt.Fprintf(stdout, "確認のみ（--dry-run）: %d 件のチャネルを取り込めます。何も変更していません。\ndry run: %d channel(s) can be imported; nothing was changed.\n",
			len(plans), len(plans))
		printChannels(stdout, chans, emails)
		return 0
	}
	chans, err := createAll(ctx, o.db, plans)
	if err != nil {
		return report(stderr, err)
	}
	emails := map[int64]string{}
	for _, pc := range plans {
		emails[pc.owner.ID] = pc.owner.Email
	}
	fmt.Fprintf(stdout, "%d 件のチャネルを取り込みました。 / %d channel(s) imported.\n", len(chans), len(chans))
	printChannels(stdout, chans, emails)
	return 0
}

func cmdChannelList(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("channel list", stderr)
	data := dataFlag(fs)
	owner := fs.String("owner", "", "list only the channels of this user (e-mail address)")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return parseStatus(err)
	}
	if len(pos) > 0 {
		return usageProblem(stderr, newProblem("余分な引数があります: %q", "unexpected argument %q", pos[0]))
	}
	o, err := openOffline(ctx, *data, false)
	if err != nil {
		return report(stderr, err)
	}
	defer func() { _ = o.close() }()
	var chans []domain.Channel
	if *owner != "" {
		u, err := o.db.Users().ByEmail(ctx, strings.TrimSpace(*owner))
		if errors.Is(err, store.ErrNotFound) {
			return report(stderr, newProblem("ユーザー %s がいません。", "there is no user %s", *owner))
		}
		if err != nil {
			return report(stderr, err)
		}
		if chans, err = o.db.Channels().ListByUser(ctx, u.ID); err != nil {
			return report(stderr, err)
		}
	} else if chans, _, err = o.db.Channels().List(ctx, store.Page{}); err != nil {
		return report(stderr, err)
	}
	users, _, err := o.db.Users().List(ctx, store.UserQuery{})
	if err != nil {
		return report(stderr, err)
	}
	emails := map[int64]string{}
	for _, u := range users {
		emails[u.ID] = u.Email
	}
	if len(chans) == 0 {
		fmt.Fprintln(stdout, "チャネルはまだありません。 / no channels yet.")
		return 0
	}
	printChannels(stdout, chans, emails)
	return 0
}

// printChannels prints one line per channel with its keys.
func printChannels(w io.Writer, chans []domain.Channel, emails map[int64]string) {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "ch\towner\tname\twriteKey\treadKey\tdevkeys")
	for _, c := range chans {
		id := "(new)"
		if c.ID != 0 {
			id = strconv.FormatInt(c.ID, 10)
		}
		name := c.Name
		if name == "" {
			name = "-"
		}
		keys := strings.Join(c.DevKeys, " ")
		if keys == "" {
			keys = "-"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", id, emails[c.UserID], name, c.WriteKey, c.ReadKey, keys)
	}
	_ = tw.Flush()
}

func cmdDeviceKey(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "add" {
		return cmdDeviceKeyAdd(ctx, args[1:], stdout, stderr)
	}
	fmt.Fprintln(stderr, "usage: tomoshibi device-key add --channel N KEY [--data DIR]")
	return 2
}

// cmdDeviceKeyAdd appends a device key to a channel (SPEC 2.3: at most
// quota.devkeys_per_channel keys, unique among the owner's channels).
func cmdDeviceKeyAdd(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("device-key add", stderr)
	data := dataFlag(fs)
	chID := fs.Int64("channel", 0, "channel id (required)")
	pos, err := parseArgs(fs, args)
	if err != nil {
		return parseStatus(err)
	}
	switch {
	case *chID <= 0:
		return usageProblem(stderr, newProblem("--channel でチャネル番号を指定してください。", "--channel is required"))
	case len(pos) != 1:
		return usageProblem(stderr, newProblem("デバイスキーを 1 つ指定してください（例: tomoshibi device-key add --channel 70001 AA:BB:CC:DD:EE:01）。",
			"give exactly one device key (for example: tomoshibi device-key add --channel 70001 AA:BB:CC:DD:EE:01)"))
	}
	key := pos[0]
	o, err := openOffline(ctx, *data, false)
	if err != nil {
		return report(stderr, err)
	}
	defer func() { _ = o.close() }()
	if p := checkDeviceKey(key, o.settings.Int(config.KeyQuotaDevkeyMaxLength)); p != nil {
		return report(stderr, p)
	}
	c, err := o.db.Channels().Get(ctx, *chID)
	if errors.Is(err, store.ErrNotFound) {
		return report(stderr, newProblem("チャネル %d がありません。", "there is no channel %d", *chID))
	}
	if err != nil {
		return report(stderr, err)
	}
	for _, k := range c.DevKeys {
		if k == key {
			return report(stderr, newProblem("デバイスキー %q は、チャネル %d にもう登録されています。", "device key %q is already registered on channel %d", key, c.ID))
		}
	}
	if max := o.settings.Int(config.KeyQuotaDevkeysPerChannel); int64(len(c.DevKeys)) >= max {
		return report(stderr, newProblem("チャネル %d にはデバイスキーがもう %d 個あります（上限）。", "channel %d already has %d device keys (the limit)", c.ID, max))
	}
	others, err := o.db.Channels().DeviceKeys(ctx, c.UserID)
	if err != nil {
		return report(stderr, err)
	}
	for _, k := range others {
		if k.Key == key {
			return report(stderr, newProblem("デバイスキー %q は、同じユーザーのチャネル %d で使われています。", "device key %q is used by channel %d of the same user", key, k.Channel))
		}
	}
	keys := append(append([]string{}, c.DevKeys...), key)
	if err := o.db.Channels().SetDeviceKeys(ctx, c.ID, keys); err != nil {
		if errors.Is(err, store.ErrConflict) {
			return report(stderr, newProblem("デバイスキー %q は、同じユーザーのほかのチャネルで使われています。", "device key %q is used by another channel of the same user", key))
		}
		return report(stderr, err)
	}
	fmt.Fprintf(stdout, "デバイスキーを追加しました / device key added\n  ch:      %d\n  devkeys: %s\n", c.ID, strings.Join(keys, " "))
	return 0
}
