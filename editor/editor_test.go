package editor

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dracory/entitystore"
	_ "modernc.org/sqlite"

	"github.com/dracory/nodeadmin/shared"
	"github.com/dracory/nodestore"
)

// newTestStore builds an in-memory nodestore.
func newTestStore(t *testing.T) nodestore.StoreInterface {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	entityStore, err := entitystore.NewStore(entitystore.NewStoreOptions{
		DB:                 db,
		EntityTableName:    "entity",
		AttributeTableName: "attribute",
		AutomigrateEnabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	store, err := nodestore.NewStore(nodestore.NewStoreOptions{EntityStore: entityStore})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return store
}

// TestEditorPageChrome guards the composition invariants the editor
// relies on: the server-rendered navbar sits ABOVE #app (Vue
// re-renders #app on mount, so the navbar inside it would lose the
// listeners bootlegance wires up), the retired app-navigation
// component and its script are gone, and editor_app.js is served via
// the ?action=appjs rewrite.
func TestEditorPageChrome(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/?controller=editor", nil)
	rec := httptest.NewRecorder()
	Editor(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	page := rec.Body.String()

	navIdx := strings.Index(page, "<nav ")
	appIdx := strings.Index(page, `<div id="app">`)
	if navIdx < 0 || appIdx < 0 {
		t.Fatalf("navbar or #app missing: nav=%d app=%d", navIdx, appIdx)
	}
	if navIdx > appIdx {
		t.Fatalf("navbar must sit above #app (nav=%d app=%d) — Vue drops it on mount otherwise", navIdx, appIdx)
	}
	if strings.Contains(page, "<navbar") {
		t.Fatal("emitted <navbar> — must be a real <nav>")
	}
	if strings.Contains(page, "app-navigation") {
		t.Fatal("retired app-navigation component left in page")
	}
	if strings.Contains(page, "/js/components/navigation.js") {
		t.Fatal("retired navigation.js script left in page")
	}
	if !strings.Contains(page, `src="?controller=editor&action=appjs"`) {
		t.Fatal("editor_app.js script URL not rewritten")
	}
	if !strings.Contains(page, "na-quicknav") {
		t.Fatal("section quick nav missing")
	}
}

// TestEditorChromeDisabled proves chrome=false emits the standalone
// page bare — no nodeadmin <nav>, no section pills — for hosts that
// own the outer chrome (Options.DisableChrome).
func TestEditorChromeDisabled(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/?controller=editor", nil)
	rec := httptest.NewRecorder()
	New(nil, false).Editor(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	page := rec.Body.String()

	if strings.Contains(page, "<nav ") {
		t.Fatal("chrome=false must not inject nodeadmin <nav>")
	}
	if strings.Contains(page, "na-quicknav") {
		t.Fatal("chrome=false must not inject the section quick nav")
	}
	if strings.Contains(page, "app-navigation") {
		t.Fatal("retired app-navigation component left in page")
	}
	if !strings.Contains(page, `<div id="app">`) {
		t.Fatal("#app missing — editor page broken")
	}
	if !strings.Contains(page, `src="?controller=editor&action=appjs"`) {
		t.Fatal("editor_app.js script URL not rewritten")
	}
}

// TestEditorBadgesWithStore proves the injected chrome renders
// store-backed count badges (previously the editor passed a nil
// store, so Workflows/Messages never showed counts).
func TestEditorBadgesWithStore(t *testing.T) {
	store := newTestStore(t)
	if err := store.WorkflowCreate(context.Background(), nodestore.NewWorkflow("flow-a")); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodGet, "/?controller=editor", nil)
	rec := httptest.NewRecorder()
	New(store, true).Editor(rec, req)

	page := rec.Body.String()
	if !strings.Contains(page, "badge text-bg-secondary") {
		t.Fatal("store-backed count badges missing from editor chrome")
	}
}

// TestEditorAppJS proves the app script is served as JavaScript with
// its /api/ fetches rewritten onto the nodeadmin API mount.
func TestEditorAppJS(t *testing.T) {
	for _, tc := range []struct {
		name        string
		ctxURL      string
		wantAPIBase string
	}{
		{"default mount", "", "/nodes/api/"},
		{"custom mount", "/admin/nodes/", "/admin/nodes/api/"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/?controller=editor&action=appjs", nil)
			if tc.ctxURL != "" {
				req = req.WithContext(context.WithValue(req.Context(), shared.KeyNodeAdminURL, tc.ctxURL))
			}
			rec := httptest.NewRecorder()
			Editor(rec, req)

			if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/javascript") {
				t.Fatalf("content-type = %q", ct)
			}
			js := rec.Body.String()
			if !strings.Contains(js, "'"+tc.wantAPIBase) && !strings.Contains(js, `"`+tc.wantAPIBase) {
				t.Fatalf("api base %q not rewritten in script", tc.wantAPIBase)
			}
		})
	}
}

// TestEditorCodeEditorAssetsIncludeTemplateModes proves the vendored
// offline bundle carries every language mode the template highlighting
// selector exposes; browser behavior is covered by e2e.
func TestEditorCodeEditorAssetsIncludeTemplateModes(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/?controller=editor&action=codeeditorjs", nil)
	rec := httptest.NewRecorder()
	Editor(rec, req)

	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/javascript") {
		t.Fatalf("content-type = %q", ct)
	}
	js := rec.Body.String()
	for _, addon := range []string{"defineSimpleMode", "multiplexingMode"} {
		if !strings.Contains(js, addon) {
			t.Fatalf("code editor bundle missing %s support", addon)
		}
	}
	for _, mode := range []string{"clike", "xml", "css", "htmlmixed", "handlebars", "markdown", "python", "sql", "yaml", "php"} {
		if !strings.Contains(js, `defineMode("`+mode+`"`) {
			t.Fatalf("code editor bundle missing mode %q", mode)
		}
	}
}

