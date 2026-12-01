package xboardimport

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/jackc/pgx/v5"
)

const DefaultTimezone = "Asia/Shanghai"

func (o Options) validate() (*time.Location, error) {
	zone := o.SourceTimezone
	if zone == "" {
		zone = DefaultTimezone
	}
	if zone == "Local" {
		return nil, fmt.Errorf("--source-timezone must name the source site's time zone")
	}
	location, err := time.LoadLocation(zone)
	if err != nil {
		return nil, fmt.Errorf("--source-timezone: %w", err)
	}
	if o.StatsOnly {
		if o.AcceptMonthlyDetails {
			return nil, fmt.Errorf("--accept-monthly-details applies only to full imports")
		}
		if len(o.PlanReset) > 0 {
			return nil, fmt.Errorf("--plan-reset applies only to full imports")
		}
		for _, day := range []string{o.From, o.To} {
			if _, err := time.Parse(time.DateOnly, day); err != nil {
				return nil, fmt.Errorf("--stats-only requires both --from and --to as YYYY-MM-DD")
			}
		}
		if o.From > o.To {
			return nil, fmt.Errorf("--from must precede or equal --to")
		}
	} else if o.From != "" || o.To != "" {
		return nil, fmt.Errorf("date bounds require --stats-only")
	}
	for id, strategy := range o.PlanReset {
		if id < 1 || (strategy != "calendar_month" && strategy != "never") {
			return nil, fmt.Errorf("invalid reset mapping for plan %d: %q", id, strategy)
		}
	}
	return location, nil
}

// The first committed history pins the business-day interpretation. Concurrent
// first imports with different time zones must never both commit their daily rows.
func historyTimezone(ctx context.Context, tx pgx.Tx, requested string) (string, error) {
	var pinned string
	err := tx.QueryRow(ctx, `SELECT timezone FROM xboard_history_timezone WHERE singleton`).Scan(&pinned)
	if errors.Is(err, pgx.ErrNoRows) {
		if requested == "" {
			return DefaultTimezone, nil
		}
		return requested, nil
	}
	if err != nil {
		return "", err
	}
	if requested != "" && pinned != requested {
		return "", fmt.Errorf("XBoard history already uses %s; requested --source-timezone %s would reinterpret recorded days", pinned, requested)
	}
	return pinned, nil
}

type PlanReset struct {
	ID       int64  `json:"source_id"`
	Source   string `json:"source_method"`
	Target   string `json:"target_strategy,omitempty"`
	Explicit bool   `json:"explicit,omitempty"`
}

