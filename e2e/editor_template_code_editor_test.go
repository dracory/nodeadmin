//go:build e2e

package e2e

import (
	"fmt"
	"strings"
	"testing"
	"time"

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
	propsModalSettled := `(function(){ const m = document.getElementById('nodePropsModal'); const inst = m && bootstrap.Modal.getInstance(m); return m && m.classList.contains('show') && inst && !inst._isTransitioning; })()`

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

	multiline := "\nfirst {{payload}}\n  second line  \nunicode: café\n" +
		strings.Repeat("repeat {{payload}} café\n", 200)
	require.NoError(t, eval(page, `(function(){
		const vm = `+vm+`;
		try {
			vm.expandedCodeEditor.setValue(`+js(multiline)+`);
			vm.expandedCodeModeValue = 'yaml';
			vm.updateExpandedCodeEditorMode();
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

	// Cancelling a second expanded edit must discard both text and the
	// temporary highlighting choice made inside that dialog.
	waitExpr(t, page,
		`(function(){ return !document.getElementById('expandedCodeModal').classList.contains('show'); })()`,
		"expanded code editor to close")
	require.NoError(t, eval(page, `(function(){
		const vm = `+vm+`;
		const field = vm.editingNodeSchemaFields.find(f => f.key === 'template');
		vm.openExpandedCodeEditor(field);
		return '';
	})()`, &failure))
	require.Empty(t, failure)
	waitExpr(t, page,
		`(function(){ const vm = `+vm+`;
			return !!vm.expandedCodeField && document.getElementById('expandedCodeModal').classList.contains('show'); })()`,
		"expanded code editor to reopen")
	time.Sleep(400 * time.Millisecond)
	require.NoError(t, eval(page, `(function(){
		const vm = `+vm+`;
		try {
			vm.expandedCodeEditor.setValue('discard me');
			vm.expandedCodeModeValue = 'sql';
			vm.updateExpandedCodeEditorMode();
			vm.cancelExpandedCodeEditor();
		} catch (e) { return 'expanded cancel failed: ' + (e && e.stack || e); }
		return '';
	})()`, &failure))
	require.Empty(t, failure)
	waitExpr(t, page,
		`(function(){ return !document.getElementById('expandedCodeModal').classList.contains('show'); })()`,
		"cancelled expanded code editor to close")
	require.True(t, evalBool(t, page, `(function(){
		const vm = `+vm+`;
		return vm.editingNodeForm.template === `+js(multiline)+` &&
			vm.editingNodeForm.editorFormat === 'yaml' &&
			vm.codeEditorInst.template.getValue() === `+js(multiline)+` &&
			vm.codeEditorInst.template.getOption('mode') === 'yaml';
	})()`), "cancel must discard expanded text and highlighting edits")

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
	waitExpr(t, page,
		`(function(){ const m = document.getElementById('nodePropsModal'); return m && !m.classList.contains('show') && getComputedStyle(m).display === 'none' && !document.querySelector('.modal-backdrop'); })()`,
		"properties modal to close")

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
	waitExpr(t, page, propsModalSettled, "reopened properties modal to finish opening")
	require.NoError(t, eval(page, `(function(){
		bootstrap.Modal.getOrCreateInstance(document.getElementById('nodePropsModal')).hide();
		return '';
	})()`, &failure))
	require.Empty(t, failure)
	waitExpr(t, page,
		`(function(){ const m = document.getElementById('nodePropsModal'); return m && !m.classList.contains('show') && getComputedStyle(m).display === 'none' && !document.querySelector('.modal-backdrop'); })()`,
		"reopened properties modal to close")

	// With the bundle unavailable the bound textarea fallback remains
	// editable and still round-trips through the ordinary save path.
	var fallbackID any
	require.NoError(t, eval(page, `(function(){
		const vm = `+vm+`;
		window.__savedCodeMirror = window.CodeMirror;
		window.CodeMirror = undefined;
		const n = vm.addNode('template', 'template-fallback', 220, 220);
		try { vm.openNodeProperties(n); } catch (e) { return 'fallback open: '+e.stack; }
		return n;
	})()`, &fallbackID))
	waitExpr(t, page,
		`(function(){ const vm = `+vm+`;
			const ta = document.querySelector('#nodePropsModal .code-editor-fallback');
			return vm.editingNodeSchema && !vm.codeEditorInst.template && ta && ta.offsetParent !== null; })()`,
		"textarea fallback to be visible")
	waitExpr(t, page, propsModalSettled, "fallback properties modal to finish opening")
	fallbackText := "fallback first\n  fallback indented\n"
	require.NoError(t, eval(page, `(function(){
		const vm = `+vm+`;
		try {
			const ta = document.querySelector('#nodePropsModal .code-editor-fallback');
			ta.value = `+js(fallbackText)+`;
			ta.dispatchEvent(new Event('input', { bubbles: true }));
			vm.saveNodeProperties();
			window.CodeMirror = window.__savedCodeMirror;
			delete window.__savedCodeMirror;
		} catch (e) { return 'fallback save failed: ' + (e && e.stack || e); }
		return '';
	})()`, &failure))
	require.Empty(t, failure)
	require.True(t, evalBool(t, page, `(function(){
		const vm = `+vm+`;
		return vm.editor.getNodeFromId(`+js(fmt.Sprint(fallbackID))+`).data.template === `+js(fallbackText)+`;
	})()`), "textarea fallback must round-trip template text into node.data")
	waitExpr(t, page,
		`(function(){ const m = document.getElementById('nodePropsModal'); return m && !m.classList.contains('show') && getComputedStyle(m).display === 'none' && !document.querySelector('.modal-backdrop'); })()`,
		"fallback properties modal to close")

	// Imported Node-RED template nodes carry their highlighting choice in
	// format; without an editorFormat value the editor adopts it once
	// without giving that interop key any new runtime meaning. This node
	// also starts with an empty template, which must remain saveable so the
	// runtime message-template override stays reachable.
	var importedID any
	require.NoError(t, eval(page, `(function(){
		const vm = `+vm+`;
		const n = vm.addNode('template', 'template-imported', 300, 300, { format: 'html' });
		try { vm.openNodeProperties(n); } catch (e) { return 'imported open: '+e.stack; }
		return n;
	})()`, &importedID))
	waitExpr(t, page,
		`(function(){ const vm = `+vm+`; return vm.editingNodeForm.editorFormat === 'html' && !!vm.codeEditorInst.template; })()`,
		"imported Node-RED highlighting preference to be adopted")
	waitExpr(t, page, propsModalSettled, "imported properties modal to finish opening")
	require.NoError(t, eval(page, `(function(){
		const vm = `+vm+`;
		try { vm.saveNodeProperties(); } catch (e) { return 'imported save failed: ' + (e && e.stack || e); }
		return '';
	})()`, &failure))
	require.Empty(t, failure)
	require.True(t, evalBool(t, page, `(function(){
		const vm = `+vm+`;
		const data = vm.editor.getNodeFromId(`+js(fmt.Sprint(importedID))+`).data;
		return data.template === '' && data.editorFormat === 'html';
	})()`), "empty template and adopted highlighting preference must save")
	waitExpr(t, page,
		`(function(){ const m = document.getElementById('nodePropsModal'); return m && !m.classList.contains('show') && getComputedStyle(m).display === 'none' && !document.querySelector('.modal-backdrop'); })()`,
		"imported properties modal to close")

	// Legacy pre-mustache nodes carry format=json/text without explicit
	// syntax/output. Opening and saving must migrate those effective
	// semantics explicitly instead of materializing the mustache/str
	// defaults and changing execution.
	saveLegacy := func(format, wantOutput string) {
		var legacyID any
		require.NoError(t, eval(page, `(function(){
			const vm = `+vm+`;
			const n = vm.addNode('template', 'template-legacy-'+`+js(format)+`, 380, 380, {
				format: `+js(format)+`,
				template: '{"echo":"{{.name}}"}'
			});
			try { vm.openNodeProperties(n); } catch (e) { return 'legacy open: '+e.stack; }
			return n;
		})()`, &legacyID))
		waitExpr(t, page,
			`(function(){ const vm = `+vm+`;
				return vm.editingNodeSchema && vm.editingNodeForm.syntax === 'gotemplate' &&
					vm.editingNodeForm.output === `+js(wantOutput)+`; })()`,
			"legacy "+format+" effective syntax/output to be adopted")
		waitExpr(t, page, propsModalSettled, "legacy "+format+" properties modal to finish opening")
		require.NoError(t, eval(page, `(function(){
			const vm = `+vm+`;
			try { vm.saveNodeProperties(); } catch (e) { return 'legacy save failed: ' + (e && e.stack || e); }
			return '';
		})()`, &failure))
		require.Empty(t, failure)
		require.True(t, evalBool(t, page, `(function(){
			const vm = `+vm+`;
			const data = vm.editor.getNodeFromId(`+js(fmt.Sprint(legacyID))+`).data;
			return data.format === `+js(format)+` && data.syntax === 'gotemplate' &&
				data.output === `+js(wantOutput)+` && data.template === '{"echo":"{{.name}}"}';
		})()`), "legacy "+format+" save must preserve effective runtime semantics")
		waitExpr(t, page,
			`(function(){ const m = document.getElementById('nodePropsModal'); return m && !m.classList.contains('show') && getComputedStyle(m).display === 'none' && !document.querySelector('.modal-backdrop'); })()`,
			"legacy "+format+" properties modal to close")
	}
	saveLegacy("json", "json")
	saveLegacy("text", "str")

	if errs := w.errors(); len(errs) > 0 {
		t.Fatalf("console errors on editor: %v", errs)
	}
}
