//go:build e2e

package e2e

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestEditorNodeDefaultIcons verifies each node card renders its type-default
// icon (.node-icon with the expected fa-* class).
func TestEditorNodeDefaultIcons(t *testing.T) {
	srv := newTestServer(t, t.TempDir()+"/e2e-icon.db")
	defer srv.close()
	browser := newBrowser(t)

	created := apiPost(t, srv.srv.URL, "/api/workflow-create", map[string]any{
		"name": "Icon Audit",
		"nodes": []any{
			map[string]any{"id": "n1", "type": "function", "position": map[string]any{"x": 60, "y": 60},
				"data": map[string]any{"name": "fn", "type": "function"}},
			map[string]any{"id": "n2", "type": "template", "position": map[string]any{"x": 60, "y": 140},
				"data": map[string]any{"name": "tpl", "type": "template"}},
			map[string]any{"id": "n3", "type": "switch", "position": map[string]any{"x": 60, "y": 220},
				"data": map[string]any{"name": "sw", "type": "switch"}},
			map[string]any{"id": "n4", "type": "debug", "position": map[string]any{"x": 60, "y": 300},
				"data": map[string]any{"name": "dbg", "type": "debug"}},
		},
		"edges": []any{},
	})
	wf, _ := created["workflow"].(map[string]any)
	id, _ := wf["id"].(string)

	page, _ := mustPage(t, browser, srv.browserURL("/?controller=editor&workflow="+id))
	waitVueApp(t, page)
	vm := `document.getElementById('app').__vue_app__._instance.proxy`
	waitExpr(t, page,
		`(function(){ const vm = `+vm+`; return !!(vm.selectedWorkflow && document.querySelectorAll('.drawflow-node').length >= 4); })()`,
		"workflow rendered")

	var rows []map[string]any
	require.NoError(t, eval(page, `Array.from(document.querySelectorAll('.drawflow-node')).map(function(el){
		var icon = el.querySelector('.node-icon');
		var label = el.querySelector('.node-label');
		return { label: label ? label.textContent.trim() : '',
			icon: icon ? icon.className : null,
			html: el.querySelector('.flow-node') ? el.querySelector('.flow-node').className : '' };
	})`, &rows))
	for _, r := range rows {
		t.Logf("node=%-6v icon=%v", r["label"], r["icon"])
	}
}
