package accounts

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	corev1 "github.com/chattocorp/chatto/authling/internal/pb/authling/core/v1"
	"github.com/chattocorp/chatto/pkg/events"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// memoryPictures is an in-memory PictureObjects that survives fixture restarts.
type memoryPictures struct {
	mu      sync.Mutex
	objects map[string][]byte
}

func newMemoryPictures() *memoryPictures { return &memoryPictures{objects: map[string][]byte{}} }

func (m *memoryPictures) Location(id string) *corev1.ProfilePictureLocation {
	return &corev1.ProfilePictureLocation{Backend: &corev1.ProfilePictureLocation_Nats{Nats: &corev1.NATSObjectLocation{ObjectStore: "TEST_PICTURES", ObjectName: id}}}
}
func (m *memoryPictures) Put(_ context.Context, l *corev1.ProfilePictureLocation, data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.objects[l.GetNats().GetObjectName()] = append([]byte(nil), data...)
	return nil
}
func (m *memoryPictures) Get(_ context.Context, l *corev1.ProfilePictureLocation) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	data, ok := m.objects[l.GetNats().GetObjectName()]
	if !ok {
		return nil, ErrPictureNotFound
	}
	return append([]byte(nil), data...), nil
}
func (m *memoryPictures) Delete(_ context.Context, l *corev1.ProfilePictureLocation) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.objects, l.GetNats().GetObjectName())
	return nil
}
func (m *memoryPictures) has(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.objects[id]
	return ok
}
func (m *memoryPictures) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.objects)
}

// pictureFault replaces the profile-change append of the real publisher for
// batches that set a picture.
type pictureFault struct {
	publicationFault
	appendPicture func(context.Context, *corev1.Event, uint64) (events.StreamPosition, error)
}

func (p pictureFault) AppendProfileChange(ctx context.Context, batch []*corev1.Event, tail uint64) (events.StreamPosition, error) {
	if len(batch) == 1 && batch[0].GetProfilePictureSet() != nil {
		return p.appendPicture(ctx, batch[0], tail)
	}
	return p.publicationFault.AppendProfileChange(ctx, batch, tail)
}

func newPictureFixture(t *testing.T, dataDir string, objects *memoryPictures) (safetyFixture, Account) {
	t.Helper()
	f := newSafetyFixture(t, dataDir, nil)
	f.service.pictures = objects
	account, err := f.service.CreateLocal(accountTestContext(t), "picture@example.invalid", "a long picture test password")
	if err != nil {
		t.Fatal(err)
	}
	return f, account
}

func TestProfilePictureSetReplaceRemoveAndRead(t *testing.T) {
	objects := newMemoryPictures()
	f, account := newPictureFixture(t, t.TempDir(), objects)
	ctx := accountTestContext(t)
	first, err := f.service.SetProfilePicture(ctx, account.ID, []byte("first jpeg"))
	if err != nil {
		t.Fatal(err)
	}
	data, mediaType, err := f.service.ReadProfilePicture(ctx, first)
	if err != nil || string(data) != "first jpeg" || mediaType != PictureMediaType {
		t.Fatalf("read first = %q %q %v", data, mediaType, err)
	}
	// The stored object is ciphertext, never the plaintext image.
	if stored, _ := objects.Get(ctx, objects.Location(first)); bytes.Contains(stored, []byte("first jpeg")) {
		t.Fatal("stored object contains plaintext")
	}
	second, err := f.service.SetProfilePicture(ctx, account.ID, []byte("second jpeg"))
	if err != nil || second == first {
		t.Fatalf("replace = %q %v", second, err)
	}
	if _, _, err := f.service.ReadProfilePicture(ctx, first); !errors.Is(err, ErrPictureNotFound) {
		t.Fatalf("replaced picture read error = %v", err)
	}
	profile, err := f.service.Profile(ctx, account.ID)
	if err != nil || profile.PictureID != second {
		t.Fatalf("profile picture = %q %v", profile.PictureID, err)
	}
	if err := f.service.RemoveProfilePicture(ctx, account.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.service.ReadProfilePicture(ctx, second); !errors.Is(err, ErrPictureNotFound) {
		t.Fatalf("removed picture read error = %v", err)
	}
	// A second removal without a picture changes nothing.
	if err := f.service.RemoveProfilePicture(ctx, account.ID); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"", "pic_", "pic_../x", "evt_" + strings.Repeat("a", 20), "pic_" + strings.Repeat("a", 200)} {
		if _, _, err := f.service.ReadProfilePicture(ctx, id); !errors.Is(err, ErrPictureNotFound) {
			t.Fatalf("read %q error = %v", id, err)
		}
	}
}

