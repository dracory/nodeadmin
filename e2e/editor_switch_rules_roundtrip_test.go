//go:build e2e

package e2e

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestEditorSwitchRulesRoundtrip guards the Node-RED interop
// normalization of switch rules: imported/legacy rows carry the
// upstream shorthand shape {t, v, vt} while the row editor binds the
// native keys (op/value/valueType). Before normalization the dialog
// rendered every rule blank and edits layered a second shape on top of
// the first — the owner report was "I make the changes and save, then
// reopen the modal and the changes do not show". The data came from a
// real Node-RED import: [{"t":"eq","v":"yes","vt":"string"},{"t":"else"}].
func TestEditorSwitchRulesRoundtrip(t *testing.T) {
	srv := newTestServer(t, t.TempDir()+"/e2e-switchroundtrip.db")
	defer srv.close()
	browser := newBrowser(t)

	created := apiPost(t, srv.srv.URL, "/api/workflow-create", map[string]any{
		"name": "E2E Switch Rules Roundtrip",
		"nodes": []any{
			map[string]any{"id": "n1", "type": "switch", "position": map[string]any{"x": 120, "y": 80},
				"data": map[string]any{"name": "sw", "type": "switch",
					"property": "is_page_test", "propertyType": "message",
					"rules": []any{
						map[string]any{"t": "eq", "v": "yes", "vt": "string"},
						map[string]any{"t": "else"},
					}}},
		},
		"edges": []any{},
	})
	wf, _ := created["workflow"].(map[string]any)
	id, _ := wf["id"].(string)

	page, _ := mustPage(t, browser, srv.browserURL("/?controller=editor&workflow="+id))
	waitVueApp(t, page)
	vm := `document.getElementById('app').__vue_app__._instance.proxy`
	waitExpr(t, page,
		`(function(){ const vm = `+vm+`; return !!(vm.selectedWorkflow && String(vm.selectedWorkflow.id) === `+js(id)+` && document.querySelector('.drawflow-node')); })()`,
		"workflow rendered")

	openDialog := func() {
		require.NoError(t, eval(page, `(function(){
			const vm = `+vm+`;
			vm.openNodeProperties(document.querySelector('.drawflow-node').id.replace('node-', ''));
			return true;
		})()`, new(bool)))
		waitExpr(t, page, `(function(){ const vm = `+vm+`; return !!(vm.editingNodeForm && vm.editingNodeForm.rules); })()`, "dialog open")
	}

	openDialog()

	// The form model normalizes upstream keys onto the native shape.
	var form map[string]any
	require.NoError(t, eval(page, `(function(){
		const vm = `+vm+`;
		return JSON.parse(JSON.stringify(vm.editingNodeForm));
	})()`, &form))
	rules, _ := form["rules"].([]any)
	require.Len(t, rules, 2)
	r0, _ := rules[0].(map[string]any)
	require.Equal(t, "eq", r0["op"], "upstream t must normalize onto op")
	require.Equal(t, "yes", r0["value"], "upstream v must normalize onto value")
	require.Equal(t, "string", r0["valueType"], "upstream vt must normalize onto valueType")
	require.NotContains(t, r0, "t", "shorthand keys must not survive normalization")
	require.NotContains(t, r0, "v")
	require.NotContains(t, r0, "vt")
	r1, _ := rules[1].(map[string]any)
	require.Equal(t, "else", r1["op"], "a bare {t:else} rule becomes {op:else}")

	// The DOM bindings must display the normalized values — the owner
	// saw blank dropdowns and inputs.
	var dom map[string]any
	require.NoError(t, eval(page, `(function(){
		const selects = Array.from(document.querySelectorAll('.modal .border .d-flex select'));
		const first = selects[0];
		return { opValue: first ? first.value : null,
			opText: first && first.selectedOptions.length ? first.selectedOptions[0].textContent.trim() : null,
			opOptionCount: first ? first.options.length : 0 };
	})()`, &dom))
	require.Equal(t, "eq", dom["opValue"], "operator dropdown must show the persisted operator")
	require.Equal(t, "==", dom["opText"], "operator dropdown must render the Node-RED label")
	require.Greater(t, dom["opOptionCount"].(float64), 10.0, "operator dropdown must list the operators")

	// Edit, save, reopen: one clean shape round-trips.
	require.NoError(t, eval(page, `(function(){
		const vm = `+vm+`;
		vm.editingNodeForm.rules[0].op = 'neq';
		vm.editingNodeForm.rules[0].value = 'abc';
		vm.saveNodeProperties();
		return true;
	})()`, new(bool)))
	// saveNodeProperties is synchronous; a validation failure would leave
	// errors on the form instead of persisting — the wait below then
	// times out, which is the signal.
	waitExpr(t, page, `(function(){
		const vm = `+vm+`;
		const dfNode = vm.editor.getNodeFromId(document.querySelector('.drawflow-node').id.replace('node-', ''));
		return dfNode && dfNode.data && dfNode.data.rules && dfNode.data.rules[0] && dfNode.data.rules[0].op === 'neq';
	})()`, "edit persisted to the canvas model")

	var persisted map[string]any
	require.NoError(t, eval(page, `(function(){
		const vm = `+vm+`;
		const dfNode = vm.editor.getNodeFromId(document.querySelector('.drawflow-node').id.replace('node-', ''));
		return JSON.parse(JSON.stringify(dfNode.data || {}));
	})()`, &persisted))
	prules, _ := persisted["rules"].([]any)
	require.Len(t, prules, 2)
	pr0, _ := prules[0].(map[string]any)
	require.Equal(t, "neq", pr0["op"])
	require.Equal(t, "abc", pr0["value"])
	require.NotContains(t, pr0, "t", "saved data must carry one clean shape")

	openDialog()
	var reopened []map[string]any
	require.NoError(t, eval(page, `(function(){
		const vm = `+vm+`;
		return JSON.parse(JSON.stringify(vm.editingNodeForm.rules));
	})()`, &reopened))
	require.Len(t, reopened, 2)
	require.Equal(t, "neq", reopened[0]["op"], "the edit must survive save and reopen")
	require.Equal(t, "abc", reopened[0]["value"])
	require.Equal(t, "else", reopened[1]["op"])
}
