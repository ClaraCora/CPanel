package main

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cpanel/internal/database"
	"cpanel/internal/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestImportXboardCommandPostgres(t *testing.T) {
	for _, zone := range []string{"Asia/Shanghai", "UTC"} {
		t.Run(zone, func(t *testing.T) { checkImportXboard(t, zone) })
	}
}
func checkImportXboard(t *testing.T, zone string) {
	dsn := os.Getenv("CPANEL_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("CPANEL_TEST_DATABASE_URL is not set")
	}
	ctx := t.Context()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	schema := domain.MustID("import_test")
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+quoted); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := admin.Exec(ctx, "DROP SCHEMA "+quoted+" CASCADE"); err != nil {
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

	path := filepath.Join(t.TempDir(), "fixture.sqlite")
	src, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	sqlite := func(query string, args ...any) {
		t.Helper()
		if _, err := src.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	target := func(query string) {
		t.Helper()
		if _, err := pool.Exec(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	want := func(query, expected string) {
		t.Helper()
		var got string
		if err := pool.QueryRow(ctx, query).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != expected {
			t.Fatalf("%s: got %q want %q", query, got, expected)
		}
	}
	command := func(args ...string) error {
		return importXboardCommand(ctx, pool, append([]string{"--source", path, "--source-timezone", zone}, args...))
	}
	run := func(args ...string) {
		t.Helper()
		if err := command(args...); err != nil {
			t.Fatal(err)
		}
	}

	sqlite(`
CREATE TABLE v2_server(id,parent_id,machine_id,type,group_ids,route_ids,name,host,port,server_port,protocol_settings,show,enabled,created_at,updated_at);
INSERT INTO v2_server VALUES(17,NULL,22,'socks','[4]','[9]','Node','test.example','1080',1080,'{}',1,1,0,0);
CREATE TABLE v2_server_machine(id,name,notes,created_at,updated_at);
INSERT INTO v2_server_machine VALUES(22,'Machine','',0,0);
CREATE TABLE v2_server_route(id,remarks,match,action,action_value,created_at,updated_at);
INSERT INTO v2_server_route VALUES(9,'Route','[]','block','',0,0);
CREATE TABLE v2_server_group(id,name,created_at,updated_at);
INSERT INTO v2_server_group VALUES(4,'Group',0,0);
CREATE TABLE v2_plan(id,group_id,transfer_enable,name,speed_limit,device_limit,created_at,updated_at,reset_traffic_method);
INSERT INTO v2_plan VALUES(2,4,100,'Never',0,0,0,0,2),(3,4,100,'Inherited',0,0,0,0,NULL),(4,4,100,'Annual',0,0,0,0,3);
CREATE TABLE v2_settings(name,value);
CREATE TABLE v2_user(id,email,token,uuid,group_id,plan_id,speed_limit,device_limit,u,d,transfer_enable,banned,expired_at,remarks,created_at,updated_at,next_reset_at,is_admin);
INSERT INTO v2_user VALUES(1,'example@test.invalid','fixture-token','2796354c-621c-4119-bd88-a6776cce99dc',4,2,0,0,70,30,1000,0,NULL,'',0,0,NULL,0);
INSERT INTO v2_user VALUES(99,'admin@test.invalid','admin-token','7337f865-4005-4e10-8bd8-c0095e4582aa',4,2,0,0,0,0,1000,0,NULL,'',0,0,NULL,1);
CREATE TABLE v2_stat_server(server_id,u,d,record_at,record_type);
CREATE TABLE v2_stat_user(user_id,u,d,record_at,record_type);
`)
	epoch := time.Date(2026, 12, 1, 0, 0, 0, 0, time.FixedZone("UTC+8", 8*3600)).Unix()
	sqlite("INSERT INTO v2_stat_user VALUES(1,70,30,?,'d'),(99,20,30,?,'d')", epoch, epoch)
	sqlite("INSERT INTO v2_stat_server VALUES(17,70,30,?,'d')", epoch)

	if err := command(); err == nil || !strings.Contains(err.Error(), "3 (system=1)") || !strings.Contains(err.Error(), "4 (3)") {
		t.Fatalf("expected both unresolved plans: %v", err)
	}
	want("SELECT count(*)::text FROM machines", "0")
	sqlite(`INSERT INTO v2_settings VALUES('reset_traffic_method','"0"')`)
	run("--dry-run", "--plan-reset", "4=never")
	want("SELECT count(*)::text FROM machines", "0")
	run("--plan-reset", "4=never")
	want("SELECT string_agg(reset_strategy,',' ORDER BY id) FROM plans WHERE id LIKE 'pln_xb_%'", "never,calendar_month,never")
	if zone == "UTC" {
		want("SELECT day::text FROM imported_user_traffic_daily", "2026-11-30")
		want("SELECT day::text FROM imported_node_traffic_daily", "2026-11-30")
		// Prior importers stored UTC days without a source-zone marker.
		target("DROP TABLE xboard_history_timezone; DELETE FROM schema_migrations WHERE version=40")
		if err := importXboardCommand(ctx, pool, []string{"--source", path}); err != nil {
			t.Fatal(err)
		}
		want("SELECT timezone FROM xboard_history_timezone", "UTC")
		want("SELECT count(*)::text FROM imported_user_traffic_daily", "1")

		return
	}
	want("SELECT user_id||'/'||day||'/'||(upload_bytes+download_bytes) FROM imported_user_traffic_daily", "usr_xb_1/2026-12-01/100")
	want("SELECT day::text FROM imported_node_traffic_daily", "2026-12-01")

	target(`UPDATE nodes SET status='published',current_revision=1 WHERE id='nod_xb_17';
INSERT INTO node_revisions(id,node_id,revision,config) VALUES('rev_test','nod_xb_17',1,'{"test":true}');
UPDATE machines SET status='online' WHERE id='mch_xb_22';
UPDATE users SET traffic_used_bytes=145,subscription_token_plain='rotated' WHERE id='usr_xb_1';
UPDATE node_endpoints SET host='new.example' WHERE id='ep_xb_17';
UPDATE route_policies SET name='Edited' WHERE id='rte_xb_9';
DELETE FROM access_group_nodes WHERE node_id='nod_xb_17';`)
	sqlite(`INSERT INTO v2_server_group VALUES(8,'New group',0,0)`)
	run()
	want("SELECT status||'/'||current_revision FROM nodes WHERE id='nod_xb_17'", "published/1")
	want("SELECT config->>'test' FROM node_revisions WHERE id='rev_test'", "true")
	want("SELECT status FROM machines WHERE id='mch_xb_22'", "online")
	want("SELECT traffic_used_bytes||'/'||subscription_token_plain FROM users WHERE id='usr_xb_1'", "145/rotated")
	want("SELECT host FROM node_endpoints WHERE id='ep_xb_17'", "new.example")
	want("SELECT name FROM route_policies WHERE id='rte_xb_9'", "Edited")
	want("SELECT count(*)::text FROM access_group_nodes WHERE node_id='nod_xb_17'", "0")
	want("SELECT name FROM access_groups WHERE id='grp_xb_8'", "New group")

	sqlite("INSERT INTO v2_stat_user VALUES(1,1,2,'2026-11-30','d'),(1,3,4,'2026-11-29','d'),(1,3,4,'2026-11-30 12:00:00','d')")
	sqlite("INSERT INTO v2_stat_server VALUES(17,2,3,'2026-11-29','d')")
	if err := command("--stats-only"); err == nil {
		t.Fatal("unbounded history import accepted")
	}
	if err := command("--stats-only", "--source-timezone", "UTC", "--from", "2026-11-30", "--to", "2026-11-30"); err == nil || !strings.Contains(err.Error(), "already uses Asia/Shanghai") {
		t.Fatalf("unexpected timezone switch result: %v", err)
	}
	run("--stats-only", "--from", "2026-11-30", "--to", "2026-11-30")
	run("--stats-only", "--from", "2026-11-30", "--to", "2026-11-30")
	// The two unzoned November rows aggregate independently of the December sample.
	want("SELECT string_agg(day||'/'||(upload_bytes+download_bytes),',' ORDER BY day) FROM imported_user_traffic_daily", "2026-11-30/10,2026-12-01/100")
	want("SELECT string_agg(day::text,',' ORDER BY day) FROM imported_node_traffic_daily", "2026-12-01")
	want("SELECT traffic_used_bytes::text FROM users WHERE id='usr_xb_1'", "145")
}
