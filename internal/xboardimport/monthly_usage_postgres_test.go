package xboardimport

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cpanel/internal/database"
	"cpanel/internal/domain"
	"cpanel/internal/store"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestMonthlyImportUsesReconciliationPeriodAndReportsMixedBindings(t *testing.T) {
	ctx := t.Context()
	dsn := os.Getenv("CPANEL_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set CPANEL_TEST_DATABASE_URL for import integration tests")
	}
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	schema := domain.MustID("import_account_test")
	name := pgx.Identifier{schema}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+name); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := admin.Exec(ctx, "DROP SCHEMA "+name+" CASCADE"); err != nil {
			t.Error(err)
		}
	}()
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := database.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "source.sqlite")
	src, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	source := func(query string, args ...any) {
		t.Helper()
		if _, err := src.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	target := func(query string) {
		t.Helper()
		if _, err := pool.Exec(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	check := func(query string, want int64) {
		t.Helper()
		var got int64
		if err := pool.QueryRow(ctx, query).Scan(&got); err != nil || got != want {
			t.Fatalf("%s: got=%d want=%d err=%v", query, got, want, err)
		}
	}

	source(`CREATE TABLE v2_server(id,parent_id,machine_id,type,group_ids,route_ids,name,host,port,server_port,protocol_settings,show,enabled,created_at,updated_at);
		INSERT INTO v2_server VALUES(10,NULL,1,'socks','[1]','[]','Node 10','n10.example','1080',1080,'{}',1,1,0,0);
		CREATE TABLE v2_server_machine(id,name,notes,created_at,updated_at);
		INSERT INTO v2_server_machine VALUES(1,'Machine','',0,0);
		CREATE TABLE v2_server_route(id,remarks,match,action,action_value,created_at,updated_at);
		CREATE TABLE v2_server_group(id,name,created_at,updated_at);
		INSERT INTO v2_server_group VALUES(1,'Old Group',0,0);
		CREATE TABLE v2_plan(id,group_id,transfer_enable,name,speed_limit,device_limit,created_at,updated_at,reset_traffic_method);
		INSERT INTO v2_plan VALUES(1,1,10,'Monthly',0,0,0,0,0),(2,1,10,'Never',0,0,0,0,2);
		CREATE TABLE v2_user(id,email,token,uuid,group_id,plan_id,speed_limit,device_limit,u,d,transfer_enable,banned,expired_at,remarks,created_at,updated_at,next_reset_at,is_admin);
		INSERT INTO v2_user VALUES(8,'monthly@test.invalid','one','uuid-one',1,1,0,0,70,30,1000,0,NULL,'',0,0,NULL,0),
		(9,'never@test.invalid','two','uuid-two',1,2,0,0,200,300,1000,0,NULL,'',0,0,NULL,0);
		CREATE TABLE v2_stat_server(server_id,u,d,record_at,record_type);
		CREATE TABLE v2_stat_user(user_id,u,d,record_at,record_type);`)
	target(`INSERT INTO settings(section,key,value) VALUES('site','timezone','"Pacific/Honolulu"') ON CONFLICT(section,key) DO UPDATE SET value=EXCLUDED.value`)
	start, _, _ := store.TrafficMonthInZone(time.Now(), "Pacific/Honolulu")
	first, err := time.Parse(time.DateOnly, start)
	if err != nil {
		t.Fatal(err)
	}
	source(`INSERT INTO v2_stat_user VALUES(8,20,10,?,'d'),(8,500,500,?,'d')`, start, first.AddDate(0, 0, -1).Format(time.DateOnly))
	imp := New(pool)
	options := Options{SourcePath: path}
	result, err := imp.Run(ctx, options)
	if err == nil || !strings.Contains(err.Error(), "usr_xb_8 source=100 detail=30 delta=-70") || len(result.MonthlyDifferences) != 1 {
		t.Fatalf("unbalanced import=%+v err=%v", result, err)
	}
	check(`SELECT count(*) FROM users`, 0)
	check(`SELECT count(*) FROM machines`, 0)
	options.AcceptMonthlyDetails = true
	options.DryRun = true
	result, err = imp.Run(ctx, options)
	if err != nil || len(result.MonthlyDifferences) != 1 || result.MonthlyDifferences[0].DetailBytes != 30 {
		t.Fatalf("preview=%+v err=%v", result, err)
	}
	check(`SELECT count(*) FROM users`, 0)
	options.DryRun = false
	if _, err := imp.Run(ctx, options); err != nil {
		t.Fatal(err)
	}
	check(`SELECT traffic_used_bytes FROM users WHERE id='usr_xb_8'`, 30)
	check(`SELECT traffic_used_bytes FROM users WHERE id='usr_xb_9'`, 500)
	if _, err := store.New(pool).ScheduledTrafficReconciliation(ctx); err != nil {
		t.Fatal(err)
	}
	check(`SELECT traffic_used_bytes FROM users WHERE id='usr_xb_8'`, 30)
	check(`SELECT traffic_used_bytes FROM users WHERE id='usr_xb_9'`, 500)

	// A second source snapshot links a new group to a managed node and a new
	// node to a managed group. An old/old relation was removed locally.
	source(`INSERT INTO v2_server_group VALUES(2,'New Group',0,0);
		UPDATE v2_server SET group_ids='[1,2]' WHERE id=10;
		INSERT INTO v2_server VALUES(11,NULL,1,'socks','[1,2]','[]','Node 11','n11.example','1081',1081,'{}',1,1,0,0);`)
	target(`DELETE FROM access_group_nodes WHERE access_group_id='grp_xb_1' AND node_id='nod_xb_10'`)
	options.AcceptMonthlyDetails = false
	result, err = imp.Run(ctx, options)
	if err != nil || len(result.MissingBindings) != 2 {
		t.Fatalf("mixed import=%+v err=%v", result, err)
	}
	missing := map[MissingBinding]bool{}
	for _, binding := range result.MissingBindings {
		missing[binding] = true
	}
	if !missing[MissingBinding{"grp_xb_1", "nod_xb_11"}] || !missing[MissingBinding{"grp_xb_2", "nod_xb_10"}] {
		t.Fatalf("missing=%v", missing)
	}
	check(`SELECT count(*) FROM access_group_nodes`, 1)
	check(`SELECT count(*) FROM access_group_nodes WHERE access_group_id='grp_xb_2' AND node_id='nod_xb_11'`, 1)

	// Completing the source account's daily history satisfies the strict policy.
	source(`INSERT INTO v2_user VALUES(12,'matching@test.invalid','three','uuid-three',1,1,0,0,30,20,1000,0,NULL,'',0,0,NULL,0)`)
	source(`INSERT INTO v2_stat_user VALUES(12,30,20,?,'d')`, start)
	result, err = imp.Run(ctx, options)
	if err != nil || len(result.MonthlyDifferences) != 0 || result.Users != 1 {
		t.Fatalf("balanced import=%+v err=%v", result, err)
	}
	if _, err := store.New(pool).ScheduledTrafficReconciliation(ctx); err != nil {
		t.Fatal(err)
	}
	check(`SELECT traffic_used_bytes FROM users WHERE id='usr_xb_12'`, 50)
}
