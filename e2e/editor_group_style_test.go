//go:build e2e

package e2e

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestEditorGroupStyle guards the group properties modal style chain:
// the modal opens pre-filled from the group style, edits write the
// Node-RED style shape ({label, label-position, stroke, fill, color})
// into the group model, and serializeGroups carries it so a save
// round-trip preserves it. Untouched color keys must NOT materialize —
// the CSS default look is translucent and writing the solid display
// color would restyle every group merely for opening the modal.
//
// The visual rendering itself (fill/border/label placement) is
// floweditor-side and covered by its own suite; it activates in this
// editor with the floweditor v0.23.0 pin.
func TestEditorGroupStyle(t *testing.T) {
	srv := newTestServer(t, t.TempDir()+"/e2e-groupstyle.db")
	defer srv.close()
	browser := newBrowser(t)

	created := apiPost(t, srv.srv.URL, "/api/workflow-create", map[string]any{
		"name": "E2E Group Style",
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

	// group the nodes; open the modal and save WITHOUT touching colors:
	// only label/position write, no color keys materialize
	require.NoError(t, eval(page, `(function(){ const vm = `+vm+`;
		const ed = vm.editor;
		const ids = Object.keys(ed.drawflow.drawflow[ed.module].data);
		window.__gid = ed.addGroup('styled', ids);
		vm.openGroupProps(ed.getGroupFromId(window.__gid));
		vm.groupEdit.styleLabelPosition = 'se';
		vm.groupEdit.styleLabel = false;
		vm.saveGroupProps();
		return true;
	})()`, new(bool)))

	var untouched map[string]any
	require.NoError(t, eval(page, `(function(){ const vm = `+vm+`;
		const ed = vm.editor;
		const g = ed.getGroupFromId(window.__gid);
		return { style: g.style || null };
	})()`, &untouched))
	style, _ := untouched["style"].(map[string]any)
	require.NotNil(t, style, "style object written")
	require.Equal(t, false, style["label"], "label hidden")
	require.Equal(t, "se", style["label-position"], "position writes")
	_, hasStroke := style["stroke"]
	_, hasFill := style["fill"]
	require.False(t, hasStroke, "untouched stroke must not materialize")
	require.False(t, hasFill, "untouched fill must not materialize")

	// second pass: touch the colors — stroke/fill/color write in the
	// Node-RED shape, fill-none wins over the color
	require.NoError(t, eval(page, `(function(){ const vm = `+vm+`;
		const ed = vm.editor;
		vm.openGroupProps(ed.getGroupFromId(window.__gid));
		vm.groupEdit.styleStroke = '#ff0000';
		vm.groupEdit.strokeSet = true;
		vm.groupEdit.styleFillNone = true;
		vm.groupEdit.fillSet = true;
		vm.groupEdit.styleLabelColor = '#00ff00';
		vm.groupEdit.colorSet = true;
		vm.saveGroupProps();
		return true;
	})()`, new(bool)))

	var styled map[string]any
	require.NoError(t, eval(page, `(function(){ const vm = `+vm+`;
		const ed = vm.editor;
		const g = ed.getGroupFromId(window.__gid);
		// the save-path serialization must carry the style too
		const serialized = (vm.serializeGroups() || []).find(x => x.id === window.__gid);
		return { style: g.style || null, serialized: serialized ? serialized.style || null : null };
	})()`, &styled))
	style2, _ := styled["style"].(map[string]any)
	require.Equal(t, "#ff0000", style2["stroke"], "stroke written")
	require.Equal(t, "none", style2["fill"], "fill-none written as the Node-RED none sentinel")
	require.Equal(t, "#00ff00", style2["color"], "label color written")
	require.Equal(t, false, style2["label"], "label visibility survives the second save")
	ser, _ := styled["serialized"].(map[string]any)
	require.NotNil(t, ser, "serializeGroups carries the style")
	require.Equal(t, "#ff0000", ser["stroke"], "serialized stroke survives for the save round-trip")

	// the modal re-opens pre-filled from the style
	require.NoError(t, eval(page, `(function(){ const vm = `+vm+`;
		const ed = vm.editor;
		vm.openGroupProps(ed.getGroupFromId(window.__gid));
		return true;
	})()`, new(bool)))
	var prefill map[string]any
	require.NoError(t, eval(page, `(function(){ const vm = `+vm+`;
		return {
			label: vm.groupEdit.styleLabel,
			pos: vm.groupEdit.styleLabelPosition,
			fillNone: vm.groupEdit.styleFillNone,
			strokeSet: vm.groupEdit.strokeSet,
			colorSet: vm.groupEdit.colorSet
		};
	})()`, &prefill))
	require.Equal(t, false, prefill["label"], "checkbox reflects hidden label")
	require.Equal(t, "se", prefill["pos"], "position pre-filled")
	require.Equal(t, true, prefill["fillNone"], "fill-none checkbox pre-filled")
	require.Equal(t, true, prefill["strokeSet"], "existing stroke counts as set — preserved across saves")
	require.Equal(t, true, prefill["colorSet"], "existing color counts as set")
}
