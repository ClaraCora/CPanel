package store

import (
	"math"
	"testing"
	"time"
)

func TestAccountStatementIncludesImportsAndFirstCycleWriter(t *testing.T) {
	ctx, pool := resourcePostgresPool(t)
	node := seedEntitlements(t, pool, "calendar_month", 1000, 0)
	s := New(pool)
	for _, source := range []string{"telemetry", "reconciliation"} {
		t.Run(source, func(t *testing.T) {
			user := quotaTestUser(t, s, source, nil)
			day := time.Now().In(loadTrafficLocation("Asia/Shanghai")).Format(time.DateOnly)
			if _, err := pool.Exec(ctx, `UPDATE users SET traffic_used_bytes=91,traffic_reset_at='2020-01-01' WHERE id=$1`, user.ID); err != nil {
				t.Fatal(err)
			}
			if _, err := pool.Exec(ctx, `INSERT INTO imported_user_traffic_daily(day,user_id,upload_bytes,download_bytes) VALUES($1::date,$2,3,5)`, day, user.ID); err != nil {
				t.Fatal(err)
			}
			if source == "reconciliation" {
				if _, err := s.ScheduledTrafficReconciliation(ctx); err != nil {
					t.Fatal(err)
				}
			}
			quotaTelemetry(t, s, source, node, user.AgentID, 7, 11)
			quotaTelemetry(t, s, source, node, user.AgentID, 7, 11)
			if _, err := s.ScheduledTrafficReconciliation(ctx); err != nil {
				t.Fatal(err)
			}
			stmt, err := s.AccountStatement(ctx, user.ID, 1)
			if err != nil {
				t.Fatal(err)
			}
			if stmt.Used != 26 || stmt.MonthTotal != 26 || stmt.LocalUpload != 7 || stmt.LocalDownload != 11 || stmt.ImportedUpload != 3 || stmt.ImportedDownload != 5 || stmt.LastConnection != nil || stmt.LastPull != nil || len(stmt.Days) != 1 || stmt.Days[0].Day != day {
				t.Fatalf("incorrect statement %+v", stmt)
			}
			var transitions int
			for _, c := range stmt.Cycles {
				if c.Source == source {
					transitions++
					if c.Before != 91 || (source == "telemetry" && c.After != 26) || (source == "reconciliation" && c.After != 8) {
						t.Errorf("cycle %+v", c)
					}
				}
			}
			if transitions != 1 {
				t.Errorf("unexpected history %+v", stmt.Cycles)
			}
			last, err := s.AccountStatement(ctx, user.ID, math.MaxInt)
			if err != nil || last.Days == nil || len(last.Days) != 0 || last.HasMore || last.MonthTotal != 26 {
				t.Fatalf("empty page %+v %v", last, err)
			}
			status := s.TrafficReconciliationStatus()
			if status.LastSuccess == nil || status.Changed != 0 {
				t.Fatalf("scheduler %+v", status)
			}
		})
	}
}

func TestEntitlementImpactUsesEffectiveGroupAndCapsPreview(t *testing.T) {
	ctx, pool := resourcePostgresPool(t)
	seedEntitlements(t, pool, "never", 0, 0)
	s := New(pool)
	if _, err := pool.Exec(ctx, `INSERT INTO access_groups(id,name) VALUES('grp_other','Other')`); err != nil {
		t.Fatal(err)
	}
	var overridden string
	for i := 0; i < 12; i++ {
		u := quotaTestUser(t, s, time.Duration(i).String(), nil)
		if i == 0 {
			overridden = u.ID
			if _, err := pool.Exec(ctx, `UPDATE users SET access_group_override_id='grp_other' WHERE id=$1`, u.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	groups, err := s.EntitlementImpact(ctx, "access-groups", "grp_quota")
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, r := range groups {
		counts[r.Kind]++
		if r.ID == overridden || r.Kind == "users" && r.Total != 11 {
			t.Fatalf("unexpected impact %+v", r)
		}
	}
	if counts["users"] != 10 || counts["plans"] != 1 || counts["nodes"] != 1 {
		t.Fatalf("impact counts %+v", counts)
	}
	plan, err := s.EntitlementImpact(ctx, "plans", "pln_quota")
	if err != nil {
		t.Fatal(err)
	}
	if len(plan) != 11 || plan[0].Kind != "access-groups" || plan[1].Total != 12 {
		t.Fatalf("plan impact %+v", plan)
	}
}

func TestOverviewSeparatesDisabledPendingAndFailed(t *testing.T) {
	ctx, pool := resourcePostgresPool(t)
	seedEntitlements(t, pool, "never", 0, 0)
	_, err := pool.Exec(ctx, `INSERT INTO nodes(id,machine_id,name,protocol,server_port,status,current_revision,attempted_revision,apply_status)
        VALUES ('nf','mch_quota','failed','socks',1081,'published',3,3,'failed'),('nd','mch_quota','disabled','socks',1082,'disabled',3,3,'failed'),('nt','mch_quota','draft','socks',1083,'draft',0,0,'')`)
	if err != nil {
		t.Fatal(err)
	}
	v, err := New(pool).Overview(ctx, "today")
	if err != nil || v.NodesDisabled != 1 || v.NodesPending != 1 || v.NodesFailed != 1 || v.NodesDraft != 1 || v.NodesPublished != 2 {
		t.Fatalf("overview %+v %v", v, err)
	}
}
