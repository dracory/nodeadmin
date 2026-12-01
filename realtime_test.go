package nodeadmin

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/dracory/nodestore"
)

type fakeLocationSource struct {
	mu        sync.Mutex
	locations []nodestore.RunLocationView
	reads     int
}

func (f *fakeLocationSource) RunLocations(ctx context.Context, workflowID string) ([]nodestore.RunLocationView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads++
	return append([]nodestore.RunLocationView(nil), f.locations...), nil
}

func (f *fakeLocationSource) set(locations ...nodestore.RunLocationView) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.locations = locations
}

func (f *fakeLocationSource) readCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.reads
}

type fakePublisher struct {
	mu     sync.Mutex
	frames []interface{}
}

func (f *fakePublisher) PublishTopic(workflowID, topic string, data interface{}) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if topic != runLocationsTopic {
		return
	}
	f.frames = append(f.frames, data)
}

func (f *fakePublisher) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.frames)
}

// TestBadgeSnapshotAggregation proves counts/states aggregate per node
// from mixed location rows.
func TestBadgeSnapshotAggregation(t *testing.T) {
	source := &fakeLocationSource{}
	source.set(
		nodestore.RunLocationView{NodeID: "a", State: "queued"},
		nodestore.RunLocationView{NodeID: "a", State: "held"},
		nodestore.RunLocationView{NodeID: "a", State: "held"},
		nodestore.RunLocationView{NodeID: "b", State: "timer"},
	)
	pub := &fakePublisher{}
	bridge := newRealtimeBridge(source, pub)

	payload, ok := bridge.snapshotter()("wf", runLocationsTopic)
	if !ok {
		t.Fatalf("snapshotter rejected the run-locations topic")
	}
	snap := payload.(badgeSnapshot)
	if snap.Counts["a"].Total != 3 || snap.Counts["a"].States["held"] != 2 || snap.Counts["a"].States["queued"] != 1 {
		t.Fatalf("node a counts=%+v", snap.Counts["a"])
	}
	if snap.Counts["b"].Total != 1 || snap.Counts["b"].States["timer"] != 1 {
		t.Fatalf("node b counts=%+v", snap.Counts["b"])
	}
	if _, rejected := bridge.snapshotter()("wf", "bogus-topic"); rejected {
		t.Fatalf("unknown topics must be rejected")
	}
}

// TestRealtimeBridgeCoalescesBursts proves a burst of invalidations
// inside one window produces a single latest-count frame, not one
// frame per mutation — the transport backpressure contract.
func TestRealtimeBridgeCoalescesBursts(t *testing.T) {
	source := &fakeLocationSource{}
	source.set(nodestore.RunLocationView{NodeID: "a", State: "queued"})
	pub := &fakePublisher{}
	bridge := newRealtimeBridge(source, pub)

	for i := 0; i < 50; i++ {
		bridge.invalidate("wf")
	}
	time.Sleep(realtimeCoalesceWindow + 150*time.Millisecond)
	if got := pub.count(); got != 1 {
		t.Fatalf("burst of 50 invalidations produced %d frames, want 1", got)
	}

	// After the window closes, a new invalidation produces a fresh frame
	// carrying the latest counts.
	source.set(nodestore.RunLocationView{NodeID: "a", State: "queued"}, nodestore.RunLocationView{NodeID: "a", State: "queued"})
	bridge.invalidate("wf")
	time.Sleep(realtimeCoalesceWindow + 150*time.Millisecond)
	if got := pub.count(); got != 2 {
		t.Fatalf("post-window invalidation frames=%d, want 2", got)
	}
	last := pub.frames[len(pub.frames)-1].(badgeSnapshot)
	if last.Counts["a"].Total != 2 {
		t.Fatalf("latest frame counts=%+v, want total 2", last.Counts["a"])
	}
}

// TestRealtimeBridgeFreshness proves a connected subscriber observes an
// update within the 2-second freshness budget after a mutation.
func TestRealtimeBridgeFreshness(t *testing.T) {
	source := &fakeLocationSource{}
	source.set(nodestore.RunLocationView{NodeID: "a", State: "queued"})
	pub := &fakePublisher{}
	bridge := newRealtimeBridge(source, pub)

	start := time.Now()
	bridge.invalidate("wf")
	deadline := time.Now().Add(2 * time.Second)
	for pub.count() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if pub.count() == 0 {
		t.Fatalf("no frame within freshness budget")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("frame took %v, beyond 2s freshness budget", elapsed)
	}
}
