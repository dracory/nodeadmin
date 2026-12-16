//go:build e2e

package e2e

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestEditorWireThickness guards the slim wire styling: 3px stroke
// and proportionally small arrowheads, overriding the floweditor
// library defaults (5px wires, 14px arrows) that made the canvas look
// heavy next to Node-RED.
func TestEditorWireThickness(t *testing.T) {
	srv := newTestServer(t, t.TempDir()+"/e2e-arrows.db")
	defer srv.close()
	browser := newBrowser(t)

	created := apiPost(t, srv.srv.URL, "/api/workflow-create", map[string]any{
		"name": "E2E Arrows",
		"nodes": []any{
			map[string]any{"id": "n1", "type": "function", "position": map[string]any{"x": 80, "y": 120}, "data": map[string]any{"name": "fetch", "type": "function"}},
			map[string]any{"id": "n2", "type": "function", "position": map[string]any{"x": 360, "y": 120}, "data": map[string]any{"name": "parse", "type": "function"}},
			map[string]any{"id": "n3", "type": "function", "position": map[string]any{"x": 640, "y": 120}, "data": map[string]any{"name": "store", "type": "function"}},
			map[string]any{"id": "n4", "type": "function", "position": map[string]any{"x": 360, "y": 300}, "data": map[string]any{"name": "retry", "type": "function"}},
		},
		"edges": []any{
			map[string]any{"source": "n1", "target": "n2"},
			map[string]any{"source": "n2", "target": "n3"},
			map[string]any{"source": "n3", "target": "n4"},
		},
	})
	wf, _ := created["workflow"].(map[string]any)
	id, _ := wf["id"].(string)

	page, _ := mustPage(t, browser, srv.browserURL("/?controller=editor&workflow="+id))
	waitVueApp(t, page)
	vm := `document.getElementById('app').__vue_app__._instance.proxy`
	waitExpr(t, page,
		`(function(){ const vm = `+vm+`; return !!(vm.selectedWorkflow && String(vm.selectedWorkflow.id) === `+js(id)+` && document.querySelector('.connection .main-path')); })()`,
		"wires rendered")

	var info map[string]any
	require.NoError(t, eval(page, `(function(){
		const path = document.querySelector('.connection .main-path');
		const marker = document.querySelector('.drawflow-markers marker');
		return {
			stroke: getComputedStyle(path).strokeWidth,
			markerW: marker ? marker.getAttribute('markerWidth') : null,
		};
	})()`, &info))
	t.Logf("wire stroke=%v arrow marker=%vpx", info["stroke"], info["markerW"])
	require.Equal(t, "3px", info["stroke"], "wire stroke stays at the slim Node-RED proportion")
	require.Equal(t, "10", info["markerW"], "arrowhead sized down to match the thin wires")
}
