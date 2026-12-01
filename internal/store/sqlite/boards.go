// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
)

type boards struct{ d *DB }

const boardCols = "id, user_id, ch, name, descr, visibility, view_token, bgimage, chart_height, first_time, auto_untouched, score, created, modified"

const chartCols = "id, board_id, user_id, ch, infotype, type, name, left_, top_, width, opts, created, modified"

// insertBoard writes a new board row inside tx.
func insertBoard(ctx context.Context, tx *sql.Tx, id, userID, ch int64, b store.BoardCreate) error {
	vis := b.Visibility
	if vis == "" {
		vis = domain.VisibilityPrivate
	}
	h := b.ChartHeight
	if h == 0 {
		h = 3
	}
	now := ms(b.Now)
	_, err := tx.ExecContext(ctx, `INSERT INTO boards(id, user_id, ch, name, descr, visibility, bgimage, chart_height, first_time, auto_untouched, created, modified)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, userID, nullID(ch), b.Name, b.Desc, string(vis), b.BgImage, h, b2i(b.FirstTime), b2i(b.AutoUntouched), now, now)
	if err != nil && isConstraint(err) {
		return fmt.Errorf("%w: board id %d in use or owner missing", store.ErrConflict, id)
	}
	return err
}

// Create adds a board. Boards that are some channel's default board do not
// count toward the quota (SPEC 2.2).
func (b boards) Create(ctx context.Context, x store.BoardCreate) (domain.Board, error) {
	var id int64
	err := b.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		if x.MaxPerUser > 0 {
			var n int64
			if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM boards b WHERE b.user_id = ?
				AND NOT EXISTS (SELECT 1 FROM channels c WHERE c.bd = b.id)`, x.UserID).Scan(&n); err != nil {
				return err
			}
			if n >= x.MaxPerUser {
				return &store.QuotaError{Limit: "maxBd", Max: x.MaxPerUser}
			}
		}
		var err error
		if id, err = b.d.pickID(ctx, tx, "board", x.ID); err != nil {
			return err
		}
		return insertBoard(ctx, tx, id, x.UserID, x.Channel, x)
	})
	if err != nil {
		return domain.Board{}, err
	}
	return b.Get(ctx, id)
}

func (b boards) Get(ctx context.Context, id int64) (domain.Board, error) {
	return scanBoard(b.d.db.QueryRowContext(ctx, "SELECT "+boardCols+" FROM boards WHERE id = ?", id))
}

