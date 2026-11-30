// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package sqlite

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
)

type boards struct{ d *DB }

const boardCols = "id, user_id, ch, name, descr, visibility, view_token, bgimage, chart_height, first_time, auto_untouched, score, created, modified"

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
	var chv any
	if ch != 0 {
		chv = ch
	}
	now := ms(b.Now)
	_, err := tx.ExecContext(ctx, `INSERT INTO boards(id, user_id, ch, name, descr, visibility, bgimage, chart_height, first_time, auto_untouched, created, modified)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, userID, chv, b.Name, b.Desc, string(vis), b.BgImage, h, b2i(b.FirstTime), b2i(b.AutoUntouched), now, now)
	if err != nil && isConstraint(err) {
		return fmt.Errorf("%w: board id %d in use", store.ErrConflict, id)
	}
	return err
}

func (b boards) Get(ctx context.Context, id int64) (domain.Board, error) {
	return scanBoard(b.d.db.QueryRowContext(ctx, "SELECT "+boardCols+" FROM boards WHERE id = ?", id))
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
