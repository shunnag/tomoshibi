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
	"github.com/shunnag/tomoshibi/internal/importer"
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
	n := importer.FieldIndex(key)
	if !ok || n == 0 {
		return errors.New("want dN=name with N from 1 to 8")
	}
	if _, dup := f[n]; dup {
		return fmt.Errorf("d%d given twice", n)
	}
	f[n] = name
	return nil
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
	s := importer.ChannelSpec{ID: *id, Owner: strings.TrimSpace(*owner), WriteKey: *writeKey, ReadKey: *readKey, Name: *name}
	for n, v := range fields {
		s.Fields[n-1] = v
	}

	o, err := openOffline(ctx, *data, false)
	if err != nil {
		return report(stderr, err)
	}
	defer func() { _ = o.close() }()
	p := importer.NewPlanner(o.db, o.settings, time.Now())
	pc, warnings, errs := p.Plan(ctx, s)
	if len(errs) > 0 {
		return printErrors(stderr, errs)
	}
	for _, w := range warnings {
		warn(stderr, w)
	}
	chans, err := importer.CreateAll(ctx, o.db, []importer.PlannedChannel{pc})
	if err != nil {
		return report(stderr, err)
	}
	c := chans[0]
	fmt.Fprintf(stdout, "チャネルを作りました / channel created\n  ch:       %d\n  owner:    %s\n  name:     %s\n  writeKey: %s%s\n  readKey:  %s%s\n",
		c.ID, pc.Owner.Email, c.Name, c.WriteKey, generated(pc.GenWrite), c.ReadKey, generated(pc.GenRead))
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
	in := stdin
	if *file != "-" {
		f, err := os.Open(*file)
		if err != nil {
			return report(stderr, newProblem("ファイル %s を開けません: %v", "cannot open %s: %v", *file, err))
		}
		defer func() { _ = f.Close() }()
		in = f
	}
	specs, errs := importer.ReadManifest(in)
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
	p := importer.NewPlanner(o.db, o.settings, time.Now())
	plans := make([]importer.PlannedChannel, 0, len(specs))
	for _, s := range specs {
		if s.Bad {
			continue
		}
		pc, warnings, perrs := p.Plan(ctx, s)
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
			chans[i] = domain.Channel{ID: pc.Create.ID, Name: pc.Create.Name, WriteKey: pc.Create.WriteKey, DevKeys: pc.Create.DevKeys,
				ReadKey: pc.Create.ReadKey, UserID: pc.Owner.ID}
			if pc.GenRead {
				chans[i].ReadKey = "(generated)"
			}
			emails[pc.Owner.ID] = pc.Owner.Email
		}
		fmt.Fprintf(stdout, "確認のみ（--dry-run）: %d 件のチャネルを取り込めます。何も変更していません。\ndry run: %d channel(s) can be imported; nothing was changed.\n",
			len(plans), len(plans))
		printChannels(stdout, chans, emails)
		return 0
	}
	chans, err := importer.CreateAll(ctx, o.db, plans)
	if err != nil {
		return report(stderr, err)
	}
	emails := map[int64]string{}
	for _, pc := range plans {
		emails[pc.Owner.ID] = pc.Owner.Email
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
	if p := importer.CheckDeviceKey(key, o.settings.Int(config.KeyQuotaDevkeyMaxLength)); p != nil {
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
