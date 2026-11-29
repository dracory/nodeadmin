//go:build e2e

package e2e

import (
	"context"
	"strings"
	"testing"

	"github.com/dracory/entitystore"
	"github.com/stretchr/testify/require"
)

// TestEditorTravellerPanelReadOnly opens the workflow view, loads the
// traveller side panel, and verifies the browser renders current location,
// timeline, and fan-out lineage while payload text remains absent.
func TestEditorTravellerPanelReadOnly(t *testing.T) {
	srv := newTestServer(t, t.TempDir()+"/e2e-travellers.db")
	defer srv.close()

	created := apiPost(t, srv.localURL(), "/api/workflow-create", map[string]any{
		"name": "E2E Travellers",
		"nodes": []map[string]any{
			{"id": "node-a", "type": "junction", "position": map[string]any{"x": 100, "y": 100}, "data": map[string]any{}},
			{"id": "node-b", "type": "junction", "position": map[string]any{"x": 300, "y": 50}, "data": map[string]any{}},
			{"id": "node-c", "type": "junction", "position": map[string]any{"x": 300, "y": 150}, "data": map[string]any{}},
		},
	})
	workflow := created["workflow"].(map[string]any)
	workflowID := workflow["id"].(string)

	entityStore := srv.store.GetEntityStore()
	parentID := seedE2EEntity(t, entityStore, "noderun_journal_instance", map[string]string{
		"workflow_id": workflowID, "root_id": "root", "location_node_id": "node-a", "state": "claimed",
		"payload_hash": "parent-hash-123456", "payload_size": "12", "payload": "parent-secret",
		"created_at": "2026-01-01 00:00:00", "updated_at": "2026-01-01 00:00:02",
	})
	childAID := seedE2EEntity(t, entityStore, "noderun_journal_instance", map[string]string{
		"workflow_id": workflowID, "root_id": "root", "parent_instance_id": parentID,
		"location_node_id": "node-b", "state": "parked",
		"payload_hash": "child-a-hash-123456", "payload_size": "7", "payload": "child-a-secret",
		"created_at": "2026-01-01 00:00:01", "updated_at": "2026-01-01 00:00:03",
	})
	childBID := seedE2EEntity(t, entityStore, "noderun_journal_instance", map[string]string{
		"workflow_id": workflowID, "root_id": "root", "parent_instance_id": parentID,
		"location_node_id": "node-c", "state": "completed",
		"payload_hash": "child-b-hash-123456", "payload_size": "8", "payload": "child-b-secret",
		"created_at": "2026-01-01 00:00:02", "updated_at": "2026-01-01 00:00:04",
	})
	seedE2EEntity(t, entityStore, "noderun_journal_edge", map[string]string{
		"workflow_id": workflowID, "parent_instance_id": parentID, "child_instance_id": childAID,
		"edge_type": "copy", "ordinal": "0", "created_at": "2026-01-01 00:00:02",
	})
	seedE2EEntity(t, entityStore, "noderun_journal_edge", map[string]string{
		"workflow_id": workflowID, "parent_instance_id": parentID, "child_instance_id": childBID,
		"edge_type": "transform", "ordinal": "1", "created_at": "2026-01-01 00:00:03",
	})
	seedE2EEntity(t, entityStore, "noderun_journal_event", map[string]string{
		"workflow_id": workflowID, "instance_id": parentID, "root_id": "root", "event_type": "arrived",
		"to_node_id": "node-a", "payload_hash": "parent-hash-123456", "payload_size": "12",
		"payload": "event-secret", "created_at": "2026-01-01 00:00:00",
	})

	browser := newBrowser(t)
	page, watcher := mustPage(t, browser, srv.browserURL("/?controller=editor"))
	waitVueApp(t, page)
	clickText(t, page, ".flow-item.workflow-row", "E2E Travellers")
	waitElement(t, page, ".flow-tabs .flow-tab:not(.flow-tab-add)")

	click(t, page, `button[title="Inspect traveller instances"]`)
	waitElement(t, page, ".traveller-panel")
	waitElement(t, page, ".traveller-instance")
	waitElementText(t, page, ".traveller-instance", "claimed")
	require.Equal(t, 3, elementsLen(t, page, ".traveller-instance"))

	click(t, page, ".traveller-instance")
	waitElement(t, page, ".traveller-event")
	waitElementText(t, page, ".traveller-event", "arrived")
	waitElementText(t, page, ".traveller-family-col", "Children")
	waitElementText(t, page, ".traveller-family-col", "node-b")
	waitElementText(t, page, ".traveller-family-col", "node-c")
	require.Equal(t, 2, elementsLen(t, page, ".traveller-family-col + .traveller-family-col button"))
	require.Equal(t, 2, elementsLen(t, page, ".traveller-panel .mt-2 .traveller-meta"))
	waitElementText(t, page, ".traveller-panel", "copy")
	waitElementText(t, page, ".traveller-panel", "transform")
	waitElementText(t, page, ".traveller-panel", "12 B")

	var bodyText string
	require.NoError(t, eval(page, `document.body.innerText`, &bodyText))
	require.NotContains(t, bodyText, "parent-secret")
	require.NotContains(t, bodyText, "child-a-secret")
	require.NotContains(t, bodyText, "child-b-secret")
	require.NotContains(t, bodyText, "event-secret")
	require.True(t, strings.Contains(bodyText, "parent-hash-"))
	require.Empty(t, watcher.errors())
}

func seedE2EEntity(t *testing.T, entityStore entitystore.StoreInterface, entityType string, attrs map[string]string) string {
	t.Helper()
	entity, err := entityStore.EntityCreateWithTypeAndAttributes(context.Background(), entityType, attrs)
	require.NoError(t, err)
	return entity.ID()
}
