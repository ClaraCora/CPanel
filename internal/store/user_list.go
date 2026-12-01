package store

import (
	"context"
	"cpanel/internal/domain"
	"github.com/jackc/pgx/v5"
)

type UserListFilter struct {
	Query, Role, Status, Plan, Condition string
}

type UserListPage struct {
	Items      []domain.User  `json:"items"`
	Total      int            `json:"total"`
	RoleCounts map[string]int `json:"role_counts"`
	Page       int            `json:"page"`
	PageSize   int            `json:"page_size"`
	HasMore    bool           `json:"has_more"`
}

func (s *Store) ListUsersPage(ctx context.Context, filter UserListFilter, page, pageSize int) (UserListPage, error) {
	page = max(1, page)
	pageSize = min(100, max(1, pageSize))
	result := UserListPage{Items: []domain.User{}, Page: page, PageSize: pageSize}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return result, err
	}
	defer tx.Rollback(ctx)
	var users, friends, admins int
	err = tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE role='user'), count(*) FILTER (WHERE role='friend'), count(*) FILTER (WHERE role='admin') FROM users WHERE status <> 'archived'`).Scan(&users, &friends, &admins)
	if err != nil {
		return result, err
	}
	result.RoleCounts = map[string]int{"user": users, "friend": friends, "admin": admins, "all": users + friends + admins}
	const filtered = userListFrom + `
		AND ($1='' OR u.role=$1) AND ($2='' OR u.status=$2) AND ($3='' OR COALESCE(p.name,'未分配')=$3)
		AND ($4='' OR ($4='expiring' AND u.expires_at>now() AND u.expires_at<=now()+interval '7 days')
			OR ($4='exhausted' AND COALESCE(u.traffic_limit_override_bytes,p.traffic_limit_bytes,0)>0 AND u.traffic_used_bytes>=COALESCE(u.traffic_limit_override_bytes,p.traffic_limit_bytes,0)))
		AND ($5='' OR strpos(lower(concat_ws(E'\n', u.id,u.agent_id,u.role,u.plan_id,p.name,u.access_group_override_id,
			u.name,u.email,u.uuid,u.subscription_token_prefix,u.status,u.portal_login,u.notes,u.traffic_used_bytes,
			u.traffic_limit_override_bytes,u.speed_limit_override_mbps,u.device_limit_override,COALESCE(u.traffic_limit_override_bytes,p.traffic_limit_bytes,0),
			to_json(u.expires_at),to_json(u.traffic_reset_at),to_json(u.created_at),to_json(u.updated_at),
			(COALESCE(u.subscription_token_plain,'') <> '')::text,(u.portal_password_hash IS NOT NULL)::text,u.config_version)),lower($5))>0)`
	args := []any{filter.Role, filter.Status, filter.Plan, filter.Condition, filter.Query}
	if err = tx.QueryRow(ctx, `SELECT count(*)`+filtered, args...).Scan(&result.Total); err != nil {
		return result, err
	}
	// Bound offsets to real rows, including out-of-range pages and integer-sized inputs.
	if result.Total > 0 && page-1 <= (result.Total-1)/pageSize {
		offset := (page - 1) * pageSize
		result.Items, err = scanUserList(tx.Query(ctx, userListColumns+filtered+userListOrder+` LIMIT $6 OFFSET $7`, append(args, pageSize, offset)...))
		if err != nil {
			return result, err
		}
		result.HasMore = len(result.Items) < result.Total-offset
	}
	return result, tx.Commit(ctx)
}
