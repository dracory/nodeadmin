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

// TestEditorFragmentMySQLConfigReferenceImport guards the fragment-paste
// half of Node-RED mysql migration: both the query node and its
// MySQLdatabase config node receive fresh canvas ids, and mysql.mydb is
// rewritten to the config node's new canvas id rather than dangling at
// the pasted/backend id.
func TestEditorFragmentMySQLConfigReferenceImport(t *testing.T) {
	srv := newTestServer(t, t.TempDir()+"/e2e-fragment-mysql.db")
	defer srv.close()
	browser := newBrowser(t)

	created := apiPost(t, srv.srv.URL, "/api/workflow-create",
		map[string]any{"name": "E2E Fragment MySQL Ref", "nodes": []any{}, "edges": []any{}})
	wf, _ := created["workflow"].(map[string]any)
	id, _ := wf["id"].(string)

	page, _ := mustPage(t, browser, srv.browserURL("/?controller=editor&workflow="+id))
	waitVueApp(t, page)
	vm := `document.getElementById('app').__vue_app__._instance.proxy`
	waitExpr(t, page,
		`(function(){ const vm = `+vm+`; return !!(vm.selectedWorkflow && String(vm.selectedWorkflow.id) === `+js(id)+`); })()`,
		"workflow loaded")

	require.NoError(t, eval(page, `(function(){ const vm = `+vm+`;
		vm.importJson = JSON.stringify([
			{"id":"cfg1","type":"MySQLdatabase","host":"db.example.com","port":"3306","db":"app"},
			{"id":"query1","type":"mysql","mydb":"cfg1","x":140,"y":80,"wires":[[]]}
		]);
		vm.confirmImport();
		return true;
	})()`, new(bool)))
	waitExpr(t, page, `(function(){ const vm = `+vm+`;
		const data = vm.editor.drawflow.drawflow[vm.editor.module].data;
		return Object.keys(data).length === 2;
	})()`, "mysql fragment merged")

	var check map[string]any
	require.NoError(t, eval(page, `(function(){ const vm = `+vm+`;
		const data = vm.editor.drawflow.drawflow[vm.editor.module].data;
		const entries = Object.keys(data).map(id => ({ canvasID: id, type: data[id].class, data: data[id].data || {} }));
		const config = entries.find(e => e.type === 'MySQLdatabase');
		const query = entries.find(e => e.type === 'mysql');
		const exported = vm.exportFlow([vm.editor.module]).nodes.map(n => ({ id: n.id, type: n.type, mydb: n.data && n.data.mydb }));
		return {
			configCanvasID: config && config.canvasID,
			queryCanvasID: query && query.canvasID,
			mydb: query && query.data.mydb,
			exported: exported
		};
	})()`, &check))
	require.NotEmpty(t, check["configCanvasID"], "config node missing")
	require.NotEmpty(t, check["queryCanvasID"], "query node missing")
	require.Equal(t, check["configCanvasID"], check["mydb"], "mysql.mydb must reference the config node's fresh canvas id")
	require.NotEqual(t, "cfg1", check["mydb"], "mysql.mydb must not keep the pasted source id")

	exported, _ := check["exported"].([]any)
	var exportedQuery map[string]any
	for _, raw := range exported {
		node, _ := raw.(map[string]any)
		if node["type"] == "mysql" {
			exportedQuery = node
		}
	}
	require.NotNil(t, exportedQuery, "exported mysql node missing")
	require.Equal(t, check["configCanvasID"], exportedQuery["mydb"], "saved backend fragment must keep the remapped reference")

	// A paste is one undo entry, and undoing a later edit must restore the
	// already-remapped paste state rather than an intermediate node-by-node
	// snapshot with the stale source reference.
	require.NoError(t, eval(page, `(function(){ const vm = `+vm+`;
		vm.addNode('function', 'later edit', 240, 120, {});
		return true;
	})()`, new(bool)))
	require.NoError(t, eval(page, `(function(){ const vm = `+vm+`;
		vm.undo();
		return true;
	})()`, new(bool)))
	var undoCheck map[string]any
	require.NoError(t, eval(page, `(function(){ const vm = `+vm+`;
		const data = vm.editor.drawflow.drawflow[vm.editor.module].data;
		const entries = Object.keys(data).map(id => ({ type: data[id].class, data: data[id].data || {} }));
		const query = entries.find(e => e.type === 'mysql');
		return {
			queryMydb: query && query.data.mydb,
			nodeTypes: entries.map(e => e.type).sort()
		};
	})()`, &undoCheck))
	require.Equal(t, check["configCanvasID"], undoCheck["queryMydb"], "undo must restore the remapped mysql reference")
	require.NotContains(t, undoCheck["nodeTypes"], "function", "undo must remove the later edit")
}

