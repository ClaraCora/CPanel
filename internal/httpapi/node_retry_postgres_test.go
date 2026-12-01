package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"cpanel/internal/domain"
)

func TestRetryFailedNodeWithPendingDraftPostgres(t *testing.T) {
	server, pool, handler := consistencyPostgres(t)
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `INSERT INTO machines(id,name) VALUES('m_retry','Test machine')`); err != nil {
		t.Fatal(err)
	}
	node, err := server.store.CreateNode(ctx, domain.NodeCreate{Name: "Published", MachineID: "m_retry", Protocol: "socks", ServerPort: 1080})
	if err != nil {
		t.Fatal(err)
	}
	node, err = server.store.PublishNode(ctx, node.ID, "adm_consistency")
	if err != nil {
		t.Fatal(err)
	}
	send := func(rev int, status string) {
		t.Helper()
		body := fmt.Sprintf(`{"events":[{"type":"node.application","node_id":%d,"data":{"revision":%d,"status":%q,"stage":"kernel","error":"apply result"}}]}`, node.AgentID, rev, status)
		if _, err := server.store.RecordTelemetryBatch(ctx, "m_retry", domain.MustID("telemetry"), json.RawMessage(body)); err != nil {
			t.Fatal(err)
		}
	}
	send(1, "failed")
	// An ordinary publish remains idempotent after the Agent reports a failure.
	if got, err := server.store.PublishNode(ctx, node.ID, "adm_consistency"); err != nil || got.CurrentRevision != 1 {
		t.Fatalf("unchanged publish: %+v %v", got, err)
	}
	pending := "Pending draft"
	if _, err := server.store.UpdateNode(ctx, node.ID, domain.NodeUpdate{Name: &pending}); err != nil {
		t.Fatal(err)
	}
	path := "/ca/ht/jd/" + node.ID + "/cs"
	call := func(key string) int { return consistencyCall(handler, "POST", path, `{"revision":1}`, key, "").Code }
	if got := call(""); got != http.StatusBadRequest {
		t.Fatalf("missing intent accepted: %d", got)
	}
	result := make(chan int, 2)
	for _, key := range []string{"retry-race-first", "retry-race-second"} {
		go func() { result <- call(key) }()
	}
	a, b := <-result, <-result
	if !(a == 200 && b == 409 || a == 409 && b == 200) {
		t.Fatalf("concurrent requests: %d,%d", a, b)
	}
	var replayed int
	for _, key := range []string{"retry-race-first", "retry-race-second"} {
		response := consistencyCall(handler, "POST", path, `{"revision":1}`, key, "")
		if response.Code == http.StatusOK && response.Header().Get("Idempotency-Replayed") == "true" {
			replayed++
		}
	}
	if replayed != 1 {
		t.Fatalf("successful intent replayed %d times", replayed)
	}
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM control_changes WHERE node_id=$1 AND event_type='node.spec.replace'`, node.ID).Scan(&count); err != nil || count != 2 {
		t.Fatalf("publish + retry events=%d err=%v", count, err)
	}
	history, err := server.store.ListNodeRevisions(ctx, node.ID)
	if err != nil || len(history) != 2 || history[0].RetryOf == nil || *history[0].RetryOf != 1 {
		t.Fatalf("wrong retry history: %+v %v", history, err)
	}
	var doc struct {
		Node struct{ Name string }
		Spec struct{ Revision int }
	}
	if err := json.Unmarshal(history[0].Snapshot, &doc); err != nil || doc.Node.Name != "Published" || doc.Spec.Revision != 2 {
		t.Fatalf("retry snapshot used draft or old revision: %+v %v", doc, err)
	}
	check := func(status string, applied int) {
		t.Helper()
		got, err := server.store.GetNode(ctx, node.ID)
		if err != nil || !got.HasDraft || got.Name != pending || got.CurrentRevision != 2 || got.ApplyStatus != status || got.AppliedRevision != applied {
			t.Fatalf("unexpected result: %+v %v", got, err)
		}
	}
	send(1, "failed")
	check("", 0)
	send(1, "applied")
	check("", 1)
	send(2, "received")
	check("received", 1)
	send(1, "failed")
	check("received", 1)
	send(2, "applied")
	send(1, "failed")
	check("applied", 2)
}
