//go:build e2e

package e2e

import (
	"testing"
	"time"
)

func TestZZDebugBadge(t *testing.T) {
	srv := newTestServer(t, t.TempDir()+"/e2e-dbg.db")
	defer srv.close()

	created := apiPost(t, srv.localURL(), "/api/workflow-create", map[string]any{
		"name": "E2E Dbg",
		"nodes": []map[string]any{
			{"id": "node-b", "type": "junction", "position": map[string]any{"x": 100, "y": 100}, "data": map[string]any{}},
		},
	})
	workflow := created["workflow"].(map[string]any)
	workflowID := workflow["id"].(string)

	entityStore := srv.store.GetEntityStore()
	seedE2EEntity(t, entityStore, "noderun_inbox_item", map[string]string{
		"workflow_id": workflowID, "node_id": "node-b", "status": "pending",
		"seq_ms": "1000", "payload": `{"id":"m","payload":"x","metadata":{}}`,
	})

	browser := newBrowser(t)
	page, watcher := mustPage(t, browser, srv.browserURL("/?controller=editor"))
	waitVueApp(t, page)

	// Instrument before selection: count connect/disconnect calls and
	// capture any selectWorkflow error.
	var inst string
	instExpr := `(function(){
		const ctx = document.querySelector('#app').__vue_app__._instance.proxy;
		window.__dbg = {connect: 0, disconnect: 0, selErr: ''};
		const c = ctx.connectRunlocStream.bind(ctx);
		ctx.connectRunlocStream = function(){ window.__dbg.connect++; return c(); };
		const d = ctx.disconnectRunlocStream.bind(ctx);
		ctx.disconnectRunlocStream = function(){ window.__dbg.disconnect++; return d(); };
		const s = ctx.selectWorkflow.bind(ctx);
		ctx.selectWorkflow = async function(wf){
			try { return await s(wf); } catch (err) { window.__dbg.selErr = err.message; throw err; }
		};
		return 'instrumented';
	})()`
	if err := eval(page, instExpr, &inst); err != nil {
		t.Logf("inst eval err: %v", err)
	}

	clickText(t, page, ".flow-item.workflow-row", "E2E Dbg")
	waitElement(t, page, ".flow-tabs .flow-tab:not(.flow-tab-add)")
	time.Sleep(4 * time.Second)
	for _, e := range watcher.errors() {
		t.Logf("console error: %s", e)
	}

	var state string
	stateExpr := `(function(){
		const ctx = document.querySelector('#app').__vue_app__._instance.proxy;
		const el = document.querySelector('#node-node-b .pending-badge');
		return JSON.stringify(window.__dbg) +
			' socket:' + (ctx.runlocSocket ? 'yes' : 'no') +
			' badge:' + (el ? el.textContent + '/' + el.className : 'none') +
			' selWf:' + (ctx.selectedWorkflow ? 'yes' : 'no');
	})()`
	if err := eval(page, stateExpr, &state); err != nil {
		t.Logf("state eval err: %v", err)
	}
	t.Logf("state: %s", state)
	t.Fail()
}
