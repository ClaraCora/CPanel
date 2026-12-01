package xboardimport

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "modernc.org/sqlite"
)

type Options struct {
	SourcePath           string
	FriendIDs            map[int64]bool
	SkipNodeID           map[int64]bool
	SourceTimezone       string
	PlanReset            map[int64]string
	DryRun               bool
	StatsOnly            bool
	AcceptMonthlyDetails bool
	From, To             string
}

type Result struct {
	DryRun             bool                `json:"dry_run"`
	SourceTimezone     string              `json:"source_timezone"`
	MissingBindings    []MissingBinding    `json:"missing_bindings,omitempty"`
	MonthlyDifferences []MonthlyDifference `json:"monthly_differences,omitempty"`
	SkippedResources   []string            `json:"skipped_resources,omitempty"`
	PlanResets         []PlanReset         `json:"plan_resets,omitempty"`
	Machines           int                 `json:"machines"`
	Nodes              int                 `json:"nodes"`
	Endpoints          int                 `json:"endpoints"`
	AccessGroups       int                 `json:"access_groups"`
	Plans              int                 `json:"plans"`
	Users              int                 `json:"users"`
	Routes             int                 `json:"routes"`
	NodeStats          int                 `json:"node_stats"`
	UserStats          int                 `json:"user_stats"`
}

type Importer struct{ target *pgxpool.Pool }

func New(target *pgxpool.Pool) *Importer { return &Importer{target: target} }

func (i *Importer) Run(ctx context.Context, options Options) (Result, error) {
	if strings.TrimSpace(options.SourcePath) == "" {
		return Result{}, fmt.Errorf("source SQLite path is required")
	}
	absolutePath, err := filepath.Abs(options.SourcePath)
	if err != nil {
		return Result{}, fmt.Errorf("resolve Xboard database path: %w", err)
	}
	sourceURL := url.URL{Scheme: "file", Path: filepath.ToSlash(absolutePath), RawQuery: "mode=ro"}
	db, err := sql.Open("sqlite", sourceURL.String())
	if err != nil {
		return Result{}, fmt.Errorf("open Xboard database: %w", err)
	}
	defer db.Close()
	if err := db.PingContext(ctx); err != nil {
		return Result{}, fmt.Errorf("read Xboard database: %w", err)
	}

	source, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return Result{}, err
	}
	defer source.Rollback()
	tx, err := i.target.Begin(ctx)
	if err != nil {
		return Result{}, err
	}
	defer tx.Rollback(ctx)
	options.SourceTimezone, err = historyTimezone(ctx, tx, options.SourceTimezone)
	if err != nil {
		return Result{}, err
	}
	loc, err := options.validate()
	if err != nil {
		return Result{}, err
	}
	result := Result{DryRun: options.DryRun, SourceTimezone: loc.String()}
	var nodeParents map[int64]int64
	var newRoots, newUsers map[int64]bool
	if options.StatsOnly {
		nodeParents, err = sourceNodeParents(ctx, source, options.SkipNodeID)
	} else {
		nodeParents, newRoots, newUsers, err = importResources(ctx, source, tx, options, &result)
	}
	if err != nil {
		return result, err
	}
	if result.NodeStats, err = importStats(ctx, source, tx, loc, options, nodeParents, newRoots, false); err != nil {
		return result, err
	}
	if result.UserStats, err = importStats(ctx, source, tx, loc, options, nil, newUsers, true); err != nil {
		return result, err
	}
	if result.NodeStats+result.UserStats > 0 {
		if _, err := tx.Exec(ctx, `INSERT INTO xboard_history_timezone(timezone) VALUES($1) ON CONFLICT DO NOTHING`, loc.String()); err != nil {
			return result, err
		}
		if _, err := historyTimezone(ctx, tx, loc.String()); err != nil {
			return result, err
		}
	}
	if len(newUsers) > 0 {
		if err := verifyImportedMonthlyUsage(ctx, tx, newUsers, options.AcceptMonthlyDetails, &result); err != nil {
			return result, err
		}
	}
	if options.DryRun {
		return result, nil
	}
	if err := tx.Commit(ctx); err != nil {
		return result, err
	}
	return result, nil
}

