package natsresources

import (
	"testing"

	"github.com/chattocorp/chatto/cli/internal/testutil/inventorydoc"
)

// TestInventoryResources checks that the resource inventory lists every
// current and legacy resource, with the kind and backup policy of each current
// resource.
func TestInventoryResources(t *testing.T) {
	kinds := map[Kind]string{KindStream: ": stream,", KindKeyValue: ": KV,", KindObjectStore: ": Object Store,"}
	policies := map[BackupPolicy]string{BackupInclude: ", included.", BackupSkip: ", skipped.", BackupSkipUnlessKeys: ", skipped unless"}

	var currentItems []inventorydoc.Item
	for _, resource := range current {
		kind, knownKind := kinds[resource.Kind]
		policy, knownPolicy := policies[resource.Backup]
		if !knownKind || !knownPolicy {
			t.Fatalf("resource %s has a kind or backup policy that this test does not know", resource.Name)
		}
		currentItems = append(currentItems, inventorydoc.Item{
			Key:   resource.Name,
			Facts: []string{kind, policy},
		})
	}
	inventorydoc.Check(t, inventorydoc.List{File: "nats-resources.md", Name: "current-resources"}, currentItems)

	var legacyItems []inventorydoc.Item
	for _, resource := range legacy {
		legacyItems = append(legacyItems, inventorydoc.Item{Key: resource.Name})
	}
	inventorydoc.Check(t, inventorydoc.List{File: "nats-resources.md", Name: "legacy-resources"}, legacyItems)
}
