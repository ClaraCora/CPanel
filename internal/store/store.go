package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrTelemetryBatchTooLarge       = errors.New("telemetry event count exceeds limit")
	ErrTelemetryOverflow            = errors.New("traffic total exceeds representable range")
	ErrTelemetryBusy                = errors.New("telemetry admission limit reached")
	ErrNotFound                     = errors.New("resource not found")
	ErrConflict                     = errors.New("resource conflict")
	ErrIncompleteNodeRevision       = errors.New("historical node revision has no complete snapshot")
	ErrMachineHasNodes              = errors.New("machine still has nodes")
	ErrAccessGroupInUse             = errors.New("access group is still in use")
	ErrPlanInUse                    = errors.New("plan is still in use")
	ErrPlanUnavailable              = errors.New("plan is unavailable for new assignments")
	ErrUserExpiryInvalid            = errors.New("user expiry mode or date is invalid")
	ErrEditVersionConflict          = errors.New("resource configuration changed since it was loaded")
	ErrIdempotencyConflict          = errors.New("idempotency key was already used for another request")
	ErrIdempotencyExpired           = errors.New("idempotency key has expired")
	ErrRoutePolicyInUse             = errors.New("route policy is still in use")
	ErrRoutePolicyUnavailable       = errors.New("route policy is unavailable")
	ErrRoutePolicyScopeMismatch     = errors.New("route policy scope does not match node slot")
	ErrRouteOutboundUnavailable     = errors.New("route outbound is unavailable")
	ErrOutboundInUse                = errors.New("outbound is still in use")
	ErrOutboundKernelUnsupported    = errors.New("outbound does not support the node kernel")
	ErrOutboundKernelInvalid        = errors.New("outbound kernel support is invalid")
	ErrMachineUnavailable           = errors.New("machine is unavailable")
	ErrNodePortInUse                = errors.New("node port is already in use")
	ErrAgentNotConnected            = errors.New("agent has not connected")
	ErrAgentAlreadyNewer            = errors.New("installed Agent version is newer than target")
	ErrAgentReleaseChanged          = errors.New("agent release has changed")
	ErrAgentAlreadyLatest           = errors.New("agent is already latest")
	ErrAgentUpgradePending          = errors.New("agent upgrade is pending")
	ErrSubscriptionTokenUnavailable = errors.New("subscription token unavailable")
)

type Store struct {
	reconciliation reconciliationMonitor
	pool           *requestPool
}

func New(pool *pgxpool.Pool) *Store {
	return &Store{pool: &requestPool{base: pool}}
}

func (s *Store) Ping(ctx context.Context) error {
	return s.pool.Ping(ctx)
}

func mapError(err error) error {
	if err == nil {
		return nil
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505", "23503", "23514":
			return errors.Join(ErrConflict, err)
		}
	}
	return err
}
