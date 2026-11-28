package connectapi

import (
	"strings"
	"testing"

	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/operator/v1/operatorv1connect"
	"github.com/chattocorp/chatto/cli/internal/testutil/inventorydoc"
)

// TestInventoryConnectRPCServices checks that the interface inventory lists
// every service of the public listener with its authentication policy. A
// change to a mounted service or to its policy must change the inventory too.
// Each entry must have the exact text "- `service`: `policy`", so that no
// other text can hide a service that became public by accident.
func TestInventoryConnectRPCServices(t *testing.T) {
	api := New(nil, config.ChattoConfig{}, "test")
	var items []inventorydoc.Item
	for _, handler := range api.Handlers() {
		if handler.Handler == nil {
			t.Fatalf("handler for %q is nil", handler.ServicePath)
		}
		name := strings.Trim(handler.ServicePath, "/")
		items = append(items, inventorydoc.Item{
			Key:   name,
			Exact: "- `" + name + "`: `" + string(handler.AuthPolicy) + "`",
		})
	}
	inventorydoc.Check(t, inventorydoc.List{File: "interfaces.md", Name: "connectrpc-services"}, items)
}

// TestInventoryOperatorServices checks the operator services of the interface
// inventory. The seed service exists only in builds with the bootstrap or
// test_endpoints tag, so the inventory describes it outside the checked list.
func TestInventoryOperatorServices(t *testing.T) {
	api := New(nil, config.ChattoConfig{}, "test")
	var items []inventorydoc.Item
	for _, handler := range api.OperatorHandlers() {
		name := strings.Trim(handler.ServicePath, "/")
		if name == operatorv1connect.OperatorSeedServiceName {
			continue
		}
		if handler.Handler == nil {
			t.Fatalf("handler for %q is nil", handler.ServicePath)
		}
		items = append(items, inventorydoc.Item{Key: name})
	}
	inventorydoc.Check(t, inventorydoc.List{File: "interfaces.md", Name: "operator-services"}, items)
}
