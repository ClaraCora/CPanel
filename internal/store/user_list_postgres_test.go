package store

import (
	"testing"

	"cpanel/internal/domain"
	"github.com/jackc/pgx/v5"
)

func TestReadOnlyUserListConditionsPostgres(t *testing.T) {
	ctx, pool := resourcePostgresPool(t)
	seedEntitlements(t, pool, "calendar_month", 100, 0)
	s := New(pool)
	first := quotaTestUser(t, s, "first", nil)
	zero := int64(0)
	second := quotaTestUser(t, s, "second", &zero)
	if _, err := pool.Exec(ctx, `UPDATE users SET traffic_used_bytes=100, expires_at=now()+interval '1 day',status='paused',notes='100%_used' WHERE id=$1`, first.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE users SET traffic_used_bytes=100,expires_at=now()-interval '1 day' WHERE id=$1`, second.ID); err != nil {
		t.Fatal(err)
	}
	readCtx, req, err := s.BeginRequest(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		t.Fatal(err)
	}
	defer req.Rollback(ctx)
	legacy, err := s.ListUsers(readCtx)
	if err != nil || len(legacy) != 2 {
		t.Fatalf("legacy list=%+v err=%v", legacy, err)
	}
	for _, filter := range []UserListFilter{
		{Condition: "expiring"}, {Condition: "exhausted"}, {Status: "paused", Role: "user", Plan: "Quota plan", Query: "%_"},
		{Query: first.UUID[1:12]},
	} {
		page, err := s.ListUsersPage(readCtx, filter, 1, 1)
		if err != nil || len(page.Items) != 1 || page.Items[0].ID != first.ID || page.Items[0].ConfigVersion < 1 || page.Total != 1 || page.RoleCounts["all"] != 2 {
			t.Fatalf("filter=%+v page=%+v err=%v", filter, page, err)
		}
	}
	page, err := s.ListUsersPage(readCtx, UserListFilter{}, 2, 1)
	if err != nil || page.Total != 2 || len(page.Items) != 1 || page.HasMore {
		t.Fatalf("second page=%+v err=%v", page, err)
	}
	// Intentionally inconsistent monthly counters survive listing, so only the
	// existing maintenance job or accounting writes can repair the balance.
	var used int64
	if err := pool.QueryRow(ctx, `SELECT traffic_used_bytes FROM users WHERE id=$1`, first.ID).Scan(&used); err != nil || used != 100 {
		t.Fatalf("balance changed on read: %d, %v", used, err)
	}
}

func TestRouteEditorMetadataDoesNotDispatchPostgres(t *testing.T) {
	ctx, pool := resourcePostgresPool(t)
	s := New(pool)
	for _, sql := range []string{
		`INSERT INTO admins(id,email,name,password_hash) VALUES('adm_route','route@example.test','Admin','unused')`,
		`INSERT INTO machines(id,name) VALUES('mch_route','Route')`,
		`INSERT INTO route_policies(id,name,status,current_revision) VALUES('rte_route','Policy','published',1)`,
		`INSERT INTO route_policy_revisions(id,route_policy_id,revision,rules) VALUES('rrv_route','rte_route',1,'[]')`,
	} {
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	id := "rte_route"
	node, err := s.CreateNode(ctx, domain.NodeCreate{MachineID: "mch_route", Name: "Route", Protocol: "socks", ServerPort: 1080, RoutePolicyID: &id})
	if err != nil {
		t.Fatal(err)
	}
	node, err = s.PublishNode(ctx, node.ID, "adm_route")
	if err != nil {
		t.Fatal(err)
	}
	var baseline int
	count := func() int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM control_changes WHERE node_id=$1`, node.ID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	baseline = count()
	notes, scope, defaultTag := "clarification", "default", ""
	rules := []domain.RoutePolicyRule{}
	update := domain.RoutePolicyUpdate{Notes: &notes, Scope: &scope, DefaultOutboundTag: &defaultTag, Rules: &rules}
	policy, err := s.UpdateRoutePolicy(ctx, id, "adm_route", update)
	if err != nil || policy.CurrentRevision != 1 || policy.Notes != notes || count() != baseline {
		t.Fatalf("metadata dispatched: %+v %v", policy, err)
	}
	rules = append(rules, domain.RoutePolicyRule{Match: domain.RoutePolicyMatch{Domains: []string{"example.test"}}, Action: domain.RoutePolicyAction{Type: "block"}})
	policy, err = s.UpdateRoutePolicy(ctx, id, "adm_route", update)
	if err != nil || policy.CurrentRevision != 2 || count() != baseline+1 {
		t.Fatalf("rules did not dispatch once: %+v %v", policy, err)
	}
	// Simulate old spelling before the API normalized domains/actions and
	// omitted empty lists. Saving only metadata must preserve that revision.
	if _, err := pool.Exec(ctx, `UPDATE route_policy_revisions SET rules='[{"match":{"domains":[" EXAMPLE.TEST ","example.test"],"ports":[]},"action":{"type":" BLOCK "}}]' WHERE route_policy_id=$1 AND revision=2`, id); err != nil {
		t.Fatal(err)
	}
	policy, err = s.UpdateRoutePolicy(ctx, id, "adm_route", update)
	if err != nil || policy.CurrentRevision != 2 || count() != baseline+1 {
		t.Fatalf("identical rules dispatched: %+v %v", policy, err)
	}
}
