package nodeadmin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dracory/nodestore"
)

// triggerFlow builds httpTrigger(listener "main") -> httpResponse and
// deploys it on the engine — the request is answered by the flow, not
// the trigger.
func deployTriggerFlow(t *testing.T, admin Interface, store nodestore.StoreInterface, wfID, path string, basicAuth ...string) {
	t.Helper()
	wf := nodestore.NewWorkflow(wfID).SetID(wfID).SetNodes([]nodestore.NodeInterface{
		nodestore.NewNode("trig", "httpTrigger").SetData(map[string]interface{}{
			"method":   "GET",
			"path":     path,
			"listener": "main",
		}),
		// GET payloads carry the query object (Node-RED parity), so a
		// function node surfaces msg.req — params included — as the
		// response body for the roundtrip assertion.
		nodestore.NewNode("echo", "function").SetData(map[string]interface{}{
			"func": "msg.payload = msg.req; return msg;",
		}),
		nodestore.NewNode("resp", "httpResponse").SetData(map[string]interface{}{}),
	}).SetEdges([]nodestore.EdgeInterface{
		nodestore.NewEdge("e1", "trig", "echo"),
		nodestore.NewEdge("e2", "echo", "resp"),
	})
	if err := store.WorkflowCreate(context.Background(), wf); err != nil {
		t.Fatalf("workflow create: %v", err)
	}
	raw, _ := json.Marshal(map[string]interface{}{"id": wfID})
	req := httptest.NewRequest(http.MethodPost, "/api/workflow-start", strings.NewReader(string(raw)))
	req.Header.Set("Content-Type", "application/json")
	if len(basicAuth) == 2 {
		req.SetBasicAuth(basicAuth[0], basicAuth[1])
	}
	rec := httptest.NewRecorder()
	admin.ServeHTTP(rec, req)
	var env map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil || env["status"] != "success" {
		t.Fatalf("workflow-start failed: %v body=%s", err, rec.Body.String())
	}
	t.Cleanup(func() {
		stopRaw, _ := json.Marshal(map[string]interface{}{"id": wfID})
		stopReq := httptest.NewRequest(http.MethodPost, "/api/workflow-stop", strings.NewReader(string(stopRaw)))
		stopReq.Header.Set("Content-Type", "application/json")
		if len(basicAuth) == 2 {
			stopReq.SetBasicAuth(basicAuth[0], basicAuth[1])
		}
		admin.ServeHTTP(httptest.NewRecorder(), stopReq)
	})
}

// TestTriggerRoundtrip proves the P2 seam end to end: nodeadmin wires
// its endpointRouter onto the concrete engine at mount, the
// httpTrigger "main" node mounts its route on it, and a request
// through the admin handler is answered by the flow's httpResponse.
func TestTriggerRoundtrip(t *testing.T) {
	admin, _, store := newEngineTestAdmin(t)
	deployTriggerFlow(t, admin, store, "wf-listener", "/hook/:id")

	rec := httptest.NewRecorder()
	admin.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/hook/42", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("trigger roundtrip failed: %d body=%s", rec.Code, rec.Body.String())
	}
	var data map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &data); err != nil {
		t.Fatalf("response is not JSON: %v body=%s", err, rec.Body.String())
	}
	// The trigger injects the request object; params proves manual
	// dispatch populated PathValue for the ":id" wildcard.
	params, _ := data["params"].(map[string]interface{})
	if params["id"] != "42" {
		t.Fatalf("wildcard param not delivered, body=%s", rec.Body.String())
	}
}

// TestTriggerPublicEndpointRoundtrip proves the deliberately mounted
// public endpoint surface answers without the admin credentials while
// the compatibility dispatch inside admin.ServeHTTP remains protected.
func TestTriggerPublicEndpointRoundtrip(t *testing.T) {
	store := newTestStore(t)
	admin, err := New(Options{
		Store: store,
		IsAccessAllowed: func(r *http.Request) bool {
			u, p, ok := r.BasicAuth()
			return ok && u == "admin" && p == "s3cret"
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	deployTriggerFlow(t, admin, store, "wf-listener-public", "/public/hook", "admin", "s3cret")

	public := admin.PublicEndpoints()
	req := httptest.NewRequest(http.MethodGet, "/public/hook", nil)
	if !public.Matches(req) {
		t.Fatal("public endpoint handler does not claim the mounted route")
	}
	rec := httptest.NewRecorder()
	public.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("public endpoint must serve without admin auth: %d body=%s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	admin.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/public/hook", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("in-admin endpoint dispatch must remain behind auth, got %d", rec.Code)
	}
}

// TestPublicEndpointFallthrough exercises the composition hosts are
// expected to use: claimed endpoint requests serve publicly, unmatched
// paths delegate to the authenticated admin handler.
func TestPublicEndpointFallthrough(t *testing.T) {
	store := newTestStore(t)
	admin, err := New(Options{
		Store: store,
		IsAccessAllowed: func(r *http.Request) bool {
			u, p, ok := r.BasicAuth()
			return ok && u == "admin" && p == "s3cret"
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	deployTriggerFlow(t, admin, store, "wf-listener-fallthrough", "/fallthrough/hook", "admin", "s3cret")

	public := admin.PublicEndpoints()
	composed := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if public.Matches(r) {
			public.ServeHTTP(w, r)
			return
		}
		admin.ServeHTTP(w, r)
	})

	rec := httptest.NewRecorder()
	composed.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/fallthrough/hook", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("claimed endpoint did not serve publicly: %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	composed.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/missing", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unmatched path must fall through to authenticated admin, got %d", rec.Code)
	}
}

// TestTriggerBehindAuth proves the compatibility endpoint dispatch
// inside admin.ServeHTTP remains behind the admin access check for
// existing consumers that do not mount PublicEndpoints.
func TestTriggerBehindAuth(t *testing.T) {
	store := newTestStore(t)
	// Host-supplied gate: any scheme the host likes — this test's
	// stand-in checks Basic credentials it defines itself.
	admin, err := New(Options{
		Store: store,
		IsAccessAllowed: func(r *http.Request) bool {
			u, p, ok := r.BasicAuth()
			return ok && u == "admin" && p == "s3cret"
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	deployTriggerFlow(t, admin, store, "wf-listener-auth", "/hook", "admin", "s3cret")

	// Unauthenticated → the 401 challenge, before route dispatch.
	rec := httptest.NewRecorder()
	admin.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/hook", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("node route must sit behind admin auth, got %d", rec.Code)
	}

	// Authenticated → the flow answers.
	req := httptest.NewRequest(http.MethodGet, "/hook", nil)
	req.SetBasicAuth("admin", "s3cret")
	rec = httptest.NewRecorder()
	admin.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("authenticated trigger request failed: %d", rec.Code)
	}
}
