package store

import (
	"context"
	"encoding/json"
	"errors"

	"cpanel/internal/domain"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type nodeApplicationData struct {
	Revision int    `json:"revision"`
	Status   string `json:"status"`
	Stage    string `json:"stage"`
	Error    string `json:"error"`
}

// Application results share the authenticated, idempotent telemetry transport,
// but ordinary metric/traffic reports can never acknowledge a configuration.
func recordNodeApplication(ctx context.Context, tx pgx.Tx, machineID string, event TelemetryEvent) error {
	var data nodeApplicationData
	if err := json.Unmarshal(event.Data, &data); err != nil {
		return fmt.Errorf("decode node application result: %w", err)
	}
	if event.NodeID <= 0 || data.Revision <= 0 {
		return fmt.Errorf("node application result requires node and revision")
	}
	if data.Status != "received" && data.Status != "applied" && data.Status != "failed" {
		return fmt.Errorf("invalid node application status")
	}
	data.Stage = strings.TrimSpace(data.Stage)
	if len(data.Stage) > 64 {
		return fmt.Errorf("node application stage is too long")
	}
	message := strings.TrimSpace(data.Error)
	if len([]rune(message)) > 1000 {
		message = string([]rune(message)[:1000])
	}
	if data.Status != "failed" {
		message = ""
	}
	sampledAt := boundedTelemetryTime(event.OccurredAt, time.Now().UTC())
	// A delayed result for an older revision may confirm that older runtime,
	// but cannot fill or erase the current desired revision's result. Replayed
	// received events likewise cannot downgrade a successful/failed attempt.
	_, err := tx.Exec(ctx, `UPDATE nodes SET
		received_revision=GREATEST(received_revision,$3),
		applied_revision=CASE WHEN $4='applied' THEN GREATEST(applied_revision,$3) ELSE applied_revision END,
		attempted_revision=GREATEST(attempted_revision,$3),
		apply_status=CASE WHEN $3=current_revision AND $3>=attempted_revision AND
		  (($4='received' AND $3>applied_revision AND ($3>attempted_revision OR apply_status NOT IN ('failed','applied')))
		   OR ($4='failed' AND $3>applied_revision)
		   OR $4='applied') THEN $4 ELSE apply_status END,
		apply_stage=CASE WHEN $3=current_revision AND $3>=attempted_revision AND
		  (($4='received' AND $3>applied_revision AND ($3>attempted_revision OR apply_status NOT IN ('failed','applied')))
		   OR ($4='failed' AND $3>applied_revision)
		   OR $4='applied') THEN $5 ELSE apply_stage END,
		last_error=CASE WHEN $3=current_revision AND $3>=attempted_revision AND
		  (($4='failed' AND $3>applied_revision) OR $4='applied' OR ($4='received' AND $3>attempted_revision))
		  THEN $6 ELSE last_error END,
		last_report_at=GREATEST(COALESCE(LEAST(last_report_at,now()),'epoch'::timestamptz),LEAST($7,now())),
		updated_at=now()
		WHERE machine_id=$1 AND agent_id=$2 AND status='published' AND $3<=current_revision`,
		machineID, event.NodeID, data.Revision, data.Status, data.Stage, message, sampledAt)
	return err
}

// RetryNodeApplication assigns a new revision to the live configuration. Agent
// acknowledgments identify revisions, so a late result cannot resolve this attempt.
func (s *Store) RetryNodeApplication(ctx context.Context, id, adminID string, failedRevision int) (domain.Node, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.Node{}, err
	}
	defer tx.Rollback(ctx)
	if err := lockResourceConsistencyTx(ctx, tx); err != nil {
		return domain.Node{}, err
	}
	var machineID string
	var agentID int64
	var revision int
	err = tx.QueryRow(ctx, `UPDATE nodes SET current_revision=current_revision+1,
    apply_status='', apply_stage='', last_error='', updated_at=now()
    WHERE id=$1 AND status='published' AND current_revision=$2 AND attempted_revision=$2
      AND applied_revision<current_revision AND apply_status='failed'
    RETURNING machine_id,agent_id,current_revision`, id, failedRevision).Scan(&machineID, &agentID, &revision)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Node{}, ErrEditVersionConflict
	}
	if err != nil {
		return domain.Node{}, err
	}
	if err := captureNodeSnapshot(ctx, tx, id, adminID); err != nil {
		return domain.Node{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE node_revisions SET retry_of=$3 WHERE node_id=$1 AND revision=$2`, id, revision, failedRevision); err != nil {
		return domain.Node{}, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO control_changes(machine_id,node_id,event_type,revision,payload)
     VALUES ($1,$2,'node.spec.replace',$3,jsonb_build_object('node_id',$4::bigint,'retry_of',$5::int))`,
		machineID, id, revision, agentID, failedRevision); err != nil {
		return domain.Node{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Node{}, err
	}
	return s.GetNode(ctx, id)
}
