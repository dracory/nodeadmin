//go:build e2e

package e2e

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestEditorInjectSchemaForm covers the inject node's schema-driven
// properties dialog: explicit field ordering, rich payload-type help,
// the unabbreviated number label, and random-type min/max visibility.
func TestEditorInjectSchemaForm(t *testing.T) {
	srv := newTestServer(t, t.TempDir()+"/e2e-inject-schema.db")
	defer srv.close()
	browser := newBrowser(t)

	created := apiPost(t, srv.srv.URL, "/api/workflow-create",
		map[string]any{"name": "E2E Inject Schema", "nodes": []any{}, "edges": []any{}})
	wf, _ := created["workflow"].(map[string]any)
	require.NotNil(t, wf)
	id, _ := wf["id"].(string)
	require.NotEmpty(t, id)

	page, w := mustPage(t, browser, srv.browserURL("/?controller=editor&workflow="+id))
	waitVueApp(t, page)
	vm := `document.getElementById('app').__vue_app__._instance.proxy`
	waitExpr(t, page,
		`(function(){ const vm = `+vm+`; return vm.selectedWorkflow && String(vm.selectedWorkflow.id) === `+js(id)+`; })()`,
		"workflow to be selected")

	require.NoError(t, eval(page, `(function(){
		const vm = `+vm+`;
		const nodeId = vm.addNode('inject', 'inject', 140, 140, { payloadType: 'num', payload: '3' });
		vm.openNodeProperties(nodeId);
		return true;
	})()`, new(bool)))
	waitExpr(t, page,
		`(function(){ const vm = `+vm+`; return vm.editingNodeSchema && vm.editingNodeSchemaFields.some(f => f.key === 'payloadType'); })()`,
		"inject schema form fields")

	var initialPayloadType string
	require.NoError(t, eval(page, `(function(){ const vm = `+vm+`; return vm.editingNodeForm.payloadType; })()`, &initialPayloadType))
	require.Equal(t, "number", initialPayloadType, "legacy num should canonicalize to number in the editor")

	var order []string
	require.NoError(t, eval(page, `(function(){
		const vm = `+vm+`;
		return vm.editingNodeSchemaFields.map(f => f.key);
	})()`, &order))
	for _, key := range []string{"payloadType", "payload", "repeatType", "interval", "randomMin", "randomMax"} {
		require.NotEqual(t, -1, indexOfString(order, key), key+" missing from schema fields")
	}
	require.Less(t, indexOfString(order, "payloadType"), indexOfString(order, "payload"), "payload type before payload")
	require.Less(t, indexOfString(order, "repeatType"), indexOfString(order, "interval"), "repeat before interval")
	require.Less(t, indexOfString(order, "randomMin"), indexOfString(order, "randomMax"), "minimum before maximum")

	var renderedLabels []string
	require.NoError(t, eval(page, `Array.from(document.querySelectorAll('#nodePropsModal .modal-body > div.mb-3')).map(r => {
		const label = r.querySelector(':scope > label.form-label');
		return label ? label.textContent.trim() : '';
	})`, &renderedLabels))
	require.Less(t, indexOfString(renderedLabels, "Payload Type"), indexOfString(renderedLabels, "Payload"), "rendered payload type before payload")
	require.Less(t, indexOfString(renderedLabels, "Repeat"), indexOfString(renderedLabels, "Interval"), "rendered repeat before interval")

	var presentation struct {
		Labels       []string `json:"labels"`
		Descriptions []string `json:"descriptions"`
		Rich         bool     `json:"rich"`
	}
	require.NoError(t, eval(page, `(function(){
		const rows = Array.from(document.querySelectorAll('#nodePropsModal .modal-body > div.mb-3'));
		const row = rows.find(r => {
			const label = r.querySelector(':scope > label.form-label');
			return label && label.textContent.trim().indexOf('Payload Type') === 0;
		});
		if (!row) return { labels: [], descriptions: [], rich: false };
		return {
			labels: Array.from(row.querySelectorAll('.dropdown-item .fw-semibold')).map(el => el.textContent.trim()),
			descriptions: Array.from(row.querySelectorAll('.dropdown-item .small')).map(el => el.textContent.trim()),
			rich: !!row.querySelector('.dropdown-menu')
		};
	})()`, &presentation))
	require.True(t, presentation.Rich, "payload type should render as a rich dropdown")
	require.Contains(t, presentation.Labels, "number")
	require.NotContains(t, presentation.Labels, "num")
	require.Contains(t, presentation.Labels, "random integer")
	require.Contains(t, presentation.Labels, "random decimal")
	require.Contains(t, presentation.Descriptions, "Generate a whole number between Minimum and Maximum, inclusive")

	visibleLabels := `Array.from(document.querySelectorAll('#nodePropsModal .modal-body > div.mb-3')).filter(r => !!(r.offsetWidth || r.offsetHeight || r.getClientRects().length)).map(r => { const label = r.querySelector(':scope > label.form-label'); return label ? label.textContent.trim() : ''; })`
	waitExpr(t, page, `(function(){
		const visible = `+visibleLabels+`;
		return visible.indexOf('Payload') !== -1;
	})()`, "initial inject payload field to become visible")
	var initialVisible []string
	require.NoError(t, eval(page, visibleLabels, &initialVisible))
	require.Contains(t, initialVisible, "Payload")
	require.NotContains(t, initialVisible, "Minimum")
	require.NotContains(t, initialVisible, "Maximum")

	require.NoError(t, eval(page, `(function(){
		const vm = `+vm+`;
		vm.editingNodeForm.payloadType = 'randomInteger';
		return true;
	})()`, new(bool)))
	waitExpr(t, page, `(function(){
		const visible = `+visibleLabels+`;
		return visible.indexOf('Payload') === -1 && visible.indexOf('Minimum') !== -1 && visible.indexOf('Maximum') !== -1;
	})()`, "random integer hides payload and shows range inputs")

	var randomVisible []string
	require.NoError(t, eval(page, visibleLabels, &randomVisible))
	require.NotContains(t, randomVisible, "Payload")
	require.Contains(t, randomVisible, "Minimum")
	require.Contains(t, randomVisible, "Maximum")

	var inputTypes map[string]map[string]string
	require.NoError(t, eval(page, `(function(){
		const rows = Array.from(document.querySelectorAll('#nodePropsModal .modal-body > div.mb-3'));
		const out = {};
		rows.forEach(r => {
			const label = r.querySelector(':scope > label.form-label');
			const input = r.querySelector('input');
			if (label && input && (label.textContent.trim() === 'Minimum' || label.textContent.trim() === 'Maximum')) {
				out[label.textContent.trim()] = { type: input.type, step: input.step };
			}
		});
		return out;
	})()`, &inputTypes))
	require.Equal(t, "number", inputTypes["Minimum"]["type"])
	require.Equal(t, "any", inputTypes["Minimum"]["step"])
	require.Equal(t, "number", inputTypes["Maximum"]["type"])
	require.Equal(t, "any", inputTypes["Maximum"]["step"])

	require.NoError(t, eval(page, `(function(){
		const vm = `+vm+`;
		vm.editingNodeForm.payloadType = 'randomDecimal';
		return true;
	})()`, new(bool)))
	waitExpr(t, page, `(function(){
		const visible = `+visibleLabels+`;
		return visible.indexOf('Payload') === -1 && visible.indexOf('Minimum') !== -1 && visible.indexOf('Maximum') !== -1;
	})()`, "random decimal hides payload and shows range inputs")

	if errs := w.errors(); len(errs) > 0 {
		t.Fatalf("console errors on editor: %v", errs)
	}
}

func indexOfString(values []string, wanted string) int {
	for i, value := range values {
		if value == wanted {
			return i
		}
	}
	return -1
}
