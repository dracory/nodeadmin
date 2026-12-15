package api

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	guapi "github.com/dracory/api"

	"github.com/dracory/nodestore"
)

// workflowJSON is the wire shape for workflows — identical to
// flowrunner.Workflow's JSON form
type workflowJSON struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Nodes       []nodeJSON     `json:"nodes"`
	Edges       []edgeJSON     `json:"edges"`
	View        map[string]any `json:"view,omitempty"`
	Deployed    bool           `json:"deployed,omitempty"`
	Paused      bool           `json:"paused,omitempty"`
	CreatedAt   time.Time      `json:"createdAt"`
	UpdatedAt   time.Time      `json:"updatedAt"`
}

type nodeJSON struct {
	ID       string         `json:"id"`
	Type     string         `json:"type"`
	Position positionJSON   `json:"position"`
	Data     map[string]any `json:"data"`
}

type positionJSON struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

type edgeJSON struct {
	ID        string `json:"id"`
	Source    string `json:"source"`
	SourceKey string `json:"sourceKey,omitempty"`
	Target    string `json:"target"`
	TargetKey string `json:"targetKey,omitempty"`
}

// nodeToJSON maps a stored node to its wire form
func nodeToJSON(n nodestore.NodeInterface) nodeJSON {
	return nodeJSON{
		ID:       n.GetID(),
		Type:     n.GetType(),
		Position: positionJSON{X: n.GetPositionX(), Y: n.GetPositionY()},
		Data:     n.GetData(),
	}
}

// edgeToJSON maps a stored edge to its wire form
func edgeToJSON(e nodestore.EdgeInterface) edgeJSON {
	return edgeJSON{
		ID:        e.GetID(),
		Source:    e.GetSource(),
		SourceKey: e.GetSourceKey(),
		Target:    e.GetTarget(),
		TargetKey: e.GetTargetKey(),
	}
}

// workflowToJSON maps a nodestore workflow to its wire form
func workflowToJSON(wf nodestore.WorkflowInterface) workflowJSON {
	out := workflowJSON{
		ID:          wf.GetID(),
		Name:        wf.GetName(),
		Description: wf.GetDescription(),
		Nodes:       []nodeJSON{},
		Edges:       []edgeJSON{},
		View:        wf.GetView(),
		Deployed:    wf.GetDeployed(),
		Paused:      wf.GetPaused(),
		CreatedAt:   wf.GetCreatedAt(),
		UpdatedAt:   wf.GetUpdatedAt(),
	}
	for _, n := range wf.GetNodes() {
		out.Nodes = append(out.Nodes, nodeToJSON(n))
	}
	for _, e := range wf.GetEdges() {
		out.Edges = append(out.Edges, edgeToJSON(e))
	}
	return out
}

// workflowFromJSON maps a wire workflow onto nodestore interfaces
func workflowFromJSON(j workflowJSON) (nodestore.WorkflowInterface, error) {
	if j.Name == "" {
		return nil, errors.New("workflow name is required")
	}
	wf := nodestore.NewWorkflow(j.Name).
		SetDescription(j.Description).
		SetView(j.View).
		SetDeployed(j.Deployed).
		SetPaused(j.Paused)
	if j.ID != "" {
		wf.SetID(j.ID)
	}
	for _, n := range j.Nodes {
		wf.AddNode(nodestore.NewNode(n.ID, n.Type).
			SetPosition(n.Position.X, n.Position.Y).
			SetData(n.Data))
	}
	for _, e := range j.Edges {
		wf.AddEdge(nodestore.NewEdge(e.ID, e.Source, e.Target).
			SetSourceKey(e.SourceKey).
			SetTargetKey(e.TargetKey))
	}
	return wf, nil
}

// idRequest carries an entity ID in the JSON request body
type idRequest struct {
	ID string `json:"id"`
}

func (a *Api) listWorkflows(w http.ResponseWriter, r *http.Request) {
	list, err := a.store.WorkflowList(r.Context(), nodestore.WorkflowQuery())
	if err != nil {
		respond(w, guapi.Error(err.Error()))
		return
	}
	workflows := make([]workflowJSON, 0, len(list))
	for _, wf := range list {
		workflows = append(workflows, workflowToJSON(wf))
	}
	respond(w, guapi.SuccessWithData("workflows retrieved successfully", map[string]any{
		"workflows": workflows,
	}))
}

func (a *Api) getWorkflow(w http.ResponseWriter, r *http.Request) {
	var req idRequest
	if err := bindJSON(r, &req); err != nil {
		respond(w, guapi.Error(err.Error()))
		return
	}
	wf, err := a.store.WorkflowFindByID(r.Context(), req.ID)
	if err != nil {
		respond(w, guapi.Error(err.Error()))
		return
	}
	if wf == nil {
		respond(w, guapi.Error("workflow not found"))
		return
	}
	respond(w, guapi.SuccessWithData("workflow retrieved successfully", map[string]any{
		"workflow": workflowToJSON(wf),
	}))
}

