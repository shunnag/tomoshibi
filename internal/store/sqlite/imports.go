// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
)

type imports struct{ d *DB }

const batchCols = "id, user_id, ch, sha256, filename, rows, state, created"

func (i imports) CreateBatch(ctx context.Context, x domain.ImportBatch) (domain.ImportBatch, error) {
	state := x.State
	if state == "" {
		state = domain.ImportPreview
	}
	var id int64
	err := i.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "INSERT INTO import_batches(user_id, ch, sha256, filename, rows, state, created) VALUES (?, ?, ?, ?, ?, ?, ?)",
			x.UserID, x.Channel, x.SHA256, x.Filename, x.Rows, string(state), ms(x.Created))
		if err != nil {
			if isConstraint(err) {
				return fmt.Errorf("%w: file already imported into channel %d", store.ErrConflict, x.Channel)
			}
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	if err != nil {
		return domain.ImportBatch{}, err
	}
	return i.Batch(ctx, id)
}

func (i imports) Batch(ctx context.Context, id int64) (domain.ImportBatch, error) {
	var b domain.ImportBatch
	var state string
	var created int64
	err := i.d.db.QueryRowContext(ctx, "SELECT "+batchCols+" FROM import_batches WHERE id = ?", id).
		Scan(&b.ID, &b.UserID, &b.Channel, &b.SHA256, &b.Filename, &b.Rows, &state, &created)
	if err != nil {
		return b, notFound(err)
	}
	b.State, b.Created = domain.ImportState(state), fromMs(created)
	return b, nil
}

// AppendRows stores rows tagged with the batch. They bypass limits, the day
// counter and LastPost. A row without Received gets the batch's creation
// time as arrival. With skipDuplicates a row whose created, d1..d8,
// location and comment equal an existing row of the channel is skipped.
func (i imports) AppendRows(ctx context.Context, batchID int64, rows []domain.Point, skipDuplicates bool) (int64, error) {
	var stored int64
	err := i.d.write(ctx, len(rows), func(ctx context.Context, tx *sql.Tx) error {
		stored = 0
		var ch, created int64
		var state string
		if err := tx.QueryRowContext(ctx, "SELECT ch, state, created FROM import_batches WHERE id = ?", batchID).Scan(&ch, &state, &created); err != nil {
			return notFound(err)
		}
		if state == string(domain.ImportRolledBack) {
			return fmt.Errorf("%w: import batch %d was rolled back", store.ErrConflict, batchID)
		}
		ins, err := tx.PrepareContext(ctx, insertPointSQL)
		if err != nil {
			return err
		}
		defer func() { _ = ins.Close() }()
		var dup *sql.Stmt
		if skipDuplicates {
			if dup, err = tx.PrepareContext(ctx, `SELECT EXISTS (SELECT 1 FROM points WHERE ch = ? AND ts = ?
				AND d1 IS ? AND d2 IS ? AND d3 IS ? AND d4 IS ? AND d5 IS ? AND d6 IS ? AND d7 IS ? AND d8 IS ?
				AND lat IS ? AND lng IS ? AND cmnt IS ?)`); err != nil {
				return err
			}
			defer func() { _ = dup.Close() }()
		}
		for _, p := range rows {
			p.Channel, p.Batch = ch, batchID
			if p.Received == 0 {
				p.Received = created
			}
			if dup != nil {
				a := pointArgs(&p) // ch, ts, seq, rcv, d1..d8, lat, lng, cmnt, hide, batch
				var exists int
				if err := dup.QueryRowContext(ctx, append([]any{a[0], a[1]}, a[4:15]...)...).Scan(&exists); err != nil {
					return err
				}
				if exists != 0 {
					continue
				}
			}
			seq, err := i.d.nextSeq(ctx, tx, 1)
			if err != nil {
				return err
			}
			p.Seq = seq
			if _, err := ins.ExecContext(ctx, pointArgs(&p)...); err != nil {
				return err
			}
			stored++
		}
		_, err = tx.ExecContext(ctx, "UPDATE import_batches SET rows = rows + ? WHERE id = ?", stored, batchID)
		return err
	})
	return stored, err
}

func (i imports) Commit(ctx context.Context, batchID int64) error {
	return i.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		var state string
		if err := tx.QueryRowContext(ctx, "SELECT state FROM import_batches WHERE id = ?", batchID).Scan(&state); err != nil {
			return notFound(err)
		}
		if state == string(domain.ImportRolledBack) {
			return fmt.Errorf("%w: import batch %d was rolled back", store.ErrConflict, batchID)
		}
		_, err := tx.ExecContext(ctx, "UPDATE import_batches SET state = 'committed' WHERE id = ?", batchID)
		return err
	})
}

// PreviewBatches returns the batches in the preview state, by id.
func (i imports) PreviewBatches(ctx context.Context) ([]domain.ImportBatch, error) {
	rows, err := i.d.db.QueryContext(ctx, "SELECT "+batchCols+" FROM import_batches WHERE state = 'preview' ORDER BY id")
	if err != nil {
		return nil, err
	}
	out := []domain.ImportBatch{}
	for rows.Next() {
		var b domain.ImportBatch
		var state string
		var created int64
		if err := rows.Scan(&b.ID, &b.UserID, &b.Channel, &b.SHA256, &b.Filename, &b.Rows, &state, &created); err != nil {
			_ = rows.Close()
			return nil, err
		}
		b.State, b.Created = domain.ImportState(state), fromMs(created)
		out = append(out, b)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	return out, nil
}

// BatchBySHA returns the channel's batch of a file.
func (i imports) BatchBySHA(ctx context.Context, ch int64, sha []byte) (domain.ImportBatch, error) {
	var id int64
	if err := i.d.db.QueryRowContext(ctx, "SELECT id FROM import_batches WHERE ch = ? AND sha256 = ?", ch, sha).Scan(&id); err != nil {
		return domain.ImportBatch{}, notFound(err)
	}
	return i.Batch(ctx, id)
}

// DeleteBatch removes a batch that is not committed, with its rows.
func (i imports) DeleteBatch(ctx context.Context, batchID int64) error {
	return i.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		var ch int64
		var state string
		if err := tx.QueryRowContext(ctx, "SELECT ch, state FROM import_batches WHERE id = ?", batchID).Scan(&ch, &state); err != nil {
			return notFound(err)
		}
		if state == string(domain.ImportCommitted) {
			return fmt.Errorf("%w: import batch %d is committed", store.ErrConflict, batchID)
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM points WHERE ch = ? AND batch = ?", ch, batchID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM import_batches WHERE id = ?", batchID)
		return err
	})
}

// Rollback deletes every row of the batch and marks it rolled back.
func (i imports) Rollback(ctx context.Context, batchID int64) error {
	return i.d.write(ctx, 0, func(ctx context.Context, tx *sql.Tx) error {
		var ch int64
		if err := tx.QueryRowContext(ctx, "SELECT ch FROM import_batches WHERE id = ?", batchID).Scan(&ch); err != nil {
			return notFound(err)
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM points WHERE ch = ? AND batch = ?", ch, batchID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "UPDATE import_batches SET state = 'rolled_back' WHERE id = ?", batchID)
		return err
	})
}
