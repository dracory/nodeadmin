// Package api provides the JSON API for the node admin surface —
// POST endpoints returning dracory/api envelopes, same convention
// as flowadmin/api but backed by nodestore.
package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"

	"github.com/dracory/nodebase"
	"github.com/dracory/nodestore"
)

// EngineInterface is the narrow engine contract the node admin API
// needs (GOD ruling 2026-11-24): workflow deploy/stop, manual inject,
// queue inspection and the per-node run journal. It is defined here —
// the API never names a concrete runner — and
// noderunner.WorkflowEngine satisfies it structurally. Queue and
// journal data travel through the runner-agnostic contract types in
// nodebase (QueueInspector, RunJournalEntry).
type EngineInterface interface {
	// DeployWorkflow starts a workflow and waits for activation to
	// finish (full deploy: every node restarts).
	DeployWorkflow(ctx context.Context, workflow nodestore.WorkflowInterface, input nodestore.MessageInterface) (string, error)
	// DeployWorkflowPartial is DeployWorkflow with "modified nodes"
	// semantics: a redeploy restarts only changed nodebase.
	DeployWorkflowPartial(ctx context.Context, workflow nodestore.WorkflowInterface, input nodestore.MessageInterface) (string, error)
	// StopWorkflow stops a running workflow.
	StopWorkflow(workflowID string) error
	// GetWorkflowStatus reports "running" | "paused" | "stopped".
	GetWorkflowStatus(workflowID string) (string, error)
	// PauseWorkflow closes the workflow delivery gate while keeping
	// in-flight work and persisted backlog intact.
	PauseWorkflow(workflowID string) error
	// ResumeWorkflow reopens a paused workflow delivery gate.
	ResumeWorkflow(workflowID string) error
	// FireInjectNode fires a running inject node's own configured
	// payload (the editor fire button).
	FireInjectNode(workflowID, nodeID string) error
	// InjectMessage injects an explicit payload downstream of a node.
	InjectMessage(workflowID, fromNodeID string, payload nodestore.MessageInterface) (string, chan nodestore.MessageInterface, error)
	// DiscardPending drops the response channel of a fire-and-forget
	// injected message.
	DiscardPending(msgID string)
	// QueueHandle returns the live queue behind a queue node; ok is
	// false when the workflow is not running or the node has no queue.
	QueueHandle(workflowID, nodeID string) (nodebase.QueueInspector, bool)
	// RunJournal returns the node's recorded execution journal
	// (oldest first); ok is false when the workflow is not running.
	RunJournal(workflowID, nodeID string) ([]nodebase.RunJournalEntry, bool)
	// GetWorkflowSnapshot returns the workflow run status, per-node
	// statuses and the events recorded since the given sequence
	// number, plus the current last sequence for incremental
	// polling (the editor's debug panel contract).
	GetWorkflowSnapshot(workflowID string, since int64) (string, map[string]string, []nodebase.NodeEvent, int64)
	// LeaseRunner returns the ID of the runner instance currently
	// holding the workflow's execution lease ("" when not leased).
	LeaseRunner(workflowID string) string
}

// Api is the node admin API
type Api struct {
	store  nodestore.StoreInterface
	engine EngineInterface
	mux    *http.ServeMux
	// lifecycleLocks serializes start/stop transitions per workflow on this
	// admin process. Stop persists its intent before lease release; without
	// serialization a concurrent start can redeploy and rewrite the flag
	// while that stop is still tearing the old run down.
	lifecycleLocks   map[string]*lifecycleLockEntry
	lifecycleLocksMu sync.Mutex
	// identityProvider returns the server-side authenticated identity for
	// audit attribution on mutations. Nil means the host did not wire one;
	// operations are then attributed to "unknown" — never to a
	// client-supplied field.
	identityProvider func(r *http.Request) string
}

// New creates the API bound to a nodestore store and an engine. The
// engine may be nil — engine-bound endpoints then report
// "workflow engine not available" instead of pretending to work.
func New(store nodestore.StoreInterface, engine EngineInterface) *Api {
	a := &Api{store: store, engine: engine, lifecycleLocks: map[string]*lifecycleLockEntry{}}
	a.mux = a.buildRoutes()
	return a
}

// SetIdentityProvider wires the host's authenticated-user lookup so
// mutation endpoints can attribute operator identity server-side. Audit
// attribution must come from the authenticated request identity, never
// from caller-supplied fields.
func (a *Api) SetIdentityProvider(provider func(r *http.Request) string) {
	a.identityProvider = provider
}

// ServeHTTP implements http.Handler. Cross-site browser writes are
// blocked before routing: a "simple" cross-origin POST (e.g. a form or
// fetch with text/plain) needs no CORS preflight, so without these
// gates any web page could drive the admin API on localhost. JSON
// Content-Type forces a preflight this server never answers.
func (a *Api) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost && r.URL.Path != "/api/health" {
		if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			http.Error(w, "cross-site requests are not allowed", http.StatusForbidden)
			return
		}
		if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
			http.Error(w, "unsupported media type: application/json required", http.StatusUnsupportedMediaType)
			return
		}
	}
	a.mux.ServeHTTP(w, r)
}

type lifecycleLockEntry struct {
	mu   sync.Mutex
	refs int
}

