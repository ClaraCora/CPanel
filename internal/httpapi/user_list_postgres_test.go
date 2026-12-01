package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"cpanel/internal/domain"
)

func TestAccountListingDoesNotWaitForTrafficLockPostgres(t *testing.T) {
	server, pool, handler := consistencyPostgres(t)
	ctx := t.Context()
	user, err := server.store.CreateUser(ctx, domain.UserCreate{Name: "Concurrent lookup"})
	if err != nil {
		t.Fatal(err)
	}
	traffic, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer traffic.Rollback(ctx)
	if _, err := traffic.Exec(ctx, `SELECT id FROM users WHERE id=$1 FOR UPDATE`, user.ID); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/ca/ht/yh", "/ca/ht/yh?page=1&page_size=1&q=Concurrent"} {
		result := make(chan *httptest.ResponseRecorder, 1)
		go func() { result <- consistencyCall(handler, http.MethodGet, path, "", "", "") }()
		select {
		case response := <-result:
			if response.Code != http.StatusOK {
				t.Fatalf("GET %s status=%d %s", path, response.Code, response.Body.String())
			}
			var body struct {
				Data json.RawMessage `json:"data"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			var users []domain.User
			if path == "/ca/ht/yh" {
				err = json.Unmarshal(body.Data, &users)
			} else {
				var page struct {
					Items []domain.User `json:"items"`
					Total int           `json:"total"`
				}
				err = json.Unmarshal(body.Data, &page)
				if page.Total != 1 {
					t.Fatalf("paged total=%d", page.Total)
				}
				users = page.Items
			}
			if err != nil || len(users) != 1 || users[0].ID != user.ID || users[0].ConfigVersion < 1 {
				t.Fatalf("unexpected list=%+v err=%v", users, err)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("GET %s blocked on an unrelated traffic writer", path)
		}
	}
}

func TestSingleAccountDetailVersionsConflictAndRemovalPostgres(t *testing.T) {
	server, _, handler := consistencyPostgres(t)
	ctx := t.Context()
	target, err := server.store.CreateUser(ctx, domain.UserCreate{Name: "Target"})
	if err != nil {
		t.Fatal(err)
	}
	other, err := server.store.CreateUser(ctx, domain.UserCreate{Name: "Other"})
	if err != nil {
		t.Fatal(err)
	}
	path := "/ca/ht/yh/" + target.ID
	read := func(name, etag string, wantVersion int64) {
		t.Helper()
		response := consistencyCall(handler, http.MethodGet, path, "", "", "")
		if response.Code != http.StatusOK || response.Header().Get("ETag") != etag {
			t.Fatalf("GET detail=%d ETag=%s body=%s", response.Code, response.Header().Get("ETag"), response.Body.String())
		}
		var result struct{ Data domain.User }
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || result.Data.ID != target.ID || result.Data.Name != name || result.Data.ConfigVersion != wantVersion {
			t.Fatalf("unexpected detail ID/version/name: %+v %v", result.Data, err)
		}
	}
	read("Target", `"1"`, 1)
	save := consistencyCall(handler, http.MethodPatch, path, `{"name":"Second editor"}`, "", `"1"`)
	if save.Code != http.StatusOK {
		t.Fatalf("update=%d %s", save.Code, save.Body)
	}
	stale := consistencyCall(handler, http.MethodPatch, path, `{"name":"Stale edit"}`, "", `"1"`)
	var rejected struct{ Error struct{ Code string } }
	if err := json.Unmarshal(stale.Body.Bytes(), &rejected); err != nil || stale.Code != http.StatusConflict || rejected.Error.Code != "EDIT_VERSION_CONFLICT" {
		t.Fatalf("stale edit=%d %s %v", stale.Code, stale.Body, err)
	}
	read("Second editor", `"2"`, 2)
	retry := consistencyCall(handler, http.MethodPatch, path, `{"name":"Reviewed"}`, "", `"2"`)
	if retry.Code != http.StatusOK {
		t.Fatalf("retry=%d %s", retry.Code, retry.Body)
	}
	read("Reviewed", `"3"`, 3)
	removed := consistencyCall(handler, http.MethodDelete, path, "", "", `"3"`)
	if removed.Code != http.StatusOK {
		t.Fatalf("delete=%d %s", removed.Code, removed.Body)
	}
	for _, missing := range []string{path, "/ca/ht/yh/missing"} {
		if got := consistencyCall(handler, http.MethodGet, missing, "", "", ""); got.Code != http.StatusNotFound {
			t.Fatalf("missing=%d %s", got.Code, got.Body)
		}
	}
	legacy := consistencyCall(handler, http.MethodGet, "/ca/ht/yh", "", "", "")
	var list struct{ Data []domain.User }
	if err := json.Unmarshal(legacy.Body.Bytes(), &list); err != nil || legacy.Code != http.StatusOK || len(list.Data) != 1 || list.Data[0].ID != other.ID {
		t.Fatalf("legacy GET=%d %s err=%v", legacy.Code, legacy.Body, err)
	}
}

func TestVersionedPlanAndGroupPatchSkipUnrelatedAccountLocksPostgres(t *testing.T) {
	server, pool, handler := consistencyPostgres(t)
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `INSERT INTO access_groups(id,name) VALUES('g1','One'),('g2','Two');
		INSERT INTO plans(id,name,access_group_id) VALUES('p1','One','g1'),('p2','Two','g2');
		INSERT INTO machines(id,name) VALUES('m1','M1');
		INSERT INTO nodes(id,machine_id,name,protocol,server_port,status) VALUES('n1','m1','N1','socks',1080,'published');
		INSERT INTO access_group_nodes(access_group_id,node_id) VALUES('g1','n1')`); err != nil {
		t.Fatal(err)
	}
	plan := "p2"
	other, err := server.store.CreateUser(ctx, domain.UserCreate{Name: "Other plan", PlanID: &plan})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE users SET traffic_used_bytes=99 WHERE id=$1`, other.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM control_changes`); err != nil {
		t.Fatal(err)
	}
	busy, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Rollback(ctx)
	if _, err := busy.Exec(ctx, `SELECT id FROM users WHERE id=$1 FOR UPDATE`, other.ID); err != nil {
		t.Fatal(err)
	}
	for _, request := range []struct{ path, body, version string }{
		{"/ca/ht/tc/p1", `{"notes":"updated"}`, `"1"`},
		{"/ca/ht/qxz/g1", `{"notes":"updated","node_ids":["n1"]}`, `"2"`},
	} {
		bounded, cancel := context.WithTimeout(ctx, 3*time.Second)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, consistencyRequest(http.MethodPatch, request.path, request.body, "", request.version).WithContext(bounded))
		cancel()
		if response.Code != http.StatusOK {
			t.Fatalf("%s with locked unrelated user=%d %s", request.path, response.Code, response.Body)
		}
	}
	var used, notifications int64
	if err := busy.QueryRow(ctx, `SELECT traffic_used_bytes,(SELECT count(*) FROM control_changes) FROM users WHERE id=$1`, other.ID).Scan(&used, &notifications); err != nil || used != 99 || notifications != 0 {
		t.Fatalf("used=%d events=%d err=%v", used, notifications, err)
	}
}