func (a *Api) createWorkflow(w http.ResponseWriter, r *http.Request) {
	var j workflowJSON
	if err := bindJSON(r, &j); err != nil {
		respond(w, guapi.Error(err.Error()))
		return
	}
	wf, err := workflowFromJSON(j)
	if err != nil {
		respond(w, guapi.Error(err.Error()))
		return
	}
	// Credential extraction (flowadmin creds-store parity): real
	// secret values move out of node.Data into credential entities
	// BEFORE the document persists, so the stored nodes keep only
	// sentinel markers and secrets never hit the workflow record.
	creds := nodestore.ExtractWorkflowCredentials(wf, nil)
	// The deployed flag is server-managed in flowadmin; nodestore has
	// no engine yet, so it is stored as supplied.
	if err := a.store.WorkflowCreate(r.Context(), wf); err != nil {
		respond(w, guapi.Error(err.Error()))
		return
	}
	if err := a.store.CredentialReplaceForWorkflow(r.Context(), wf.GetID(), creds); err != nil {
		respond(w, guapi.Error(err.Error()))
		return
	}
	respond(w, guapi.SuccessWithData("workflow created successfully", map[string]any{
		"workflow": workflowToJSON(wf),
	}))
}

// workflowUpdateRequest extends the wire workflow with the scoped-save
// fields. Scopes is a pointer so an absent key (full-document replace,
// legacy clients) stays distinguishable from an explicit empty list
// (view/metadata-only save).
type workflowUpdateRequest struct {
	workflowJSON
	Scopes        *[]string `json:"scopes"`
	UnscopedScope string    `json:"unscopedScope,omitempty"`
}

// childFlowScopeIndex indexes every childFlow reference form — stable id
// and display label — found in the given views' childFlows entities, so a
// stored node's data.childFlow resolves to its child flow id regardless of
// whether it carries the id (current model) or a legacy name.
func childFlowScopeIndex(views ...map[string]any) map[string]string {
	idx := map[string]string{}
	for _, view := range views {
		flows, _ := view["childFlows"].([]any)
		for _, f := range flows {
			m, ok := f.(map[string]any)
			if !ok {
				continue
			}
			id, _ := m["id"].(string)
			if id == "" {
				continue
			}
			idx[id] = id
			if label, _ := m["label"].(string); label != "" {
				idx[label] = id
			}
		}
	}
	return idx
}

func resolveChildFlowScope(ref string, idx map[string]string) string {
	if ref == "" {
		return ""
	}
	if id, ok := idx[ref]; ok {
		return id
	}
	return ref
}

// scopedWorkflowMerge builds the merged document for a scoped save: only
// the child entities owned by the requested scopes are replaced by the
// incoming nodes/edges; everything else is carried over untouched. A
// scope with no incoming nodes deletes that child flow's contents.
func scopedWorkflowMerge(j workflowJSON, scopes []string, unscopedScope string, existing nodestore.WorkflowInterface) (nodestore.WorkflowInterface, error) {
	idx := childFlowScopeIndex(j.View, existing.GetView())
	scopeSet := map[string]bool{}
	for _, s := range scopes {
		scopeSet[s] = true
		scopeSet[resolveChildFlowScope(s, idx)] = true
	}
	unscopedInScope := unscopedScope != "" && scopeSet[resolveChildFlowScope(unscopedScope, idx)]

	const unscopedKey = "\x00unscoped"
	nodeScope := func(n nodeJSON) string {
		// type:"component" nodes ARE the child flow entity — their own
		// id is the scope key.
		if n.Type == "component" {
			return n.ID
		}
		ref, _ := n.Data["childFlow"].(string)
		if ref == "" {
			return unscopedKey
		}
		return resolveChildFlowScope(ref, idx)
	}
	inScope := func(scope string) bool {
		if scope == unscopedKey {
			return unscopedInScope
		}
		return scopeSet[scope]
	}

	keptNodes := []nodeJSON{}
	keptScopes := map[string]string{} // kept node id -> scope
	droppedIDs := map[string]bool{}
	for _, n := range existing.GetNodes() {
		nj := nodeToJSON(n)
		sc := nodeScope(nj)
		if inScope(sc) {
			droppedIDs[nj.ID] = true
			continue
		}
		keptNodes = append(keptNodes, nj)
		keptScopes[nj.ID] = sc
	}
	keptEdges := []edgeJSON{}
	for _, e := range existing.GetEdges() {
		ej := edgeToJSON(e)
		// Drop wires touching a replaced node; keep everything else,
		// including edges whose endpoints live in untouched scopes.
		if droppedIDs[ej.Source] || droppedIDs[ej.Target] {
			continue
		}
		keptEdges = append(keptEdges, ej)
	}

	// Every incoming node must belong to a requested scope — a scoped
	// payload cannot smuggle edits into untouched child flows.
	incomingScopes := map[string]string{}
	for _, n := range j.Nodes {
		sc := nodeScope(n)
		if !inScope(sc) {
			return nil, fmt.Errorf("node %s is outside the save scopes", n.ID)
		}
		if _, dup := keptScopes[n.ID]; dup {
			return nil, fmt.Errorf("node %s collides with an out-of-scope node", n.ID)
		}
		incomingScopes[n.ID] = sc
	}
	allScopes := map[string]string{}
	for id, sc := range keptScopes {
		allScopes[id] = sc
	}
	for id, sc := range incomingScopes {
		allScopes[id] = sc
	}
	for _, e := range j.Edges {
		ss, okS := allScopes[e.Source]
		ts, okT := allScopes[e.Target]
		if !okS || !okT {
			return nil, fmt.Errorf("edge %s references a node outside the save scopes", e.ID)
		}
		if ss != ts {
			return nil, fmt.Errorf("edge %s crosses child flow scopes", e.ID)
		}
	}

	j.Nodes = append(keptNodes, j.Nodes...)
	j.Edges = append(keptEdges, j.Edges...)
	return workflowFromJSON(j)
}