// acquireLifecycleLock returns the unlock function for a workflow lifecycle
// transition. References are counted before waiting so the registry entry can
// be removed only when no operation holds or waits for it.
func (a *Api) acquireLifecycleLock(workflowID string) func() {
	a.lifecycleLocksMu.Lock()
	entry := a.lifecycleLocks[workflowID]
	if entry == nil {
		entry = &lifecycleLockEntry{}
		a.lifecycleLocks[workflowID] = entry
	}
	entry.refs++
	a.lifecycleLocksMu.Unlock()

	entry.mu.Lock()
	return func() {
		entry.mu.Unlock()
		a.lifecycleLocksMu.Lock()
		entry.refs--
		if entry.refs == 0 {
			delete(a.lifecycleLocks, workflowID)
		}
		a.lifecycleLocksMu.Unlock()
	}
}

// buildRoutes registers all API routes on a ServeMux

func (a *Api) buildRoutes() *http.ServeMux {
	mux := http.NewServeMux()

	// Health (GET allowed: probe endpoint carries no parameters)
	mux.HandleFunc("GET /api/health", a.healthCheck)
	mux.HandleFunc("POST /api/health", a.healthCheck)

	// Workflows
	mux.HandleFunc("POST /api/workflow-fetch-all", a.listWorkflows)
	mux.HandleFunc("POST /api/workflow-fetch", a.getWorkflow)
	mux.HandleFunc("POST /api/workflow-create", a.createWorkflow)
	mux.HandleFunc("POST /api/workflow-update", a.updateWorkflow)
	mux.HandleFunc("POST /api/workflow-delete", a.deleteWorkflow)

	// Messages
	mux.HandleFunc("POST /api/message-fetch-all", a.listMessages)
	mux.HandleFunc("POST /api/message-fetch", a.getMessage)
	mux.HandleFunc("POST /api/message-create", a.createMessage)
	mux.HandleFunc("POST /api/message-update", a.updateMessage)
	mux.HandleFunc("POST /api/message-delete", a.deleteMessage)

	// Per-node inbox backlog depth (editor badges): the only GET under
	// /api besides health — read-only, no body, so it rides the same
	// 1.5s status poll without a POST round-trip.
	mux.HandleFunc("GET /api/workflows/{id}/pending", a.workflowPending)

	// Workflow lifecycle (deployed flag)
	mux.HandleFunc("POST /api/workflow-start", a.workflowStart)
	mux.HandleFunc("POST /api/workflow-stop", a.workflowStop)
	mux.HandleFunc("POST /api/workflow-pause", a.workflowPause)
	mux.HandleFunc("POST /api/workflow-resume", a.workflowResume)
	mux.HandleFunc("POST /api/workflow-status", a.workflowStatus)

	// Workflow groups + global env (config entity)
	mux.HandleFunc("POST /api/workflow-groups-fetch", a.fetchWorkflowGroups)
	mux.HandleFunc("POST /api/workflow-groups-update", a.updateWorkflowGroups)
	mux.HandleFunc("POST /api/global-env-fetch", a.fetchGlobalEnv)
	mux.HandleFunc("POST /api/global-env-update", a.updateGlobalEnv)

	// Node schemas + manual inject
	mux.HandleFunc("POST /api/node-fetch-all", a.listNodeTypes)
	mux.HandleFunc("POST /api/node-schema-fetch", a.getNodeSchema)
	mux.HandleFunc("POST /api/node-inject", a.nodeInject)
	mux.HandleFunc("POST /api/node-run-journal", a.nodeRunJournal)
	mux.HandleFunc("POST /api/run-locations", a.runLocations)
	mux.HandleFunc("POST /api/run-location-operation", a.runLocationOperation)
	mux.HandleFunc("POST /api/node-delete-cascade", a.nodeDeleteCascade)
	mux.HandleFunc("POST /api/traveller-instances", a.travellerInstances)
	mux.HandleFunc("POST /api/traveller-instance-timeline", a.travellerInstanceTimeline)
	mux.HandleFunc("POST /api/traveller-instance-lineage", a.travellerInstanceLineage)

	// Engine-bound queues
	mux.HandleFunc("POST /api/queue-items", a.queueItems)
	mux.HandleFunc("POST /api/queue-hold", a.queueHold)
	mux.HandleFunc("POST /api/queue-item-delete", a.queueItemDelete)
	mux.HandleFunc("POST /api/queue-item-requeue", a.queueItemRequeue)

	// Node-RED + child flow import/export
	mux.HandleFunc("POST /api/workflow-import-nodered", a.importNodeRED)
	mux.HandleFunc("POST /api/workflow-export-nodered", a.exportNodeRED)
	mux.HandleFunc("POST /api/workflow-export-golang", a.exportGolang)
	mux.HandleFunc("POST /api/fragment-import-nodered", a.fragmentImportNodeRED)
	mux.HandleFunc("POST /api/fragment-export-nodered", a.fragmentExportNodeRED)
	mux.HandleFunc("POST /api/child-flow-export", a.exportChildFlow)
	mux.HandleFunc("POST /api/child-flow-import", a.importChildFlow)

	return mux
}

// respond writes a dracory/api envelope as JSON
func respond(w http.ResponseWriter, res interface{ ToString() string }) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write([]byte(res.ToString()))
}

// bindJSON decodes a JSON request body into v
func bindJSON(r *http.Request, v any) error {
	return json.NewDecoder(r.Body).Decode(v)
}
