//go:build e2e

package e2e

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestProbeNodeWidth measures node card widths with the current fixed
// 160px CSS versus a candidate auto-width override, to validate the
// Node-RED expand-to-label layout before committing it to floweditor.
func TestProbeNodeWidth(t *testing.T) {
	srv := newTestServer(t, t.TempDir()+"/e2e-nodewidth-probe.db")
	defer srv.close()
	browser := newBrowser(t)

	created := apiPost(t, srv.srv.URL, "/api/workflow-create", map[string]any{
		"name": "E2E Node Width Probe",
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

	measure := func(tag string) {
		var dims []map[string]any
		require.NoError(t, eval(page, `Array.from(document.querySelectorAll('.drawflow-node')).map(function(el){
			const label = el.querySelector('.node-label');
			const r = el.getBoundingClientRect();
			const lr = label ? label.getBoundingClientRect() : { width: 0 };
			return { id: el.id, w: Math.round(r.width), h: Math.round(r.height), labelW: Math.round(lr.width),
				label: label ? label.textContent.trim() : '', labelLines: label ? Math.round(label.getBoundingClientRect().height / 18) : 0 };
		})`, &dims))
		for _, d := range dims {
			t.Logf("%s %-24s node=%vx%v labelW=%v lines=%v", tag, d["label"], d["w"], d["h"], d["labelW"], d["labelLines"])
		}
	}

	measure("BEFORE")

	// candidate override: auto width, modest minimum
	require.NoError(t, eval(page, `(function(){
		const st = document.createElement('style');
		st.textContent = '.drawflow .drawflow-node { width: auto !important; min-width: 100px !important; }' +
			'.drawflow .drawflow-node .drawflow_content_node { width: auto !important; }' +
			'.flow-node .node-header { white-space: nowrap; }';
		document.head.appendChild(st);
		return true;
	})()`, new(bool)))
	waitExpr(t, page, `true`, "style applied")

	measure("AFTER ")
}
