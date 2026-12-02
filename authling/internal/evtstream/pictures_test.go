package evtstream

import (
	"strings"
	"testing"

	corev1 "github.com/chattocorp/chatto/authling/internal/pb/authling/core/v1"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func testPictureLocation(id string) *corev1.ProfilePictureLocation {
	return &corev1.ProfilePictureLocation{Backend: &corev1.ProfilePictureLocation_Nats{Nats: &corev1.NATSObjectLocation{ObjectStore: "AUTHLING_PROFILE_PICTURES", ObjectName: id}}}
}

func validPictureSet() *corev1.ProfilePictureSetEvent {
	return &corev1.ProfilePictureSetEvent{
		AccountId: "acc_one", PictureId: "pic_new", Location: testPictureLocation("pic_new"), MediaType: "image/jpeg",
		PictureEnvelopeVersion: 1, UserKeyRef: "uk_one", CredentialKeyRef: "dk_one", PictureNonce: make([]byte, 24),
		ReplacedPictureId: "pic_old", ReplacedLocation: testPictureLocation("pic_old"),
	}
}

func decodePictureEvent(t *testing.T, event *corev1.Event) error {
	t.Helper()
	event.Id, event.CreatedAt = "evt_picture", timestamppb.Now()
	data, err := proto.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	_, err = Decode(data)
	return err
}

func TestDecodeValidatesProfilePictureEvents(t *testing.T) {
	if err := decodePictureEvent(t, &corev1.Event{Event: &corev1.Event_ProfilePictureSet{ProfilePictureSet: validPictureSet()}}); err != nil {
		t.Fatalf("valid picture set: %v", err)
	}
	first := validPictureSet()
	first.ReplacedPictureId, first.ReplacedLocation = "", nil
	if err := decodePictureEvent(t, &corev1.Event{Event: &corev1.Event_ProfilePictureSet{ProfilePictureSet: first}}); err != nil {
		t.Fatalf("valid first picture: %v", err)
	}
	for name, mutate := range map[string]func(*corev1.ProfilePictureSetEvent){
		"account": func(e *corev1.ProfilePictureSetEvent) { e.AccountId = "acc.one" },
		"picture prefix": func(e *corev1.ProfilePictureSetEvent) {
			e.PictureId, e.Location = "evt_x", testPictureLocation("evt_x")
		},
		"picture length": func(e *corev1.ProfilePictureSetEvent) {
			id := "pic_" + strings.Repeat("a", 200)
			e.PictureId, e.Location = id, testPictureLocation(id)
		},
		"object name":       func(e *corev1.ProfilePictureSetEvent) { e.Location = testPictureLocation("pic_other") },
		"missing location":  func(e *corev1.ProfilePictureSetEvent) { e.Location = nil },
		"empty backend":     func(e *corev1.ProfilePictureSetEvent) { e.Location = &corev1.ProfilePictureLocation{} },
		"media type":        func(e *corev1.ProfilePictureSetEvent) { e.MediaType = "image/svg+xml" },
		"envelope version":  func(e *corev1.ProfilePictureSetEvent) { e.PictureEnvelopeVersion = 2 },
		"key reference":     func(e *corev1.ProfilePictureSetEvent) { e.UserKeyRef = "" },
		"nonce":             func(e *corev1.ProfilePictureSetEvent) { e.PictureNonce = make([]byte, 12) },
		"replaced location": func(e *corev1.ProfilePictureSetEvent) { e.ReplacedLocation = nil },
		"location only":     func(e *corev1.ProfilePictureSetEvent) { e.ReplacedPictureId = "" },
		"replaces itself": func(e *corev1.ProfilePictureSetEvent) {
			e.ReplacedPictureId, e.ReplacedLocation = e.PictureId, e.Location
		},
	} {
		event := validPictureSet()
		mutate(event)
		if err := decodePictureEvent(t, &corev1.Event{Event: &corev1.Event_ProfilePictureSet{ProfilePictureSet: event}}); err == nil {
			t.Errorf("%s: malformed picture set was accepted", name)
		}
	}
	removal := func() *corev1.ProfilePictureRemovedEvent {
		return &corev1.ProfilePictureRemovedEvent{AccountId: "acc_one", PictureId: "pic_old", Location: testPictureLocation("pic_old"), AdministratorAccountId: "acc_admin"}
	}
	if err := decodePictureEvent(t, &corev1.Event{Event: &corev1.Event_ProfilePictureRemoved{ProfilePictureRemoved: removal()}}); err != nil {
		t.Fatalf("valid removal: %v", err)
	}
	for name, mutate := range map[string]func(*corev1.ProfilePictureRemovedEvent){
		"picture":       func(e *corev1.ProfilePictureRemovedEvent) { e.PictureId = "" },
		"location":      func(e *corev1.ProfilePictureRemovedEvent) { e.Location = nil },
		"administrator": func(e *corev1.ProfilePictureRemovedEvent) { e.AdministratorAccountId = "uk_admin" },
	} {
		event := removal()
		mutate(event)
		if err := decodePictureEvent(t, &corev1.Event{Event: &corev1.Event_ProfilePictureRemoved{ProfilePictureRemoved: event}}); err == nil {
			t.Errorf("%s: malformed removal was accepted", name)
		}
	}
	erasure := func() *corev1.AccountErasureRequestedEvent {
		return &corev1.AccountErasureRequestedEvent{AccountId: "acc_one", PriorCredentialEventId: "evt_credential", UserKeyRef: "uk_one", CredentialKeyRef: "dk_one"}
	}
	if err := decodePictureEvent(t, &corev1.Event{Event: &corev1.Event_AccountErasureRequested{AccountErasureRequested: erasure()}}); err != nil {
		t.Fatalf("historical erasure without picture: %v", err)
	}
	withPicture := erasure()
	withPicture.ProfilePictureId, withPicture.ProfilePictureLocation = "pic_old", testPictureLocation("pic_old")
	if err := decodePictureEvent(t, &corev1.Event{Event: &corev1.Event_AccountErasureRequested{AccountErasureRequested: withPicture}}); err != nil {
		t.Fatalf("erasure with picture: %v", err)
	}
	withPicture.ProfilePictureLocation = nil
	if err := decodePictureEvent(t, &corev1.Event{Event: &corev1.Event_AccountErasureRequested{AccountErasureRequested: withPicture}}); err == nil {
		t.Fatal("erasure picture without location was accepted")
	}
}