// TestEditorPageIncludesExpandedCodeEditor guards the expanded editor
// surface markup required by the template node's Node-RED-style editor.
func TestEditorPageIncludesExpandedCodeEditor(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/?controller=editor", nil)
	rec := httptest.NewRecorder()
	Editor(rec, req)

	page := rec.Body.String()
	for _, needle := range []string{"expandedCodeModal", "expanded-code-editor-host", "expanded-code-done"} {
		if !strings.Contains(page, needle) {
			t.Fatalf("editor page missing %q", needle)
		}
	}
}

// TestEditorComponentPortParity guards the Node-RED subflow-port parity
// contract: componentIn/componentOut markers edit only a label (never a
// raw JSON fallback, Disabled flag or per-node info), render as compact
// grey ports, and inputLabels/outputLabels round-trip through
// serializeComponentDefs/populateComponentDefFlow.
func TestEditorComponentPortParity(t *testing.T) {
	pageRec := httptest.NewRecorder()
	Editor(pageRec, httptest.NewRequest(http.MethodGet, "/?controller=editor", nil))
	page := pageRec.Body.String()
	for _, needle := range []string{
		"editingIsComponentPort",
		"nodePortLabelInput",
		"v-model=\"editingNodePortLabel\"",
		// JSON fallback and info panel are excluded for port markers
		`v-else-if="!editingIsComponentPort"`,
		// card/port rendering lives in floweditor's nodecard bundle
		"drawflow-nodecard.min.js",
	} {
		if !strings.Contains(page, needle) {
			t.Fatalf("editor page missing port parity markup %q", needle)
		}
	}

	jsRec := httptest.NewRecorder()
	Editor(jsRec, httptest.NewRequest(http.MethodGet, "/?controller=editor&action=appjs", nil))
	js := jsRec.Body.String()
	for _, needle := range []string{
		"editingNodePortLabel",
		"portLabel",
		"inputLabels",
		"outputLabels",
		"portLabelAt",
		"componentDefExtras",
		"DrawflowNodeCard.portHTML",
	} {
		if !strings.Contains(js, needle) {
			t.Fatalf("editor app script missing port parity logic %q", needle)
		}
	}
}

// TestEditorNodeAppearance guards the Node-RED Appearance-tab parity
// contract: the node properties modal carries Properties/Appearance
// tabs, label visibility (node.data.l) and a custom icon picker
// (node.data.icon) using Node-RED-compatible keys, and the canvas
// renders header icons plus label-hidden compact nodes.
func TestEditorNodeAppearance(t *testing.T) {
	pageRec := httptest.NewRecorder()
	Editor(pageRec, httptest.NewRequest(http.MethodGet, "/?controller=editor", nil))
	page := pageRec.Body.String()
	for _, needle := range []string{
		"appearance-tab-link",
		"nodeShowLabelCheck",
		"icon-picker-grid",
		"filteredIconChoices",
		// label/icon card styles live in floweditor's nodecard bundle
		"drawflow-nodecard.min.js",
	} {
		if !strings.Contains(page, needle) {
			t.Fatalf("editor page missing appearance markup %q", needle)
		}
	}

	jsRec := httptest.NewRecorder()
	Editor(jsRec, httptest.NewRequest(http.MethodGet, "/?controller=editor&action=appjs", nil))
	js := jsRec.Body.String()
	for _, needle := range []string{
		"editingNodeShowLabel",
		"editingNodeIcon",
		"normalizeIconName",
		"ICON_CHOICES",
		"data.l = false",
		"DrawflowNodeCard.refreshCard",
		"nodeCardHtml",
	} {
		if !strings.Contains(js, needle) {
			t.Fatalf("editor app script missing appearance logic %q", needle)
		}
	}
}

