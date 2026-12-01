package nodeadmin

import (
	"context"
	"sync"
	"time"

	"github.com/dracory/nodestore"
)

// realtime.go — the editor realtime bridge: durable run-location counts
// streamed to editor clients over the multiplexed dashboard websocket.
// nodeadmin owns the run-location semantics; the nodebase dashboard hub
// stays domain-neutral (opaque topics). One client-visible socket carries
// both widget state and badge counts, multiplexed by topic.

// runLocationsTopic is the editor badge topic name on the shared socket.
const runLocationsTopic = "run-locations"

// realtimeCoalesceWindow is the server-side coalescing window: bursts of
// location mutations within one window produce a single latest-count
// frame rather than one frame per hop.
const realtimeCoalesceWindow = 150 * time.Millisecond

// runLocationSource is the engine/store read seam the snapshotter needs.
type runLocationSource interface {
	RunLocations(ctx context.Context, workflowID string) ([]nodestore.RunLocationView, error)
}

// runLocationNotifier is the engine invalidation seam.
type runLocationNotifier interface {
	AddRunLocationChangeListener(fn func(workflowID string))
}

// topicPublisher is the hub publish seam (nodebase dashboard.Hub).
type topicPublisher interface {
	PublishTopic(workflowID, topic string, data interface{})
}

// badgeNodeCount is one node's badge payload: total count plus the
// per-state breakdown the tooltip renders. Counts are durable locations
// only — completed/deleted rows are already excluded by the projection.
type badgeNodeCount struct {
	Total  int            `json:"total"`
	States map[string]int `json:"states,omitempty"`
}

// badgeSnapshot is the run-locations topic payload: per-node counts for
// one workflow. The shape is stable for snapshot and update frames.
type badgeSnapshot struct {
	Workflow string                    `json:"workflow"`
	Counts   map[string]badgeNodeCount `json:"counts"`
}

// summarizeBadgeCounts aggregates the run-location projection into the
// badge payload shape.
func summarizeBadgeCounts(locations []nodestore.RunLocationView) map[string]badgeNodeCount {
	counts := map[string]badgeNodeCount{}
	for _, loc := range locations {
		nodeID := loc.NodeID
		if nodeID == "" {
			nodeID = "(unknown)"
		}
		entry := counts[nodeID]
		entry.Total++
		if loc.State != "" {
			if entry.States == nil {
				entry.States = map[string]int{}
			}
			entry.States[loc.State]++
		}
		counts[nodeID] = entry
	}
	return counts
}

// realtimeBridge fans engine invalidation notifications out to topic
// subscribers with coalescing: notifications mark the workflow dirty and
// schedule exactly one trailing flush per window, so a burst of hops
// produces one latest-count frame per window rather than one per hop.
type realtimeBridge struct {
	source    runLocationSource
	publisher topicPublisher

	mu        sync.Mutex
	scheduled map[string]bool
}

func newRealtimeBridge(source runLocationSource, publisher topicPublisher) *realtimeBridge {
	return &realtimeBridge{
		source:    source,
		publisher: publisher,
		scheduled: map[string]bool{},
	}
}

// attach wires the bridge into the engine's invalidation seam. No-op when
// the engine cannot notify (older engines): subscribers then still get
// correct snapshots on connect and resync moments.
func (b *realtimeBridge) attach(engine interface{}) {
	notifier, ok := engine.(runLocationNotifier)
	if !ok || notifier == nil {
		return
	}
	notifier.AddRunLocationChangeListener(func(workflowID string) {
		b.invalidate(workflowID)
	})
}

// invalidate marks one workflow's counts stale and schedules the
// coalesced flush.
func (b *realtimeBridge) invalidate(workflowID string) {
	b.mu.Lock()
	if b.scheduled[workflowID] {
		b.mu.Unlock()
		return
	}
	b.scheduled[workflowID] = true
	b.mu.Unlock()
	time.AfterFunc(realtimeCoalesceWindow, func() {
		b.mu.Lock()
		delete(b.scheduled, workflowID)
		b.mu.Unlock()
		b.flush(workflowID)
	})
}

// flush re-reads the projection and publishes the latest counts. The
// publish is a no-op when no session subscribes to the topic for this
// workflow, so a stream of invalidations costs little for unwatched
// workflows.
func (b *realtimeBridge) flush(workflowID string) {
	snap, err := b.snapshot(workflowID)
	if err != nil {
		return
	}
	b.publisher.PublishTopic(workflowID, runLocationsTopic, snap)
}

// snapshot reads the current projection into the topic payload shape.
func (b *realtimeBridge) snapshot(workflowID string) (badgeSnapshot, error) {
	locations, err := b.source.RunLocations(context.Background(), workflowID)
	if err != nil {
		return badgeSnapshot{}, err
	}
	return badgeSnapshot{
		Workflow: workflowID,
		Counts:   summarizeBadgeCounts(locations),
	}, nil
}

// snapshotter returns the hub topic-snapshot hook: subscribe frames for
// the run-locations topic answer with the current count snapshot. Unknown
// topics are rejected.
func (b *realtimeBridge) snapshotter() func(workflowID, topic string) (interface{}, bool) {
	return func(workflowID, topic string) (interface{}, bool) {
		if topic != runLocationsTopic {
			return nil, false
		}
		snap, err := b.snapshot(workflowID)
		if err != nil {
			// A workflow that was never deployed or has no durable
			// substrate still gets a valid empty snapshot — empty counts
			// are the truthful answer, not an error.
			snap = badgeSnapshot{Workflow: workflowID, Counts: map[string]badgeNodeCount{}}
		}
		return snap, true
	}
}