func (b boards) listBoards(ctx context.Context, q string, args ...any) ([]domain.Board, error) {
	rows, err := b.d.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []domain.Board{}
	for rows.Next() {
		x, err := scanBoard(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func (b boards) ListByUser(ctx context.Context, userID int64) ([]domain.Board, error) {
	return b.listBoards(ctx, "SELECT "+boardCols+" FROM boards WHERE user_id = ? ORDER BY id", userID)
}

func (b boards) ListByVisibility(ctx context.Context, vis []domain.Visibility, p store.Page) ([]domain.Board, int64, error) {
	if len(vis) == 0 {
		return []domain.Board{}, 0, nil
	}
	marks := make([]string, len(vis))
	args := make([]any, len(vis))
	for i, v := range vis {
		marks[i], args[i] = "?", string(v)
	}
	where := "visibility IN (" + strings.Join(marks, ",") + ")"
	var total int64
	if err := b.d.db.QueryRowContext(ctx, "SELECT count(*) FROM boards WHERE "+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	list, err := b.listBoards(ctx, "SELECT "+boardCols+" FROM boards WHERE "+where+" ORDER BY score DESC, id"+limitOffset(p), args...)
	return list, total, err
}

func (b boards) Update(ctx context.Context, id int64, p store.BoardPatch) (domain.Board, error) {
	var set []string
	var args []any
	add := func(col string, v any) {
		set = append(set, col+" = ?")
		args = append(args, v)
	}
	if p.Name != nil {
		add("name", *p.Name)
	}
	if p.Desc != nil {
		add("descr", *p.Desc)
	}
	if p.Visibility != nil {
		add("visibility", string(*p.Visibility))
	}
	if p.ViewToken != nil {
		add("view_token", nullString(*p.ViewToken))
		add("view_token_mac", b.d.nullMAC(macViewToken, *p.ViewToken))
	}
	if p.BgImage != nil {
		add("bgimage", *p.BgImage)
	}
	if p.ChartHeight != nil {
		add("chart_height", *p.ChartHeight)
	}
	if p.AutoUntouched != nil {
		add("auto_untouched", b2i(*p.AutoUntouched))
	}
	if !p.Now.IsZero() {
		add("modified", ms(p.Now))
	}
	err := b.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		if len(set) == 0 {
			var one int
			return notFound(tx.QueryRowContext(ctx, "SELECT 1 FROM boards WHERE id = ?", id).Scan(&one))
		}
		res, err := tx.ExecContext(ctx, "UPDATE boards SET "+strings.Join(set, ", ")+" WHERE id = ?", append(args, id)...)
		if err != nil && isConstraint(err) {
			return fmt.Errorf("%w: view token in use", store.ErrConflict)
		}
		return mustAffect(res, err)
	})
	if err != nil {
		return domain.Board{}, err
	}
	return b.Get(ctx, id)
}

// Delete removes the board; charts, kiosk links and kiosk sessions follow by
// cascade, and a channel that had it as default board is unlinked.
func (b boards) Delete(ctx context.Context, id int64) error {
	return b.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		return deleteBoard(ctx, tx, id)
	})
}

func deleteBoard(ctx context.Context, tx *sql.Tx, id int64) error {
	if err := mustAffect(tx.ExecContext(ctx, "DELETE FROM boards WHERE id = ?", id)); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, "UPDATE channels SET bd = NULL WHERE bd = ?", id)
	return err
}

// EnsureDefault returns the channel's default board, creating and linking
// one from create (owned by the channel's owner) when there is none.
func (b boards) EnsureDefault(ctx context.Context, ch int64, create store.BoardCreate) (domain.Board, bool, error) {
	var id int64
	var created bool
	err := b.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		created = false
		var owner int64
		var bd sql.NullInt64
		if err := tx.QueryRowContext(ctx, "SELECT user_id, bd FROM channels WHERE id = ?", ch).Scan(&owner, &bd); err != nil {
			return notFound(err)
		}
		if bd.Valid {
			var one int
			err := tx.QueryRowContext(ctx, "SELECT 1 FROM boards WHERE id = ?", bd.Int64).Scan(&one)
			if err == nil {
				id = bd.Int64
				return nil
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		var err error
		if id, err = b.d.pickID(ctx, tx, "board", create.ID); err != nil {
			return err
		}
		if err := insertBoard(ctx, tx, id, owner, ch, create); err != nil {
			return err
		}
		created = true
		_, err = tx.ExecContext(ctx, "UPDATE channels SET bd = ? WHERE id = ?", id, ch)
		return err
	})
	if err != nil {
		return domain.Board{}, false, err
	}
	x, err := b.Get(ctx, id)
	return x, created, err
}

func (b boards) GenerateDefaultCharts(ctx context.Context, boardID int64, charts []store.ChartCreate) (bool, error) {
	var done bool
	err := b.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		done = false
		var first int
		if err := tx.QueryRowContext(ctx, "SELECT first_time FROM boards WHERE id = ?", boardID).Scan(&first); err != nil {
			return notFound(err)
		}
		if first == 0 {
			return nil
		}
		for _, c := range charts {
			c.BoardID = boardID
			if _, err := insertChart(ctx, b.d, tx, c); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, "UPDATE boards SET first_time = 0 WHERE id = ?", boardID); err != nil {
			return err
		}
		done = true
		return nil
	})
	return done, err
}

