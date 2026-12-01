package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

type AccountDay struct {
	Day              string `json:"day"`
	Upload           int64  `json:"upload"`
	Download         int64  `json:"download"`
	ImportedUpload   int64  `json:"imported_upload"`
	ImportedDownload int64  `json:"imported_download"`
}

type CycleChange struct {
	At     time.Time `json:"at"`
	Before int64     `json:"before"`
	After  int64     `json:"after"`
	Source string    `json:"source"`
}

type AccountStatement struct {
	TimeZone         string        `json:"timezone"`
	Strategy         string        `json:"strategy"`
	From             string        `json:"from"`
	Until            string        `json:"until"`
	PeriodStart      string        `json:"period_start"`
	Used             int64         `json:"used"`
	MonthTotal       int64         `json:"month_total"`
	LocalUpload      int64         `json:"local_upload"`
	LocalDownload    int64         `json:"local_download"`
	ImportedUpload   int64         `json:"imported_upload"`
	ImportedDownload int64         `json:"imported_download"`
	LastPull         *time.Time    `json:"last_pull"`
	LastHTTP         *int          `json:"last_http"`
	LastConnection   *time.Time    `json:"last_connection"`
	LastNode         string        `json:"last_node"`
	Days             []AccountDay  `json:"days"`
	HasMore          bool          `json:"has_more"`
	Cycles           []CycleChange `json:"cycles"`
}

func (s *Store) AccountStatement(ctx context.Context, id string, page int) (AccountStatement, error) {
	result := AccountStatement{Days: []AccountDay{}, Cycles: []CycleChange{}}
	// Read usage, retained detail and cycle changes at a single committed
	// point even when an Agent uploads traffic between these queries.
	ctx, tx, err := s.BeginRequest(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return result, err
	}
	defer tx.Rollback(ctx)
	location := loadTrafficLocation(s.SettingString(ctx, "site", "timezone", "Asia/Shanghai"))
	now := time.Now().In(location)
	result.TimeZone = location.String()
	result.Until = now.Format(time.DateOnly)
	var nextMonth string
	result.PeriodStart, nextMonth, _ = trafficMonthBounds(now, location)
	retention := s.SettingInt(ctx, "retention", "traffic_days", 90, 1)
	result.From = now.AddDate(0, 0, -retention).Format(time.DateOnly)
	if result.From > result.PeriodStart {
		result.From = result.PeriodStart
	}
	err = s.pool.QueryRow(ctx, `SELECT COALESCE(p.reset_strategy,'never'),u.traffic_used_bytes,a.created_at,a.status_code,i.last_seen_at,COALESCE(i.last_node_name,'')
		FROM users u LEFT JOIN plans p ON p.id=u.plan_id
		LEFT JOIN LATERAL (SELECT created_at,status_code FROM subscription_access_events WHERE user_id=u.id ORDER BY created_at DESC,id DESC LIMIT 1) a ON true
		LEFT JOIN LATERAL (SELECT last_seen_at,last_node_name FROM user_access_ips WHERE user_id=u.id ORDER BY last_seen_at DESC,ip_address LIMIT 1) i ON true
		WHERE u.id=$1 AND u.status<>'archived'`, id).Scan(&result.Strategy, &result.Used, &result.LastPull, &result.LastHTTP, &result.LastConnection, &result.LastNode)
	if errors.Is(err, pgx.ErrNoRows) {
		return result, ErrNotFound
	}
	if err != nil {
		return result, err
	}
	const sources = `WITH detail AS (
		SELECT day,upload_bytes AS up,download_bytes AS down,0::bigint AS imported_up,0::bigint AS imported_down
		FROM traffic_daily WHERE user_id=$1 AND day BETWEEN $2::date AND $3::date
		UNION ALL SELECT day,0,0,upload_bytes,download_bytes FROM imported_user_traffic_daily
		WHERE user_id=$1 AND day BETWEEN $2::date AND $3::date)`
	err = s.pool.QueryRow(ctx, sources+` SELECT COALESCE(sum(up) FILTER (WHERE day <= $5::date),0),COALESCE(sum(down) FILTER (WHERE day <= $5::date),0),
		COALESCE(sum(imported_up) FILTER (WHERE day <= $5::date),0),COALESCE(sum(imported_down) FILTER (WHERE day <= $5::date),0),
		COALESCE(sum(up::numeric+down+imported_up+imported_down) FILTER (WHERE day >= $4::date AND day < $3::date),0) FROM detail`,
		id, result.From, nextMonth, result.PeriodStart, result.Until).Scan(&result.LocalUpload, &result.LocalDownload, &result.ImportedUpload, &result.ImportedDownload, &result.MonthTotal)
	if err != nil {
		return result, err
	}
	const size = 14
	// Each retained date yields at most one grouped row, even across nodes.
	offset := int64(min(max(page, 1)-1, max(retention, 31)/size+1)) * size
	rows, err := s.pool.Query(ctx, sources+` SELECT day::text,sum(up),sum(down),sum(imported_up),sum(imported_down)
		FROM detail GROUP BY day ORDER BY day DESC LIMIT 15 OFFSET $4`, id, result.From, result.Until, offset)
	if err != nil {
		return result, err
	}
	days, err := pgx.CollectRows(rows, pgx.RowToStructByPos[AccountDay])
	if err != nil {
		return result, err
	}
	if len(days) > size {
		result.HasMore = true
		days = days[:size]
	}
	result.Days = days
	rows, err = s.pool.Query(ctx, `SELECT changed_at,previous_used,next_used,source FROM user_quota_cycles
		WHERE user_id=$1 ORDER BY changed_at DESC,id DESC LIMIT 12`, id)
	if err != nil {
		return result, err
	}
	result.Cycles, err = pgx.CollectRows(rows, pgx.RowToStructByPos[CycleChange])
	if err != nil {
		return result, err
	}
	return result, tx.Commit(ctx)
}
