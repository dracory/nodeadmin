//go:build e2e

package e2e

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/fetch"
	"github.com/chromedp/chromedp"
	"github.com/stretchr/testify/require"
)

// serveLocalDrawflow intercepts the CDN drawflow.min.js fetch and
// fulfills it from the sibling floweditor checkout's dist bundle when
// one is present, so a fork-change under development is exercised
// before its tag is published. Without the checkout the test runs
// against whichever bundle the page's jsDelivr pin serves.
// The interception is disabled when the test finishes.
func serveLocalDrawflow(t *testing.T, b *browser) {
	t.Helper()
	dist := filepath.Join("..", "..", "floweditor", "dist", "drawflow.min.js")
	body, err := os.ReadFile(dist)
	if err != nil {
		t.Logf("local floweditor dist unavailable (%v) — testing the pinned CDN bundle", err)
		return
	}
	b64 := base64.StdEncoding.EncodeToString(body)

	chromedp.ListenTarget(b.tabCtx, func(ev any) {
		paused, ok := ev.(*fetch.EventRequestPaused)
		if !ok {
			return
		}
		go func() {
			c := chromedp.FromContext(b.tabCtx)
			cctx := cdp.WithExecutor(b.tabCtx, c.Target)
			var err error
			if strings.Contains(paused.Request.URL, "drawflow.min.js") {
				err = fetch.FulfillRequest(paused.RequestID, 200).
					WithResponseHeaders([]*fetch.HeaderEntry{
						{Name: "Content-Type", Value: "text/javascript"},
					}).
					WithBody(b64).
					Do(cctx)
			} else {
				err = fetch.ContinueRequest(paused.RequestID).Do(cctx)
			}
			if err != nil {
				t.Logf("fetch interception for %s: %v", paused.Request.URL, err)
			}
		}()
	})

	enCtx, enCancel := context.WithTimeout(b.tabCtx, 30*time.Second)
	defer enCancel()
	require.NoError(t, chromedp.Run(enCtx, fetch.Enable().WithPatterns(
		[]*fetch.RequestPattern{{URLPattern: "*drawflow.min.js*"}})))
	t.Cleanup(func() {
		disCtx, disCancel := context.WithTimeout(b.tabCtx, 30*time.Second)
		defer disCancel()
		_ = chromedp.Run(disCtx, fetch.Disable())
	})
}

// vm is the Vue root proxy of the mounted editor app.
const editorVM = `document.getElementById('app').__vue_app__._instance.proxy`

// waitDrawflowNodes polls until n .drawflow-node elements exist.
func waitDrawflowNodes(t *testing.T, ctx context.Context, n int) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		var got int
		if err := eval(ctx, `document.querySelectorAll('.drawflow-node').length`, &got); err == nil && got == n {
			return
		}
		time.Sleep(250 * time.Millisecond)
	}
	var got int
	_ = eval(ctx, `document.querySelectorAll('.drawflow-node').length`, &got)
	t.Fatalf("expected %d .drawflow-node elements, saw %d", n, got)
}

// TestEditorNodePrefixIds renders a workflow whose backend node ids
// start with the literal 'node-' prefix. floweditor's nodeKey used to
// strip the prefix from every id, so a getNodeFromId('node-a') inside
// the nodeCreated dispatch missed the model and threw — aborting the
// render loop after the first node.
func TestEditorNodePrefixIds(t *testing.T) {
	srv := newTestServer(t, t.TempDir()+"/e2e-node-prefix.db")
	defer srv.close()
	browser := newBrowser(t)
	serveLocalDrawflow(t, browser)

	id := createWorkflow(t, srv.localURL(), "E2E Node Prefix", []map[string]any{
		{
			"id":       "node-a",
			"type":     "log",
			"position": map[string]any{"x": 100, "y": 100},
			"data":     map[string]any{},
		},
		{
			"id":       "node-b",
			"type":     "debug",
			"position": map[string]any{"x": 400, "y": 100},
			"data":     map[string]any{},
		},
	}, []map[string]any{
		{"source": "node-a", "target": "node-b"},
	})

	page, _ := mustPage(t, browser, srv.browserURL("/?controller=editor&workflow="+id))
	waitVueApp(t, page)

	// Both nodes render — before the fix the second addNode never ran.
	waitDrawflowNodes(t, page, 2)
	require.Equal(t, 2, elementsLen(t, page, ".drawflow-node"))
	require.Equal(t, 1, elementsLen(t, page, ".connection"),
		"node-a → node-b edge should render exactly one connection")
}

// TestEditorDispatchHandlerIsolation proves a throwing app handler
// registered for nodeCreated cannot abort the render loop: every app
// listener goes through editorOn, which isolates the fault so the
// dispatch (and the addNode call site mid-renderFlow) survives.
func TestEditorDispatchHandlerIsolation(t *testing.T) {
	srv := newTestServer(t, t.TempDir()+"/e2e-dispatch-isolation.db")
	defer srv.close()
	browser := newBrowser(t)
	serveLocalDrawflow(t, browser)

	id := createWorkflow(t, srv.localURL(), "E2E Handler Isolation", []map[string]any{
		debugNode("iso-1"),
		func() map[string]any {
			n := debugNode("iso-2")
			n["position"] = map[string]any{"x": 400, "y": 100}
			return n
		}(),
	}, nil)

	page, _ := mustPage(t, browser, srv.browserURL("/?controller=editor&workflow="+id))
	waitVueApp(t, page)
	waitDrawflowNodes(t, page, 2)

	// Make the label-refresh handler throw, then re-render the same
	// workflow: without isolation the first addNode's dispatch would
	// propagate the throw and the second node would never be created.
	// renderFlow's trailing refreshAllOutputLabels calls the same
	// (throwing) method outside dispatch — that throw is expected and
	// is not what this test asserts on.
	require.NoError(t, eval(page, `(function(){
		const vm = `+editorVM+`;
		vm.refreshOutputLabels = () => { throw new Error('e2e injected handler fault'); };
		try { vm.renderFlow(vm.selectedWorkflow); } catch (e) { window.e2eRenderErr = e.message; }
		return true;
	})()`, new(bool)))

	waitDrawflowNodes(t, page, 2)
	require.Equal(t, 2, elementsLen(t, page, ".drawflow-node"),
		"a throwing nodeCreated handler must not abort subsequent node rendering")
}
