package store

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

type ReconciliationStatus struct {
	LastSuccess   *time.Time `json:"last_success"`
	LastFailure   *time.Time `json:"last_failure"`
	LastError     string     `json:"last_error"`
	Skipped       int        `json:"skipped"`
	OldestPending *time.Time `json:"oldest_pending"`
	Changed       int64      `json:"changed"`
}

type reconciliationMonitor struct {
	sync.RWMutex
	pending map[int64]time.Time
	status  ReconciliationStatus
}

func (s *Store) ScheduledTrafficReconciliation(ctx context.Context) (int64, error) {
	skipped := make(map[int64]bool)
	count, err := s.reconcileTrafficBatches(ctx, skipped)
	if errors.Is(err, context.Canceled) {
		return count, err
	}
	now := time.Now().UTC()
	s.reconciliation.Lock()
	defer s.reconciliation.Unlock()
	if err == nil {
		s.reconciliation.status.LastSuccess = &now
		s.reconciliation.status.Changed = count
		pending := make(map[int64]time.Time, len(skipped))
		var oldest *time.Time
		for id := range skipped {
			since, ok := s.reconciliation.pending[id]
			if !ok {
				since = now
			}
			pending[id] = since
			if oldest == nil || since.Before(*oldest) {
				oldest = &since
			}
		}
		s.reconciliation.pending = pending
		s.reconciliation.status.Skipped = len(skipped)
		s.reconciliation.status.OldestPending = oldest
	} else {
		s.reconciliation.status.LastFailure = &now
		reason := "数据库对账失败"
		var dbError *pgconn.PgError
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			reason = "数据库对账超时"
		case errors.As(err, &dbError):
			reason += "（SQLSTATE " + dbError.Code + "）"
		}
		s.reconciliation.status.LastError = reason + "，详情见该时间的 Hub 日志"
	}
	return count, err
}

func (s *Store) TrafficReconciliationStatus() ReconciliationStatus {
	s.reconciliation.RLock()
	defer s.reconciliation.RUnlock()
	return s.reconciliation.status
}
