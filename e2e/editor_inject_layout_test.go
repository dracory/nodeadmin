//go:build e2e

package e2e

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestEditorInjectLayout guards the Node-RED parity layout of inject
// nodes: the card stays single-line (no body row), the fire trigger is
// a compact square straddling the left edge — slightly before the
// node — and a status pill overlays the bottom edge without adding
// height. Regression coverage for the body-row layout that made
// inject cards span two lines.
func TestEditorInjectLayout(t *testing.T) {
	srv := newTestServer(t, t.TempDir()+"/e2e-injectlayout.db")
	defer srv.close()
	browser := newBrowser(t)

	created := apiPost(t, srv.srv.URL, "/api/workflow-create", map[string]any{
		"name": "E2E Inject Layout",
		"nodes": []any{
			map[string]any{"id": "n1", "type": "inject", "position": map[string]any{"x": 120, "y": 80},
				"data": map[string]any{"name": "page-home", "type": "inject"}},
			map[string]any{"id": "n2", "type": "function", "position": map[string]any{"x": 120, "y": 180},
				"data": map[string]any{"name": "authentication", "type": "function"}},
		},
		"edges": []any{},
	})
	wf, _ := created["workflow"].(map[string]any)
	id, _ := wf["id"].(string)

	page, _ := mustPage(t, browser, srv.browserURL("/?controller=editor&workflow="+id))
	waitVueApp(t, page)
	vm := `document.getElementById('app').__vue_app__._instance.proxy`
	waitExpr(t, page,
		`(function(){ const vm = `+vm+`; return !!(vm.selectedWorkflow && String(vm.selectedWorkflow.id) === `+js(id)+` && document.querySelector('.flow-node.inject')); })()`,
		"inject node rendered")

	measure := func() map[string]any {
		var out map[string]any
		require.NoError(t, eval(page, `(function(){
			const inj = document.querySelector('.flow-node.inject').closest('.drawflow-node');
			const fn = document.querySelector('.flow-node.function').closest('.drawflow-node');
			const btn = inj.querySelector('.inject-fire-btn');
			const ir = inj.getBoundingClientRect(), fr = fn.getBoundingClientRect(), br = btn.getBoundingClientRect();
			const dot = inj.querySelector('.node-status-dot');
			return {
				injH: ir.height, fnH: fr.height,
				btnNodeLeftDelta: ir.left - br.left, // positive = trigger protrudes before the node
				btnW: br.width, btnH: br.height,
				btnCenterY: br.top + br.height / 2, nodeCenterY: ir.top + ir.height / 2,
				hasDot: !!dot,
				dotTopDelta: dot ? dot.getBoundingClientRect().top - ir.bottom : 0,
				dotBottomDelta: dot ? dot.getBoundingClientRect().bottom - ir.bottom : 0,
			};
		})()`, &out))
		return out
	}

	// Baseline: no statuses — the inject card must be as short as the
	// plain single-line function card.
	m0 := measure()
	require.InDelta(t, m0["fnH"], m0["injH"], 4,
		"inject card must stay single-line like any other node (no body row)")
	require.Positive(t, m0["btnNodeLeftDelta"], "fire trigger must protrude slightly before the node's left edge")
	require.LessOrEqual(t, m0["btnNodeLeftDelta"], 12.0, "trigger protrudes slightly, not detached")
	require.InDelta(t, m0["nodeCenterY"], m0["btnCenterY"], 4, "trigger is vertically centered on the node")
	require.LessOrEqual(t, m0["btnH"], 30.0, "trigger is compact, not a bootstrap button row")

	// Apply a status the way the status poll does: the pill overlays
	// the bottom edge and the card height must not change.
	require.NoError(t, eval(page, `(function(){
		const vm = `+vm+`;
		vm.applyNodeStatuses({ n1: 'running' });
		return true;
	})()`, new(bool)))
	waitExpr(t, page, `!!document.querySelector('.flow-node.inject .node-status-dot')`, "status pill rendered")

	m1 := measure()
	require.True(t, m1["hasDot"].(bool), "status pill must render on the inject card")
	require.InDelta(t, m0["injH"], m1["injH"], 1, "status pill must not add height to the card")
	require.Less(t, m1["dotTopDelta"].(float64), 0.0,
		"status pill starts inside the card — it straddles the bottom edge")
	require.Greater(t, m1["dotBottomDelta"].(float64), 0.0,
		"status pill protrudes below the card — it overlays the edge, not a body row")

	// The status pill must render on nodes without a body row too —
	// before the redesign it appended to .node-body, which plain nodes
	// do not have, so they never showed status at all.
	require.NoError(t, eval(page, `(function(){
		const vm = `+vm+`;
		vm.applyNodeStatuses({ n2: 'running' });
		return true;
	})()`, new(bool)))
	waitExpr(t, page, `!!document.querySelector('.flow-node.function .node-status-dot')`, "status on plain node")

	// "ok" is the engine's activation bookkeeping, not information —
	// it must render nothing (silence means healthy), and reaching ok
	// after running must clear the transient pill again.
	require.NoError(t, eval(page, `(function(){
		const vm = `+vm+`;
		vm.applyNodeStatuses({ n1: 'ok', n2: 'ok' });
		return true;
	})()`, new(bool)))
	waitExpr(t, page, `!document.querySelector('.node-status-dot')`, "ok clears every status pill")
	require.Equal(t, 0, elementsLen(t, page, ".node-status-dot"),
		"the ok state must not paint — silence means healthy")
}
