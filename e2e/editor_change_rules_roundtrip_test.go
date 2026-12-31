//go:build e2e

package e2e

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEditorChangeRulesRoundtrip(t *testing.T) {
	srv := newTestServer(t, t.TempDir()+"/e2e-changeroundtrip.db")
	defer srv.close()
	browser := newBrowser(t)

	created := apiPost(t, srv.srv.URL, "/api/workflow-create", map[string]any{
		"name": "E2E Change Rules Roundtrip",
		"nodes": []any{
			map[string]any{"id": "n1", "type": "change", "position": map[string]any{"x": 120, "y": 80},
				"data": map[string]any{"name": "change", "type": "change",
					"rules": []any{
						map[string]any{"t": "set", "p": "topic_original", "pt": "msg", "to": "topic", "tot": "msg"},
						map[string]any{"t": "move", "p": "payload_original", "pt": "msg", "to": "payload", "tot": "msg"},
						map[string]any{"t": "change", "p": "payload.description", "pt": "msg", "from": "/foo/gi", "fromt": "re", "to": "bar", "tot": "str"},
						map[string]any{"t": "delete", "p": "payload.trace", "pt": "msg"},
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

	var form map[string]any
	require.NoError(t, eval(page, `(function(){
		const vm = `+vm+`;
		return JSON.parse(JSON.stringify(vm.editingNodeForm));
	})()`, &form))
	rules, _ := form["rules"].([]any)
	require.Len(t, rules, 4)

	r0, _ := rules[0].(map[string]any)
	require.Equal(t, "set", r0["op"])
	require.Equal(t, "msg.topic_original", r0["field"])
	require.Equal(t, "msg", r0["fieldType"])
	require.Equal(t, "msg.topic", r0["value"])
	require.Equal(t, "message", r0["valueType"])
	require.NotContains(t, r0, "t")
	require.NotContains(t, r0, "p")
	require.NotContains(t, r0, "pt")
	require.NotContains(t, r0, "to")
	require.NotContains(t, r0, "tot")

	r1, _ := rules[1].(map[string]any)
	require.Equal(t, "move", r1["op"])
	require.Equal(t, "msg.payload_original", r1["field"])
	require.Equal(t, "payload", r1["value"])

	r2, _ := rules[2].(map[string]any)
	require.Equal(t, "replace", r2["op"])
	require.Equal(t, "description", r2["field"])
	require.Equal(t, "(?i)foo", r2["pattern"])
	require.Equal(t, "bar", r2["replacement"])
	require.NotContains(t, r2, "from")
	require.NotContains(t, r2, "fromt")

	r3, _ := rules[3].(map[string]any)
	require.Equal(t, "delete", r3["op"])
	require.Equal(t, "trace", r3["field"])

	var dom map[string]any
	require.NoError(t, eval(page, `(function(){
		const inputByPlaceholder = (name) => Array.from(document.querySelectorAll('.modal input')).find(el => el.placeholder === name);
		const field = inputByPlaceholder('Field');
		const value = inputByPlaceholder('Value');
		return {
			field: field ? field.value : null,
			value: value ? value.value : null,
			selectValues: Array.from(document.querySelectorAll('.modal select')).map(el => el.value),
		};
	})()`, &dom))
	require.Equal(t, "msg.topic_original", dom["field"])
	require.Equal(t, "msg.topic", dom["value"])
	require.Contains(t, dom["selectValues"], "msg")
	require.Contains(t, dom["selectValues"], "set")
	require.Contains(t, dom["selectValues"], "message")

	require.NoError(t, eval(page, `(function(){
		const vm = `+vm+`;
		vm.editingNodeForm.rules[0].field = 'msg.topic_copy';
		vm.editingNodeForm.rules[0].value = 'msg.topic_current';
		vm.saveNodeProperties();
		return true;
	})()`, new(bool)))
	waitExpr(t, page, `(function(){
		const vm = `+vm+`;
		const dfNode = vm.editor.getNodeFromId(document.querySelector('.drawflow-node').id.replace('node-', ''));
		return dfNode && dfNode.data && dfNode.data.rules && dfNode.data.rules[0] && dfNode.data.rules[0].field === 'msg.topic_copy';
	})()`, "edit persisted to the canvas model")

	var persisted map[string]any
	require.NoError(t, eval(page, `(function(){
		const vm = `+vm+`;
		const dfNode = vm.editor.getNodeFromId(document.querySelector('.drawflow-node').id.replace('node-', ''));
		return JSON.parse(JSON.stringify(dfNode.data || {}));
	})()`, &persisted))
	prules, _ := persisted["rules"].([]any)
	require.Len(t, prules, 4)
	pr0, _ := prules[0].(map[string]any)
	require.Equal(t, "msg.topic_copy", pr0["field"])
	require.Equal(t, "msg.topic_current", pr0["value"])
	require.NotContains(t, pr0, "t")
	require.NotContains(t, pr0, "p")
	require.NotContains(t, pr0, "pt")
	require.NotContains(t, pr0, "to")
	require.NotContains(t, pr0, "tot")
	pr2, _ := prules[2].(map[string]any)
	require.Equal(t, "replace", pr2["op"])
	require.Equal(t, "(?i)foo", pr2["pattern"])
	require.Equal(t, "bar", pr2["replacement"])

	openDialog()
	var reopened []map[string]any
	require.NoError(t, eval(page, `(function(){
		const vm = `+vm+`;
		return JSON.parse(JSON.stringify(vm.editingNodeForm.rules));
	})()`, &reopened))
	require.Len(t, reopened, 4)
	require.Equal(t, "set", reopened[0]["op"])
	require.Equal(t, "msg.topic_copy", reopened[0]["field"])
	require.Equal(t, "msg.topic_current", reopened[0]["value"])
	require.Equal(t, "move", reopened[1]["op"])
	require.Equal(t, "replace", reopened[2]["op"])
	require.Equal(t, "delete", reopened[3]["op"])
}
