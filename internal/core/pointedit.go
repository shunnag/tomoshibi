// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package core

import (
	"context"
	"unicode/utf8"

	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
)

// MaxCommentRunes is the longest point comment in code points (SPEC 2.5,
// 4.7 list).
const MaxCommentRunes = 64

// Annotate changes the comment and/or the hide flag of the row addressed
// by (created, seq) of a channel the actor may change (owner or
// administrator, not a viewer) and returns the row as stored afterwards. cmnt "" removes
// the comment; nil members stay unchanged. A row that does not exist, and
// a channel the actor may not manage, are ErrNotFound.
func (s *PointService) Annotate(ctx context.Context, a domain.Actor, ch, created, seq int64, cmnt *string, hide *bool) (domain.Point, error) {
	c, err := changeable(ctx, s.store, a, ch)
	if err != nil {
		return domain.Point{}, err
	}
	if cmnt != nil && utf8.RuneCountInString(*cmnt) > MaxCommentRunes {
		return domain.Point{}, domain.Invalid("comment", "too_long", "at most 64 characters")
	}
	if cmnt != nil || hide != nil {
		ok, err := s.store.Points().AnnotateRow(ctx, c.ID, created, seq, store.Annotation{Cmnt: cmnt, Hide: hide})
		if err != nil {
			return domain.Point{}, err
		}
		if !ok {
			return domain.Point{}, ErrNotFound
		}
	}
	return pointAt(ctx, s.store, c.ID, created, seq)
}

// pointAt returns the row (created, seq) of channel ch.
func pointAt(ctx context.Context, st store.Store, ch, created, seq int64) (domain.Point, error) {
	rows, err := st.Points().Query(ctx, store.PointQuery{Channel: ch, From: created, To: created})
	if err != nil {
		return domain.Point{}, err
	}
	for _, p := range rows {
		if p.Seq == seq {
			return p, nil
		}
	}
	return domain.Point{}, ErrNotFound
}