// TestEditorNodeCardDeclutter guards the Node-RED card-content parity
// contract: cards carry icon + label only — no type text, no internal
// bookkeeping keys (childFlow ids, port metadata, appearance flags) in
// the summary line.
func TestEditorNodeCardDeclutter(t *testing.T) {
	jsRec := httptest.NewRecorder()
	Editor(jsRec, httptest.NewRequest(http.MethodGet, "/?controller=editor&action=appjs", nil))
	js := jsRec.Body.String()
	if strings.Contains(js, "Type: ${") {
		t.Fatalf("node card still renders the type row")
	}
	// Cards are icon + label only: the config summary line was removed
	// per owner directive, so no summary builder may exist at all.
	if strings.Contains(js, "nodeSummary") {
		t.Fatalf("node card summary logic is back — cards must stay icon + label only")
	}
	if !strings.Contains(js, "DrawflowNodeCard.cardHTML") {
		t.Fatalf("editor app script missing card rendering delegation")
	}
}

// TestEditorMinimapToggle guards the owner directive that the minimap
// overlay be optional: a dropdown toggle controls visibility and the
// preference persists in localStorage.
func TestEditorMinimapToggle(t *testing.T) {
	pageRec := httptest.NewRecorder()
	Editor(pageRec, httptest.NewRequest(http.MethodGet, "/?controller=editor", nil))
	page := pageRec.Body.String()
	for _, needle := range []string{"toggleMinimap", "drawflow-minimap.min.js"} {
		if !strings.Contains(page, needle) {
			t.Fatalf("editor page missing minimap toggle markup %q", needle)
		}
	}

	jsRec := httptest.NewRecorder()
	Editor(jsRec, httptest.NewRequest(http.MethodGet, "/?controller=editor&action=appjs", nil))
	js := jsRec.Body.String()
	for _, needle := range []string{"showMinimap", "toggleMinimap", "nodeadmin.showMinimap", "new DrawflowMinimap"} {
		if !strings.Contains(js, needle) {
			t.Fatalf("editor app script missing minimap toggle logic %q", needle)
		}
	}
}

// TestEditorSnapGrid guards the Node-RED grid parity feature: the
// editor activates the floweditor snap grid (20px, Node-RED default),
// which both snaps dragged nodes and renders the dotted backdrop.
func TestEditorSnapGrid(t *testing.T) {
	jsRec := httptest.NewRecorder()
	Editor(jsRec, httptest.NewRequest(http.MethodGet, "/?controller=editor&action=appjs", nil))
	js := jsRec.Body.String()
	if !strings.Contains(js, "snap_grid = 20") {
		t.Fatalf("editor does not activate the snap grid")
	}
}

// TestEditorDebugLocateNode guards the Node-RED debug parity feature:
// clicking a node name in the debug panel jumps to the node — opening
// its child flow tab, selecting, centering and flashing it.
func TestEditorDebugLocateNode(t *testing.T) {
	pageRec := httptest.NewRecorder()
	Editor(pageRec, httptest.NewRequest(http.MethodGet, "/?controller=editor", nil))
	page := pageRec.Body.String()
	for _, needle := range []string{"locateNode(ev.node_id)", "debug-node", "node-locate-flash"} {
		if !strings.Contains(page, needle) {
			t.Fatalf("editor page missing debug locate markup %q", needle)
		}
	}

	jsRec := httptest.NewRecorder()
	Editor(jsRec, httptest.NewRequest(http.MethodGet, "/?controller=editor&action=appjs", nil))
	js := jsRec.Body.String()
	for _, needle := range []string{"locateNode(nodeId)", "openFlowItem(", "selectNode", "centerNode", "node-locate-flash"} {
		if !strings.Contains(js, needle) {
			t.Fatalf("editor app script missing debug locate logic %q", needle)
		}
	}
}