// A full import brings historical traffic only for resources created in this transaction.
func importResources(ctx context.Context, source *sql.Tx, tx pgx.Tx, options Options, result *Result) (map[int64]int64, map[int64]bool, map[int64]bool, error) {
	hosts, err := rootMachineHosts(ctx, source, options.SkipNodeID)
	if err != nil {
		return nil, nil, nil, err
	}
	if result.Machines, err = importMachines(ctx, source, tx, hosts, result); err != nil {
		return nil, nil, nil, err
	}
	routes, validRoutes, err := importRoutes(ctx, source, tx, result)
	if err != nil {
		return nil, nil, nil, err
	}
	result.Routes = routes
	parents, newRoots, err := importNodes(ctx, source, tx, options.SkipNodeID, validRoutes, result)
	if err != nil {
		return nil, nil, nil, err
	}
	groups, validGroups, err := importGroups(ctx, source, tx, parents, newRoots, options.SkipNodeID, result)
	if err != nil {
		return nil, nil, nil, err
	}
	result.AccessGroups = groups
	plans, validPlans, err := importPlans(ctx, source, tx, validGroups, options, result)
	if err != nil {
		return nil, nil, nil, err
	}
	result.Plans = plans
	newUsers := map[int64]bool{}
	result.Users, err = importUsers(ctx, source, tx, options.FriendIDs, validGroups, validPlans, newUsers, result)
	return parents, newRoots, newUsers, err
}