// Repoint makes boardID the default board of ch; the previous default board
// is deleted when it is an untouched auto-created board (SPEC 2.11).
func (b boards) Repoint(ctx context.Context, ch, boardID int64) (int64, error) {
	var deleted int64
	err := b.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		deleted = 0
		var old sql.NullInt64
		if err := tx.QueryRowContext(ctx, "SELECT bd FROM channels WHERE id = ?", ch).Scan(&old); err != nil {
			return notFound(err)
		}
		var one int
		if err := tx.QueryRowContext(ctx, "SELECT 1 FROM boards WHERE id = ?", boardID).Scan(&one); err != nil {
			return notFound(err)
		}
		if _, err := tx.ExecContext(ctx, "UPDATE channels SET bd = ? WHERE id = ?", boardID, ch); err != nil {
			return err
		}
		if !old.Valid || old.Int64 == boardID {
			return nil
		}
		var untouched int
		err := tx.QueryRowContext(ctx, "SELECT auto_untouched FROM boards WHERE id = ?", old.Int64).Scan(&untouched)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && untouched == 0) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := deleteBoard(ctx, tx, old.Int64); err != nil {
			return err
		}
		// deleteBoard also unlinks any other channel that used the old board.
		deleted = old.Int64
		return nil
	})
	return deleted, err
}

func (b boards) SetLayout(ctx context.Context, boardID int64, chartHeight *int, tiles []store.TilePos, now time.Time) error {
	return b.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		q, args := "UPDATE boards SET modified = ?", []any{ms(now)}
		if chartHeight != nil {
			q += ", chart_height = ?"
			args = append(args, *chartHeight)
		}
		if err := mustAffect(tx.ExecContext(ctx, q+" WHERE id = ?", append(args, boardID)...)); err != nil {
			return err
		}
		for _, t := range tiles {
			err := mustAffect(tx.ExecContext(ctx, "UPDATE charts SET left_ = ?, top_ = ?, width = ?, modified = ? WHERE id = ? AND board_id = ?",
				t.Left, t.Top, t.Width, ms(now), t.Chart, boardID))
			if err != nil {
				return fmt.Errorf("chart %d on board %d: %w", t.Chart, boardID, err)
			}
		}
		return nil
	})
}

func (b boards) TouchScore(ctx context.Context, ch, score int64) error {
	return b.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "UPDATE boards SET score = ? WHERE score < ? AND id IN (SELECT board_id FROM charts WHERE ch = ?)", score, score, ch)
		return err
	})
}

// ByViewToken implements store.Boards: the row is found by the lookup hash
// of the token and confirmed with a constant-time comparison.
func (b boards) ByViewToken(ctx context.Context, token string) (domain.Board, error) {
	if token == "" {
		return domain.Board{}, store.ErrNotFound
	}
	x, err := scanBoard(b.d.db.QueryRowContext(ctx, "SELECT "+boardCols+" FROM boards WHERE view_token_mac = ?", b.d.lookupMAC(macViewToken, token)))
	if err != nil {
		return domain.Board{}, err
	}
	if !keyMatches(token, x.ViewToken) {
		return domain.Board{}, store.ErrNotFound
	}
	return x, nil
}

func (b boards) ChartsChannel(ctx context.Context, boardID, ch int64) (bool, error) {
	var n int
	err := b.d.db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM charts WHERE board_id = ? AND ch = ?)", boardID, ch).Scan(&n)
	return n != 0, err
}

