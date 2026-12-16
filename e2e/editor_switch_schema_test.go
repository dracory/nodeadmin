//go:build e2e

package e2e

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestEditorSwitchSchemaForm renders the redesigned switch node
// properties dialog and verifies the Node-RED parity layout end to end.
func TestEditorSwitchSchemaForm(t *testing.T) {
	srv := newTestServer(t, t.TempDir()+"/e2e-switch-probe.db")
	defer srv.close()
	browser := newBrowser(t)

	created := apiPost(t, srv.srv.URL, "/api/workflow-create",
		map[string]any{"name": "E2E Switch Probe", "nodes": []any{}, "edges": []any{}})
	wf, _ := created["workflow"].(map[string]any)
	require.NotNil(t, wf)
	id, _ := wf["id"].(string)

	page, _ := mustPage(t, browser, srv.browserURL("/?controller=editor&workflow="+id))
	waitVueApp(t, page)
	vm := `document.getElementById('app').__vue_app__._instance.proxy`
	waitExpr(t, page,
		`(function(){ const vm = `+vm+`; return vm.selectedWorkflow && String(vm.selectedWorkflow.id) === `+js(id)+`; })()`,
		"workflow to be selected")

	require.NoError(t, eval(page, `(function(){
		const vm = `+vm+`;
		const nodeId = vm.addNode('switch', 'switch', 140, 140, {
			type: 'switch', name: 'home ?', property: 'uri[0]', propertyType: 'message',
			rules: [
				{ op: 'empty' },
				{ op: 'else' }
			],
			mode: 'first'
		});
		window.__nodeId = nodeId;
		vm.openNodeProperties(nodeId);
		return true;
	})()`, new(bool)))

	waitExpr(t, page,
		`(function(){ const vm = `+vm+`; return vm.editingNodeSchema && vm.editingNodeSchemaFields.length > 0; })()`,
		"schema form fields")

	var state struct {
		Fields         []string `json:"fields"`
		HTML           string   `json:"html"`
		PropertyType   string   `json:"propertyType"`
		CanvasOutputs  int      `json:"canvasOutputs"`
		OutputLabels   []string `json:"outputLabels"`
	}
	require.NoError(t, eval(page, `(function(){
		const vm = `+vm+`;
		const modal = document.getElementById('nodePropsModal');
		const node = vm.editor.getNodeFromId(window.__nodeId);
		return {
			fields: (vm.editingNodeSchemaFields || []).map(function(f){ return f.key + ':' + f.field; }),
			html: modal ? modal.querySelector('.modal-body').innerText.slice(0, 1200) : 'NO MODAL',
			propertyType: vm.editingNodeForm.propertyType,
			canvasOutputs: Object.keys((node && node.outputs) || {}).length,
			outputLabels: ((node && node.data) || {}).outputs || []
		};
	})()`, &state))
	t.Logf("fields=%v propertyType=%q canvasOutputs=%d outputLabels=%v\n--- modal text ---\n%s",
		state.Fields, state.PropertyType, state.CanvasOutputs, state.OutputLabels, state.HTML)

	// assertions: Node-RED parity layout
	require.Contains(t, state.Fields, "property:typedinput", "node-level property typed-input")
	require.Equal(t, "message", state.PropertyType, "persisted propertyType adopted")
	require.Equal(t, 2, state.CanvasOutputs, "two rules = two canvas output ports")

	// save and verify outputs labels written
	require.NoError(t, eval(page, `(function(){
		const vm = `+vm+`;
		vm.saveNodeProperties();
		return true;
	})()`, new(bool)))
	var saved struct {
		Outputs      []string `json:"outputs"`
		Property     string   `json:"property"`
		PropertyType string   `json:"propertyType"`
		Mode         string   `json:"mode"`
	}
	require.NoError(t, eval(page, `(function(){
		const vm = `+vm+`;
		const data = vm.editor.getNodeFromId(window.__nodeId).data || {};
		return { outputs: data.outputs || [], property: data.property, propertyType: data.propertyType, mode: data.mode };
	})()`, &saved))
	t.Logf("saved: %+v", saved)
	require.Equal(t, "uri[0]", saved.Property)
	require.Equal(t, "message", saved.PropertyType, "typedinput type sibling persisted")
	require.Equal(t, []string{"rule 1", "otherwise"}, saved.Outputs, "else rule labels its port otherwise")
}
