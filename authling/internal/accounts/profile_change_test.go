package accounts

import (
	"context"
	"errors"
	"testing"

	"github.com/chattocorp/chatto/authling/internal/evtstream"
	corev1 "github.com/chattocorp/chatto/authling/internal/pb/authling/core/v1"
	"github.com/chattocorp/chatto/pkg/events"
)

// rejectingProfileChanges rejects every profile save as a known conflict and
// records the batches it received.
type rejectingProfileChanges struct {
	*evtstream.Publisher
	batches [][]*corev1.Event
}

func (p *rejectingProfileChanges) AppendProfileChange(_ context.Context, batch []*corev1.Event, _ uint64) (events.StreamPosition, error) {
	p.batches = append(p.batches, batch)
	return events.StreamPosition{}, events.ErrConflict
}

func TestSaveProfileAppliesNamesAndPictureTogether(t *testing.T) {
	objects := newMemoryPictures()
	f, account := newPictureFixture(t, t.TempDir(), objects)
	ctx := accountTestContext(t)

	saved, err := f.service.SaveProfile(ctx, account.ID, ProfileChange{PreferredUsername: "pictured", FullName: "Pictured Person", Picture: []byte("jpeg")})
	if err != nil {
		t.Fatal(err)
	}
	if saved.PreferredUsername != "pictured" || saved.FullName != "Pictured Person" || saved.PictureID == "" || !objects.has(saved.PictureID) {
		t.Fatalf("saved profile = %+v", saved)
	}

	// A save with RemovePicture removes the picture and keeps new names.
	removed, err := f.service.SaveProfile(ctx, account.ID, ProfileChange{PreferredUsername: "plain", RemovePicture: true})
	if err != nil {
		t.Fatal(err)
	}
	if removed.PreferredUsername != "plain" || removed.PictureID != "" {
		t.Fatalf("profile after removal = %+v", removed)
	}

	// A new picture takes precedence over RemovePicture.
	replaced, err := f.service.SaveProfile(ctx, account.ID, ProfileChange{PreferredUsername: "plain", Picture: []byte("new"), RemovePicture: true})
	if err != nil || replaced.PictureID == "" {
		t.Fatalf("profile with picture and removal = %+v %v", replaced, err)
	}
	if err := f.service.handle.Projector().Err(); err != nil {
		t.Fatal("invalid history", err)
	}
}

func TestSaveProfileStoresNothingWhenRejected(t *testing.T) {
	objects := newMemoryPictures()
	f, account := newPictureFixture(t, t.TempDir(), objects)
	ctx := accountTestContext(t)
	before, err := f.service.Profile(ctx, account.ID)
	if err != nil {
		t.Fatal(err)
	}

	// Invalid names fail before the picture object is written.
	if _, err := f.service.SaveProfile(ctx, account.ID, ProfileChange{PreferredUsername: "x", Picture: []byte("jpeg")}); !errors.Is(err, ErrInvalidProfile) {
		t.Fatalf("invalid names error = %v", err)
	}
	if objects.count() != 0 {
		t.Fatal("invalid names stored a picture object")
	}

	// A rejected batch commits neither event and deletes the new object.
	publisher := &rejectingProfileChanges{Publisher: f.publisher}
	f.service.publisher = publisher
	if _, err := f.service.SaveProfile(ctx, account.ID, ProfileChange{PreferredUsername: "changed", Picture: []byte("jpeg")}); err == nil {
		t.Fatal("rejected save succeeded")
	}
	if len(publisher.batches) == 0 || len(publisher.batches[0]) != 2 ||
		publisher.batches[0][0].GetProfileUpdated() == nil || publisher.batches[0][1].GetProfilePictureSet() == nil {
		t.Fatalf("save did not send one batch of names and picture: %v", publisher.batches)
	}
	after, err := f.service.Profile(ctx, account.ID)
	if err != nil || after != before {
		t.Fatalf("profile after rejected save = %+v %v, want %+v", after, err, before)
	}
	if objects.count() != 0 {
		t.Fatal("rejected save left a picture object")
	}
}