func TestProfilePictureReplaysAfterRestart(t *testing.T) {
	dataDir := t.TempDir()
	objects := newMemoryPictures()
	f, account := newPictureFixture(t, dataDir, objects)
	ctx := accountTestContext(t)
	if _, err := f.service.SetProfilePicture(ctx, account.ID, []byte("first")); err != nil {
		t.Fatal(err)
	}
	current, err := f.service.SetProfilePicture(ctx, account.ID, []byte("second"))
	if err != nil {
		t.Fatal(err)
	}
	f.stop()
	restarted := newSafetyFixture(t, dataDir, nil)
	restarted.service.pictures = objects
	data, _, err := restarted.service.ReadProfilePicture(accountTestContext(t), current)
	if err != nil || string(data) != "second" {
		t.Fatalf("replayed read = %q %v", data, err)
	}
	if id, err := restarted.service.ProfilePictureID(accountTestContext(t), account.ID); err != nil || id != current {
		t.Fatalf("replayed current picture = %q %v", id, err)
	}
}

func TestProfilePictureRetriesAfterOCCConflict(t *testing.T) {
	objects := newMemoryPictures()
	f, account := newPictureFixture(t, t.TempDir(), objects)
	ctx := accountTestContext(t)
	conflicts := 0
	f.service.publisher = pictureFault{publicationFault: publicationFault{Publisher: f.publisher}, appendPicture: func(ctx context.Context, event *corev1.Event, tail uint64) (events.StreamPosition, error) {
		if conflicts == 0 {
			conflicts++
			// Another replica changes the profile between the tail read and the append.
			if _, err := f.service.UpdateProfile(ctx, account.ID, "racer", "Racing Name"); err != nil {
				t.Fatal(err)
			}
		}
		return f.publisher.AppendProfileChange(ctx, []*corev1.Event{event}, tail)
	}}
	id, err := f.service.SetProfilePicture(ctx, account.ID, []byte("after conflict"))
	if err != nil || conflicts != 1 {
		t.Fatalf("set after conflict = %q %v (conflicts %d)", id, err, conflicts)
	}
	profile, err := f.service.Profile(ctx, account.ID)
	if err != nil || profile.PictureID != id || profile.FullName != "Racing Name" {
		t.Fatalf("profile after conflict = %+v %v", profile, err)
	}
}

func TestProfilePictureObjectCleanupAfterFailedAppend(t *testing.T) {
	for _, tc := range []struct {
		name       string
		err        error
		commit     bool
		wantObject bool
	}{
		{name: "repeated conflict", err: events.ErrConflict},
		// An unknown outcome keeps the object: the batch can still commit.
		{name: "reply lost before commit", err: context.DeadlineExceeded, wantObject: true},
		{name: "reply lost after commit", err: context.DeadlineExceeded, commit: true, wantObject: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			objects := newMemoryPictures()
			f, account := newPictureFixture(t, t.TempDir(), objects)
			ctx := accountTestContext(t)
			var pictureID string
			f.service.publisher = pictureFault{publicationFault: publicationFault{Publisher: f.publisher}, appendPicture: func(ctx context.Context, event *corev1.Event, tail uint64) (events.StreamPosition, error) {
				pictureID = event.GetProfilePictureSet().GetPictureId()
				if tc.commit {
					if _, err := f.publisher.AppendProfileChange(ctx, []*corev1.Event{event}, tail); err != nil {
						t.Fatal(err)
					}
				}
				return events.StreamPosition{}, tc.err
			}}
			if _, err := f.service.SetProfilePicture(ctx, account.ID, []byte("jpeg")); err == nil {
				t.Fatal("set succeeded after append failure")
			}
			if got := objects.has(pictureID); got != tc.wantObject {
				t.Fatalf("object kept = %v, want %v", got, tc.wantObject)
			}
			if tc.commit {
				// The command returns without waiting; wait for the commit here.
				if _, err := f.service.accountAtTail(ctx, account.ID); err != nil {
					t.Fatal(err)
				}
				if data, _, err := f.service.ReadProfilePicture(ctx, pictureID); err != nil || string(data) != "jpeg" {
					t.Fatalf("committed picture read = %q %v", data, err)
				}
			}
		})
	}
}

func TestAccountErasureRecordsAndHidesProfilePicture(t *testing.T) {
	objects := newMemoryPictures()
	f, account := newPictureFixture(t, t.TempDir(), objects)
	ctx := accountTestContext(t)
	id, err := f.service.SetProfilePicture(ctx, account.ID, []byte("jpeg"))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.service.RequestErasure(ctx, account.ID, account.AuthenticationVersion, nil); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.service.ReadProfilePicture(ctx, id); !errors.Is(err, ErrPictureNotFound) {
		t.Fatalf("erased picture read error = %v", err)
	}
	// The erasure request names the picture so that a cleanup job can delete it.
	subject := "authling.evt.account." + account.ID
	msg, err := f.stream.GetLastMsgForSubject(ctx, subject)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(msg.Data, []byte(id)) {
		t.Fatal("erasure request does not name the current picture")
	}
	if objects.count() != 1 {
		t.Fatalf("objects = %d; the cleanup job, not the command, deletes the object", objects.count())
	}
}