// BackfillSubscriptionTokens restores only the recoverable Xboard subscription tokens.
// It intentionally leaves every other imported resource and any already-saved token unchanged.
func (i *Importer) BackfillSubscriptionTokens(ctx context.Context, sourcePath string) (int, error) {
	if strings.TrimSpace(sourcePath) == "" {
		return 0, fmt.Errorf("source SQLite path is required")
	}
	absolutePath, err := filepath.Abs(sourcePath)
	if err != nil {
		return 0, fmt.Errorf("resolve Xboard database path: %w", err)
	}
	sourceURL := url.URL{Scheme: "file", Path: filepath.ToSlash(absolutePath), RawQuery: "mode=ro"}
	source, err := sql.Open("sqlite", sourceURL.String())
	if err != nil {
		return 0, fmt.Errorf("open Xboard database: %w", err)
	}
	defer source.Close()
	if err := source.PingContext(ctx); err != nil {
		return 0, fmt.Errorf("read Xboard database: %w", err)
	}

	rows, err := source.QueryContext(ctx, `SELECT id,token FROM v2_user WHERE is_admin=0 ORDER BY id`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	tx, err := i.target.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	count := 0
	for rows.Next() {
		var id int64
		var token string
		if err := rows.Scan(&id, &token); err != nil {
			return count, err
		}
		if strings.TrimSpace(token) == "" {
			continue
		}
		digest := sha256.Sum256([]byte(token))
		prefix := token
		if len(prefix) > 12 {
			prefix = prefix[:12]
		}
		command, err := tx.Exec(ctx, `UPDATE users SET subscription_token_plain=$2,
			subscription_token_hash=$3,subscription_token_prefix=$4,updated_at=now()
			WHERE id=$1 AND status <> 'archived' AND COALESCE(subscription_token_plain,'')=''`,
			userID(id), token, digest[:], prefix)
		if err != nil {
			return count, err
		}
		count += int(command.RowsAffected())
	}
	if err := rows.Err(); err != nil {
		return count, err
	}
	if err := tx.Commit(ctx); err != nil {
		return count, err
	}
	return count, nil
}

type sourceNode struct {
	ID               int64
	ParentID         int64
	MachineID        int64
	Type             string
	GroupIDs         string
	RouteIDs         string
	Name             string
	Host             string
	Port             string
	ServerPort       int64
	ProtocolSettings string
	Show             int64
	Enabled          int64
	CreatedAt        any
	UpdatedAt        any
}

func rootMachineHosts(ctx context.Context, source *sql.Tx, skipped map[int64]bool) (map[int64]string, error) {
	rows, err := source.QueryContext(ctx, `SELECT machine_id,host,id FROM v2_server WHERE COALESCE(parent_id,0)=0 AND machine_id IS NOT NULL ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[int64]string{}
	for rows.Next() {
		var machineID, nodeID int64
		var host string
		if err := rows.Scan(&machineID, &host, &nodeID); err != nil {
			return nil, err
		}
		if !skipped[nodeID] && result[machineID] == "" {
			result[machineID] = host
		}
	}
	return result, rows.Err()
}

func importMachines(ctx context.Context, source *sql.Tx, tx pgx.Tx, hosts map[int64]string, result *Result) (int, error) {
	rows, err := source.QueryContext(ctx, `SELECT id,name,COALESCE(notes,''),created_at,updated_at FROM v2_server_machine ORDER BY id`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	count := 0
	for rows.Next() {
		var id int64
		var name, notes string
		var created, updated any
		if err := rows.Scan(&id, &name, &notes, &created, &updated); err != nil {
			return count, err
		}
		host, wanted := hosts[id]
		if !wanted {
			continue
		}
		change, err := tx.Exec(ctx, `INSERT INTO machines(id,name,host,notes,status,kernel_type,created_at,updated_at)
			VALUES($1,$2,$3,$4,'pending','singbox',$5,$6) ON CONFLICT(id) DO NOTHING`,
			machineID(id), name, host, notes, sourceTimeOrNow(created), sourceTimeOrNow(updated))
		if err != nil {
			return count, err
		}
		if change.RowsAffected() == 0 {
			result.SkippedResources = append(result.SkippedResources, machineID(id))
			continue
		}
		count++
	}
	return count, rows.Err()
}

func importRoutes(ctx context.Context, source *sql.Tx, tx pgx.Tx, result *Result) (int, map[int64]bool, error) {
	rows, err := source.QueryContext(ctx, `SELECT id,remarks,COALESCE(match,'[]'),action,COALESCE(action_value,''),created_at,updated_at FROM v2_server_route ORDER BY id`)
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()
	count := 0
	valid := map[int64]bool{}
	for rows.Next() {
		var id int64
		var name, match, action, actionValue string
		var created, updated any
		if err := rows.Scan(&id, &name, &match, &action, &actionValue, &created, &updated); err != nil {
			return count, nil, err
		}
		matchValue := any(match)
		if json.Valid([]byte(match)) {
			matchValue = json.RawMessage(match)
		}
		notes, err := json.Marshal(map[string]any{"xboard_id": id, "match": matchValue, "action": action, "action_value": actionValue})
		if err != nil {
			return count, nil, err
		}
		change, err := tx.Exec(ctx, `INSERT INTO route_policies(id,name,status,notes,created_at,updated_at) VALUES($1,$2,'disabled',$3,$4,$5)
			ON CONFLICT(id) DO NOTHING`,
			routeID(id), name, string(notes), sourceTimeOrNow(created), sourceTimeOrNow(updated))
		if err != nil {
			return count, nil, err
		}
		valid[id] = true
		if change.RowsAffected() == 0 {
			result.SkippedResources = append(result.SkippedResources, routeID(id))
			continue
		}
		count++
	}
	return count, valid, rows.Err()
}

func importNodes(ctx context.Context, source *sql.Tx, tx pgx.Tx, skipped map[int64]bool, validRoutes map[int64]bool, result *Result) (map[int64]int64, map[int64]bool, error) {
	rows, err := source.QueryContext(ctx, `SELECT id,COALESCE(parent_id,0),COALESCE(machine_id,0),type,COALESCE(group_ids,'[]'),COALESCE(route_ids,'[]'),name,host,COALESCE(port,''),server_port,COALESCE(protocol_settings,'{}'),show,enabled,created_at,updated_at FROM v2_server ORDER BY parent_id,id`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	all := make([]sourceNode, 0)
	byID := map[int64]sourceNode{}
	for rows.Next() {
		var item sourceNode
		if err := rows.Scan(&item.ID, &item.ParentID, &item.MachineID, &item.Type, &item.GroupIDs, &item.RouteIDs, &item.Name, &item.Host, &item.Port, &item.ServerPort, &item.ProtocolSettings, &item.Show, &item.Enabled, &item.CreatedAt, &item.UpdatedAt); err != nil {
			return nil, nil, err
		}
		all = append(all, item)
		byID[item.ID] = item
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}

	parents := make(map[int64]int64, len(all))
	for _, item := range all {
		parents[item.ID] = rootNodeID(item.ID, byID)
	}
	importedRoots := map[int64]bool{}
	for _, item := range all {
		if item.ParentID != 0 || item.MachineID == 0 || skipped[item.ID] {
			continue
		}
		var route *string
		for _, id := range intList(item.RouteIDs) {
			if validRoutes[id] {
				value := routeID(id)
				route = &value
				break
			}
		}
		change, err := tx.Exec(ctx, `INSERT INTO nodes(id,machine_id,route_policy_id,name,protocol,listen_ip,server_port,kernel_type,config,status,created_at,updated_at)
			VALUES($1,$2,$3,$4,$5,'0.0.0.0',$6,'singbox',$7,'draft',$8,$9) ON CONFLICT(id) DO NOTHING`,
			nodeID(item.ID), machineID(item.MachineID), route, item.Name, strings.ToLower(item.Type), item.ServerPort, validJSON(item.ProtocolSettings), sourceTimeOrNow(item.CreatedAt), sourceTimeOrNow(item.UpdatedAt))
		if err != nil {
			return nil, nil, err
		}
		if change.RowsAffected() == 0 {
			result.SkippedResources = append(result.SkippedResources, nodeID(item.ID))
			continue
		}
		importedRoots[item.ID] = true
		result.Nodes++
	}

	for _, item := range all {
		rootID := parents[item.ID]
		if rootID == 0 || skipped[rootID] || !importedRoots[rootID] {
			continue
		}
		port, _ := strconv.Atoi(strings.TrimSpace(item.Port))
		if port == 0 {
			port = int(item.ServerPort)
		}
		if port < 1 || port > 65535 || strings.TrimSpace(item.Host) == "" {
			return nil, nil, fmt.Errorf("Xboard node %d has invalid endpoint %q:%d", item.ID, item.Host, port)
		}
		status := "active"
		if item.Show == 0 || item.Enabled == 0 {
			status = "disabled"
		}
		_, err := tx.Exec(ctx, `INSERT INTO node_endpoints(id,node_id,name,host,port,status,sort_order,created_at,updated_at)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, endpointID(item.ID), nodeID(rootID), item.Name, item.Host, port, status, item.ID, sourceTimeOrNow(item.CreatedAt), sourceTimeOrNow(item.UpdatedAt))
		if err != nil {
			return nil, nil, err
		}
		result.Endpoints++
	}
	return parents, importedRoots, nil
}

