package store

import (
	"context"
	"fmt"

	"cpanel/internal/domain"
	"github.com/jackc/pgx/v5"
)

type DailyTrafficGroup struct {
	domain.TrafficRank
	Imported domain.TrafficSummary `json:"imported"`
}

type DailyTrafficPage[T any] struct {
	Items    []T  `json:"items"`
	Page     int  `json:"page"`
	PageSize int  `json:"page_size"`
	Total    int  `json:"total"`
	HasMore  bool `json:"has_more"`
}

type DailyTrafficBreakdown struct {
	DailyTrafficPage[DailyTrafficGroup]
	Day       string                                `json:"day"`
	Chart     *domain.TrafficSummary                `json:"chart"`
	Dimension domain.TrafficSummary                 `json:"dimension_total"`
	Imported  domain.TrafficSummary                 `json:"imported"`
	Details   *DailyTrafficPage[domain.TrafficRank] `json:"details,omitempty"`
}

func (s *Store) DailyTrafficBreakdown(ctx context.Context, day, dimension, parent string, page, pageSize, detailPage int) (DailyTrafficBreakdown, error) {
	result := DailyTrafficBreakdown{
		Day: day,
		DailyTrafficPage: DailyTrafficPage[DailyTrafficGroup]{
			Items: []DailyTrafficGroup{}, Page: page, PageSize: pageSize,
		},
	}
	// Keep the chart, both levels of rows and their totals on one committed
	// snapshot while Agents are still writing today's ledger.
	ctx, tx, err := s.BeginRequest(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return result, err
	}
	defer tx.Rollback(ctx)

	samples, err := s.listDailyTraffic(ctx, 1, &day)
	if err != nil {
		return result, err
	}
	if len(samples) > 0 {
		sample := samples[0]
		result.Chart = &domain.TrafficSummary{
			UploadBytes: sample.UploadBytes, DownloadBytes: sample.DownloadBytes,
			TotalBytes: sample.UploadBytes + sample.DownloadBytes,
		}
	}

	// These SQL identifiers come only from the supported grouping choices.
	group, groupTable, child, childTable := "user_id", "users", "node_id", "nodes"
	importedTable := "imported_user_traffic_daily"
	if dimension == "node" {
		group, groupTable, child, childTable = child, childTable, group, groupTable
		importedTable = "imported_node_traffic_daily"
	}

	offset := int64(page-1) * int64(pageSize)
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
		WITH combined AS (
			SELECT %[1]s AS id, upload_bytes AS up, download_bytes AS down, 0::bigint AS imported_up, 0::bigint AS imported_down
			FROM traffic_daily WHERE day=$1::date
			UNION ALL
			SELECT %[1]s, upload_bytes, download_bytes, upload_bytes, download_bytes
			FROM %[2]s WHERE day=$1::date
		), grouped AS (
			SELECT id, sum(up) AS up, sum(down) AS down,
				sum(imported_up) AS imported_up, sum(imported_down) AS imported_down
			FROM combined GROUP BY id
		), totals AS (
			SELECT count(*) AS count, COALESCE(sum(up),0) AS up, COALESCE(sum(down),0) AS down,
				COALESCE(sum(imported_up),0) AS imported_up, COALESCE(sum(imported_down),0) AS imported_down
			FROM grouped
		), page AS (
			SELECT g.*, r.name FROM grouped g JOIN %[3]s r ON r.id=g.id
			ORDER BY g.up+g.down DESC, r.name, g.id LIMIT $2 OFFSET $3
		)
		SELECT t.count,t.up,t.down,t.imported_up,t.imported_down,p.id,p.name,
			COALESCE(p.up,0),COALESCE(p.down,0),COALESCE(p.imported_up,0),COALESCE(p.imported_down,0)
		FROM totals t LEFT JOIN page p ON true ORDER BY p.up+p.down DESC, p.name, p.id
	`, group, importedTable, groupTable), day, pageSize, offset)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	parentVisible := false
	for rows.Next() {
		var id, name *string
		var item DailyTrafficGroup
		err = rows.Scan(&result.Total, &result.Dimension.UploadBytes, &result.Dimension.DownloadBytes,
			&result.Imported.UploadBytes, &result.Imported.DownloadBytes,
			&id, &name, &item.UploadBytes, &item.DownloadBytes, &item.Imported.UploadBytes, &item.Imported.DownloadBytes)
		if err != nil {
			return result, err
		}
		if id != nil {
			item.ID, item.Name = *id, *name
			item.TotalBytes = item.UploadBytes + item.DownloadBytes
			item.Imported.TotalBytes = item.Imported.UploadBytes + item.Imported.DownloadBytes
			result.Items = append(result.Items, item)
			parentVisible = parentVisible || item.ID == parent
		}
	}
	if err := rows.Err(); err != nil {
		return result, err
	}
	result.HasMore = offset+int64(len(result.Items)) < int64(result.Total)
	result.Dimension.TotalBytes = result.Dimension.UploadBytes + result.Dimension.DownloadBytes
	result.Imported.TotalBytes = result.Imported.UploadBytes + result.Imported.DownloadBytes

	if parentVisible {
		details := &DailyTrafficPage[domain.TrafficRank]{Items: []domain.TrafficRank{}, Page: detailPage, PageSize: pageSize}
		result.Details = details
		filter := fmt.Sprintf(" FROM traffic_daily t WHERE t.day=$1::date AND t.%s=$2", group)
		if err := s.pool.QueryRow(ctx, "SELECT count(*)"+filter, day, parent).Scan(&details.Total); err != nil {
			return result, err
		}
		detailOffset := int64(detailPage-1) * int64(pageSize)
		if detailOffset < int64(details.Total) {
			details.Items, err = s.trafficRanking(ctx, fmt.Sprintf(`
				SELECT r.id,r.name,t.upload_bytes,t.download_bytes,t.upload_bytes+t.download_bytes
				FROM traffic_daily t JOIN %s r ON r.id=t.%s
				WHERE t.day=$1::date AND t.%s=$2
				ORDER BY t.upload_bytes+t.download_bytes DESC,r.name,r.id LIMIT $3 OFFSET $4
			`, childTable, child, group), day, parent, pageSize, detailOffset)
			if err != nil {
				return result, err
			}
			details.HasMore = detailOffset+int64(len(details.Items)) < int64(details.Total)
		}
	}
	return result, tx.Commit(ctx)
}
