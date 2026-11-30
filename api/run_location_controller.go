package api

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"time"

	guapi "github.com/dracory/api"
	"github.com/dracory/nodestore"
)

// Run-location operator endpoints (Phase 3): the engine owns live-memory
// reconciliation, so mutations are required to route through it; reads can
// fall back to the store's own projection when the engine cannot provide
// one. Payload text is never returned — views carry hash/size only.

// runLocationOperator is the optional EngineInterface extension the
// operator seam needs. noderunner.WorkflowEngine satisfies it
// structurally; it stays an assertion so older engines keep compiling.
type runLocationOperator interface {
	RunLocations(ctx context.Context, workflowID string) ([]nodestore.RunLocationView, error)
	RunLocation(ctx context.Context, workflowID, itemID string) (*nodestore.RunLocationView, error)
	ApplyRunLocationOperation(ctx context.Context, req nodestore.RunLocationOperationRequest) (*nodestore.RunLocationView, error)
}

// runLocationReader is the store-side read projection used when no
// operator-capable engine is wired (nodestore.EntityInboxStore).
type runLocationReader interface {
	RunLocations(ctx context.Context, workflowID string) ([]nodestore.RunLocationView, error)
}

type runLocationRequest struct {
	WorkflowID   string `json:"workflow_id"`
	ItemID       string `json:"item_id,omitempty"`
	Operation    string `json:"operation,omitempty"`
	TargetNodeID string `json:"target_node_id,omitempty"`
	Reason       string `json:"reason,omitempty"`
}

// operatorIdentity derives audit attribution from the authenticated
// request identity. Client-supplied operator fields are never trusted —
// when the host wires no identity provider the op is attributed to
// "unknown".
func (a *Api) operatorIdentity(r *http.Request) string {
	if a.identityProvider != nil {
		if id := a.identityProvider(r); id != "" {
			return id
		}
	}
	return "unknown"
}

func (a *Api) runLocationOperator() (runLocationOperator, error) {
	op, ok := a.engine.(runLocationOperator)
	if !ok || op == nil {
		return nil, errors.New("run location operations require a location-capable engine")
	}
	return op, nil
}

func (a *Api) runLocationReader() (runLocationReader, error) {
	if op, err := a.runLocationOperator(); err == nil {
		return op, nil
	}
	if reader, ok := a.store.(runLocationReader); ok && reader != nil {
		return reader, nil
	}
	return nil, errors.New("run locations are not available")
}

// runLocationBacklog is the per-node backlog summary the editor panel
// renders above the location list.
type runLocationBacklog struct {
	NodeID           string   `json:"node_id"`
	Count            int      `json:"count"`
	OldestEnqueuedAt string   `json:"oldest_enqueued_at"`
	OldestAgeSeconds int64    `json:"oldest_age_seconds"`
	States           []string `json:"states"`
	Kinds            []string `json:"kinds"`
}

func summarizeRunLocations(locations []nodestore.RunLocationView, now time.Time) []runLocationBacklog {
	type agg struct {
		count    int
		oldest   string
		oldestAt time.Time
		states   map[string]bool
		kinds    map[string]bool
	}
	byNode := map[string]*agg{}
	order := []string{}
	for _, loc := range locations {
		nodeID := loc.NodeID
		if nodeID == "" {
			nodeID = "(unknown)"
		}
		a := byNode[nodeID]
		if a == nil {
			a = &agg{states: map[string]bool{}, kinds: map[string]bool{}}
			byNode[nodeID] = a
			order = append(order, nodeID)
		}
		a.count++
		if loc.EnqueuedAt != "" {
			if at, err := time.Parse(time.RFC3339Nano, loc.EnqueuedAt); err == nil {
				if a.oldest == "" || at.Before(a.oldestAt) {
					a.oldest, a.oldestAt = loc.EnqueuedAt, at
				}
			} else if at, err := time.Parse("2006-01-02 15:04:05", loc.EnqueuedAt); err == nil {
				at = at.UTC()
				if a.oldest == "" || at.Before(a.oldestAt) {
					a.oldest, a.oldestAt = loc.EnqueuedAt, at
				}
			}
		}
		if loc.State != "" {
			a.states[loc.State] = true
		}
		if loc.Kind != "" {
			a.kinds[loc.Kind] = true
		}
	}
	sort.Strings(order)
	out := make([]runLocationBacklog, 0, len(order))
	for _, nodeID := range order {
		a := byNode[nodeID]
		entry := runLocationBacklog{NodeID: nodeID, Count: a.count, OldestEnqueuedAt: a.oldest}
		if !a.oldestAt.IsZero() {
			entry.OldestAgeSeconds = int64(now.Sub(a.oldestAt).Seconds())
			if entry.OldestAgeSeconds < 0 {
				entry.OldestAgeSeconds = 0
			}
		}
		for s := range a.states {
			entry.States = append(entry.States, s)
		}
		for k := range a.kinds {
			entry.Kinds = append(entry.Kinds, k)
		}
		sort.Strings(entry.States)
		sort.Strings(entry.Kinds)
		out = append(out, entry)
	}
	return out
}

// runLocations lists the workflow's durable queue locations plus a
// per-node backlog summary (count, oldest age, states).
func (a *Api) runLocations(w http.ResponseWriter, r *http.Request) {
	var req runLocationRequest
	if err := bindJSON(r, &req); err != nil {
		respond(w, guapi.Error(err.Error()))
		return
	}
	if req.WorkflowID == "" {
		respond(w, guapi.Error("workflow_id is required"))
		return
	}
	reader, err := a.runLocationReader()
	if err != nil {
		respond(w, guapi.Error(err.Error()))
		return
	}
	locations, err := reader.RunLocations(r.Context(), req.WorkflowID)
	if err != nil {
		respond(w, guapi.Error(err.Error()))
		return
	}
	respond(w, guapi.SuccessWithData("run locations fetched", map[string]interface{}{
		"workflow_id": req.WorkflowID,
		"count":       len(locations),
		"locations":   locations,
		"backlog":     summarizeRunLocations(locations, time.Now().UTC()),
	}))
}

// runLocationOperation applies one operator mutation (hold, release,
// retry, delete, move) through the engine so the durable transition and
// the live-queue reconciliation stay atomic from the operator's view.
func (a *Api) runLocationOperation(w http.ResponseWriter, r *http.Request) {
	var req runLocationRequest
	if err := bindJSON(r, &req); err != nil {
		respond(w, guapi.Error(err.Error()))
		return
	}
	if req.WorkflowID == "" || req.ItemID == "" || req.Operation == "" {
		respond(w, guapi.Error("workflow_id, item_id and operation are required"))
		return
	}
	op, err := a.runLocationOperator()
	if err != nil {
		respond(w, guapi.Error(err.Error()))
		return
	}
	view, err := op.ApplyRunLocationOperation(r.Context(), nodestore.RunLocationOperationRequest{
		WorkflowID:   req.WorkflowID,
		ItemID:       req.ItemID,
		Operation:    req.Operation,
		TargetNodeID: req.TargetNodeID,
		Operator:     a.operatorIdentity(r),
		Reason:       req.Reason,
	})
	if err != nil {
		respond(w, guapi.Error(err.Error()))
		return
	}
	respond(w, guapi.SuccessWithData("run location operation applied", map[string]interface{}{
		"workflow_id": req.WorkflowID,
		"item_id":     req.ItemID,
		"operation":   req.Operation,
		"location":    view,
	}))
}
