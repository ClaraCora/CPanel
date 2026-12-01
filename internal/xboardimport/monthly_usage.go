package xboardimport

import (
	"context"
	"fmt"
	"strings"
	"time"

	"cpanel/internal/store"
	"github.com/jackc/pgx/v5"
)

type MissingBinding struct {
	GroupID string `json:"group_id"`
	NodeID  string `json:"node_id"`
}

type MonthlyDifference struct {
	UserID      string `json:"user_id"`
	SourceBytes int64  `json:"source_bytes"`
	DetailBytes int64  `json:"detail_bytes"`
	DeltaBytes  int64  `json:"detail_minus_source_bytes"`
}

// Only newly created accounts belong to this import transaction. Existing
// accounts can already contain traffic from live Agents and must stay untouched.
func verifyImportedMonthlyUsage(ctx context.Context, tx pgx.Tx, newUsers map[int64]bool, accept bool, result *Result) error {
	var zone string
	err := tx.QueryRow(ctx, `SELECT COALESCE((SELECT value #>> '{}' FROM settings WHERE section='site' AND key='timezone' AND jsonb_typeof(value)='string'),'Asia/Shanghai')`).Scan(&zone)
	if err != nil {
		return err
	}
	start, end, reset := store.TrafficMonthInZone(time.Now(), zone)
	ids := make([]string, 0, len(newUsers))
	for id := range newUsers {
		ids = append(ids, userID(id))
	}
	rows, err := tx.Query(ctx, `WITH details AS (
		SELECT user_id,upload_bytes,download_bytes FROM imported_user_traffic_daily WHERE user_id=ANY($1) AND day>=$2::date AND day<$3::date
		UNION ALL SELECT user_id,upload_bytes,download_bytes FROM traffic_daily WHERE user_id=ANY($1) AND day>=$2::date AND day<$3::date
	), amounts AS (
		SELECT u.id,u.traffic_used_bytes,COALESCE(sum(d.upload_bytes::numeric+d.download_bytes),0)::bigint AS total
		FROM users u JOIN plans p ON p.id=u.plan_id AND p.reset_strategy='calendar_month'
		LEFT JOIN details d ON d.user_id=u.id WHERE u.id=ANY($1) GROUP BY u.id
	)
	SELECT id,traffic_used_bytes,total,total-traffic_used_bytes FROM amounts WHERE traffic_used_bytes<>total ORDER BY id`, ids, start, end)
	if err != nil {
		return err
	}
	differences, err := pgx.CollectRows(rows, pgx.RowToStructByPos[MonthlyDifference])
	if err != nil {
		return err
	}
	result.MonthlyDifferences = differences
	if len(differences) > 0 && !accept {
		notices := make([]string, 0, len(differences))
		for _, change := range differences {
			notices = append(notices, fmt.Sprintf("%s source=%d detail=%d delta=%+d B", change.UserID, change.SourceBytes, change.DetailBytes, change.DeltaBytes))
		}
		return fmt.Errorf("target month %s to %s (exclusive): %s; complete the source daily records or use --accept-monthly-details", start, end, strings.Join(notices, ", "))
	}
	for _, change := range differences {
		if _, err := tx.Exec(ctx, `UPDATE users SET traffic_used_bytes=$2 WHERE id=$1`, change.UserID, change.DetailBytes); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `UPDATE users u SET traffic_reset_at=$2 FROM plans p WHERE u.id=ANY($1) AND p.id=u.plan_id AND p.reset_strategy='calendar_month' AND u.traffic_reset_at IS DISTINCT FROM $2`, ids, reset)
	return err
}