func TestProjectionRejectsInconsistentPictureHistory(t *testing.T) {
	location := func(id string) *corev1.ProfilePictureLocation {
		return newMemoryPictures().Location(id)
	}
	created := &corev1.Event{Id: "evt_created", CreatedAt: timestamppb.Now(), Event: &corev1.Event_AccountCreated{AccountCreated: &corev1.AccountCreatedEvent{AccountId: "acc_one"}}}
	set := func(id, replaced, userRef string) *corev1.Event {
		payload := &corev1.ProfilePictureSetEvent{AccountId: "acc_one", PictureId: id, Location: location(id), MediaType: PictureMediaType, PictureEnvelopeVersion: 1, UserKeyRef: userRef, CredentialKeyRef: "dk_one", PictureNonce: make([]byte, 24)}
		if replaced != "" {
			payload.ReplacedPictureId, payload.ReplacedLocation = replaced, location(replaced)
		}
		return &corev1.Event{Id: "evt_" + id, CreatedAt: timestamppb.Now(), Event: &corev1.Event_ProfilePictureSet{ProfilePictureSet: payload}}
	}
	removed := func(id string) *corev1.Event {
		return &corev1.Event{Id: "evt_rm_" + id, CreatedAt: timestamppb.Now(), Event: &corev1.Event_ProfilePictureRemoved{ProfilePictureRemoved: &corev1.ProfilePictureRemovedEvent{AccountId: "acc_one", PictureId: id, Location: location(id)}}}
	}
	// newProjection has a structural account with a protected credential.
	newProjection := func(t *testing.T) *Projection {
		p := NewProjection(nil, nil)
		if err := p.Apply(created, 1); err != nil {
			t.Fatal(err)
		}
		p.credentials = map[string]protectedCredential{"acc_one": {accountID: "acc_one", userKeyRef: "uk_one", credentialKeyRef: "dk_one"}}
		return p
	}
	for _, tc := range []struct {
		name    string
		history []*corev1.Event
	}{
		{"absent account", []*corev1.Event{{Id: "evt_x", CreatedAt: timestamppb.Now(), Event: &corev1.Event_ProfilePictureSet{ProfilePictureSet: &corev1.ProfilePictureSetEvent{AccountId: "acc_two", PictureId: "pic_a"}}}}},
		{"other key hierarchy", []*corev1.Event{set("pic_a", "", "uk_other")}},
		{"replaces nothing while a picture is current", []*corev1.Event{set("pic_a", "", "uk_one"), set("pic_b", "", "uk_one")}},
		{"replaces another picture", []*corev1.Event{set("pic_a", "", "uk_one"), set("pic_b", "pic_x", "uk_one")}},
		{"replaces without a current picture", []*corev1.Event{set("pic_b", "pic_a", "uk_one")}},
		{"reuses a picture id", []*corev1.Event{set("pic_a", "", "uk_one"), set("pic_a", "pic_a", "uk_one")}},
		{"reuses a removed picture id", []*corev1.Event{set("pic_a", "", "uk_one"), removed("pic_a"), set("pic_a", "", "uk_one")}},
		{"reuses a replaced picture id", []*corev1.Event{set("pic_a", "", "uk_one"), set("pic_b", "pic_a", "uk_one"), set("pic_a", "pic_b", "uk_one")}},
		{"removes another picture", []*corev1.Event{set("pic_a", "", "uk_one"), removed("pic_b")}},
		{"removes without a picture", []*corev1.Event{removed("pic_a")}},
		{"erasure omits the current picture", []*corev1.Event{set("pic_a", "", "uk_one"), {Id: "evt_erase", CreatedAt: timestamppb.Now(), Event: &corev1.Event_AccountErasureRequested{AccountErasureRequested: &corev1.AccountErasureRequestedEvent{AccountId: "acc_one", UserKeyRef: "uk_one", CredentialKeyRef: "dk_one"}}}}},
		{"erasure names a picture without one", []*corev1.Event{{Id: "evt_erase", CreatedAt: timestamppb.Now(), Event: &corev1.Event_AccountErasureRequested{AccountErasureRequested: &corev1.AccountErasureRequestedEvent{AccountId: "acc_one", UserKeyRef: "uk_one", CredentialKeyRef: "dk_one", ProfilePictureId: "pic_a", ProfilePictureLocation: location("pic_a")}}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newProjection(t)
			var err error
			for i, event := range tc.history {
				if err = p.Apply(event, uint64(i+2)); err != nil {
					break
				}
			}
			if err == nil {
				t.Fatal("inconsistent picture history was accepted")
			}
		})
	}
	t.Run("valid history", func(t *testing.T) {
		p := newProjection(t)
		for i, event := range []*corev1.Event{set("pic_a", "", "uk_one"), set("pic_b", "pic_a", "uk_one"), removed("pic_b"), set("pic_c", "", "uk_one")} {
			if err := p.Apply(event, uint64(i+2)); err != nil {
				t.Fatal(err)
			}
		}
		if current, ok := p.currentPicture("acc_one"); !ok || current.pictureID != "pic_c" || len(p.pictureOwners) != 1 {
			t.Fatalf("current = %+v %v owners %v", current, ok, p.pictureOwners)
		}
	})
}
