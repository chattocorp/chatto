package web

import (
	"context"
	"testing"
)

func TestCurrentViewerLoadsOncePerRequest(t *testing.T) {
	loads := 0
	loader := &viewerLoader{load: func() viewer {
		loads++
		return viewer{AccountID: "acc_test", Email: "person@example.com", PictureID: "pic_test", Administrator: true}
	}}
	ctx := context.WithValue(context.Background(), viewerContextKey{}, loader)

	first := currentViewer(ctx)
	second := currentViewer(ctx)
	if loads != 1 {
		t.Fatalf("viewer loaded %d times, want 1", loads)
	}
	if first != second || !first.SignedIn() || first.PictureID != "pic_test" || !first.Administrator {
		t.Fatalf("unexpected viewer: %+v, %+v", first, second)
	}
}

func TestCurrentViewerWithoutLoaderIsSignedOut(t *testing.T) {
	if currentViewer(context.Background()).SignedIn() {
		t.Fatal("a request without a viewer loader must render as signed out")
	}
}
