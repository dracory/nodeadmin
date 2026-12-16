//go:build e2e

package e2e

import (
	"os"
	"testing"

	"github.com/chromedp/chromedp"
	"github.com/stretchr/testify/require"
)

// TestProbeSwitchSchemaForm renders the switch node's schema-driven
// properties dialog and captures a screenshot plus the field list.
func TestProbeSwitchSchemaForm(t *testing.T) {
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
			type: 'switch', name: 'home ?', property: 'uri[0]', propertyType: 'msg',
			rules: [
				{ property: 'uri[0]', op: 'empty', valueType: 'string' },
				{ op: 'else' }
			],
			mode: 'first'
		});
		vm.openNodeProperties(nodeId);
		return true;
	})()`, new(bool)))

	waitExpr(t, page,
		`(function(){ const vm = `+vm+`; return vm.editingNodeSchema && vm.editingNodeSchemaFields.length > 0; })()`,
		"schema form fields")

	var state struct {
		Fields []string `json:"fields"`
		HTML   string   `json:"html"`
	}
	require.NoError(t, eval(page, `(function(){
		const vm = `+vm+`;
		const modal = document.getElementById('nodePropsModal');
		return {
			fields: (vm.editingNodeSchemaFields || []).map(function(f){ return f.key + ':' + f.field; }),
			html: modal ? modal.querySelector('.modal-body').innerText.slice(0, 1500) : 'NO MODAL'
		};
	})()`, &state))
	t.Logf("fields=%v\n--- modal text ---\n%s", state.Fields, state.HTML)

	// screenshot
	var buf []byte
	require.NoError(t, chromedp.Run(page, chromedp.FullScreenshot(&buf, 90)))
	require.NoError(t, os.WriteFile(t.TempDir()+"/switch-dialog.png", buf, 0644))
}
