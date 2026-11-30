// SPDX-License-Identifier: MIT OR Apache-2.0
// Copyright (c) 2026 shunnag

package sqlite

// Methods below are M0 stubs completed by milestone M1 work package W5
// (DESIGN 22). Each returns store.ErrNotImplemented.

import (
	"context"
	"time"

	"github.com/shunnag/tomoshibi/internal/domain"
	"github.com/shunnag/tomoshibi/internal/store"
)

type (
	sessions struct{ d *DB }
	points   struct{ d *DB }
	monitors struct{ d *DB }
	notify   struct{ d *DB }
	imports  struct{ d *DB }
)

func (u users) List(ctx context.Context, q store.UserQuery) ([]domain.User, int64, error) {
	return nil, 0, store.ErrNotImplemented
}
func (u users) Update(ctx context.Context, id int64, p store.UserPatch) (domain.User, error) {
	return domain.User{}, store.ErrNotImplemented
}
func (u users) Delete(ctx context.Context, id int64) error { return store.ErrNotImplemented }
func (u users) CreateToken(ctx context.Context, t domain.UserToken) error {
	return store.ErrNotImplemented
}
func (u users) ConsumeToken(ctx context.Context, hash []byte, kind domain.TokenKind, now time.Time) (domain.UserToken, error) {
	return domain.UserToken{}, store.ErrNotImplemented
}
func (s sessions) Create(ctx context.Context, x domain.Session) error { return store.ErrNotImplemented }
func (s sessions) Get(ctx context.Context, idHash []byte) (domain.Session, error) {
	return domain.Session{}, store.ErrNotImplemented
}
func (s sessions) Touch(ctx context.Context, idHash []byte, lastSeen, expires time.Time) error {
	return store.ErrNotImplemented
}
func (s sessions) Delete(ctx context.Context, idHash []byte) error { return store.ErrNotImplemented }
func (s sessions) ListByUser(ctx context.Context, userID int64) ([]domain.Session, error) {
	return nil, store.ErrNotImplemented
}
func (s sessions) DeleteByUser(ctx context.Context, userID int64, except []byte) (int64, error) {
	return 0, store.ErrNotImplemented
}
func (c channels) List(ctx context.Context, p store.Page) ([]domain.Channel, int64, error) {
	return nil, 0, store.ErrNotImplemented
}
func (c channels) CountByUser(ctx context.Context, userID int64) (int64, error) {
	return 0, store.ErrNotImplemented
}
func (c channels) Update(ctx context.Context, id int64, p store.ChannelPatch) (domain.Channel, error) {
	return domain.Channel{}, store.ErrNotImplemented
}
func (c channels) SetDeviceKeys(ctx context.Context, id int64, keys []string) error {
	return store.ErrNotImplemented
}
func (c channels) DeviceKeys(ctx context.Context, userID int64) ([]store.DeviceKey, error) {
	return nil, store.ErrNotImplemented
}
func (c channels) Delete(ctx context.Context, id int64) error { return store.ErrNotImplemented }
func (c channels) CountRejected(ctx context.Context, id int64, reason string) error {
	return store.ErrNotImplemented
}
func (p points) Ingest(ctx context.Context, b store.IngestBatch) (store.IngestOutcome, error) {
	return store.IngestOutcome{}, store.ErrNotImplemented
}
func (p points) Query(ctx context.Context, q store.PointQuery) ([]domain.Point, error) {
	return nil, store.ErrNotImplemented
}
func (p points) Scan(ctx context.Context, q store.ScanQuery, fn func(domain.Point) error) error {
	return store.ErrNotImplemented
}
func (p points) Annotate(ctx context.Context, ch, created int64, a store.Annotation) (bool, error) {
	return false, store.ErrNotImplemented
}
func (p points) AnnotateRow(ctx context.Context, ch, created, seq int64, a store.Annotation) (bool, error) {
	return false, store.ErrNotImplemented
}
func (p points) DeleteAll(ctx context.Context, ch int64) (int64, error) {
	return 0, store.ErrNotImplemented
}
func (p points) Prune(ctx context.Context, r store.PruneRequest) (int64, error) {
	return 0, store.ErrNotImplemented
}
func (p points) Count(ctx context.Context, ch int64) (int64, error) {
	return 0, store.ErrNotImplemented
}
func (b boards) Create(ctx context.Context, x store.BoardCreate) (domain.Board, error) {
	return domain.Board{}, store.ErrNotImplemented
}
func (b boards) ListByUser(ctx context.Context, userID int64) ([]domain.Board, error) {
	return nil, store.ErrNotImplemented
}
func (b boards) ListByVisibility(ctx context.Context, vis []domain.Visibility, p store.Page) ([]domain.Board, int64, error) {
	return nil, 0, store.ErrNotImplemented
}
func (b boards) Update(ctx context.Context, id int64, p store.BoardPatch) (domain.Board, error) {
	return domain.Board{}, store.ErrNotImplemented
}
func (b boards) Delete(ctx context.Context, id int64) error { return store.ErrNotImplemented }
func (b boards) EnsureDefault(ctx context.Context, ch int64, create store.BoardCreate) (domain.Board, bool, error) {
	return domain.Board{}, false, store.ErrNotImplemented
}
func (b boards) GenerateDefaultCharts(ctx context.Context, boardID int64, charts []store.ChartCreate) (bool, error) {
	return false, store.ErrNotImplemented
}
func (b boards) Repoint(ctx context.Context, ch, boardID int64) (int64, error) {
	return 0, store.ErrNotImplemented
}
func (b boards) SetLayout(ctx context.Context, boardID int64, chartHeight *int, tiles []store.TilePos, now time.Time) error {
	return store.ErrNotImplemented
}
func (b boards) TouchScore(ctx context.Context, ch, score int64) error {
	return store.ErrNotImplemented
}
func (b boards) ByViewToken(ctx context.Context, token string) (domain.Board, error) {
	return domain.Board{}, store.ErrNotImplemented
}
func (b boards) ChartsChannel(ctx context.Context, boardID, ch int64) (bool, error) {
	return false, store.ErrNotImplemented
}
func (b boards) ChannelOnPublicBoard(ctx context.Context, ch int64) (bool, error) {
	return false, store.ErrNotImplemented
}
func (b boards) CreateChart(ctx context.Context, c store.ChartCreate) (domain.Chart, error) {
	return domain.Chart{}, store.ErrNotImplemented
}
func (b boards) Chart(ctx context.Context, id int64) (domain.Chart, error) {
	return domain.Chart{}, store.ErrNotImplemented
}
func (b boards) Charts(ctx context.Context, boardID int64) ([]domain.Chart, error) {
	return nil, store.ErrNotImplemented
}
func (b boards) UpdateChart(ctx context.Context, id int64, p store.ChartPatch) (domain.Chart, error) {
	return domain.Chart{}, store.ErrNotImplemented
}
func (b boards) DeleteChart(ctx context.Context, id int64) error { return store.ErrNotImplemented }
func (b boards) CountChartsByChannel(ctx context.Context, ch int64) (int64, error) {
	return 0, store.ErrNotImplemented
}
func (b boards) CreateKioskLink(ctx context.Context, k domain.KioskLink) (domain.KioskLink, error) {
	return domain.KioskLink{}, store.ErrNotImplemented
}
func (b boards) KioskLinks(ctx context.Context, boardID int64) ([]domain.KioskLink, error) {
	return nil, store.ErrNotImplemented
}
func (b boards) KioskLinkByHash(ctx context.Context, hash []byte) (domain.KioskLink, error) {
	return domain.KioskLink{}, store.ErrNotImplemented
}
func (b boards) RevokeKioskLink(ctx context.Context, id int64, at time.Time) error {
	return store.ErrNotImplemented
}
func (m monitors) Alive(ctx context.Context, ch int64) (domain.Monitor, error) {
	return domain.Monitor{}, store.ErrNotImplemented
}
func (m monitors) PutAlive(ctx context.Context, ch int64, x store.MonitorSpec) (domain.Monitor, error) {
	return domain.Monitor{}, store.ErrNotImplemented
}
func (m monitors) DeleteAlive(ctx context.Context, ch int64) error { return store.ErrNotImplemented }
func (m monitors) DataRules(ctx context.Context, ch int64) ([]domain.Monitor, error) {
	return nil, store.ErrNotImplemented
}
func (m monitors) AddDataRule(ctx context.Context, ch int64, x store.MonitorSpec) (domain.Monitor, error) {
	return domain.Monitor{}, store.ErrNotImplemented
}
func (m monitors) UpdateDataRule(ctx context.Context, ch int64, index int, x store.MonitorSpec) (domain.Monitor, error) {
	return domain.Monitor{}, store.ErrNotImplemented
}
func (m monitors) DeleteDataRule(ctx context.Context, ch int64, index int) error {
	return store.ErrNotImplemented
}
func (m monitors) ListByUser(ctx context.Context, userID int64) ([]domain.Monitor, error) {
	return nil, store.ErrNotImplemented
}
func (m monitors) ListActive(ctx context.Context, kind domain.MonitorKind) ([]domain.Monitor, error) {
	return nil, store.ErrNotImplemented
}
func (m monitors) SetLatch(ctx context.Context, id int64, notified bool, armedAt *time.Time, now time.Time) error {
	return store.ErrNotImplemented
}
func (n notify) CreateTarget(ctx context.Context, t store.TargetCreate) (domain.NotifyTarget, error) {
	return domain.NotifyTarget{}, store.ErrNotImplemented
}
func (n notify) Target(ctx context.Context, id int64) (domain.NotifyTarget, error) {
	return domain.NotifyTarget{}, store.ErrNotImplemented
}
func (n notify) Targets(ctx context.Context, userID int64) ([]domain.NotifyTarget, error) {
	return nil, store.ErrNotImplemented
}
func (n notify) UpdateTarget(ctx context.Context, id int64, p store.TargetPatch) (domain.NotifyTarget, error) {
	return domain.NotifyTarget{}, store.ErrNotImplemented
}
func (n notify) DeleteTarget(ctx context.Context, id int64) error { return store.ErrNotImplemented }
func (n notify) Enqueue(ctx context.Context, item domain.OutboxItem) (int64, error) {
	return 0, store.ErrNotImplemented
}
func (n notify) Due(ctx context.Context, now time.Time, limit int) ([]domain.OutboxItem, error) {
	return nil, store.ErrNotImplemented
}
func (n notify) MarkSent(ctx context.Context, id int64, at time.Time) error {
	return store.ErrNotImplemented
}
func (n notify) MarkFailed(ctx context.Context, id int64, attempts int, next time.Time, lastErr string, final bool) error {
	return store.ErrNotImplemented
}
func (n notify) Log(ctx context.Context, targetID int64, limit int) ([]domain.OutboxItem, error) {
	return nil, store.ErrNotImplemented
}
func (i imports) CreateBatch(ctx context.Context, x domain.ImportBatch) (domain.ImportBatch, error) {
	return domain.ImportBatch{}, store.ErrNotImplemented
}
func (i imports) Batch(ctx context.Context, id int64) (domain.ImportBatch, error) {
	return domain.ImportBatch{}, store.ErrNotImplemented
}
func (i imports) AppendRows(ctx context.Context, batchID int64, rows []domain.Point, skipDuplicates bool) (int64, error) {
	return 0, store.ErrNotImplemented
}
func (i imports) Commit(ctx context.Context, batchID int64) error   { return store.ErrNotImplemented }
func (i imports) Rollback(ctx context.Context, batchID int64) error { return store.ErrNotImplemented }