func (a *Api) updateWorkflow(w http.ResponseWriter, r *http.Request) {
	var req workflowUpdateRequest
	if err := bindJSON(r, &req); err != nil {
		respond(w, guapi.Error(err.Error()))
		return
	}
	j := req.workflowJSON
	if j.ID == "" {
		respond(w, guapi.Error("workflow id is required"))
		return
	}
	existing, err := a.store.WorkflowFindByID(r.Context(), j.ID)
	if err != nil {
		respond(w, guapi.Error(err.Error()))
		return
	}
	if existing == nil {
		respond(w, guapi.Error("workflow not found"))
		return
	}
	var wf nodestore.WorkflowInterface
	if req.Scopes == nil {
		// Full-document replace (legacy clients and wholesale canvas
		// operations: import, undo).
		wf, err = workflowFromJSON(j)
	} else {
		wf, err = scopedWorkflowMerge(j, *req.Scopes, req.UnscopedScope, existing)
	}
	if err != nil {
		respond(w, guapi.Error(err.Error()))
		return
	}
	// The deployed flag is server-managed: the editor's save payload
	// does not carry it, so trusting j.Deployed here would silently
	// clear the flag on every save and break boot-time resume.
	wf.SetDeployed(existing.GetDeployed())
	// Paused is likewise server-managed; editor saves must not clear it.
	wf.SetPaused(existing.GetPaused())
	// Credential extraction BEFORE update: the previously stored map
	// preserves values the editor sent back as sentinels or omitted;
	// the stored nodes keep only sentinel markers.
	existingCreds, err := a.store.CredentialMapForWorkflow(r.Context(), j.ID)
	if err != nil {
		respond(w, guapi.Error(err.Error()))
		return
	}
	creds := nodestore.ExtractWorkflowCredentials(wf, existingCreds)
	if err := a.store.WorkflowUpdate(r.Context(), wf); err != nil {
		respond(w, guapi.Error(err.Error()))
		return
	}
	if err := a.store.CredentialReplaceForWorkflow(r.Context(), j.ID, creds); err != nil {
		respond(w, guapi.Error(err.Error()))
		return
	}
	respond(w, guapi.SuccessWithData("workflow updated successfully", map[string]any{
		"workflow": workflowToJSON(wf),
	}))
}

func (a *Api) deleteWorkflow(w http.ResponseWriter, r *http.Request) {
	var req idRequest
	if err := bindJSON(r, &req); err != nil {
		respond(w, guapi.Error(err.Error()))
		return
	}
	if req.ID == "" {
		respond(w, guapi.Error("workflow id is required"))
		return
	}
	// A deployed workflow cannot be deleted: its runner would keep
	// mutating durable rows beneath the purge. The deployed flag is
	// server-managed truth (boot resume keys off it); the operator must
	// stop the workflow first.
	if existing, err := a.store.WorkflowFindByID(r.Context(), req.ID); err == nil && existing != nil && existing.GetDeployed() {
		respond(w, guapi.Error("workflow is deployed — stop it before deleting"))
		return
	}
	if err := a.store.WorkflowDeleteByID(r.Context(), req.ID); err != nil {
		respond(w, guapi.Error(err.Error()))
		return
	}
	// Purge the workflow's durable runtime rows (inbox/traveller/timer/
	// journal) so parked work neither leaks storage nor resurrects
	// against a future workflow reusing the id. The purge is permanent
	// by design — the client confirmation names the count.
	if purger, ok := a.store.(interface {
		DeleteWorkflowInbox(workflowID string) error
	}); ok {
		_ = purger.DeleteWorkflowInbox(req.ID)
	}
	// Cascade the workflow's non-child records (nodes/edges already
	// cascade inside WorkflowDeleteByID): secrets must not linger and
	// deploy history/groups go with their owner.
	_ = a.store.CredentialDeleteByWorkflowID(r.Context(), req.ID)
	_ = a.store.DeployRecordDeleteByWorkflowID(r.Context(), req.ID)
	if groups, err := a.store.NodeGroupList(r.Context(),
		nodestore.NodeGroupQuery().WithWorkflowID(req.ID)); err == nil {
		for _, g := range groups {
			_ = a.store.NodeGroupDeleteByID(r.Context(), g.GetID())
		}
	}
	respond(w, guapi.Success("workflow deleted successfully"))
}
