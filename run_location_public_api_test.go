package nodeadmin

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/dracory/entitystore"
	"github.com/dracory/noderunner"
	"github.com/dracory/nodestore"
	_ "modernc.org/sqlite"
)

// TestRunLocationPublicAPI exercises the integration boundary end to end:
// the /api/run-locations and /api/run-location-operation endpoints on the
// real nodeadmin handler, dispatching into a real noderunner engine, over
// real nodestore durable rows — no fakes anywhere in the loop. All five
// operator actions are driven through the public surface: hold, release,
// move, delete, and retry (a failed traveller instance — the only state
// where retry is eligible). It also proves operator attribution is the
// server-side authenticated identity, not a caller-supplied field.
func TestRunLocationPublicAPI(t *testing.T) {
	// File-backed SQLite: the engine's durable drainer runs concurrent
	// transactions, so the in-memory single-connection pool would
	// deadlock the harness (modernc :memory: is per-connection).
	db, err := sql.Open("sqlite", "file:"+t.TempDir()+"/locations.db?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	entityStore, err := entitystore.NewStore(entitystore.NewStoreOptions{
		DB:                 db,
		EntityTableName:    "entity",
		AttributeTableName: "attribute",
		AutomigrateEnabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	store, err := nodestore.NewStore(nodestore.NewStoreOptions{EntityStore: entityStore})
	if err != nil {
		t.Fatal(err)
	}
	engine := noderunner.NewWorkflowEngine()
	admin, err := New(Options{
		Store:           store,
		Engine:          engine,
		IsAccessAllowed: func(r *http.Request) bool { return true },
		GetAuthUserID:   func(r *http.Request) string { return "test-user" },
	})
	if err != nil {
		t.Fatal(err)
	}
	post := func(path, body string) map[string]interface{} {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		admin.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status %d: %s", path, rec.Code, rec.Body.String())
		}
		var env map[string]interface{}
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
			t.Fatalf("%s decode: %v", path, err)
		}
		if status, _ := env["status"].(string); status != "success" {
			t.Fatalf("%s failed: %s", path, rec.Body.String())
		}
		data, _ := env["data"].(map[string]interface{})
		return data
	}
	var workflowID string
	op := func(itemID, operation, extra string) map[string]interface{} {
		t.Helper()
		data := post("/api/run-location-operation", `{"workflow_id":"`+workflowID+
			`","item_id":"`+itemID+`","operation":"`+operation+`"`+extra+`}`)
		loc, _ := data["location"].(map[string]interface{})
		return loc
	}
	locationIDs := func() map[string]bool {
		data := post("/api/run-locations", `{"workflow_id":"`+workflowID+`"}`)
		out := map[string]bool{}
		for _, raw := range data["locations"].([]interface{}) {
			out[raw.(map[string]interface{})["id"].(string)] = true
		}
		return out
	}
	drain := func(itemID string) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for locationIDs()[itemID] {
			if time.Now().After(deadline) {
				_, _, events, _ := engine.GetWorkflowSnapshot(workflowID, 0)
				for _, ev := range events {
					t.Logf("event: %s %s %s", ev.Level, ev.NodeID, ev.Message)
				}
				t.Fatalf("row %s never drained", itemID)
			}
			time.Sleep(100 * time.Millisecond)
		}
	}

	// A real workflow through the public create endpoint.
	created := post("/api/workflow-create", `{"name":"loc api","nodes":[
		{"id":"node-a","type":"junction","position":{"x":0,"y":0},"data":{}},
		{"id":"node-b","type":"junction","position":{"x":100,"y":0},"data":{}}]}`)
	workflowID = created["workflow"].(map[string]interface{})["id"].(string)

	// Real durable rows seeded while the workflow is stopped, then parked
	// via the public hold endpoint — pre-deploy parking keeps every leg
	// deterministic (a pending row on a live workflow races the drainer).
	inbox := nodestore.NewEntityInboxStore(entityStore, db, "sqlite")
	seed := func(payload string) *nodestore.RunInboxItem {
		t.Helper()
		row := &nodestore.RunInboxItem{
			WorkflowID: workflowID, NodeID: "node-b",
			Payload: nodestore.NewMessage().SetPayload(payload),
		}
		if err := inbox.SaveInboxItem(row); err != nil {
			t.Fatal(err)
		}
		return row
	}
	item := seed("via-api")
	moveRow := seed("via-move")
	deleteRow := seed("via-delete")
	for _, row := range []*nodestore.RunInboxItem{item, moveRow, deleteRow} {
		if loc := op(row.ID, "hold", ""); loc["status"] != "held" {
			t.Fatalf("park %s failed: %v", row.ID, loc)
		}
	}
	// Retry needs a failed traveller instance — the only state where
	// retry is eligible. Seed through a traveller-flagged store handle,
	// then drive the instance terminal.
	// Traveller rows are projected only when the shared store's
	// traveller-execution flag is on — the wiring nodeadmin.New performs
	// builds that store internally, so enable it there too.
	if shared, ok := engine.DurableInboxStore.(*nodestore.EntityInboxStore); ok {
		shared.SetTravellerExecution(true)
	}
	engine.SetTravellerExecution(true)
	travellerInbox := nodestore.NewEntityInboxStore(entityStore, db, "sqlite")
	travellerInbox.SetTravellerExecution(true)
	retryRow := &nodestore.RunInboxItem{
		WorkflowID: workflowID, NodeID: "node-b",
		Payload: nodestore.NewMessage().SetPayload("via-retry"),
	}
	if err := travellerInbox.SaveInboxItem(retryRow); err != nil {
		t.Fatal(err)
	}
	// Terminal shape: failed instances carry no queue delivery fields —
	// leaving them set would let the deploy survivor pass adopt the row.
	if err := entityStore.AttributesSet(context.Background(), retryRow.ID, map[string]string{
		"state": "failed", "queue_status": "", "queue_sequence": "",
		"queue_enqueued_at": "", "queue_claim_node_id": "",
	}); err != nil {
		t.Fatalf("mark retry row failed: %v", err)
	}

	// Attribution check on the real surface: a spoofed operator field in
	// the request body must lose to GetAuthUserID. Re-holding an already
	// held row errors, so probe with a fresh seeded row.
	probe := seed("via-probe")
	op(probe.ID, "hold", `,"operator":"spoofed-root"`)
	_, _, events, _ := engine.GetWorkflowSnapshot(workflowID, 0)
	attributed := ""
	for _, ev := range events {
		if strings.Contains(ev.Message, "location "+probe.ID) {
			attributed = ev.Message
		}
	}
	if !strings.Contains(attributed, "operator test-user") || strings.Contains(attributed, "spoofed-root") {
		t.Fatalf("audit attribution wrong — want operator test-user, got %q", attributed)
	}

	// Deploy through the public endpoint; parked and failed rows must
	// survive the engine's survivor adoption pass unclaimed.
	post("/api/workflow-start", `{"id":"`+workflowID+`","mode":"full"}`)
	defer func() { _ = engine.StopWorkflow(workflowID) }()
	time.Sleep(400 * time.Millisecond)
	ids := locationIDs()
	for _, row := range []*nodestore.RunInboxItem{item, moveRow, deleteRow, retryRow, probe} {
		if !ids[row.ID] {
			t.Fatalf("parked row %s vanished on deploy; locations now: %v", row.ID, ids)
		}
	}

	// Release: the engine reconciles the pending row into live memory
	// and the drainer delivers it — the durable row disappears once
	// executed and acked.
	if loc := op(item.ID, "release", `,"reason":"drain"`); loc["status"] != "pending" {
		t.Fatalf("release failed: %v", loc)
	}
	drain(item.ID)

	// Move: relocates the row to node-a; the moved pending row drains
	// there.
	if loc := op(moveRow.ID, "move", `,"target_node_id":"node-a"`); loc["node_id"] != "node-a" {
		t.Fatalf("move failed: %v", loc)
	}
	drain(moveRow.ID)

	// Delete: the row leaves the active queue immediately — no drain.
	if loc := op(deleteRow.ID, "delete", `,"reason":"cancel"`); loc["state"] != "deleted" {
		t.Fatalf("delete failed: %v", loc)
	}
	if locationIDs()[deleteRow.ID] {
		t.Fatal("deleted row still listed as a run location")
	}

	// Retry: the failed traveller instance re-enters the queue under the
	// same instance ID, then drains.
	if loc := op(retryRow.ID, "retry", `,"reason":"replay"`); loc["state"] != "queued" {
		t.Fatalf("retry failed: %v", loc)
	}
	drain(retryRow.ID)

	// Terminal guard through the public surface: an op on the deleted
	// row must now be rejected — history is not mutable.
	req := httptest.NewRequest(http.MethodPost, "/api/run-location-operation",
		strings.NewReader(`{"workflow_id":"`+workflowID+`","item_id":"`+deleteRow.ID+`","operation":"release"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	admin.ServeHTTP(rec, req)
	if strings.Contains(rec.Body.String(), `"status":"success"`) {
		t.Fatalf("op on deleted row succeeded: %s", rec.Body.String())
	}
}