// Only these static SQL expressions can enter the SELECT for different SQLite schemas.
func sourceResetFields(ctx context.Context, source *sql.Tx) (string, string, error) {
	var hasColumn, hasSettings bool
	err := source.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pragma_table_info('v2_plan') WHERE name='reset_traffic_method'),EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name='v2_settings')`).Scan(&hasColumn, &hasSettings)
	if err != nil {
		return "", "", err
	}
	column := "reset_traffic_method"
	if !hasColumn {
		column = "'unknown (missing reset_traffic_method column)'"
	}
	// XBoard uses the anniversary-based monthly strategy when the setting is absent.
	systemMethod := "1"
	if hasSettings {
		var setting sql.NullString
		err := source.QueryRowContext(ctx, `SELECT value FROM v2_settings WHERE name='reset_traffic_method'`).Scan(&setting)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return "", "", err
		}
		if setting.Valid {
			systemMethod = strings.TrimSpace(setting.String)
			var quoted string
			if strings.HasPrefix(systemMethod, "\"") && json.Unmarshal([]byte(systemMethod), &quoted) == nil {
				systemMethod = quoted
			}
		}
	}
	return column, systemMethod, nil
}

func resolvePlanReset(id int64, source sql.NullString, system, override string) PlanReset {
	method := strings.TrimSpace(source.String)
	mapping := PlanReset{ID: id, Source: method}
	if !source.Valid {
		method = system
		mapping.Source = "system=" + system
	}
	switch method {
	case "0":
		mapping.Target = "calendar_month"
	case "2":
		mapping.Target = "never"
	}
	if override != "" {
		mapping.Target = override
		mapping.Explicit = true
	}
	return mapping
}

// An unzoned value is a wall-clock date in the source site. A Unix timestamp or
// zoned timestamp is an instant and must be converted before selecting its day.
func businessDay(value any, location *time.Location) (string, error) {
	if data, ok := value.([]byte); ok {
		value = string(data)
	}
	if text, ok := value.(string); ok {
		for _, layout := range []string{time.DateOnly, "2006-01-02 15:04:05", "2006-01-02T15:04:05"} {
			if wall, err := time.ParseInLocation(layout, strings.TrimSpace(text), location); err == nil {
				return wall.Format(time.DateOnly), nil
			}
		}
	}
	if instant := nullableSourceTime(value); instant != nil {
		return instant.In(location).Format(time.DateOnly), nil
	}
	return "", fmt.Errorf("invalid XBoard record_at %v", value)
}

func sourceNodeParents(ctx context.Context, source *sql.Tx, skipped map[int64]bool) (map[int64]int64, error) {
	rows, err := source.QueryContext(ctx, `SELECT id,COALESCE(parent_id,0),COALESCE(machine_id,0) FROM v2_server`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byID := map[int64]sourceNode{}
	for rows.Next() {
		var n sourceNode
		if err := rows.Scan(&n.ID, &n.ParentID, &n.MachineID); err != nil {
			return nil, err
		}
		byID[n.ID] = n
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	parents := map[int64]int64{}
	for id := range byID {
		root := rootNodeID(id, byID)
		if root != 0 && byID[root].MachineID != 0 && !skipped[root] {
			parents[id] = root
		}
	}
	return parents, nil
}

type dailyKey struct {
	id  int64
	day string
}
type dailyTraffic struct{ upload, download int64 }

func importStats(ctx context.Context, source *sql.Tx, tx pgx.Tx, location *time.Location, o Options, parents map[int64]int64, created map[int64]bool, userStats bool) (int, error) {
	query := `SELECT server_id,u,d,CAST(record_at AS TEXT) FROM v2_stat_server WHERE record_type='d'`
	insert := `INSERT INTO imported_node_traffic_daily(day,node_id,upload_bytes,download_bytes)
        SELECT $1::text::date,id,$3,$4 FROM nodes WHERE id=$2 ON CONFLICT DO NOTHING`
	destinationID := nodeID
	if userStats {
		query = `SELECT s.user_id,s.u,s.d,CAST(s.record_at AS TEXT) FROM v2_stat_user s JOIN v2_user u ON u.id=s.user_id WHERE s.record_type='d' AND u.is_admin=0 ORDER BY s.user_id`
		insert = `INSERT INTO imported_user_traffic_daily(day,user_id,upload_bytes,download_bytes)
            SELECT $1::text::date,id,$3,$4 FROM users WHERE id=$2 ON CONFLICT DO NOTHING`
		destinationID = userID
	}
	if !o.StatsOnly && len(created) == 0 {
		return 0, nil
	}
	rows, err := source.QueryContext(ctx, query)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	totals := map[dailyKey]dailyTraffic{}
	count := 0
	flush := func() error {
		for key, total := range totals {
			change, err := tx.Exec(ctx, insert, key.day, destinationID(key.id), total.upload, total.download)
			if err != nil {
				return err
			}
			count += int(change.RowsAffected())
		}
		clear(totals)
		return nil
	}
	var previous int64
	for rows.Next() {
		var id, up, down int64
		var at any
		if err := rows.Scan(&id, &up, &down, &at); err != nil {
			return 0, err
		}
		if !userStats {
			id = parents[id]
		}
		if id == 0 || (!o.StatsOnly && !created[id]) {
			continue
		}
		// Rows for one subscriber are contiguous. Bound memory by that subscriber's history.
		if userStats && previous != id {
			if err := flush(); err != nil {
				return count, err
			}
			previous = id
		}
		day, err := businessDay(at, location)
		if err != nil {
			return 0, fmt.Errorf("%s: %w", destinationID(id), err)
		}
		if o.StatsOnly && (day < o.From || day > o.To) {
			continue
		}
		key := dailyKey{id, day}
		total := totals[key]
		if up < 0 || down < 0 || up > math.MaxInt64-total.upload || down > math.MaxInt64-total.download {
			return 0, fmt.Errorf("invalid traffic for %s on %s", destinationID(id), day)
		}
		total.upload += up
		total.download += down
		totals[key] = total
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if err := flush(); err != nil {
		return count, err
	}
	return count, nil
}
