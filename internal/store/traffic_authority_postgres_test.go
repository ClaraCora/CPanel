package store

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"cpanel/internal/domain"
)

func TestLateTrafficUsesHistoricalAuthorizationAndDurableReceipt(t *testing.T) {
	ctx, pool := resourcePostgresPool(t)
	node := seedEntitlements(t, pool, "never", 0, 0)
	s := New(pool)
	user := quotaTestUser(t, s, "delayed", nil)
	if _, err := pool.Exec(ctx, `INSERT INTO access_groups(id,name) VALUES('grp_next','Next');
		INSERT INTO plans(id,access_group_id,name,reset_strategy) VALUES('pln_next','grp_next','Next','never');
		INSERT INTO machines(id,name) VALUES('mch_other','Other');
		INSERT INTO nodes(id,machine_id,name,protocol,server_port,status) VALUES('nod_unknown','mch_quota','Unrelated','socks',1081,'published')`); err != nil {
		t.Fatal(err)
	}
	quotaTelemetry(t, s, "prior", node, user.AgentID, 40, 60)
	var sampled time.Time
	if err := pool.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&sampled); err != nil {
		t.Fatal(err)
	}
	plan := "pln_next"
	if _, err := s.UpdateUser(ctx, user.ID, domain.UserUpdate{PlanID: &plan}); err != nil {
		t.Fatal(err)
	}
	members, err := s.AgentNodeUsers(ctx, "mch_quota", node)
	if err != nil || len(members) != 0 {
		t.Fatalf("revoked members=%v err=%v", members, err)
	}
	var unrelated int64
	if err := pool.QueryRow(ctx, `SELECT agent_id FROM nodes WHERE id='nod_unknown'`).Scan(&unrelated); err != nil {
		t.Fatal(err)
	}
	deliver := func(key, machine string, nodeID int64, at time.Time, wantNew bool) {
		t.Helper()
		data, err := json.Marshal(TelemetryBatch{Events: []TelemetryEvent{{Type: "node.telemetry", NodeID: nodeID, OccurredAt: at.Format(time.RFC3339Nano), Data: json.RawMessage(fmt.Sprintf(`{"traffic":{"%d":[10,20]}}`, user.AgentID))}}})
		if err != nil {
			t.Fatal(err)
		}
		created, err := s.RecordTelemetryBatch(ctx, machine, key, data)
		if err != nil || created != wantNew {
			t.Fatalf("%s accepted=%v err=%v", key, created, err)
		}
	}
	deliver("t2-00000000000000000000000000000001-1", "mch_quota", node, sampled, true)
	deliver("t2-00000000000000000000000000000001-1", "mch_quota", node, sampled, false)
	deliver("post-revocation", "mch_quota", node, time.Now(), true)
	deliver("wrong-node", "mch_quota", unrelated, sampled, true)
	deliver("wrong-machine", "mch_other", node, sampled, true)
	deliver("out-of-window", "mch_quota", node, sampled.Add(-25*time.Hour), true)
	var used, details int64
	if err := pool.QueryRow(ctx, `SELECT u.traffic_used_bytes,(SELECT sum(upload_bytes+download_bytes) FROM traffic_daily WHERE user_id=u.id) FROM users u WHERE u.id=$1`, user.ID).Scan(&used, &details); err != nil {
		t.Fatal(err)
	}
	if used != 130 || details != 130 {
		t.Fatalf("balance=%d details=%d, want 130 each", used, details)
	}
	// The original machine can still account for its own in-flight sample after
	// reassignment. Its delayed report cannot update metadata on the new machine.
	if _, err := pool.Exec(ctx, `UPDATE nodes SET machine_id='mch_other',last_report_at=NULL WHERE id='nod_quota'`); err != nil {
		t.Fatal(err)
	}
	deliver("old-machine-tail", "mch_quota", node, sampled, true)
	var heartbeat *time.Time
	if err := pool.QueryRow(ctx, `SELECT u.traffic_used_bytes,n.last_report_at FROM users u,nodes n WHERE u.id=$1 AND n.id='nod_quota'`, user.ID).Scan(&used, &heartbeat); err != nil {
		t.Fatal(err)
	}
	if used != 160 || heartbeat != nil {
		t.Fatalf("old machine tail balance=%d heartbeat=%v", used, heartbeat)
	}
}

