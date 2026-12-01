//go:build e2e

package e2e

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestEditorRunLocationBadges covers the unified realtime badge surface:
// per-node consolidated counts on the canvas for a STOPPED workflow
// (parked work still exists), zero-hide, the click list with eligible
// operator actions, and continued payload absence.
func TestEditorRunLocationBadges(t *testing.T) {
	srv := newTestServer(t, t.TempDir()+"/e2e-badges.db")
	defer srv.close()

	created := apiPost(t, srv.localURL(), "/api/workflow-create", map[string]any{
		"name": "E2E Badges",
		"nodes": []map[string]any{
			{"id": "node-a", "type": "junction", "position": map[string]any{"x": 100, "y": 100}, "data": map[string]any{}},
			{"id": "node-b", "type": "junction", "position": map[string]any{"x": 300, "y": 50}, "data": map[string]any{}},
		},
	})
	workflow := created["workflow"].(map[string]any)
	workflowID := workflow["id"].(string)

	entityStore := srv.store.GetEntityStore()
	seedE2EEntity(t, entityStore, "noderun_inbox_item", map[string]string{
		"workflow_id": workflowID, "node_id": "node-b", "status": "held",
		"seq_ms": "1000", "payload": `{"id":"m-held","payload":"held-secret","metadata":{}}`,
	})
	seedE2EEntity(t, entityStore, "noderun_inbox_item", map[string]string{
		"workflow_id": workflowID, "node_id": "node-b", "status": "pending",
		"seq_ms": "2000", "payload": `{"id":"m-queued","payload":"queued-secret","metadata":{}}`,
	})
	seedE2EEntity(t, entityStore, "noderun_inbox_item", map[string]string{
		"workflow_id": workflowID, "node_id": "node-b", "status": "pending",
		"seq_ms": "2500", "payload": `{"id":"m-queued2","payload":"queued-secret-2","metadata":{}}`,
	})

	browser := newBrowser(t)
	page, _ := mustPage(t, browser, srv.browserURL("/?controller=editor"))
	waitVueApp(t, page)
	clickText(t, page, ".flow-item.workflow-row", "E2E Badges")
	waitElement(t, page, ".flow-tabs .flow-tab:not(.flow-tab-add)")

	// The badge appears on node-b with the consolidated count of 3 —
	// the workflow is STOPPED (never deployed), proving badges tell the
	// truth about parked work independent of run state. node-a has no
	// work: its badge stays hidden (zero-hide).
	eventually(t, 10*time.Second, "badge on node-b shows 3", func() bool {
		var text string
		if err := eval(page, `(function(){
			const el = document.querySelector('#node-node-b .pending-badge');
			return el && !el.classList.contains('d-none') ? el.textContent : '';
		})()`, &text); err != nil {
			return false
		}
		return strings.TrimSpace(text) == "3"
	})
	var nodeAHidden bool
	require.NoError(t, eval(page, `(function(){
		const el = document.querySelector('#node-node-a .pending-badge');
		return !el || el.classList.contains('d-none');
	})()`, &nodeAHidden))
	require.True(t, nodeAHidden, "node-a badge must be hidden at zero")

	// Tooltip carries the exact count and state breakdown.
	var title string
	require.NoError(t, eval(page, `(function(){
		const el = document.querySelector('#node-node-b .pending-badge');
		return el ? (el.getAttribute('title') || '') : '';
	})()`, &title))
	require.Contains(t, title, "3 waiting", "tooltip breakdown: %q", title)

	// Click the badge: the waiting-work list opens with per-row eligible
	// actions and no payload text anywhere.
	require.NoError(t, eval(page, `document.querySelector('#node-node-b .pending-badge').click()`, nil))
	waitElement(t, page, "#badgeListModal table")
	eventually(t, 5*time.Second, "badge list rows render", func() bool {
		return elementsLen(t, page, "#badgeListModal tbody tr") == 3
	})
	waitElementText(t, page, "#badgeListModal", "release")
	waitElementText(t, page, "#badgeListModal", "delete")
	var modalText string
	require.NoError(t, eval(page, `document.querySelector('#badgeListModal').textContent`, &modalText))
	require.NotContains(t, modalText, "held-secret", "payload text leaked into the badge list")
	require.NotContains(t, modalText, "queued-secret", "payload text leaked into the badge list")

	// Destructive confirm gate: declining leaves every row untouched.
	require.NoError(t, eval(page, `window.confirm = () => false`, nil))
	click(t, page, "#badgeListModal .btn-outline-danger")
	time.Sleep(500 * time.Millisecond)
	require.Equal(t, 3, elementsLen(t, page, "#badgeListModal tbody tr"),
		"declined delete must leave rows untouched")
}
