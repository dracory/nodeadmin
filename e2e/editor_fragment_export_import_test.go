//go:build e2e

package e2e

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestEditorFragmentExportImport guards the selection export/import
// round trip (Node-RED parity): right-click export produces a Node-RED
// flow JSON array of the selected nodes with their internal wires and
// fully-contained groups, and pasting a fragment into an open flow
// merges it into the current tab with fresh ids — wires and groups
// included — instead of replacing the canvas or creating a workflow.
func TestEditorFragmentExportImport(t *testing.T) {
	srv := newTestServer(t, t.TempDir()+"/e2e-fragment.db")
	defer srv.close()
	browser := newBrowser(t)

	created := apiPost(t, srv.srv.URL, "/api/workflow-create", map[string]any{
		"name": "E2E Fragment",
		"nodes": []any{
			map[string]any{"id": "n1", "type": "function", "position": map[string]any{"x": 80, "y": 80}, "data": map[string]any{"name": "alpha", "type": "function"}},
			map[string]any{"id": "n2", "type": "function", "position": map[string]any{"x": 380, "y": 80}, "data": map[string]any{"name": "beta", "type": "function"}},
		},
		"edges": []any{
			map[string]any{"id": "e1", "source": "n1", "sourceKey": "output_1", "target": "n2", "targetKey": "input_1"},
		},
	})
	wf, _ := created["workflow"].(map[string]any)
	id, _ := wf["id"].(string)

	page, _ := mustPage(t, browser, srv.browserURL("/?controller=editor&workflow="+id))
	waitVueApp(t, page)
	vm := `document.getElementById('app').__vue_app__._instance.proxy`
	waitExpr(t, page,
		`(function(){ const vm = `+vm+`; return !!(vm.selectedWorkflow && String(vm.selectedWorkflow.id) === `+js(id)+`); })()`,
		"workflow loaded")

	// Group both nodes, select them, capture the clipboard export
	require.NoError(t, eval(page, `(function(){ const vm = `+vm+`;
		const ed = vm.editor;
		const ids = Object.keys(ed.drawflow.drawflow[ed.module].data);
		ed.addGroup('frag-group', ids);
		ed.selectNodes(ids);
		Object.defineProperty(navigator, 'clipboard', {
			configurable: true,
			value: { writeText: t => { window.__captured = t; return Promise.resolve(); } }
		});
		vm.exportSelection(ids[0]);
		return true;
	})()`, new(bool)))
	waitExpr(t, page, `typeof window.__captured === 'string' && window.__captured.length > 10`, "export captured")

	// The exported JSON is a Node-RED flow array: two typed nodes, the
	// wire between them, and the group object
	var check map[string]any
	require.NoError(t, eval(page, `(function(){
		const arr = JSON.parse(window.__captured);
		const nodes = arr.filter(o => o.type !== 'tab' && o.type !== 'group');
		const group = arr.find(o => o.type === 'group');
		return {
			nodeCount: nodes.length,
			types: nodes.map(n => n.type).sort().join(','),
			names: nodes.map(n => n.name).sort().join(','),
			wired: nodes.some(n => Array.isArray(n.wires) && n.wires.some(w => w.length > 0)),
			hasGroup: !!group,
			groupMembers: group ? group.nodes.length : 0
		};
	})()`, &check))
	require.Equal(t, float64(2), check["nodeCount"], "two nodes exported")
	require.Equal(t, "function,function", check["types"])
	require.Equal(t, "alpha,beta", check["names"], "node names survive the conversion")
	require.Equal(t, true, check["wired"], "internal wire exported as Node-RED wires")
	require.Equal(t, true, check["hasGroup"], "fully-selected group exported")
	require.Equal(t, float64(2), check["groupMembers"], "group carries both members")

	// Paste the fragment back through the import modal path: it must
	// MERGE into the open flow with fresh ids — 4 nodes total, the
	// copies wired and grouped, positions nudged off the originals
	require.NoError(t, eval(page, `(function(){ const vm = `+vm+`;
		vm.importJson = window.__captured;
		vm.confirmImport();
		return true;
	})()`, new(bool)))
	waitExpr(t, page, `(function(){ const vm = `+vm+`;
		const ed = vm.editor;
		return Object.keys(ed.drawflow.drawflow[ed.module].data).length === 4;
	})()`, "fragment merged: 4 nodes on canvas")

	var merged map[string]any
	require.NoError(t, eval(page, `(function(){ const vm = `+vm+`;
		const ed = vm.editor;
		const flow = ed.drawflow.drawflow[ed.module];
		const data = flow.data;
		const ids = Object.keys(data);
		// the copies: nodes whose position is offset by +24/+24
		const copies = ids.filter(id => data[id].pos_x === 104 && data[id].pos_y === 104 || data[id].pos_x === 404);
		const wired = ids.some(id => {
			const outs = data[id].outputs || {};
			return Object.values(outs).some(o => (o.connections || []).length > 0);
		});
		const connCount = ids.reduce((acc, id) => acc + Object.values(data[id].outputs || {})
			.reduce((a, o) => a + (o.connections || []).length, 0), 0);
		const groups = Object.values(flow.groups || {});
		return {
			ids: ids,
			uniqueIds: new Set(ids).size,
			connections: connCount,
			wireSurvives: wired,
			groupCount: groups.length,
			offsetCopy: ids.some(id => data[id].pos_x === 104 && data[id].pos_y === 104)
		};
	})()`, &merged))
	require.Equal(t, float64(4), merged["uniqueIds"], "fresh ids: no collisions with the originals")
	require.Equal(t, float64(2), merged["connections"], "both wires present: original plus copy")
	require.Equal(t, true, merged["offsetCopy"], "pasted copy nudged off the exact overlap")
	require.Equal(t, float64(2), merged["groupCount"], "copy grouped: original group plus merged group")
}
