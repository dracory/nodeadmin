//go:build e2e

package e2e

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestEditorRenderMultiChildFlowImport covers the imported-legacy-flow
// render regression: a function node with numeric outputs:2 (Node-RED
// multi-output fan-out) wired from its second output sits in the FIRST
// child flow, a second child flow carries its own nodes. Before the
// fix the function rendered a single output port, addConnection threw
// on output_2, the uncaught exception aborted renderFlow mid-loop and
// every later child flow stayed empty — the "imported tabs are empty"
// bug. The test asserts the full render survives: both child flows
// populated, the multi-output function carrying two ports, and the
// output_2 edge wired.
func TestEditorRenderMultiChildFlowImport(t *testing.T) {
	srv := newTestServer(t, t.TempDir()+"/e2e-multiflow-render.db")
	defer srv.close()
	browser := newBrowser(t)

	created := apiPost(t, srv.srv.URL, "/api/workflow-create", map[string]any{
		"name": "E2E Multiflow Render",
		"nodes": []any{
			map[string]any{
				"id": "fn1", "type": "function",
				"position": map[string]any{"x": 100, "y": 100},
				"data": map[string]any{
					"name": "split routes", "childFlow": "First",
					"outputs": 2, "func": "return [msg, msg];",
				},
			},
			map[string]any{
				"id": "dbg1", "type": "debug",
				"position": map[string]any{"x": 400, "y": 100},
				"data":     map[string]any{"name": "out", "childFlow": "First"},
			},
			map[string]any{
				"id": "inj2", "type": "inject",
				"position": map[string]any{"x": 100, "y": 100},
				"data":     map[string]any{"name": "kick", "childFlow": "Second"},
			},
		},
		"edges": []any{
			map[string]any{
				"id": "e1", "source": "fn1", "target": "dbg1",
				"sourceKey": "output_2", "targetKey": "input_1",
			},
		},
	})
	wf, _ := created["workflow"].(map[string]any)
	require.NotNil(t, wf)
	id, _ := wf["id"].(string)
	require.NotEmpty(t, id)

	page, _ := mustPage(t, browser, srv.browserURL("/?controller=editor&workflow="+id))
	waitVueApp(t, page)

	vm := `document.getElementById('app').__vue_app__._instance.proxy`
	waitExpr(t, page,
		`(function(){ const vm = `+vm+`; return vm.selectedWorkflow && String(vm.selectedWorkflow.id) === `+js(id)+`; })()`,
		"workflow to be selected")

	// The render is synchronous inside selectWorkflow, but the canvas
	// module switch settles asynchronously; wait until the Second
	// child flow materializes in Drawflow at all.
	waitExpr(t, page,
		`(function(){ const vm = `+vm+`; const df = vm.editor.drawflow.drawflow; return !!(df['First'] && df['Second']); })()`,
		"both child flows to materialize")

	var result map[string]any
	require.NoError(t, eval(page, `(function(){
		const vm = `+vm+`;
		const df = vm.editor.drawflow.drawflow;
		const count = m => Object.keys((df[m] && df[m].data) || {}).length;
		let fnPorts = 0, conns = 0;
		Object.values(df['First'].data || {}).forEach(n => {
			if (n.class === 'function') fnPorts = Object.keys(n.outputs || {}).length;
			Object.values(n.outputs || {}).forEach(o => { conns += (o.connections || []).length; });
		});
		return { first: count('First'), second: count('Second'), fnPorts: fnPorts, conns: conns };
	})()`, &result))

	require.Equal(t, float64(2), result["first"], "First child flow should hold both its nodes")
	require.Equal(t, float64(1), result["second"],
		"Second child flow must render its node — empty means renderFlow aborted mid-loop")
	require.Equal(t, float64(2), result["fnPorts"],
		"function node with numeric outputs:2 must render two output ports")
	require.Equal(t, float64(1), result["conns"], "the output_2 edge should be wired")
}
