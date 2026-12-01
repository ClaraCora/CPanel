package store

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type ImpactItem struct {
	Kind  string `json:"kind"`
	ID    string `json:"id"`
	Name  string `json:"name"`
	Total int    `json:"total"`
}

// Each kind has its own count and bounded preview. Group membership follows
// the same override-before-plan rule as Agent authorization.
func (s *Store) EntitlementImpact(ctx context.Context, kind, id string) ([]ImpactItem, error) {
	query := `WITH target_group AS (SELECT id FROM access_groups WHERE id=$1 AND status<>'archived'),
		affected(kind,id,name) AS (
		SELECT 'plans',p.id,p.name FROM plans p JOIN target_group g ON p.access_group_id=g.id WHERE p.status<>'archived'
		UNION ALL SELECT 'users',u.id,u.name FROM users u LEFT JOIN plans p ON p.id=u.plan_id JOIN target_group g ON COALESCE(u.access_group_override_id,p.access_group_id)=g.id WHERE u.status<>'archived'
		UNION ALL SELECT 'nodes',n.id,n.name FROM nodes n JOIN access_group_nodes gn ON gn.node_id=n.id JOIN target_group g ON g.id=gn.access_group_id WHERE n.status='published')`
	if kind == "plans" {
		query = `WITH affected(kind,id,name) AS (
			SELECT 'users',u.id,u.name FROM users u WHERE u.plan_id=$1 AND u.status<>'archived'
			UNION ALL SELECT 'access-groups',g.id,g.name FROM plans p JOIN access_groups g ON g.id=p.access_group_id WHERE p.id=$1)`
	} else if kind != "access-groups" {
		return nil, ErrNotFound
	}
	rows, err := s.pool.Query(ctx, query+` SELECT kind,id,name,total FROM (
		SELECT kind,id,name,count(*) OVER (PARTITION BY kind) AS total,row_number() OVER (PARTITION BY kind ORDER BY name,id) AS pos FROM affected) a
		WHERE pos<=10 ORDER BY kind,pos`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[ImpactItem])
}

// Retried installer failures can include free-form service logs. Archive only a
// recognized diagnostic category; raw output may contain URLs or credentials.
func archivedUpgradeReason(message string) string {
	m := strings.ToLower(message)
	switch {
	case message == "":
		return ""
	case strings.Contains(m, "signature"), strings.Contains(m, "checksum"), strings.Contains(m, "sha256"), strings.Contains(m, "verify"):
		return "发行包校验失败"
	case strings.Contains(m, "tls"), strings.Contains(m, "ssl"):
		return "下载 TLS 连接失败"
	case strings.Contains(m, "timeout"), strings.Contains(m, "timed out"), strings.Contains(m, "deadline"), strings.Contains(m, "within 12m"):
		return "升级超时"
	case strings.Contains(m, "download"), strings.Contains(m, "curl"):
		return "下载发行包失败"
	case strings.Contains(m, "no space"), strings.Contains(m, "disk"):
		return "磁盘空间或写入异常"
	case strings.Contains(m, "healthy"), strings.Contains(m, "restart"):
		return "服务重启或健康检查失败"
	case strings.Contains(m, "version"), strings.Contains(m, "版本"):
		return "升级目标版本不匹配"
	case strings.Contains(m, "停用"), strings.Contains(m, "归档"):
		return "服务器已停用或归档"
	default:
		return "升级失败，具体诊断见机器升级日志"
	}
}

type MachineUpgradeRecord struct {
	TaskID       string    `json:"task_id,omitempty"`
	AgentVersion string    `json:"agent_version"`
	Previous     bool      `json:"previous,omitempty"`
	Target       string    `json:"target"`
	Status       string    `json:"status"`
	Error        string    `json:"error"`
	Updated      time.Time `json:"updated"`
}

func (s *Store) MachineUpgradeHistory(ctx context.Context, id string) ([]MachineUpgradeRecord, error) {
	rows, err := s.pool.Query(ctx, `SELECT a.task_id,a.agent_version,a.previous,b.target_version,a.status,a.error,a.updated_at
		FROM (
			SELECT batch_id,task_id,agent_version,false AS previous,status,error,updated_at FROM agent_upgrade_batch_items WHERE machine_id=$1
			UNION ALL
			SELECT batch_id,task_id,agent_version,true,status,error,ended_at FROM agent_upgrade_previous_attempts WHERE machine_id=$1
		) a JOIN agent_upgrade_batches b ON b.id=a.batch_id
		ORDER BY a.updated_at DESC,a.previous,a.batch_id DESC LIMIT 10`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[MachineUpgradeRecord])
}
