package api

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/dracory/entitystore"
	"github.com/dracory/nodestore"
)

func seedJournalEntity(t *testing.T, entityStore entitystore.StoreInterface, entityType string, attrs map[string]string) string {
	t.Helper()
	entity, err := entityStore.EntityCreateWithTypeAndAttributes(context.Background(), entityType, attrs)
	if err != nil {
		t.Fatalf("seed %s: %v", entityType, err)
	}
	return entity.ID()
}

func seedTravellerFamily(t *testing.T, store nodestore.StoreInterface, workflowID string) (parentID, childAID, childBID string) {
	t.Helper()
	entityStore := store.GetEntityStore()
	parentID = seedJournalEntity(t, entityStore, "noderun_journal_instance", map[string]string{
		"workflow_id": workflowID, "root_id": "root", "location_node_id": "node-b", "state": "claimed",
		"payload_hash": "parent-hash", "payload_size": "12", "payload": "parent-secret",
		"created_at": "2026-01-01 00:00:00", "updated_at": "2026-01-01 00:00:02",
	})
	childAID = seedJournalEntity(t, entityStore, "noderun_journal_instance", map[string]string{
		"workflow_id": workflowID, "root_id": "root", "parent_instance_id": parentID, "location_node_id": "node-a", "state": "parked",
		"payload_hash": "child-a-hash", "payload_size": "4", "payload": "child-a-secret",
		"created_at": "2026-01-01 00:00:01", "updated_at": "2026-01-01 00:00:03",
	})
	childBID = seedJournalEntity(t, entityStore, "noderun_journal_instance", map[string]string{
		"workflow_id": workflowID, "root_id": "root", "parent_instance_id": parentID, "location_node_id": "node-c", "state": "completed",
		"payload_hash": "child-b-hash", "payload_size": "5", "payload": "child-b-secret",
		"created_at": "2026-01-01 00:00:02", "updated_at": "2026-01-01 00:00:04",
	})
	seedJournalEntity(t, entityStore, "noderun_journal_edge", map[string]string{
		"workflow_id": workflowID, "parent_instance_id": parentID, "child_instance_id": childAID,
		"edge_type": "copy", "ordinal": "0", "created_at": "2026-01-01 00:00:03",
	})
	seedJournalEntity(t, entityStore, "noderun_journal_edge", map[string]string{
		"workflow_id": workflowID, "parent_instance_id": parentID, "child_instance_id": childBID,
		"edge_type": "transform", "ordinal": "1", "created_at": "2026-01-01 00:00:04",
	})
	seedJournalEntity(t, entityStore, "noderun_journal_event", map[string]string{
		"workflow_id": workflowID, "instance_id": parentID, "root_id": "root", "event_type": "arrived",
		"to_node_id": "node-b", "payload_hash": "parent-hash", "payload_size": "12", "payload": "event-secret",
		"created_at": "2026-01-01 00:00:00",
	})
	seedJournalEntity(t, entityStore, "noderun_journal_event", map[string]string{
		"workflow_id": workflowID, "instance_id": parentID, "root_id": "root", "event_type": "departed",
		"from_node_id": "node-b", "port": "out", "payload_hash": "parent-hash", "payload_size": "12",
		"created_at": "2026-01-01 00:00:02",
	})
	return parentID, childAID, childBID
}

func TestTravellerInstancesEmpty(t *testing.T) {
	handler := New(newTestStore(t), newFakeEngine())
	env, _ := postAPI(t, handler, "/api/traveller-instances", map[string]interface{}{"workflow_id": "wf-empty"})
	data := apiData(t, env, "/api/traveller-instances")
	if got := data["count"]; got != float64(0) {
		t.Fatalf("expected empty count 0, got %v", got)
	}
	if instances, ok := data["instances"].([]interface{}); !ok || len(instances) != 0 {
		t.Fatalf("expected empty instances array, got %#v", data["instances"])
	}
}

