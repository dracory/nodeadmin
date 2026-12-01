package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/dracory/nodestore"
)

// TestRunLocationsList verifies the location list plus the per-node
// backlog summary the operator panel renders (count, oldest age, states)
// — and that payload fields never appear in the response.
func TestRunLocationsList(t *testing.T) {
	engine := newFakeEngine()
	engine.locations = []nodestore.RunLocationView{
		{ID: "loc-1", WorkflowID: "wf-1", NodeID: "node-b", Kind: "traveller", State: "queued", Status: "pending",
			EnqueuedAt:  time.Now().Add(-2 * time.Minute).UTC().Format(time.RFC3339Nano),
			PayloadHash: "hash-1", PayloadSize: 10, EligibleActions: []string{"hold", "delete", "move"}},
		{ID: "loc-2", WorkflowID: "wf-1", NodeID: "node-b", Kind: "inbox", State: "queued", Status: "held",
			EnqueuedAt: time.Now().Add(-time.Minute).UTC().Format(time.RFC3339Nano), Held: true},
		{ID: "loc-3", WorkflowID: "wf-1", NodeID: "node-a", Kind: "traveller", State: "failed",
			PayloadHash: "hash-3", PayloadSize: 4, EligibleActions: []string{"retry", "delete", "move"}},
		{ID: "loc-4", WorkflowID: "wf-1", NodeID: "node-c", Kind: "timer", State: "timer", Status: "pending",
			DueAt: time.Now().Add(time.Minute).UTC().Format(time.RFC3339Nano), Action: "delay-release",
			TimerKey: "hold:message-1", TimerGroup: "hold", PayloadHash: "hash-4", PayloadSize: 12,
			EligibleActions: []string{"release", "delete"}},
	}
	handler := New(newTestStore(t), engine)

	env, _ := postAPI(t, handler, "/api/run-locations", map[string]interface{}{"workflow_id": "wf-1"})
	data := apiData(t, env, "/api/run-locations")
	if got := data["count"]; got != float64(4) {
		t.Fatalf("count = %v, want 4", got)
	}
	backlog := data["backlog"].([]interface{})
	if len(backlog) != 3 {
		t.Fatalf("backlog groups = %d, want 3: %#v", len(backlog), backlog)
	}
	byNode := map[string]map[string]interface{}{}
	for _, raw := range backlog {
		entry := raw.(map[string]interface{})
		byNode[entry["node_id"].(string)] = entry
	}
	nodeB := byNode["node-b"]
	if nodeB == nil || nodeB["count"] != float64(2) {
		t.Fatalf("node-b backlog = %#v", nodeB)
	}
	if nodeB["oldest_age_seconds"].(float64) < 119 {
		t.Fatalf("node-b oldest age too small: %#v", nodeB)
	}
	if len(nodeB["states"].([]interface{})) != 1 || len(nodeB["kinds"].([]interface{})) != 2 {
		t.Fatalf("node-b states/kinds = %#v", nodeB)
	}

	locations := data["locations"].([]interface{})
	var timer map[string]interface{}
	for _, item := range locations {
		loc := item.(map[string]interface{})
		if loc["kind"] == "timer" {
			timer = loc
		}
	}
	if timer == nil || timer["due_at"] == "" || timer["action"] != "delay-release" || timer["timer_key"] != "hold:message-1" {
		t.Fatalf("timer location projection missing due/action/key: %#v", timer)
	}

	raw, _ := json.Marshal(env)
	if strings.Contains(string(raw), `"payload"`) {
		t.Fatalf("run-locations response leaked a payload field: %s", raw)
	}
}

// TestRunLocationOperation verifies mutations route through the engine's
// operator seam — and that audit attribution comes from the server-side
// authenticated identity, never from a client-supplied "operator" field.
func TestRunLocationOperation(t *testing.T) {
	engine := newFakeEngine()
	engine.appliedView = &nodestore.RunLocationView{
		ID: "loc-1", WorkflowID: "wf-1", NodeID: "node-a", Kind: "traveller",
		State: "queued", Status: "pending", EligibleActions: []string{"hold", "delete", "move"},
	}
	handler := New(newTestStore(t), engine)
	handler.SetIdentityProvider(func(*http.Request) string { return "admin-tester" })

	env, _ := postAPI(t, handler, "/api/run-location-operation", map[string]interface{}{
		// The client tries to spoof a different operator; the wired
		// identity must win.
		"workflow_id": "wf-1", "item_id": "loc-1", "operation": "release", "operator": "spoofed-root", "reason": "manual",
	})
	data := apiData(t, env, "/api/run-location-operation")
	if data["location"].(map[string]interface{})["id"] != "loc-1" {
		t.Fatalf("location view = %#v", data["location"])
	}
	req := engine.appliedReq
	if req == nil || req.Operation != "release" || req.Operator != "admin-tester" || req.Reason != "manual" {
		t.Fatalf("applied request = %#v", req)
	}
}

// TestRunLocationOperationUnknownOperator attributes to "unknown" when
// no identity provider is wired — still never to a client field.
func TestRunLocationOperationUnknownOperator(t *testing.T) {
	engine := newFakeEngine()
	handler := New(newTestStore(t), engine)

	postAPI(t, handler, "/api/run-location-operation", map[string]interface{}{
		"workflow_id": "wf-1", "item_id": "loc-1", "operation": "delete", "operator": "spoofed-root",
	})
	req := engine.appliedReq
	if req == nil || req.Operator != "unknown" {
		t.Fatalf("unauthenticated op must attribute to \"unknown\", got %#v", req)
	}
}

// TestRunLocationOperationErrors covers required-field validation and
// engine failure propagation.
func TestRunLocationOperationErrors(t *testing.T) {
	engine := newFakeEngine()
	handler := New(newTestStore(t), engine)

	env, _ := postAPI(t, handler, "/api/run-location-operation", map[string]interface{}{"workflow_id": "wf-1"})
	if msg := apiError(t, env, "/api/run-location-operation"); msg != "workflow_id, item_id and operation are required" {
		t.Fatalf("unexpected validation error: %q", msg)
	}

	engine.locationErr = errors.New("location changed concurrently")
	env, _ = postAPI(t, handler, "/api/run-location-operation", map[string]interface{}{
		"workflow_id": "wf-1", "item_id": "loc-1", "operation": "delete",
	})
	if msg := apiError(t, env, "/api/run-location-operation"); msg != "location changed concurrently" {
		t.Fatalf("engine error not propagated: %q", msg)
	}
}
