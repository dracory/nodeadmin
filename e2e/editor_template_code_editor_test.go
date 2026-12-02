//go:build e2e

package e2e

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestEditorTemplateCodeEditor covers the template node's Node-RED-style
// editor: the Template property mounts as a multiline CodeMirror, the
// highlighting selector renders inline with the editor and changes modes,
// the expanded editor returns edits, and save round-trips both content and
// the editor-only highlighting preference into node.data.
func TestEditorTemplateCodeEditor(t *testing.T) {
	srv := newTestServer(t, t.TempDir()+"/e2e-template-code-editor.db")
	defer srv.close()
	browser := newBrowser(t)

	created := apiPost(t, srv.srv.URL, "/api/workflow-create",
		map[string]any{"name": "E2E Template Code Editor", "nodes": []any{}, "edges": []any{}})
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
	require.True(t, evalBool(t, page, `typeof CodeMirror !== 'undefined'`),
		"vendored CodeMirror bundle must load")

	var nodeID any
	require.NoError(t, eval(page, `(function(){
		const vm = `+vm+`;
		const n = vm.addNode('template', 'template', 140, 140);
		try { vm.openNodeProperties(n); } catch (e) { return 'open: '+e.stack; }
		return n;
	})()`, &nodeID))

	waitExpr(t, page,
		`(function(){ const vm = `+vm+`;
			return vm.editingNodeSchema && !!vm.codeEditorInst.template; })()`,
		"template code editor to mount")

	// The highlighting selector renders inline with the code editor, not
	// as a second standalone schema row, and exposes the Node-RED list.
	require.Equal(t, 1, elementsLen(t, page, `#nodePropsModal .code-mode-select`),
		"template editor should render one inline highlighting selector")
	require.Equal(t, 11, elementsLen(t, page, `#nodePropsModal .code-mode-select option`),
		"highlighting selector must expose the full Node-RED choice list")
	require.True(t, evalBool(t, page, `(function(){
		const vm = `+vm+`;
		return vm.editingNodeForm.editorFormat === 'handlebars' &&
			!!document.querySelector('#nodePropsModal .CodeMirror-gutters');
	})()`), "mustache-compatible default and line numbers must be present")

	// Switching highlighting applies to the live editor immediately.
	var failure string
	require.NoError(t, eval(page, `(function(){
		const vm = `+vm+`;
		try {
			vm.editingNodeForm.editorFormat = 'json';
			const field = vm.editingNodeSchemaFields.find(f => f.key === 'template');
			vm.updateCodeEditorMode(field);
		} catch (e) { return 'mode switch failed: ' + (e && e.stack || e); }
		return '';
	})()`, &failure))
	require.Empty(t, failure)
	require.True(t, evalBool(t, page, `(function(){
		const vm = `+vm+`;
		const mode = vm.codeEditorInst.template.getOption('mode');
		return mode && typeof mode === 'object' && mode.name === 'javascript' && mode.json === true;
	})()`), "JSON highlighting must apply immediately")

	// Open the expanded editor, edit multiline text there, switch its
	// highlighting, and apply it back to the properties dialog.
	require.NoError(t, eval(page, `(function(){
		const vm = `+vm+`;
		const field = vm.editingNodeSchemaFields.find(f => f.key === 'template');
		vm.openExpandedCodeEditor(field);
		return '';
	})()`, &failure))
	require.Empty(t, failure)
	waitExpr(t, page,
		`(function(){ const vm = `+vm+`; return !!vm.expandedCodeEditor; })()`,
		"expanded code editor to mount")

	multiline := "first {{payload}}\n  second line\nunicode: café\n"
	require.NoError(t, eval(page, `(function(){
		const vm = `+vm+`;
		try {
			vm.expandedCodeEditor.setValue(`+js(multiline)+`);
			vm.editingNodeForm.editorFormat = 'yaml';
			vm.updateCodeEditorMode(vm.expandedCodeField);
			vm.applyExpandedCodeEditor();
		} catch (e) { return 'expanded edit failed: ' + (e && e.stack || e); }
		return '';
	})()`, &failure))
	require.Empty(t, failure)

	require.True(t, evalBool(t, page, `(function(){
		const vm = `+vm+`;
		return vm.editingNodeForm.template === `+js(multiline)+` &&
			vm.codeEditorInst.template.getValue() === `+js(multiline)+` &&
			vm.codeEditorInst.template.getOption('mode') === 'yaml';
	})()`), "expanded edits and mode must return to the inline editor")

	// Save through the real properties path — content and highlighting
	// preference land on node.data while remaining editor-only metadata.
	require.NoError(t, eval(page, `(function(){
		const vm = `+vm+`;
		try { vm.saveNodeProperties(); } catch (e) { return 'save failed: ' + (e && e.stack || e); }
		return '';
	})()`, &failure))
	require.Empty(t, failure)
	require.True(t, evalBool(t, page, `(function(){
		const vm = `+vm+`;
		const data = vm.editor.getNodeFromId(`+js(fmt.Sprint(nodeID))+`).data;
		return data.template === `+js(multiline)+` && data.editorFormat === 'yaml';
	})()`), "saveNodeProperties must round-trip template and editorFormat into node.data")

	// Reopening adopts the stored highlighting preference.
	require.NoError(t, eval(page, `(function(){
		const vm = `+vm+`;
		vm.openNodeProperties(`+js(fmt.Sprint(nodeID))+`);
		return '';
	})()`, &failure))
	require.Empty(t, failure)
	waitExpr(t, page,
		`(function(){ const vm = `+vm+`; return vm.editingNodeForm.editorFormat === 'yaml' && !!vm.codeEditorInst.template; })()`,
		"stored highlighting preference on reopen")

	if errs := w.errors(); len(errs) > 0 {
		t.Fatalf("console errors on editor: %v", errs)
	}
}
