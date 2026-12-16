//go:build e2e

package e2e

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestEditorNoOutputPortLabels guards the owner directive that output
// port labels (rule 1, otherwise, true/false) must NOT render on the
// canvas — they floated outside the node box over the wires and
// cluttered the UI; Node-RED does not paint them either. The labels
// array may still persist in node data, but nothing may inject the
// spans.
func TestEditorNoOutputPortLabels(t *testing.T) {
	srv := newTestServer(t, t.TempDir()+"/e2e-nolabels.db")
	defer srv.close()
	browser := newBrowser(t)

	created := apiPost(t, srv.srv.URL, "/api/workflow-create", map[string]any{
		"name": "E2E No Output Labels",
		"nodes": []any{
			map[string]any{"id": "n1", "type": "switch", "position": map[string]any{"x": 120, "y": 80},
				"data": map[string]any{"name": "sw", "type": "switch",
					"rules": []any{map[string]any{"op": "eq", "value": "1"}, map[string]any{"op": "else"}}}},
		},
		"edges": []any{},
	})
	wf, _ := created["workflow"].(map[string]any)
	id, _ := wf["id"].(string)

	page, _ := mustPage(t, browser, srv.browserURL("/?controller=editor&workflow="+id))
	waitVueApp(t, page)
	waitExpr(t, page, `!!document.querySelector('.drawflow-node')`, "node rendered")

	n := elementsLen(t, page, ".output-label")
	t.Logf("output-label spans on canvas: %d", n)
	require.Equal(t, 0, n, "no output port labels should render on the canvas")
	require.Equal(t, 2, elementsLen(t, page, ".drawflow-node .outputs .output"), "switch still has its two ports")
}
