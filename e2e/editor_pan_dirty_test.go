//go:build e2e

package e2e

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestEditorPanningDoesNotMarkDirty guards the canvas-navigation dirty
// rule: moving the viewport to inspect nodes is not a workflow edit, so
// it must not raise the Unsaved changes badge.
func TestEditorPanningDoesNotMarkDirty(t *testing.T) {
	srv := newTestServer(t, t.TempDir()+"/e2e-pan-dirty.db")
	defer srv.close()
	browser := newBrowser(t)

	created := apiPost(t, srv.srv.URL, "/api/workflow-create", map[string]any{
		"name":  "E2E Pan Dirty",
		"nodes": []any{map[string]any{"id": "n1", "type": "function", "position": map[string]any{"x": 60, "y": 60}, "data": map[string]any{"name": "a", "type": "function"}}},
		"edges": []any{},
	})
	wf, _ := created["workflow"].(map[string]any)
	id, _ := wf["id"].(string)

	page, _ := mustPage(t, browser, srv.browserURL("/?controller=editor&workflow="+id))
	waitVueApp(t, page)
	vm := `document.getElementById('app').__vue_app__._instance.proxy`
	waitExpr(t, page,
		`(function(){ const vm = `+vm+`; return !!(vm.selectedWorkflow && String(vm.selectedWorkflow.id) === `+js(id)+`); })()`,
		"workflow loaded")

	var initial map[string]any
	require.NoError(t, eval(page, `(function(){ const vm = `+vm+`; return {
		dirty: vm.dirty,
		viewDirty: vm.viewDirty,
		x: vm.editor.canvas_x,
		y: vm.editor.canvas_y,
	}; })()`, &initial))
	require.Equal(t, false, initial["dirty"], "workflow loads clean")
	require.Equal(t, false, initial["viewDirty"], "workflow loads without view edits")

	var after map[string]any
	require.NoError(t, eval(page, `(function(){
		const vm = `+vm+`;
		const canvas = document.getElementById('drawflow');
		const rect = canvas.getBoundingClientRect();
		const startX = rect.left + Math.min(500, rect.width / 2);
		const startY = rect.top + Math.min(300, rect.height / 2);
		const fire = (type, x, y) => canvas.dispatchEvent(new MouseEvent(type, {
			bubbles: true,
			cancelable: true,
			clientX: x,
			clientY: y,
			button: 0,
			buttons: type === 'mouseup' ? 0 : 1,
			shiftKey: true,
		}));
		fire('mousedown', startX, startY);
		fire('mousemove', startX + 90, startY + 70);
		fire('mouseup', startX + 90, startY + 70);
		return {
			dirty: vm.dirty,
			viewDirty: vm.viewDirty,
			x: vm.editor.canvas_x,
			y: vm.editor.canvas_y,
		};
	})()`, &after))

	require.NotEqual(t, initial["x"], after["x"], "the drag panned the canvas horizontally")
	require.NotEqual(t, initial["y"], after["y"], "the drag panned the canvas vertically")
	require.Equal(t, false, after["dirty"], "panning does not mark the workflow dirty")
	require.Equal(t, false, after["viewDirty"], "panning does not mark view state dirty")
}
