package api

import (
	"context"
	"errors"
	"net/http"

	guapi "github.com/dracory/api"
	"github.com/dracory/nodestore"
)

// journalReader is the read-only traveller journal projection exposed by
// nodestore. It is deliberately outside StoreInterface so older store
// implementations keep satisfying the main contract.
type journalReader interface {
	JournalInstance(ctx context.Context, workflowID, instanceID string) (*nodestore.JournalInstanceView, error)
	JournalInstances(ctx context.Context, workflowID string) ([]nodestore.JournalInstanceView, error)
	JournalTimeline(ctx context.Context, workflowID, instanceID string) ([]nodestore.JournalEventView, error)
	JournalLineage(ctx context.Context, workflowID, instanceID string) (*nodestore.JournalLineageView, error)
}

type travellerInstanceRequest struct {
	WorkflowID string `json:"workflow_id"`
	InstanceID string `json:"instance_id"`
}

func (a *Api) travellerJournalReader() (journalReader, error) {
	reader, ok := a.store.(journalReader)
	if !ok {
		return nil, errors.New("traveller journal not available")
	}
	return reader, nil
}

// travellerInstances lists current traveller-instance locations/state for one
// workflow. Payload text is never exposed; each row carries hash/size only.
func (a *Api) travellerInstances(w http.ResponseWriter, r *http.Request) {
	var req travellerInstanceRequest
	if err := bindJSON(r, &req); err != nil {
		respond(w, guapi.Error(err.Error()))
		return
	}
	if req.WorkflowID == "" {
		respond(w, guapi.Error("workflow_id is required"))
		return
	}
	reader, err := a.travellerJournalReader()
	if err != nil {
		respond(w, guapi.Error(err.Error()))
		return
	}
	instances, err := reader.JournalInstances(r.Context(), req.WorkflowID)
	if err != nil {
		respond(w, guapi.Error(err.Error()))
		return
	}
	respond(w, guapi.SuccessWithData("traveller instances fetched", map[string]interface{}{
		"workflow_id": req.WorkflowID,
		"count":       len(instances),
		"instances":   instances,
	}))
}

// travellerInstanceTimeline returns one instance's ordered travel events.
func (a *Api) travellerInstanceTimeline(w http.ResponseWriter, r *http.Request) {
	var req travellerInstanceRequest
	if err := bindJSON(r, &req); err != nil {
		respond(w, guapi.Error(err.Error()))
		return
	}
	if req.WorkflowID == "" || req.InstanceID == "" {
		respond(w, guapi.Error("workflow_id and instance_id are required"))
		return
	}
	reader, err := a.travellerJournalReader()
	if err != nil {
		respond(w, guapi.Error(err.Error()))
		return
	}
	instance, err := reader.JournalInstance(r.Context(), req.WorkflowID, req.InstanceID)
	if err != nil {
		respond(w, guapi.Error(err.Error()))
		return
	}
	if instance == nil {
		respond(w, guapi.Error("traveller instance not found"))
		return
	}
	events, err := reader.JournalTimeline(r.Context(), req.WorkflowID, req.InstanceID)
	if err != nil {
		respond(w, guapi.Error(err.Error()))
		return
	}
	respond(w, guapi.SuccessWithData("traveller timeline fetched", map[string]interface{}{
		"workflow_id": req.WorkflowID,
		"instance_id": req.InstanceID,
		"count":       len(events),
		"events":      events,
	}))
}

// travellerInstanceLineage returns the direct parent/child family around one
// traveller instance, plus the connecting lineage edges.
func (a *Api) travellerInstanceLineage(w http.ResponseWriter, r *http.Request) {
	var req travellerInstanceRequest
	if err := bindJSON(r, &req); err != nil {
		respond(w, guapi.Error(err.Error()))
		return
	}
	if req.WorkflowID == "" || req.InstanceID == "" {
		respond(w, guapi.Error("workflow_id and instance_id are required"))
		return
	}
	reader, err := a.travellerJournalReader()
	if err != nil {
		respond(w, guapi.Error(err.Error()))
		return
	}
	lineage, err := reader.JournalLineage(r.Context(), req.WorkflowID, req.InstanceID)
	if err != nil {
		respond(w, guapi.Error(err.Error()))
		return
	}
	if lineage == nil {
		respond(w, guapi.Error("traveller instance not found"))
		return
	}
	respond(w, guapi.SuccessWithData("traveller lineage fetched", map[string]interface{}{
		"workflow_id": req.WorkflowID,
		"instance_id": req.InstanceID,
		"lineage":     lineage,
	}))
}
