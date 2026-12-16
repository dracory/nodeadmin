//go:build e2e

package e2e

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestEditorInteractionMode guards the per-user canvas interaction
// preference: the editor exposes the Node-RED select mode by default,
// the toolbar toggle flips it live (the editor property follows) and
// the choice persists in localStorage across reloads. The underlying
// drag/wheel behaviors are covered by floweditor's own suite — this
// tests the wiring: default, live flip, persistence.
func TestEditorInteractionMode(t *testing.T) {
	srv := newTestServer(t, t.TempDir()+"/e2e-interactionmode.db")
	defer srv.close()
	browser := newBrowser(t)

	created := apiPost(t, srv.srv.URL, "/api/workflow-create", map[string]any{
		"name":  "E2E Interaction Mode",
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

	// fresh browser profile: the Node-RED select mode is the default
	var mode string
	require.NoError(t, eval(page, `(function(){ const vm = `+vm+`; return vm.interactionMode; })()`, &mode))
	require.Equal(t, "select", mode, "select mode is the default interaction model")

	// the toolbar toggle flips the editor live and persists the choice
	require.NoError(t, eval(page, `(function(){ const vm = `+vm+`; vm.toggleInteractionMode(); return true; })()`, new(bool)))
	var flipped map[string]any
	require.NoError(t, eval(page, `(function(){ const vm = `+vm+`; return {
		mode: vm.interactionMode,
		editor: vm.editor ? vm.editor.interaction_mode : null,
		stored: localStorage.getItem('nodeadmin.interactionMode'),
	}; })()`, &flipped))
	require.Equal(t, "pan", flipped["mode"], "toggle flips select -> pan")
	require.Equal(t, "pan", flipped["editor"], "the editor property flips live, no re-init")
	require.Equal(t, "pan", flipped["stored"], "the choice persists in localStorage")

	// persistence: a fresh page load in the same browser profile keeps pan
	page2, _ := mustPage(t, browser, srv.browserURL("/?controller=editor&workflow="+id))
	waitVueApp(t, page2)
	waitExpr(t, page2,
		`(function(){ const vm = `+vm+`; return !!(vm.selectedWorkflow && String(vm.selectedWorkflow.id) === `+js(id)+`); })()`,
		"workflow reloaded")
	require.NoError(t, eval(page2, `(function(){ const vm = `+vm+`; return vm.interactionMode; })()`, &mode))
	require.Equal(t, "pan", mode, "the preference survives reload")
}