func TestLateTrafficUsesOriginalMonthAndCurrentQuota(t *testing.T) {
	ctx, pool := resourcePostgresPool(t)
	node := seedEntitlements(t, pool, "calendar_month", 500, 0)
	s := New(pool)
	user := quotaTestUser(t, s, "previous-month", nil)
	location := loadTrafficLocation("Asia/Shanghai")
	sampled := time.Date(2026, 1, 31, 23, 59, 0, 0, location)
	received := sampled.Add(2 * time.Minute)
	if _, err := pool.Exec(ctx, `UPDATE traffic_authorization_edges SET started_at=$1`, sampled.Add(-30*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM access_group_nodes WHERE node_id='nod_quota'`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE traffic_authorization_edges SET ended_at=$1 WHERE kind='node_group'`, sampled.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO imported_user_traffic_daily(day,user_id,upload_bytes) VALUES('2026-02-01',$1,15)`, user.ID); err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	event := TelemetryEvent{Type: "node.telemetry", NodeID: node, OccurredAt: sampled.Format(time.RFC3339Nano), Data: json.RawMessage(fmt.Sprintf(`{"traffic":{"%d":[12,18]}}`, user.AgentID))}
	if err := recordNodeTelemetryAt(ctx, tx, "mch_quota", event, location, received); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	var used, oldDay int64
	var resetAt time.Time
	if err := pool.QueryRow(ctx, `SELECT u.traffic_used_bytes,u.traffic_reset_at,(SELECT sum(upload_bytes+download_bytes) FROM traffic_daily WHERE user_id=u.id AND day='2026-01-31') FROM users u WHERE id=$1`, user.ID).Scan(&used, &resetAt, &oldDay); err != nil {
		t.Fatal(err)
	}
	if oldDay != 30 || used != 15 || !resetAt.Equal(time.Date(2026, 3, 1, 0, 0, 0, 0, location)) {
		t.Fatalf("January daily=%d February balance=%d reset=%v", oldDay, used, resetAt)
	}
}

func TestScheduledReconciliationSkipsBusyAccountsAndRetries(t *testing.T) {
	ctx, pool := resourcePostgresPool(t)
	seedEntitlements(t, pool, "calendar_month", 1000, 0)
	if _, err := pool.Exec(ctx, `INSERT INTO users(id,plan_id,name,uuid,subscription_token_hash,subscription_token_prefix,traffic_used_bytes)
	SELECT 'u'||i,'pln_quota','Account '||i,'uuid-'||i,decode(lpad(to_hex(i),4,'0'),'hex'),'abc',81 FROM generate_series(1,260) i`); err != nil {
		t.Fatal(err)
	}
	lock, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Rollback(ctx)
	if _, err := lock.Exec(ctx, `SELECT id FROM users WHERE id='u2' FOR UPDATE`); err != nil {
		t.Fatal(err)
	}
	s := New(pool)
	bounded, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	n, err := s.ScheduledTrafficReconciliation(bounded)
	if err != nil || n != 259 {
		t.Fatalf("first sweep changed=%d err=%v", n, err)
	}
	status := s.TrafficReconciliationStatus()
	if status.Skipped != 1 || status.OldestPending == nil {
		t.Fatalf("missing pending accounts: %+v", status)
	}
	last := *status.OldestPending
	n, err = s.ScheduledTrafficReconciliation(bounded)
	if err != nil || n != 0 || !s.TrafficReconciliationStatus().OldestPending.Equal(last) {
		t.Fatalf("second sweep changed=%d err=%v status=%+v", n, err, s.TrafficReconciliationStatus())
	}
	if _, err := pool.Exec(bounded, `SELECT id FROM users WHERE id='u1' FOR UPDATE NOWAIT`); err != nil {
		t.Fatal(err)
	}
	var balance int64
	if err := lock.QueryRow(ctx, `SELECT traffic_used_bytes FROM users WHERE id='u2'`).Scan(&balance); err != nil || balance != 81 {
		t.Fatalf("locked account balance=%d err=%v", balance, err)
	}
	if err := lock.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	n, err = s.ScheduledTrafficReconciliation(ctx)
	status = s.TrafficReconciliationStatus()
	if err != nil || n != 1 || status.Skipped != 0 || status.OldestPending != nil {
		t.Fatalf("retry changed=%d err=%v status=%+v", n, err, status)
	}
}

func TestPlanAndGroupMetadataDoNotReconcileOrNotify(t *testing.T) {
	ctx, pool := resourcePostgresPool(t)
	seedEntitlements(t, pool, "calendar_month", 200, 0)
	s := New(pool)
	acct := quotaTestUser(t, s, "unrelated", nil)
	if _, err := pool.Exec(ctx, `INSERT INTO access_groups(id,name) VALUES('g2','Second'),('g3','Third');
		INSERT INTO plans(id,access_group_id,name) VALUES('p2','g2','Second');
		INSERT INTO nodes(id,machine_id,name,protocol,server_port,status) VALUES ('n2','mch_quota','N2','socks',1081,'published'),('n3','mch_quota','N3','socks',1082,'published');
		INSERT INTO access_group_nodes(access_group_id,node_id) VALUES('g2','n2'),('g3','n3');
		UPDATE users SET traffic_used_bytes=70;
		DELETE FROM control_changes`); err != nil {
		t.Fatal(err)
	}
	lock, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Rollback(ctx)
	if _, err := lock.Exec(ctx, `SELECT id FROM users WHERE id=$1 FOR UPDATE`, acct.ID); err != nil {
		t.Fatal(err)
	}
	bounded, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	note := "metadata only"
	if _, err := s.UpdatePlan(bounded, "p2", domain.PlanUpdate{Notes: &note}); err != nil {
		t.Fatal(err)
	}
	ids := []string{"n2"}
	if _, err := s.UpdateAccessGroup(bounded, "g2", domain.AccessGroupUpdate{Notes: &note, NodeIDs: &ids}); err != nil {
		t.Fatal(err)
	}
	var changes int
	var used int64
	if err := pool.QueryRow(ctx, `SELECT traffic_used_bytes,(SELECT count(*) FROM control_changes) FROM users WHERE id=$1`, acct.ID).Scan(&used, &changes); err != nil || used != 70 || changes != 0 {
		t.Fatalf("unrelated usage=%d notifications=%d err=%v", used, changes, err)
	}
	if err := lock.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	plan := "p2"
	if _, err := s.CreateUser(ctx, domain.UserCreate{Name: "second", PlanID: &plan}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM control_changes`); err != nil {
		t.Fatal(err)
	}
	group := "g3"
	if _, err := s.UpdatePlan(ctx, plan, domain.PlanUpdate{AccessGroupID: &group}); err != nil {
		t.Fatal(err)
	}
	check := func(want []string) {
		t.Helper()
		var got []string
		if err := pool.QueryRow(ctx, `SELECT COALESCE(array_agg(node_id ORDER BY node_id),'{}') FROM control_changes`).Scan(&got); err != nil || fmt.Sprint(got) != fmt.Sprint(want) {
			t.Fatalf("node refreshes %v want %v err=%v", got, want, err)
		}
		if _, err := pool.Exec(ctx, `DELETE FROM control_changes`); err != nil {
			t.Fatal(err)
		}
	}
	check([]string{"n2", "n3"})
	ids = []string{"nod_quota"}
	if _, err := s.UpdateAccessGroup(ctx, "g3", domain.AccessGroupUpdate{NodeIDs: &ids}); err != nil {
		t.Fatal(err)
	}
	check([]string{"n3", "nod_quota"})
}
