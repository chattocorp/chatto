package core

import (
	"io"
	"testing"
)

func TestContentAssetID(t *testing.T) {
	first := ContentAssetID([]byte("cat.gif"))
	if first != ContentAssetID([]byte("cat.gif")) {
		t.Fatal("equal content got different IDs")
	}
	if first == ContentAssetID([]byte("dog.gif")) {
		t.Fatal("different content got the same ID")
	}
	// Public server asset URLs accept only the shape of NewAssetID.
	if id, namespaced, ok := serverAssetRequestKey(first); !ok || namespaced || id != first {
		t.Fatalf("content ID %q is not a valid server asset ID", first)
	}
	if len(first) != len(NewAssetID()) {
		t.Fatalf("content ID %q does not have the length of NewAssetID", first)
	}
}

func TestStoreLinkPreviewImageStoresEqualContentOnce(t *testing.T) {
	for _, backend := range []string{"nats", "s3"} {
		t.Run(backend, func(t *testing.T) {
			var core *ChattoCore
			if backend == "s3" {
				core, _, _ = setupTestCoreWithS3(t)
			} else {
				core, _ = setupTestCore(t)
			}
			ctx := testContext(t)
			data := []byte("GIF89a-same-bytes")

			first, err := core.storeLinkPreviewImage(ctx, data, "image/gif", "link-preview.gif")
			if err != nil {
				t.Fatalf("store first copy: %v", err)
			}
			second, err := core.storeLinkPreviewImage(ctx, data, "image/gif", "link-preview.gif")
			if err != nil {
				t.Fatalf("store second copy: %v", err)
			}
			if first.GetId() != ContentAssetID(data) || second.GetId() != first.GetId() {
				t.Fatalf("asset IDs = %q, %q; want content ID %q", first.GetId(), second.GetId(), ContentAssetID(data))
			}
			if ServerAssetDeliveryKey(first) != ServerAssetDeliveryKey(second) {
				t.Fatal("equal content got different storage keys")
			}

			location, ok := core.ResolvePublicServerAsset(ctx, ServerAssetDeliveryKey(first))
			if !ok {
				t.Fatal("stored preview media is not a public server asset")
			}
			reader, _, err := core.GetPublicServerAsset(ctx, location)
			if err != nil {
				t.Fatalf("read stored preview media: %v", err)
			}
			if closer, ok := reader.(io.Closer); ok {
				defer closer.Close()
			}
			got, err := io.ReadAll(reader)
			if err != nil {
				t.Fatalf("read stored bytes: %v", err)
			}
			if string(got) != string(data) {
				t.Fatalf("stored bytes = %q, want %q", got, data)
			}

			if backend == "nats" {
				info, err := core.storage.serverAssets.GetInfo(ctx, PublicServerAssetObjectKey(first.GetId()))
				if err != nil {
					t.Fatalf("inspect stored object: %v", err)
				}
				firstNUID := info.NUID
				if _, err := core.storeLinkPreviewImage(ctx, data, "image/gif", "link-preview.gif"); err != nil {
					t.Fatalf("store third copy: %v", err)
				}
				info, err = core.storage.serverAssets.GetInfo(ctx, PublicServerAssetObjectKey(first.GetId()))
				if err != nil {
					t.Fatalf("inspect stored object again: %v", err)
				}
				if info.NUID != firstNUID {
					t.Fatal("storing equal content wrote the object again")
				}
			}
		})
	}
}