// TestEditorCommentExpansion guards the Node-RED comment parity
// feature: a comment node's canvas label is the comment text itself
// (its info field), wrapping across lines as the card expands.
func TestEditorCommentExpansion(t *testing.T) {
	pageRec := httptest.NewRecorder()
	Editor(pageRec, httptest.NewRequest(http.MethodGet, "/?controller=editor", nil))
	page := pageRec.Body.String()
	for _, needle := range []string{"flow-node.comment", "pre-wrap"} {
		if !strings.Contains(page, needle) {
			t.Fatalf("editor page missing comment expansion css %q", needle)
		}
	}

	jsRec := httptest.NewRecorder()
	Editor(jsRec, httptest.NewRequest(http.MethodGet, "/?controller=editor&action=appjs", nil))
	js := jsRec.Body.String()
	for _, needle := range []string{"nodeDisplayData", "nodeData.info"} {
		if !strings.Contains(js, needle) {
			t.Fatalf("editor app script missing comment label logic %q", needle)
		}
	}
}

// TestEditorDefaultNodeLabel guards the Node-RED parity behaviour
// where a node with an empty label falls back to its type's display
// name instead of rendering blank.
func TestEditorDefaultNodeLabel(t *testing.T) {
	jsRec := httptest.NewRecorder()
	Editor(jsRec, httptest.NewRequest(http.MethodGet, "/?controller=editor&action=appjs", nil))
	js := jsRec.Body.String()
	if !strings.Contains(js, "an empty label never renders blank") {
		t.Fatalf("editor app script missing default label fallback")
	}
}

// TestEditorTopLevelTypedInput guards the Node-RED typed-input parity
// feature at top level of the schema form: a format:"typedinput"
// schema property renders a type dropdown + value input pair, the
// sibling type key initializes from persisted data or the schema
// default, and saving persists it alongside the value.
func TestEditorTopLevelTypedInput(t *testing.T) {
	pageRec := httptest.NewRecorder()
	Editor(pageRec, httptest.NewRequest(http.MethodGet, "/?controller=editor", nil))
	page := pageRec.Body.String()
	for _, needle := range []string{
		"field.field === 'typedinput'",
		"editingNodeForm[field.typeField]",
	} {
		if !strings.Contains(page, needle) {
			t.Fatalf("editor page missing top-level typedinput markup %q", needle)
		}
	}

	jsRec := httptest.NewRecorder()
	Editor(jsRec, httptest.NewRequest(http.MethodGet, "/?controller=editor&action=appjs", nil))
	js := jsRec.Body.String()
	for _, needle := range []string{
		"typeField: prop.typeField || null",
		"form[prop.typeField]",
		"data[f.typeField]",
	} {
		if !strings.Contains(js, needle) {
			t.Fatalf("editor app script missing top-level typedinput logic %q", needle)
		}
	}
}

// TestEditorItemsRowIndexBadge guards the "→ N" port indicator on
// items rows: switch rule rows read like Node-RED's output mapping.
func TestEditorItemsRowIndexBadge(t *testing.T) {
	pageRec := httptest.NewRecorder()
	Editor(pageRec, httptest.NewRequest(http.MethodGet, "/?controller=editor", nil))
	page := pageRec.Body.String()
	if !strings.Contains(page, "field.rowIndexBadge") {
		t.Fatal("editor page missing the row index badge markup")
	}

	jsRec := httptest.NewRecorder()
	Editor(jsRec, httptest.NewRequest(http.MethodGet, "/?controller=editor&action=appjs", nil))
	js := jsRec.Body.String()
	if !strings.Contains(js, "rowIndexBadge") {
		t.Fatal("editor app script missing the row index badge field flag")
	}
}

// TestEditorSwitchElseLabels guards the Node-RED otherwise parity in
// output port labels: a rule with the "else" operator labels its own
// port "otherwise" in position rather than "rule N".
func TestEditorSwitchElseLabels(t *testing.T) {
	jsRec := httptest.NewRecorder()
	Editor(jsRec, httptest.NewRequest(http.MethodGet, "/?controller=editor&action=appjs", nil))
	js := jsRec.Body.String()
	if !strings.Contains(js, "op === 'else' ? 'otherwise'") {
		t.Fatal("editor app script missing else-position otherwise port labels")
	}
}
