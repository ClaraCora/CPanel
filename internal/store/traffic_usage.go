package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// TrafficMonthInZone applies the same site timezone fallback and calendar
// boundaries to import checks as to the Hub's periodic reconciliation.
func TrafficMonthInZone(now time.Time, siteZone string) (string, string, time.Time) {
	return trafficMonthBounds(now, loadTrafficLocation(siteZone))
}

func trafficMonthBounds(now time.Time, location *time.Location) (string, string, time.Time) {
	if location == nil {
		location = loadTrafficLocation("")
	}
	localNow := now.In(location)
	monthStart := time.Date(localNow.Year(), localNow.Month(), 1, 0, 0, 0, 0, location)
	nextMonth := monthStart.AddDate(0, 1, 0)
	return monthStart.Format(time.DateOnly), nextMonth.Format(time.DateOnly), nextMonth
}

func (s *Store) ReconcileTrafficUsage(ctx context.Context) (int64, error) {
	return s.reconcileTrafficBatches(ctx, nil)
}

// Each run visits the bounded key space once, including low-ID accounts that
// the previous run skipped. The locks protect only one short batch, and the
// aggregate gets a fresh statement snapshot after those locks are acquired.
func (s *Store) reconcileTrafficBatches(ctx context.Context, skipped map[int64]bool) (int64, error) {
	location := loadTrafficLocation(s.SettingString(ctx, "site", "timezone", "Asia/Shanghai"))
	var ceiling, cursor, changed int64
	if err := s.pool.QueryRow(ctx, `SELECT COALESCE(max(agent_id),0) FROM users`).Scan(&ceiling); err != nil {
		return 0, err
	}
	for cursor < ceiling {
		rows, err := s.pool.Query(ctx, `SELECT agent_id FROM users WHERE status <> 'archived' AND agent_id > $1 AND agent_id <= $2 ORDER BY agent_id LIMIT 128`, cursor, ceiling)
		if err != nil {
			return changed, err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil || len(ids) == 0 {
			return changed, err
		}
		count, err := s.reconcileTrafficBatch(ctx, ids, location, skipped)
		if err != nil {
			return changed, err
		}
		changed += count
		cursor = ids[len(ids)-1]
	}
	return changed, nil
}

func (s *Store) reconcileTrafficBatch(ctx context.Context, candidates []int64, location *time.Location, skipped map[int64]bool) (int64, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	query := `SELECT agent_id,id FROM users WHERE agent_id=ANY($1) AND status <> 'archived' ORDER BY agent_id FOR NO KEY UPDATE`
	if skipped != nil {
		query += " SKIP LOCKED"
	}
	rows, err := tx.Query(ctx, query, candidates)
	if err != nil {
		return 0, err
	}
	type account struct {
		AgentID int64
		ID      string
	}
	accounts, err := pgx.CollectRows(rows, pgx.RowToStructByPos[account])
	if err != nil {
		return 0, err
	}
	ids := make([]string, 0, len(accounts))
	for _, u := range accounts {
		ids = append(ids, u.ID)
	}
	changed, err := reconcileLockedAccounts(ctx, tx, ids, location, true)
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	if skipped != nil && len(accounts) < len(candidates) {
		for _, id := range candidates {
			skipped[id] = true
		}
		for _, u := range accounts {
			delete(skipped, u.AgentID)
		}
	}
	return changed, nil
}

func reconcileLockedAccounts(ctx context.Context, tx pgx.Tx, ids []string, location *time.Location, notify bool) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	if _, err := tx.Exec(ctx, `SET LOCAL cpanel.quota_source='reconciliation'`); err != nil {
		return 0, err
	}
	start, end, reset := trafficMonthBounds(time.Now(), location)
	rows, err := tx.Query(ctx, `WITH monthly AS (
		SELECT user_id,sum(up::numeric+down)::bigint AS used FROM (
			SELECT user_id,upload_bytes AS up,download_bytes AS down FROM traffic_daily WHERE user_id=ANY($1) AND day >= $2::date AND day < $3::date
			UNION ALL SELECT user_id,upload_bytes,download_bytes FROM imported_user_traffic_daily WHERE user_id=ANY($1) AND day >= $2::date AND day < $3::date
		) detail GROUP BY user_id
	), expected AS (
		SELECT u.id,u.traffic_used_bytes AS old_used,COALESCE(u.traffic_limit_override_bytes,p.traffic_limit_bytes,0) AS quota,
			CASE WHEN p.reset_strategy='calendar_month' THEN COALESCE(m.used,0) ELSE u.traffic_used_bytes END AS used,
			CASE WHEN p.reset_strategy='calendar_month' THEN $4::timestamptz END AS reset_at
		FROM users u LEFT JOIN plans p ON p.id=u.plan_id LEFT JOIN monthly m ON m.user_id=u.id WHERE u.id=ANY($1)
	)
	UPDATE users u SET traffic_used_bytes=e.used,traffic_reset_at=e.reset_at FROM expected e WHERE u.id=e.id
		AND (u.traffic_used_bytes IS DISTINCT FROM e.used OR u.traffic_reset_at IS DISTINCT FROM e.reset_at)
		RETURNING u.id,(e.quota>0 AND e.old_used>=e.quota) IS DISTINCT FROM (e.quota>0 AND e.used>=e.quota)`, ids, start, end, reset)
	if err != nil {
		return 0, err
	}
	type correction struct {
		ID            string
		AccessChanged bool
	}
	corrections, err := pgx.CollectRows(rows, pgx.RowToStructByPos[correction])
	if err != nil {
		return 0, err
	}
	if notify {
		for _, c := range corrections {
			if c.AccessChanged {
				if err := notifyUserPublishedNodesTx(ctx, tx, c.ID); err != nil {
					return 0, err
				}
			}
		}
	}
	return int64(len(corrections)), nil
}

