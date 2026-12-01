//go:build e2e

package e2e

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// openWorkflowContextMenu dispatches the same contextmenu event the
// Explorer row receives from a real right-click.
func openWorkflowContextMenu(t *testing.T, pageCtx context.Context, workflowName string) {
	t.Helper()
	require.NoError(t, eval(pageCtx, `(function(){
		const row = [...document.querySelectorAll('.flow-item.workflow-row')]
			.find(e => (e.innerText || '').includes(`+js(workflowName)+`));
		if (!row) return false;
		row.dispatchEvent(new MouseEvent('contextmenu', {
			bubbles: true, cancelable: true, clientX: 180, clientY: 180
		}));
		return true;
	})()`, new(bool)))
}

func TestEditorWorkflowDeleteStoppedConfirmAndClearSelection(t *testing.T) {
	srv := newTestServer(t, t.TempDir()+"/e2e-workflow-delete.db")
	defer srv.close()

	const workflowName = "E2E Delete Me"
	const nodeID = "dddd3333-3333-4333-8333-dddddddddddd"
	created := apiPost(t, srv.localURL(), "/api/workflow-create", map[string]any{
		"name": workflowName,
		"nodes": []map[string]any{
			{"id": nodeID, "type": "junction", "position": map[string]any{"x": 100, "y": 100}, "data": map[string]any{}},
		},
	})
	workflow := created["workflow"].(map[string]any)
	workflowID := workflow["id"].(string)

	entityStore := srv.store.GetEntityStore()
	seedE2EEntity(t, entityStore, "noderun_inbox_item", map[string]string{
		"workflow_id": workflowID, "node_id": nodeID, "status": "pending",
		"seq_ms": "1000", "payload": `{"id":"m-delete-1","payload":"secret-1","metadata":{}}`,
	})
	seedE2EEntity(t, entityStore, "noderun_inbox_item", map[string]string{
		"workflow_id": workflowID, "node_id": nodeID, "status": "held",
		"seq_ms": "2000", "payload": `{"id":"m-delete-2","payload":"secret-2","metadata":{}}`,
	})

	browser := newBrowser(t)
	page, watcher := mustPage(t, browser, srv.browserURL("/?controller=editor"))
	waitVueApp(t, page)
	clickText(t, page, ".flow-item.workflow-row", workflowName)
	waitElement(t, page, ".flow-tabs .flow-tab:not(.flow-tab-add)")

	// All three workflow-management surfaces expose the action.
	waitElement(t, page, `button[title="Delete workflow"]`)
	openWorkflowContextMenu(t, page, workflowName)
	waitElementText(t, page, ".flow-context-menu", "Delete workflow")
	require.NoError(t, eval(page, `document.getElementById('app').__vue_app__._instance.proxy.closeWorkflowContextMenu()`, nil))
	click(t, page, `i[title="Workflow properties"]`)
	waitElement(t, page, "#workflowPropsModal.show")
	waitElementText(t, page, "#workflowPropsModal", "Delete workflow")
	clickText(t, page, "#workflowPropsModal button", "Cancel")

	// Decline once through each surface: every entry point reaches the same
	// confirmation, which names the workflow, the attached nodes and
	// messages, and the exact total waiting-work count; nothing is deleted.
	require.NoError(t, eval(page, `
		window.__deleteConfirms = [];
		window.confirm = message => {
			window.__deleteConfirms.push(String(message));
			return false;
		};
	`, nil))

	openWorkflowContextMenu(t, page, workflowName)
	clickText(t, page, ".flow-context-menu .dropdown-item", "Delete workflow")
	eventually(t, 5*time.Second, "context-menu delete confirmation requested", func() bool {
		return evalBool(t, page, `(window.__deleteConfirms || []).length === 1`)
	})

	click(t, page, `button[title="Delete workflow"]`)
	eventually(t, 5*time.Second, "toolbar delete confirmation requested", func() bool {
		return evalBool(t, page, `(window.__deleteConfirms || []).length === 2`)
	})

	click(t, page, `i[title="Workflow properties"]`)
	waitElement(t, page, "#workflowPropsModal.show")
	clickText(t, page, "#workflowPropsModal button", "Delete workflow")
	eventually(t, 5*time.Second, "properties delete confirmation requested", func() bool {
		return evalBool(t, page, `(window.__deleteConfirms || []).length === 3`)
	})
	clickText(t, page, "#workflowPropsModal button", "Cancel")
	var confirmText string
	require.NoError(t, eval(page, `(window.__deleteConfirms || [])[0] || ''`, &confirmText))
	require.Contains(t, confirmText, workflowName)
	require.Contains(t, strings.ToLower(confirmText), "attached nodes")
	require.Contains(t, strings.ToLower(confirmText), "messages")
	require.Contains(t, confirmText, "2 waiting")
	waitElementText(t, page, ".flow-item.workflow-row", workflowName)

	runLocations := apiPost(t, srv.localURL(), "/api/run-locations", map[string]any{"workflow_id": workflowID})
	require.Equal(t, float64(2), runLocations["count"], "declined delete must leave waiting work untouched")

	// Accept: the row disappears, the open workspace is cleared, and the
	// empty-editor welcome state replaces it.
	require.NoError(t, eval(page, `
		window.confirm = message => {
			window.__deleteConfirms.push(String(message));
			return true;
		};
	`, nil))
	click(t, page, `button[title="Delete workflow"]`)
	eventually(t, 10*time.Second, "workflow deleted and selection cleared", func() bool {
		return evalBool(t, page, `(function(){
			const rowsGone = ![...document.querySelectorAll('.flow-item.workflow-row')]
				.some(e => (e.innerText || '').includes(`+js(workflowName)+`));
			const workspaceHidden = getComputedStyle(document.querySelector('.editor-workspace')).display === 'none';
			const welcomeShown = getComputedStyle(document.querySelector('.editor-welcome')).display !== 'none';
			return rowsGone && workspaceHidden && welcomeShown;
		})()`)
	})

	list := apiPost(t, srv.localURL(), "/api/workflow-fetch-all", map[string]any{})
	workflows, _ := list["workflows"].([]any)
	for _, item := range workflows {
		wf, _ := item.(map[string]any)
		require.NotEqual(t, workflowID, wf["id"], "deleted workflow must be absent from the backend list")
	}
	require.Empty(t, watcher.errors())
}