func importGroups(ctx context.Context, source *sql.Tx, tx pgx.Tx, parents map[int64]int64, importedRoots, skipped map[int64]bool, result *Result) (int, map[int64]bool, error) {
	rows, err := source.QueryContext(ctx, `SELECT id,name,created_at,updated_at FROM v2_server_group ORDER BY id`)
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()
	count := 0
	newGroups := map[int64]bool{}
	valid := map[int64]bool{}
	for rows.Next() {
		var id int64
		var name string
		var created, updated any
		if err := rows.Scan(&id, &name, &created, &updated); err != nil {
			return count, nil, err
		}
		change, err := tx.Exec(ctx, `INSERT INTO access_groups(id,name,status,notes,created_at,updated_at) VALUES($1,$2,'active',$3,$4,$5)
			ON CONFLICT(id) DO NOTHING`, groupID(id), name, fmt.Sprintf("从 Xboard 权限组 %d 导入", id), sourceTimeOrNow(created), sourceTimeOrNow(updated))
		if err != nil {
			return count, nil, err
		}
		valid[id] = true
		if change.RowsAffected() == 0 {
			result.SkippedResources = append(result.SkippedResources, groupID(id))
			continue
		}
		newGroups[id] = true
		count++
	}
	if err := rows.Err(); err != nil {
		return count, nil, err
	}
	serverRows, err := source.QueryContext(ctx, `SELECT id,COALESCE(group_ids,'[]') FROM v2_server WHERE COALESCE(parent_id,0)=0 AND machine_id IS NOT NULL`)
	if err != nil {
		return count, nil, err
	}
	defer serverRows.Close()
	for serverRows.Next() {
		var id int64
		var groups string
		if err := serverRows.Scan(&id, &groups); err != nil {
			return count, nil, err
		}
		rootID := parents[id]
		if rootID == 0 || skipped[rootID] {
			continue
		}
		for _, group := range intList(groups) {
			if !valid[group] {
				continue
			}
			switch {
			case !importedRoots[rootID] && !newGroups[group]:
				continue
			case !importedRoots[rootID] || !newGroups[group]:
				var missing bool
				err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM access_groups g,nodes n WHERE g.id=$1 AND n.id=$2
					AND g.status<>'archived' AND n.status<>'archived' AND NOT EXISTS (SELECT 1 FROM access_group_nodes gn WHERE gn.access_group_id=g.id AND gn.node_id=n.id))`, groupID(group), nodeID(rootID)).Scan(&missing)
				if err != nil {
					return count, nil, err
				}
				if missing {
					result.MissingBindings = append(result.MissingBindings, MissingBinding{GroupID: groupID(group), NodeID: nodeID(rootID)})
				}
				continue
			}
			if _, err := tx.Exec(ctx, `INSERT INTO access_group_nodes(access_group_id,node_id) VALUES($1,$2) ON CONFLICT DO NOTHING`, groupID(group), nodeID(rootID)); err != nil {
				return count, nil, err
			}
		}
	}
	return count, valid, serverRows.Err()
}

func importPlans(ctx context.Context, source *sql.Tx, tx pgx.Tx, validGroups map[int64]bool, options Options, result *Result) (int, map[int64]bool, error) {
	resetColumn, systemMethod, err := sourceResetFields(ctx, source)
	if err != nil {
		return 0, nil, err
	}
	rows, err := source.QueryContext(ctx, `SELECT id,group_id,transfer_enable,name,COALESCE(speed_limit,0),COALESCE(device_limit,0),created_at,updated_at,`+resetColumn+` FROM v2_plan ORDER BY id`)
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()
	count := 0
	valid := map[int64]bool{}
	for rows.Next() {
		var id, group, trafficGB, speed, devices int64
		var name string
		var created, updated any
		var method sql.NullString
		if err := rows.Scan(&id, &group, &trafficGB, &name, &speed, &devices, &created, &updated, &method); err != nil {
			return count, nil, err
		}
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM plans WHERE id=$1)`, planID(id)).Scan(&exists); err != nil {
			return count, nil, err
		}
		valid[id] = true
		if exists {
			result.SkippedResources = append(result.SkippedResources, planID(id))
			continue
		}
		mapping := resolvePlanReset(id, method, systemMethod, options.PlanReset[id])
		result.PlanResets = append(result.PlanResets, mapping)
		if mapping.Target == "" {
			continue
		}
		if !validGroups[group] {
			return count, nil, fmt.Errorf("Xboard plan %d references missing group %d", id, group)
		}
		change, err := tx.Exec(ctx, `INSERT INTO plans(id,access_group_id,name,status,traffic_limit_bytes,speed_limit_mbps,device_limit,default_valid_days,reset_strategy,notes,created_at,updated_at)
			VALUES($1,$2,$3,'active',$4,$5,$6,0,$10,$7,$8,$9) ON CONFLICT(id) DO NOTHING`,
			planID(id), groupID(group), name, trafficGB*1024*1024*1024, speed, devices, fmt.Sprintf("从 Xboard 套餐 %d 导入", id), sourceTimeOrNow(created), sourceTimeOrNow(updated), mapping.Target)
		if err != nil {
			return count, nil, err
		}
		valid[id] = true
		if change.RowsAffected() == 0 {
			result.SkippedResources = append(result.SkippedResources, planID(id))
			continue
		}
		count++
	}
	if err := rows.Err(); err != nil {
		return count, nil, err
	}
	for id := range options.PlanReset {
		if !valid[id] {
			return count, nil, fmt.Errorf("--plan-reset references absent XBoard plan %d", id)
		}
	}
	var unresolved []string
	for _, mapping := range result.PlanResets {
		if mapping.Target == "" {
			unresolved = append(unresolved, fmt.Sprintf("%d (%s)", mapping.ID, mapping.Source))
		}
	}
	if len(unresolved) > 0 {
		return count, nil, fmt.Errorf("explicit --plan-reset ID=calendar_month|never required for plans: %s", strings.Join(unresolved, ", "))
	}
	return count, valid, nil
}

