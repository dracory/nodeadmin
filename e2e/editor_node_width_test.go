//go:build e2e

package e2e

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestEditorNodeAutoWidth guards the Node-RED parity layout shipped in
// floweditor v0.18.0: node cards size to their content instead of a
// fixed 160px width. A long label expands its card on one line, small
// nodes shrink to the 100px minimum. The editor loads the floweditor
// bundle from the pinned CDN release, so this measures the real
// artifact end to end.
func TestEditorNodeAutoWidth(t *testing.T) {
	srv := newTestServer(t, t.TempDir()+"/e2e-nodewidth.db")
	defer srv.close()
	browser := newBrowser(t)

	created := apiPost(t, srv.srv.URL, "/api/workflow-create", map[string]any{
		"name": "E2E Node Width",
		"nodes": []any{
			map[string]any{"id": "n1", "type": "function", "position": map[string]any{"x": 60, "y": 60},
				"data": map[string]any{"name": "admin", "type": "function"}},
			map[string]any{"id": "n2", "type": "function", "position": map[string]any{"x": 60, "y": 140},
				"data": map[string]any{"name": "authentication", "type": "function"}},
			map[string]any{"id": "n3", "type": "switch", "position": map[string]any{"x": 60, "y": 220},
				"data": map[string]any{"name": "form-makewish-ajax ?", "type": "switch",
					"rules": []any{map[string]any{"op": "empty"}, map[string]any{"op": "else"}}}},
			map[string]any{"id": "n4", "type": "debug", "position": map[string]any{"x": 60, "y": 320},
				"data": map[string]any{"name": "x", "type": "debug"}},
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

	var dims []map[string]any
	require.NoError(t, eval(page, `Array.from(document.querySelectorAll('.drawflow-node')).map(function(el){
		const label = el.querySelector('.node-label');
		const r = el.getBoundingClientRect();
		return { w: r.width, h: r.height, labelH: label ? label.getBoundingClientRect().height : 0,
			label: label ? label.textContent.trim() : '' };
	})`, &dims))
	require.NotEmpty(t, dims, "no node cards rendered")

	byLabel := map[string]map[string]any{}
	for _, d := range dims {
		byLabel[d["label"].(string)] = d
		t.Logf("%-24s node=%.0fx%.0f", d["label"], d["w"], d["h"])
	}

	wide, ok := byLabel["form-makewish-ajax ?"]
	require.True(t, ok, "wide-label switch node not rendered")
	mid, ok := byLabel["authentication"]
	require.True(t, ok, "mid-label node not rendered")
	small, ok := byLabel["x"]
	require.True(t, ok, "small-label node not rendered")

	wW, wM, wS := wide["w"].(float64), mid["w"].(float64), small["w"].(float64)
	require.Greater(t, wW, wM, "long label must widen its card beyond the mid label")
	require.Greater(t, wM, wS, "mid label must be wider than the tiny one")
	require.GreaterOrEqual(t, wS, 99.0, "small nodes clamp at the 100px minimum")
	require.NotEqual(t, 160.0, wW, "fixed 160px width is gone")

	// Label heights prove wrapping, not node heights — a switch node's
	// card is legitimately taller because it carries several output ports.
	lW, lS := wide["labelH"].(float64), small["labelH"].(float64)
	require.InDelta(t, lS, lW, 2, "the wide label must stay on one line — no height growth from wrapping")
}
