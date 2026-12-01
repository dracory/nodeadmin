package api

import (
	"context"
	"net/http"

	guapi "github.com/dracory/api"
	"github.com/dracory/nodestore"
)

// nodeDeleteCascadeRequest is the payload for the node deletion cascade:
// the editor calls it after the operator confirms that parked work at a
// canvas-deleted node may be permanently destroyed.
type nodeDeleteCascadeRequest struct {
	WorkflowID string `json:"workflow_id"`
	NodeID     string `json:"node_id"`
}

// nodeDeleteCascade permanently removes every durable location parked at
// one node — the deletion-cascade half of the editor's node-delete flow.
// Rows are deleted through the engine's operator seam so timer-held
// instances resolve terminally and live memory reconciles exactly as for
// operator-initiated deletes. Rows in transient states that refuse the
// delete (mid-claim) are reported, not silently skipped: the caller
// surfaces the count so the operator knows what remains.
func (a *Api) nodeDeleteCascade(w http.ResponseWriter, r *http.Request) {
	var req nodeDeleteCascadeRequest
	if err := bindJSON(r, &req); err != nil {
		respond(w, guapi.Error(err.Error()))
		return
	}
	if req.WorkflowID == "" || req.NodeID == "" {
		respond(w, guapi.Error("workflow_id and node_id are required"))
		return
	}
	op, err := a.runLocationOperator()
	if err != nil {
		respond(w, guapi.Error(err.Error()))
		return
	}
	locations, err := op.RunLocations(r.Context(), req.WorkflowID)
	if err != nil {
		respond(w, guapi.Error(err.Error()))
		return
	}
	operator := a.operatorIdentity(r)
	deleted := 0
	failed := 0
	for _, loc := range locations {
		if loc.NodeID != req.NodeID {
			continue
		}
		_, err := op.ApplyRunLocationOperation(r.Context(), nodestore.RunLocationOperationRequest{
			WorkflowID: req.WorkflowID,
			ItemID:     loc.ID,
			Operation:  nodestore.RunLocationOperationDelete,
			Operator:   operator,
			Reason:     "node deleted",
		})
		if err != nil {
			failed++
			continue
		}
		deleted++
	}
	respond(w, guapi.SuccessWithData("node locations purged", map[string]any{
		"deleted": deleted,
		"failed":  failed,
	}))
}

// nodeLocationCount reports how much durable work is parked at one node —
// the count the editor's delete confirmation names.
func (a *Api) nodeLocationCount(ctx context.Context, workflowID, nodeID string) (int, error) {
	reader, err := a.runLocationReader()
	if err != nil {
		return 0, err
	}
	locations, err := reader.RunLocations(ctx, workflowID)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, loc := range locations {
		if loc.NodeID == nodeID {
			count++
		}
	}
	return count, nil
}