func TestTravellerSingleInstance(t *testing.T) {
	store := newTestStore(t)
	entityStore := store.GetEntityStore()
	instanceID := seedJournalEntity(t, entityStore, "noderun_journal_instance", map[string]string{
		"workflow_id": "wf-single", "root_id": "root", "location_node_id": "node-a", "state": "parked",
		"payload_hash": "single-hash", "payload_size": "8", "payload": "single-secret",
		"created_at": "2026-01-01 00:00:00", "updated_at": "2026-01-01 00:00:01",
	})
	seedJournalEntity(t, entityStore, "noderun_journal_event", map[string]string{
		"workflow_id": "wf-single", "instance_id": instanceID, "root_id": "root", "event_type": "arrived",
		"to_node_id": "node-a", "payload_hash": "single-hash", "payload_size": "8",
		"created_at": "2026-01-01 00:00:00",
	})
	handler := New(store, newFakeEngine())

	env, _ := postAPI(t, handler, "/api/traveller-instances", map[string]interface{}{"workflow_id": "wf-single"})
	data := apiData(t, env, "/api/traveller-instances")
	instances := data["instances"].([]interface{})
	if len(instances) != 1 || instances[0].(map[string]interface{})["id"] != instanceID {
		t.Fatalf("expected one instance %s, got %#v", instanceID, instances)
	}
	env, _ = postAPI(t, handler, "/api/traveller-instance-lineage", map[string]interface{}{
		"workflow_id": "wf-single", "instance_id": instanceID,
	})
	lineage := apiData(t, env, "/api/traveller-instance-lineage")["lineage"].(map[string]interface{})
	if len(lineage["parents"].([]interface{})) != 0 || len(lineage["children"].([]interface{})) != 0 || len(lineage["edges"].([]interface{})) != 0 {
		t.Fatalf("single-instance lineage should have empty arrays, got %#v", lineage)
	}
}

func TestTravellerInspectionFanOut(t *testing.T) {
	store := newTestStore(t)
	parentID, childAID, childBID := seedTravellerFamily(t, store, "wf-1")
	handler := New(store, newFakeEngine())

	env, _ := postAPI(t, handler, "/api/traveller-instances", map[string]interface{}{"workflow_id": "wf-1"})
	data := apiData(t, env, "/api/traveller-instances")
	if got := data["count"]; got != float64(3) {
		t.Fatalf("expected 3 instances, got %v", got)
	}
	instances := data["instances"].([]interface{})
	if instances[0].(map[string]interface{})["id"] != childAID {
		t.Fatalf("instances should sort by location/state/id, first=%v", instances[0])
	}
	if instances[1].(map[string]interface{})["id"] != parentID {
		t.Fatalf("instances should sort by location/state/id, second=%v", instances[1])
	}
	if instances[2].(map[string]interface{})["id"] != childBID {
		t.Fatalf("instances should sort by location/state/id, third=%v", instances[2])
	}

	env, _ = postAPI(t, handler, "/api/traveller-instance-timeline", map[string]interface{}{
		"workflow_id": "wf-1", "instance_id": parentID,
	})
	data = apiData(t, env, "/api/traveller-instance-timeline")
	events := data["events"].([]interface{})
	if len(events) != 2 || events[0].(map[string]interface{})["event_type"] != "arrived" || events[1].(map[string]interface{})["event_type"] != "departed" {
		t.Fatalf("unexpected timeline events: %#v", events)
	}

	env, _ = postAPI(t, handler, "/api/traveller-instance-lineage", map[string]interface{}{
		"workflow_id": "wf-1", "instance_id": parentID,
	})
	data = apiData(t, env, "/api/traveller-instance-lineage")
	lineage := data["lineage"].(map[string]interface{})
	if lineage["instance"].(map[string]interface{})["id"] != parentID {
		t.Fatalf("wrong selected instance: %#v", lineage["instance"])
	}
	children := lineage["children"].([]interface{})
	edges := lineage["edges"].([]interface{})
	if len(children) != 2 || len(edges) != 2 {
		t.Fatalf("expected fan-out lineage with 2 children/edges, got %#v", lineage)
	}

	raw, _ := json.Marshal(env)
	if strings.Contains(string(raw), `"payload"`) || strings.Contains(string(raw), "secret") {
		t.Fatalf("inspection response leaked payload metadata: %s", raw)
	}
}

func TestTravellerTimelineAndLineageNotFound(t *testing.T) {
	handler := New(newTestStore(t), newFakeEngine())
	env, _ := postAPI(t, handler, "/api/traveller-instance-timeline", map[string]interface{}{
		"workflow_id": "wf-1", "instance_id": "missing",
	})
	if msg := apiError(t, env, "/api/traveller-instance-timeline"); msg != "traveller instance not found" {
		t.Fatalf("unexpected timeline error: %q", msg)
	}
	env, _ = postAPI(t, handler, "/api/traveller-instance-lineage", map[string]interface{}{
		"workflow_id": "wf-1", "instance_id": "missing",
	})
	if msg := apiError(t, env, "/api/traveller-instance-lineage"); msg != "traveller instance not found" {
		t.Fatalf("unexpected lineage error: %q", msg)
	}
}