func TestEditorWorkflowDeleteDeployedRequiresStop(t *testing.T) {
	srv := newTestServer(t, t.TempDir()+"/e2e-workflow-delete-running.db")
	defer srv.close()

	const workflowName = "E2E Delete Running"
	workflowID := createWorkflow(t, srv.localURL(), workflowName, []map[string]any{
		{
			"id":       "trig-delete-running",
			"type":     "httpTrigger",
			"position": map[string]any{"x": 100, "y": 100},
			"data":     map[string]any{"method": "GET", "path": "/e2e-delete-running", "listener": "main"},
		},
	}, nil)
	apiPost(t, srv.localURL(), "/api/workflow-start", map[string]any{"id": workflowID})
	require.Equal(t, "running", workflowStatus(t, srv.localURL(), workflowID))
	defer func() {
		if workflowStatus(t, srv.localURL(), workflowID) == "running" {
			apiPost(t, srv.localURL(), "/api/workflow-stop", map[string]any{"id": workflowID})
		}
	}()

	browser := newBrowser(t)
	page, watcher := mustPage(t, browser, srv.browserURL("/?controller=editor"))
	waitVueApp(t, page)
	clickText(t, page, ".flow-item.workflow-row", workflowName)
	waitElement(t, page, ".flow-tabs .flow-tab:not(.flow-tab-add)")

	// The action stays visible but unavailable, with the stop-first reason
	// exposed on the toolbar and in the workflow-row menu.
	waitElement(t, page, `button[title="Stop the workflow before deleting"]`)
	require.True(t, evalBool(t, page,
		`document.querySelector('button[title="Stop the workflow before deleting"]').disabled`),
		"deployed workflow delete action must be disabled")

	openWorkflowContextMenu(t, page, workflowName)
	waitElementText(t, page, ".flow-context-menu", "Delete workflow")
	require.True(t, evalBool(t, page, `(function(){
		const item = [...document.querySelectorAll('.flow-context-menu .dropdown-item')]
			.find(e => (e.innerText || '').includes('Delete workflow'));
		return item && item.disabled && (item.title || '').includes('Stop the workflow');
	})()`), "context-menu delete must be disabled with the stop-first reason")
	require.NoError(t, eval(page, `document.getElementById('app').__vue_app__._instance.proxy.closeWorkflowContextMenu()`, nil))

	// Once the user stops the workflow, the same delete action becomes
	// available without requiring a reload.
	click(t, page, `button[title*="Undeploy"]`)
	waitElement(t, page, `button[title="Delete workflow"]`)
	require.False(t, evalBool(t, page,
		`document.querySelector('button[title="Delete workflow"]').disabled`),
		"stopped workflow delete action must become enabled")

	list := apiPost(t, srv.localURL(), "/api/workflow-fetch-all", map[string]any{})
	workflows, _ := list["workflows"].([]any)
	require.NotZero(t, len(workflows), "deployed workflow must remain present")
	require.Empty(t, watcher.errors())
}
