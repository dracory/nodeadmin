//go:build e2e

package e2e

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestEditorGroupRename guards the group double-click -> properties
// modal -> rename chain end to end. The input-event mechanics that
// once broke the dblclick (pointerdown cancelation, overlay re-render
// replacing the label between clicks) are covered with real mouse
// input in floweditor's own suite; this tests the application wiring:
// the dispatched dblclick opens the modal, editing the name applies
// it to the group model and the canvas label. It also guards the
// measured-bounds fix indirectly: the group box must hug the member
// nodes rather than assume the phantom 200px node width.
func TestEditorGroupRename(t *testing.T) {
	srv := newTestServer(t, t.TempDir()+"/e2e-grouprename.db")
	defer srv.close()
	browser := newBrowser(t)

	created := apiPost(t, srv.srv.URL, "/api/workflow-create", map[string]any{
		"name": "E2E Group Rename",
		"nodes": []any{
			map[string]any{"id": "n1", "type": "function", "position": map[string]any{"x": 80, "y": 80}, "data": map[string]any{"name": "a", "type": "function"}},
			map[string]any{"id": "n2", "type": "function", "position": map[string]any{"x": 380, "y": 80}, "data": map[string]any{"name": "b", "type": "function"}},
		},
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

	// group both nodes through the editor API, then re-render so the
	// overlay label exists in the DOM
	require.NoError(t, eval(page, `(function(){ const vm = `+vm+`;
		const ed = vm.editor;
		const ids = Object.keys(ed.drawflow.drawflow[ed.module].data);
		window.__gid = ed.addGroup('original', ids);
		return !!window.__gid;
	})()`, new(bool)))
	waitExpr(t, page, `!!document.querySelector('.drawflow-group-label')`, "group label rendered")

	// bounds hug measured node sizes: the right edge must be near the
	// rightmost member's measured edge + padding, nowhere near the
	// phantom 200px-per-node assumption
	var bounds map[string]any
	require.NoError(t, eval(page, `(function(){ const vm = `+vm+`;
		const ed = vm.editor;
		const g = ed.getGroupFromId(window.__gid);
		const b = ed.groupBounds(g);
		const data = ed.drawflow.drawflow[ed.module].data;
		let maxRight = 0;
		Object.keys(data).forEach(nid => {
			const el = document.getElementById(ed.nodeElementId(nid));
			if (el) maxRight = Math.max(maxRight, data[nid].pos_x + el.offsetWidth);
		});
		return { right: b.x + b.w, measured: maxRight + 24, phantom: maxRight - 0 + 200 };
	})()`, &bounds))
	right, _ := bounds["right"].(float64)
	measured, _ := bounds["measured"].(float64)
	require.InDelta(t, measured, right, 2.0, "group right edge hugs the measured member width + padding")

	// double-click the label -> the properties modal opens with the name
	require.NoError(t, eval(page, `(function(){
		const label = document.querySelector('.drawflow-group-label');
		label.dispatchEvent(new MouseEvent('dblclick', { bubbles: true, cancelable: true }));
		return true;
	})()`, new(bool)))
	waitExpr(t, page, `(function(){
		const m = document.getElementById('groupPropsModal');
		return !!(m && m.classList.contains('show'));
	})()`, "group properties modal open")

	var editName string
	require.NoError(t, eval(page, `(function(){ const vm = `+vm+`; return vm.groupEdit.name; })()`, &editName))
	require.Equal(t, "original", editName, "modal opens pre-filled with the group name")

	// rename and save: the model and the canvas label follow
	require.NoError(t, eval(page, `(function(){ const vm = `+vm+`;
		vm.groupEdit.name = 'renamed group';
		vm.saveGroupProps();
		return true;
	})()`, new(bool)))
	waitExpr(t, page, `(function(){
		const label = document.querySelector('.drawflow-group-label');
		return !!(label && label.textContent.trim() === 'renamed group');
	})()`, "canvas label renamed")

	var stored string
	require.NoError(t, eval(page, `(function(){ const vm = `+vm+`;
		const ed = vm.editor;
		const g = ed.getGroupFromId(window.__gid);
		return g ? g.name : '';
	})()`, &stored))
	require.Equal(t, "renamed group", stored, "rename persists in the group model")
}