// TestEditorFullFlowImportDoesNotPasteIntoCurrentTab ensures a full exported
// flow (identified by its tab object) keeps its tab-level env/disabled
// semantics by taking the workflow import path instead of being flattened
// into the currently open flow as a selection fragment.
func TestEditorFullFlowImportDoesNotPasteIntoCurrentTab(t *testing.T) {
	srv := newTestServer(t, t.TempDir()+"/e2e-full-flow-import-route.db")
	defer srv.close()
	browser := newBrowser(t)

	created := apiPost(t, srv.srv.URL, "/api/workflow-create",
		map[string]any{"name": "E2E Full Flow Import Route", "nodes": []any{}, "edges": []any{}})
	wf, _ := created["workflow"].(map[string]any)
	id, _ := wf["id"].(string)

	page, _ := mustPage(t, browser, srv.browserURL("/?controller=editor&workflow="+id))
	waitVueApp(t, page)
	vm := `document.getElementById('app').__vue_app__._instance.proxy`
	waitExpr(t, page,
		`(function(){ const vm = `+vm+`; return !!(vm.selectedWorkflow && String(vm.selectedWorkflow.id) === `+js(id)+`); })()`,
		"workflow loaded")

	var route string
	require.NoError(t, eval(page, `(function(){ const vm = `+vm+`;
		vm.importNodeRedFlow = function() { window.__importRoute = 'full'; };
		vm.mergeNodeRedFragment = function() { window.__importRoute = 'fragment'; };
		vm.importJson = JSON.stringify([
			{"id":"tab1","type":"tab","label":"Main","disabled":true,"env":[{"name":"MODE","value":"test","type":"str"}]},
			{"id":"query1","type":"mysql","z":"tab1","mydb":"","x":140,"y":80,"wires":[[]]}
		]);
		vm.confirmImport();
		return window.__importRoute || '';
	})()`, &route))
	require.Equal(t, "full", route)

	// The explicit paste option preserves Node-RED's selection import path
	// for older saved fragments that happened to include the generated tab.
	require.NoError(t, eval(page, `(function(){ const vm = `+vm+`;
		window.__importRoute = '';
		vm.importMergeSingleTab = true;
		vm.confirmImport();
		return true;
	})()`, new(bool)))
	require.NoError(t, eval(page, `window.__importRoute || ''`, &route))
	require.Equal(t, "fragment", route)

	// Additional declared tabs still carry flow structure even when only one
	// currently contains nodes; paste mode must not flatten them away.
	require.NoError(t, eval(page, `(function(){ const vm = `+vm+`;
		window.__importRoute = '';
		vm.importJson = JSON.stringify([
			{"id":"tab1","type":"tab","label":"Main"},
			{"id":"tab2","type":"tab","label":"Empty","disabled":true},
			{"id":"query1","type":"mysql","z":"tab1","mydb":"","x":140,"y":80,"wires":[[]]}
		]);
		vm.confirmImport();
		return window.__importRoute || '';
	})()`, &route))
	require.Equal(t, "full", route)
}