func importUsers(ctx context.Context, source *sql.Tx, tx pgx.Tx, friends, validGroups, validPlans, newUsers map[int64]bool, result *Result) (int, error) {
	rows, err := source.QueryContext(ctx, `SELECT id,email,token,uuid,COALESCE(group_id,0),COALESCE(plan_id,0),COALESCE(speed_limit,0),COALESCE(device_limit,0),u,d,transfer_enable,banned,expired_at,COALESCE(remarks,''),created_at,updated_at,next_reset_at FROM v2_user WHERE is_admin=0 ORDER BY id`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	count := 0
	for rows.Next() {
		var id, group, plan, speed, devices, upload, download, limit, banned int64
		var email, token, uuid, notes string
		var expires, created, updated, reset any
		if err := rows.Scan(&id, &email, &token, &uuid, &group, &plan, &speed, &devices, &upload, &download, &limit, &banned, &expires, &notes, &created, &updated, &reset); err != nil {
			return count, err
		}
		role := "user"
		if friends[id] {
			role = "friend"
		}
		status := "active"
		if banned != 0 {
			status = "paused"
		}
		var importedPlan *string
		if validPlans[plan] {
			value := planID(plan)
			importedPlan = &value
		}
		var importedGroup *string
		if validGroups[group] {
			value := groupID(group)
			importedGroup = &value
		}
		digest := sha256.Sum256([]byte(token))
		prefix := token
		if len(prefix) > 12 {
			prefix = prefix[:12]
		}
		change, err := tx.Exec(ctx, `INSERT INTO users(id,role,plan_id,access_group_override_id,name,email,uuid,subscription_token_hash,subscription_token_prefix,subscription_token_plain,status,
			traffic_limit_override_bytes,speed_limit_override_mbps,device_limit_override,traffic_used_bytes,traffic_reset_at,expires_at,notes,created_at,updated_at)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,NULLIF($12::bigint,0),NULLIF($13::integer,0),NULLIF($14::integer,0),$15,$16,$17,$18,$19,$20)
			ON CONFLICT(id) DO NOTHING`,
			userID(id), role, importedPlan, importedGroup, email, email, uuid, digest[:], prefix, token, status, limit, speed, devices, upload+download,
			nullableSourceTime(reset), nullableSourceTime(expires), notes, sourceTimeOrNow(created), sourceTimeOrNow(updated))
		if err != nil {
			return count, err
		}
		if change.RowsAffected() == 0 {
			result.SkippedResources = append(result.SkippedResources, userID(id))
			continue
		}
		newUsers[id] = true
		count++
	}
	return count, rows.Err()
}

func rootNodeID(id int64, nodes map[int64]sourceNode) int64 {
	seen := map[int64]bool{}
	for id != 0 && !seen[id] {
		seen[id] = true
		node, ok := nodes[id]
		if !ok {
			return 0
		}
		if node.ParentID == 0 {
			return id
		}
		id = node.ParentID
	}
	return 0
}

func intList(value string) []int64 {
	var raw []any
	if json.Unmarshal([]byte(value), &raw) != nil {
		return nil
	}
	result := make([]int64, 0, len(raw))
	for _, value := range raw {
		var number int64
		var err error
		switch typed := value.(type) {
		case float64:
			number = int64(typed)
			if typed != float64(number) {
				continue
			}
		case string:
			number, err = strconv.ParseInt(strings.TrimSpace(typed), 10, 64)
		default:
			continue
		}
		if err == nil {
			result = append(result, number)
		}
	}
	return result
}

func validJSON(value string) json.RawMessage {
	if json.Valid([]byte(value)) {
		return json.RawMessage(value)
	}
	return json.RawMessage(`{}`)
}

func sourceTimeOrNow(value any) time.Time {
	if parsed := nullableSourceTime(value); parsed != nil {
		return *parsed
	}
	return time.Now().UTC()
}

func nullableSourceTime(value any) *time.Time {
	var parsed time.Time
	switch typed := value.(type) {
	case nil:
		return nil
	case time.Time:
		parsed = typed
	case int64:
		if typed <= 0 {
			return nil
		}
		parsed = time.Unix(typed, 0)
	case float64:
		if typed <= 0 {
			return nil
		}
		parsed = time.Unix(int64(typed), 0)
	case []byte:
		return nullableSourceTime(string(typed))
	case string:
		text := strings.TrimSpace(typed)
		if text == "" || text == "0" {
			return nil
		}
		if seconds, err := strconv.ParseInt(text, 10, 64); err == nil {
			if seconds <= 0 {
				return nil
			}
			parsed = time.Unix(seconds, 0)
			break
		}
		for _, layout := range []string{"2006-01-02 15:04:05", time.RFC3339, "2006-01-02"} {
			candidate, err := time.ParseInLocation(layout, text, time.UTC)
			if err == nil {
				parsed = candidate
				break
			}
		}
		if parsed.IsZero() {
			return nil
		}
	default:
		return nil
	}
	parsed = parsed.UTC()
	return &parsed
}

func machineID(id int64) string  { return fmt.Sprintf("mch_xb_%d", id) }
func nodeID(id int64) string     { return fmt.Sprintf("nod_xb_%d", id) }
func endpointID(id int64) string { return fmt.Sprintf("ep_xb_%d", id) }
func groupID(id int64) string    { return fmt.Sprintf("grp_xb_%d", id) }
func planID(id int64) string     { return fmt.Sprintf("pln_xb_%d", id) }
func userID(id int64) string     { return fmt.Sprintf("usr_xb_%d", id) }
func routeID(id int64) string    { return fmt.Sprintf("rte_xb_%d", id) }