func (b boards) ChannelOnPublicBoard(ctx context.Context, ch int64) (bool, error) {
	var n int
	err := b.d.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM charts c JOIN boards b ON b.id = c.board_id
		WHERE c.ch = ? AND b.visibility = 'public')`, ch).Scan(&n)
	return n != 0, err
}

// insertChart allocates an id and writes a chart inside tx.
func insertChart(ctx context.Context, d *DB, tx *sql.Tx, c store.ChartCreate) (int64, error) {
	id, err := d.pickID(ctx, tx, "chart", c.ID)
	if err != nil {
		return 0, err
	}
	typ := c.Type
	if typ == "" {
		typ = "line"
	}
	width := c.Width
	if width == 0 {
		width = 4
	}
	opts := c.Opts
	if opts == nil {
		opts = []byte("{}")
	}
	now := ms(c.Now)
	_, err = tx.ExecContext(ctx, "INSERT INTO charts("+chartCols+") VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		id, c.BoardID, c.UserID, c.Channel, string(c.InfoType), typ, c.Name, c.Left, c.Top, width, string(opts), now, now)
	if err != nil && isConstraint(err) {
		return 0, fmt.Errorf("%w: chart id %d in use or board missing", store.ErrConflict, id)
	}
	return id, err
}

func (b boards) CreateChart(ctx context.Context, c store.ChartCreate) (domain.Chart, error) {
	var id int64
	err := b.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		var one int
		if err := tx.QueryRowContext(ctx, "SELECT 1 FROM boards WHERE id = ?", c.BoardID).Scan(&one); err != nil {
			return notFound(err)
		}
		if c.MaxPerBoard > 0 {
			var n int64
			if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM charts WHERE board_id = ?", c.BoardID).Scan(&n); err != nil {
				return err
			}
			if n >= c.MaxPerBoard {
				return &store.QuotaError{Limit: "maxCharts", Max: c.MaxPerBoard}
			}
		}
		var err error
		id, err = insertChart(ctx, b.d, tx, c)
		return err
	})
	if err != nil {
		return domain.Chart{}, err
	}
	return b.Chart(ctx, id)
}

func (b boards) Chart(ctx context.Context, id int64) (domain.Chart, error) {
	return scanChart(b.d.db.QueryRowContext(ctx, "SELECT "+chartCols+" FROM charts WHERE id = ?", id))
}

func (b boards) Charts(ctx context.Context, boardID int64) ([]domain.Chart, error) {
	rows, err := b.d.db.QueryContext(ctx, "SELECT "+chartCols+" FROM charts WHERE board_id = ? ORDER BY id", boardID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []domain.Chart{}
	for rows.Next() {
		c, err := scanChart(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (b boards) UpdateChart(ctx context.Context, id int64, p store.ChartPatch) (domain.Chart, error) {
	var set []string
	var args []any
	add := func(col string, v any) {
		set = append(set, col+" = ?")
		args = append(args, v)
	}
	if p.Channel != nil {
		add("ch", *p.Channel)
	}
	if p.Type != nil {
		add("type", *p.Type)
	}
	if p.Name != nil {
		add("name", *p.Name)
	}
	if p.Left != nil {
		add("left_", *p.Left)
	}
	if p.Top != nil {
		add("top_", *p.Top)
	}
	if p.Width != nil {
		add("width", *p.Width)
	}
	if p.Opts != nil {
		add("opts", string(p.Opts))
	}
	if !p.Now.IsZero() {
		add("modified", ms(p.Now))
	}
	err := b.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		if len(set) == 0 {
			var one int
			return notFound(tx.QueryRowContext(ctx, "SELECT 1 FROM charts WHERE id = ?", id).Scan(&one))
		}
		return mustAffect(tx.ExecContext(ctx, "UPDATE charts SET "+strings.Join(set, ", ")+" WHERE id = ?", append(args, id)...))
	})
	if err != nil {
		return domain.Chart{}, err
	}
	return b.Chart(ctx, id)
}

func (b boards) DeleteChart(ctx context.Context, id int64) error {
	return b.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		return mustAffect(tx.ExecContext(ctx, "DELETE FROM charts WHERE id = ?", id))
	})
}

func (b boards) CountChartsByChannel(ctx context.Context, ch int64) (int64, error) {
	var n int64
	err := b.d.db.QueryRowContext(ctx, "SELECT count(*) FROM charts WHERE ch = ?", ch).Scan(&n)
	return n, err
}

const kioskCols = "id, token_hash, board_id, label, created, expires, revoked_at"

func (b boards) CreateKioskLink(ctx context.Context, k domain.KioskLink) (domain.KioskLink, error) {
	var id int64
	err := b.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "INSERT INTO kiosk_links(token_hash, board_id, label, created, expires, revoked_at) VALUES (?, ?, ?, ?, ?, ?)",
			k.TokenHash, k.BoardID, k.Label, ms(k.Created), nullTime(k.Expires), nullTime(k.RevokedAt))
		if err != nil {
			if isConstraint(err) {
				return fmt.Errorf("%w: kiosk token in use or board missing", store.ErrConflict)
			}
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	if err != nil {
		return domain.KioskLink{}, err
	}
	return scanKiosk(b.d.db.QueryRowContext(ctx, "SELECT "+kioskCols+" FROM kiosk_links WHERE id = ?", id))
}

func (b boards) KioskLinks(ctx context.Context, boardID int64) ([]domain.KioskLink, error) {
	rows, err := b.d.db.QueryContext(ctx, "SELECT "+kioskCols+" FROM kiosk_links WHERE board_id = ? ORDER BY id", boardID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []domain.KioskLink{}
	for rows.Next() {
		k, err := scanKiosk(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

func (b boards) KioskLinkByHash(ctx context.Context, hash []byte) (domain.KioskLink, error) {
	return scanKiosk(b.d.db.QueryRowContext(ctx, "SELECT "+kioskCols+" FROM kiosk_links WHERE token_hash = ?", hash))
}

func (b boards) RevokeKioskLink(ctx context.Context, id int64, at time.Time) error {
	return b.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		return mustAffect(tx.ExecContext(ctx, "UPDATE kiosk_links SET revoked_at = COALESCE(revoked_at, ?) WHERE id = ?", ms(at), id))
	})
}

func scanBoard(r scanner) (domain.Board, error) {
	var x domain.Board
	var ch sql.NullInt64
	var token sql.NullString
	var vis string
	var first, untouched int
	var created, modified int64
	err := r.Scan(&x.ID, &x.UserID, &ch, &x.Name, &x.Desc, &vis, &token, &x.BgImage, &x.ChartHeight, &first, &untouched, &x.Score, &created, &modified)
	if err != nil {
		return x, notFound(err)
	}
	x.Channel, x.ViewToken = ch.Int64, token.String
	x.Visibility = domain.Visibility(vis)
	x.FirstTime, x.AutoUntouched = first != 0, untouched != 0
	x.Created, x.Modified = fromMs(created), fromMs(modified)
	return x, nil
}

func scanChart(r scanner) (domain.Chart, error) {
	var c domain.Chart
	var info, opts string
	var created, modified int64
	err := r.Scan(&c.ID, &c.BoardID, &c.UserID, &c.Channel, &info, &c.Type, &c.Name, &c.Left, &c.Top, &c.Width, &opts, &created, &modified)
	if err != nil {
		return c, notFound(err)
	}
	c.InfoType, c.Opts = domain.InfoType(info), []byte(opts)
	c.Created, c.Modified = fromMs(created), fromMs(modified)
	return c, nil
}

func scanKiosk(r scanner) (domain.KioskLink, error) {
	var k domain.KioskLink
	var created int64
	var expires, revoked sql.NullInt64
	if err := r.Scan(&k.ID, &k.TokenHash, &k.BoardID, &k.Label, &created, &expires, &revoked); err != nil {
		return k, notFound(err)
	}
	k.Created, k.Expires, k.RevokedAt = fromMs(created), timePtr(expires), timePtr(revoked)
	return k, nil
}
