package core

import (
	"testing"

	"github.com/chattocorp/chatto/cli/internal/natsresources"
	"github.com/chattocorp/chatto/cli/internal/notificationstream"
	"github.com/chattocorp/chatto/cli/internal/testutil/inventorydoc"
)

// TestInventoryDurableConsumers checks that the resource inventory lists
// every durable consumer of durableWorkerDiagnosticSpecs under its stream.
// The JOBS consumers have their own list; see TestInventoryJobConsumers.
func TestInventoryDurableConsumers(t *testing.T) {
	lists := map[string]string{
		natsresources.EVT:             "durable-consumers-evt",
		notificationstream.StreamName: "durable-consumers-notifications",
	}
	items := make(map[string][]inventorydoc.Item)
	for _, spec := range durableWorkerDiagnosticSpecs(true) {
		if spec.streamName == natsresources.Jobs {
			continue
		}
		if _, listed := lists[spec.streamName]; !listed {
			t.Fatalf("durable consumer %q reads stream %q, which has no list in the resource inventory", spec.consumerName, spec.streamName)
		}
		items[spec.streamName] = append(items[spec.streamName], inventorydoc.Item{Key: spec.consumerName})
	}
	for stream, name := range lists {
		inventorydoc.Check(t, inventorydoc.List{File: "nats-resources.md", Name: name}, items[stream])
	}
}

// TestInventoryJobConsumers checks that the resource inventory lists every
// job type with its durable JOBS consumer.
func TestInventoryJobConsumers(t *testing.T) {
	var items []inventorydoc.Item
	for _, kind := range jobTypes() {
		items = append(items, inventorydoc.Item{
			Key:   kind,
			Facts: []string{"`" + JobsConsumerName(kind) + "`"},
		})
	}
	inventorydoc.Check(t, inventorydoc.List{File: "nats-resources.md", Name: "job-consumers"}, items)
}