// recordUserTraffic runs after all users in the batch have been locked. Quota
// affects access, never acceptance of a final report from a previously allowed
// user; traffic accounting therefore intentionally does not use the quota CTE.
func recordUserTraffic(ctx context.Context, tx pgx.Tx, nodeID, machineID string, agentID int64, sampledAt, receivedAt time.Time, location *time.Location, traffic [2]int64) error {
	var userID string
	var before, quota int64
	err := tx.QueryRow(ctx, trafficAccountableUsersCTE+`
		SELECT u.id,u.traffic_used_bytes,u.traffic_limit_bytes FROM nodes n
		JOIN traffic_accountable_users u ON u.agent_id=$3
		WHERE n.id=$1 AND (
		 (n.status='published' AND n.machine_id=$2 AND EXISTS(SELECT 1 FROM access_group_nodes gn WHERE gn.node_id=n.id AND gn.access_group_id=u.access_group_id))
		 OR traffic_authorized_at(u.id,n.id,$2,$4)
		)`, nodeID, machineID, agentID, sampledAt).
		Scan(&userID, &before, &quota)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO traffic_daily(day,user_id,node_id,upload_bytes,download_bytes)
		VALUES($1::date,$2,$3,$4,$5)
		ON CONFLICT(day,user_id,node_id) DO UPDATE SET
		  upload_bytes=traffic_daily.upload_bytes+EXCLUDED.upload_bytes,
		  download_bytes=traffic_daily.download_bytes+EXCLUDED.download_bytes`,
		telemetryDay(sampledAt, location), userID, nodeID, traffic[0], traffic[1]); err != nil {
		return err
	}
	after, err := updateAccountUsage(ctx, tx, userID, receivedAt, location, traffic)
	if err != nil {
		return err
	}
	if quota > 0 && (before >= quota) != (after >= quota) {
		return notifyUserPublishedNodesTx(ctx, tx, userID)
	}
	return nil
}

// The caller holds the account row lock. A plan change recalculates the
// current period using the same totals as telemetry, with no additional bytes.
func updateAccountUsage(ctx context.Context, tx pgx.Tx, userID string, now time.Time, location *time.Location, delta [2]int64) (int64, error) {
	start, end, reset := trafficMonthBounds(now, location)
	var after int64
	err := tx.QueryRow(ctx, `WITH effective AS (
		SELECT u.id,p.reset_strategy FROM users u LEFT JOIN plans p ON p.id=u.plan_id WHERE u.id=$1
	), monthly AS (
		SELECT COALESCE(sum(upload_bytes::numeric+download_bytes),0)::bigint AS used_bytes FROM (
			SELECT upload_bytes,download_bytes FROM traffic_daily WHERE user_id=$1 AND day >= $4::date AND day < $5::date
			UNION ALL
			SELECT upload_bytes,download_bytes FROM imported_user_traffic_daily WHERE user_id=$1 AND day >= $4::date AND day < $5::date
		) combined
	)
	UPDATE users u SET traffic_used_bytes=CASE WHEN e.reset_strategy='calendar_month' THEN m.used_bytes ELSE u.traffic_used_bytes+$2+$3 END,
		traffic_reset_at=CASE WHEN e.reset_strategy='calendar_month' THEN $6::timestamptz ELSE NULL END
	FROM effective e,monthly m WHERE u.id=e.id RETURNING u.traffic_used_bytes`, userID, delta[0], delta[1], start, end, reset).
		Scan(&after)
	return after, err
}
