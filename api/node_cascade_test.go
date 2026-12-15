package api

import (
	"context"
	"testing"

	"github.com/dracory/nodestore"
)

// cascadeFake records every delete operation the cascade applies.
type cascadeFake struct {
	*fakeEngine
	deleted []string
}

func (f *cascadeFake) ApplyRunLocationOperation(ctx context.Context, req nodestore.RunLocationOperationRequest) (*nodestore.RunLocationView, error) {
	if req.Operation == nodestore.RunLocationOperationDelete {
		f.deleted = append(f.deleted, req.ItemID)
	}
	return &nodestore.RunLocationView{ID: req.ItemID}, nil
}

// TestNodeDeleteCascade proves the cascade deletes exactly the rows parked
// at the target node through the operator seam — never rows at other
// nodes — and reports the count.
func TestNodeDeleteCascade(t *testing.T) {
	base := newFakeEngine()
	base.locations = []nodestore.RunLocationView{
		{ID: "l1", WorkflowID: "wf", NodeID: "victim", State: "queued"},
		{ID: "l2", WorkflowID: "wf", NodeID: "victim", State: "timer"},
		{ID: "l3", WorkflowID: "wf", NodeID: "bystander", State: "queued"},
	}
	engine := &cascadeFake{fakeEngine: base}
	handler := New(newTestStore(t), engine)

	env, _ := postAPI(t, handler, "/api/node-delete-cascade", map[string]interface{}{
		"workflow_id": "wf", "node_id": "victim",
	})
	data := apiData(t, env, "/api/node-delete-cascade")
	if data["deleted"] != float64(2) {
		t.Fatalf("deleted=%v want 2", data["deleted"])
	}
	if len(engine.deleted) != 2 || engine.deleted[0] == "l3" || engine.deleted[1] == "l3" {
		t.Fatalf("cascade touched bystander rows: %v", engine.deleted)
	}
}

// TestWorkflowDeleteRefusedWhileDeployed proves a deployed workflow
// cannot be deleted — the runner would keep mutating durable rows
// beneath the purge.
func TestWorkflowDeleteRefusedWhileDeployed(t *testing.T) {
	store := newTestStore(t)
	wf := nodestore.NewWorkflow("wf-deployed").SetID("wf-deployed").SetDeployed(true)
	if err := store.WorkflowCreate(context.Background(), wf); err != nil {
		t.Fatalf("seed workflow: %v", err)
	}
	handler := New(store, newFakeEngine())

	env, _ := postAPI(t, handler, "/api/workflow-delete", map[string]interface{}{"id": "wf-deployed"})
	if env["status"] != "error" {
		t.Fatalf("deployed delete must error: %v", env)
	}
	if found, err := store.WorkflowFindByID(context.Background(), "wf-deployed"); err != nil || found == nil {
		t.Fatalf("deployed workflow was deleted")
	}
}

// TestWorkflowDeleteStoppedSucceeds proves a stopped workflow deletes
// cleanly.
func TestWorkflowDeleteStoppedSucceeds(t *testing.T) {
	store := newTestStore(t)
	wf := nodestore.NewWorkflow("wf-stopped").SetID("wf-stopped")
	if err := store.WorkflowCreate(context.Background(), wf); err != nil {
		t.Fatalf("seed workflow: %v", err)
	}
	handler := New(store, newFakeEngine())

	env, _ := postAPI(t, handler, "/api/workflow-delete", map[string]interface{}{"id": "wf-stopped"})
	if env["status"] != "success" {
		t.Fatalf("stopped delete must succeed: %v", env)
	}
}
