//go:build e2e

package e2e

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestEditorTravellerBacklog covers the Phase 3 backlog surface in the
// browser: per-node count/oldest age/state summary, per-location state
// and status, eligible action buttons, the destructive confirmation
// gate on delete, and continued payload absence.
func TestEditorTravellerBacklog(t *testing.T) {
	srv := newTestServer(t, t.TempDir()+"/e2e-backlog.db")
	defer srv.close()

	created := apiPost(t, srv.localURL(), "/api/workflow-create", map[string]any{
		"name": "E2E Backlog",
		"nodes": []map[string]any{
			{"id": "node-a", "type": "junction", "position": map[string]any{"x": 100, "y": 100}, "data": map[string]any{}},
			{"id": "node-b", "type": "junction", "position": map[string]any{"x": 300, "y": 50}, "data": map[string]any{}},
		},
	})
	workflow := created["workflow"].(map[string]any)
	workflowID := workflow["id"].(string)

	entityStore := srv.store.GetEntityStore()
	heldRow := seedE2EEntity(t, entityStore, "noderun_inbox_item", map[string]string{
		"workflow_id": workflowID, "node_id": "node-b", "status": "held",
		"seq_ms": "1000", "payload": `{"id":"m-held","payload":"held-secret","metadata":{}}`,
	})
	seedE2EEntity(t, entityStore, "noderun_inbox_item", map[string]string{
		"workflow_id": workflowID, "node_id": "node-b", "status": "pending",
		"seq_ms": "2000", "payload": `{"id":"m-queued","payload":"queued-secret","metadata":{}}`,
	})
	timerPayload := `{"id":"m-timer","payload":"timer-secret","metadata":{}}`
	seedE2EEntity(t, entityStore, "noderun_timer", map[string]string{
		"workflow_id": workflowID, "node_id": "node-b", "status": "pending",
		"seq_ms": "3000", "payload": timerPayload, "payload_hash": "timer-hash", "payload_size": "64",
		"timer_key": "hold:e2e-timer", "group_key": "hold", "action": "delay-release",
		"due_at": time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano), "state_json": `{}`,
	})
	// Backlog "oldest" only renders past one second — let the seeded
	// rows age a moment before the panel reads them.
	time.Sleep(1500 * time.Millisecond)

	browser := newBrowser(t)
	page, watcher := mustPage(t, browser, srv.browserURL("/?controller=editor"))
	waitVueApp(t, page)
	clickText(t, page, ".flow-item.workflow-row", "E2E Backlog")
	waitElement(t, page, ".flow-tabs .flow-tab:not(.flow-tab-add)")

	click(t, page, `button[title="Inspect traveller instances"]`)
	waitElement(t, page, ".traveller-panel")

	// Per-node backlog summary: count, oldest age marker, state list.
	waitElement(t, page, ".traveller-backlog-node")
	waitElementText(t, page, ".traveller-backlog-node", "3 waiting")
	waitElementText(t, page, ".traveller-backlog-node", "oldest")
	waitElementText(t, page, ".traveller-backlog-node", "queued")

	// Per-location rows: state/status badges, timer due/action/key detail,
	// and eligible actions only.
	require.Equal(t, 3, elementsLen(t, page, ".traveller-location"))
	waitElementText(t, page, ".traveller-location", "held")
	waitElementText(t, page, ".traveller-location", "pending")
	waitElementText(t, page, ".traveller-location", "timer")
	waitElementText(t, page, ".traveller-location", "due")
	waitElementText(t, page, ".traveller-location", "delay-release")
	waitElementText(t, page, ".traveller-location", "hold:e2e-timer")
	waitElementText(t, page, ".traveller-location .btn", "release")
	waitElementText(t, page, ".traveller-location .btn", "hold")
	require.Equal(t, 3, elementsLen(t, page, ".traveller-location .btn-outline-danger"))

	// Destructive confirmation: stub confirm() to decline — clicking
	// delete must leave the row untouched, proving the destructive path
	// requires explicit operator consent before the API call fires.
	require.NoError(t, eval(page, `window.confirm = () => false`, nil))
	click(t, page, ".traveller-location .btn-outline-danger")
	time.Sleep(500 * time.Millisecond)
	require.Equal(t, 3, elementsLen(t, page, ".traveller-location"))

	// Non-destructive release still applies through the UI: the held row
	// becomes pending and its eligible actions flip.
	clickText(t, page, ".traveller-location .btn", "release")
	eventually(t, 10*time.Second, "held row released via UI", func() bool {
		var txt string
		if err := eval(page, `document.querySelector('.traveller-panel').innerText`, &txt); err != nil {
			return false
		}
		return strings.Count(txt, "pending") >= 3
	})

	// The delete button for that row now targets a pending location —
	// still confirm-gated; payload text never rendered anywhere.
	var bodyText string
	require.NoError(t, eval(page, `document.body.innerText`, &bodyText))
	require.NotContains(t, bodyText, "held-secret")
	require.NotContains(t, bodyText, "queued-secret")
	require.NotContains(t, bodyText, "timer-secret")
	_ = heldRow
	require.Empty(t, watcher.errors())
}
