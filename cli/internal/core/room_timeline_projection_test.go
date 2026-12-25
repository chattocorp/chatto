package core

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/chattocorp/chatto/cli/internal/encryption"
	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
)

// =============================================================================
// Test helpers (shared with thread_projection_test.go)
// =============================================================================

func fixedTime(seed int) time.Time {
	return time.Date(2026, 1, 1, 12, 0, seed, 0, time.UTC)
}

type postedOpts struct {
	envelopeID                string
	eventID                   string
	roomID                    string
	actorID                   string
	body                      string
	inReplyTo                 string
	inThread                  string
	echoOfEventID             string
	echoFromThreadRootEventID string
	mentionedUserIDs          []string
	mentions                  []*evtv1.MessageMention
	at                        int
}

func postedEvent(o postedOpts) *evtv1.Event {
	envID := o.envelopeID
	if envID == "" {
		envID = o.eventID
	}
	return &evtv1.Event{
		Id:        envID,
		ActorId:   o.actorID,
		CreatedAt: timestamppb.New(fixedTime(o.at)),
		Event: &evtv1.Event_MessagePosted{
			MessagePosted: &evtv1.MessagePostedEvent{
				RoomId:                    o.roomID,
				InReplyTo:                 o.inReplyTo,
				InThread:                  o.inThread,
				EchoOfEventId:             o.echoOfEventID,
				EchoFromThreadRootEventId: o.echoFromThreadRootEventID,
				MentionedUserIds:          o.mentionedUserIDs,
				Mentions:                  o.mentions,
			},
		},
	}
}

func threadCreatedEvent(envID, roomID, rootEventID, actorID string, at int) *evtv1.Event {
	return &evtv1.Event{
		Id:        envID,
		ActorId:   actorID,
		CreatedAt: timestamppb.New(fixedTime(at)),
		Event: &evtv1.Event_ThreadCreated{
			ThreadCreated: &evtv1.ThreadCreatedEvent{
				RoomId:            roomID,
				ThreadRootEventId: rootEventID,
			},
		},
	}
}

func editedEvent(envID, targetID, roomID, actorID, newBody string, at int) *evtv1.Event {
	return &evtv1.Event{
		Id:        envID,
		ActorId:   actorID,
		CreatedAt: timestamppb.New(fixedTime(at)),
		Event: &evtv1.Event_MessageEdited{
			MessageEdited: &evtv1.MessageEditedEvent{
				RoomId:  roomID,
				EventId: targetID,
			},
		},
	}
}

func bodyEvent(envID, targetID, roomID, actorID, body string, at int) *evtv1.Event {
	return bodyEventWithAssets(envID, targetID, roomID, actorID, body, nil, at)
}

func bodyEventWithAssets(envID, targetID, roomID, actorID, body string, assetIDs []string, at int) *evtv1.Event {
	return &evtv1.Event{
		Id:        envID,
		ActorId:   actorID,
		CreatedAt: timestamppb.New(fixedTime(at)),
		Event: &evtv1.Event_MessageBody{
			MessageBody: &evtv1.MessageBodyEvent{
				RoomId:  roomID,
				EventId: targetID,
				Body: &evtv1.MessageBody{
					AuthorId:          actorID,
					BodyEventId:       envID,
					EncryptionVersion: encryption.EnvelopeVersionV2,
					EncryptedBody:     []byte(body),
					AssetIds:          assetIDs,
				},
			},
		},
	}
}

func bodylessPostedEvent(envID, roomID, actorID string, at int) *evtv1.Event {
	return &evtv1.Event{
		Id:        envID,
		ActorId:   actorID,
		CreatedAt: timestamppb.New(fixedTime(at)),
		Event: &evtv1.Event_MessagePosted{
			MessagePosted: &evtv1.MessagePostedEvent{
				RoomId: roomID,
			},
		},
	}
}

func retractedEvent(envID, targetID, roomID, actorID, reason string, at int) *evtv1.Event {
	return &evtv1.Event{
		Id:        envID,
		ActorId:   actorID,
		CreatedAt: timestamppb.New(fixedTime(at)),
		Event: &evtv1.Event_MessageRetracted{
			MessageRetracted: &evtv1.MessageRetractedEvent{
				RoomId:  roomID,
				EventId: targetID,
				Reason:  reason,
			},
		},
	}
}

func joinedEvent(envID, roomID, userID string, at int) *evtv1.Event {
	return &evtv1.Event{
		Id:        envID,
		ActorId:   userID,
		CreatedAt: timestamppb.New(fixedTime(at)),
		Event: &evtv1.Event_UserJoinedRoom{
			UserJoinedRoom: &evtv1.UserJoinedRoomEvent{RoomId: roomID},
		},
	}
}

func leftEvent(envID, roomID, userID string, at int) *evtv1.Event {
	return &evtv1.Event{
		Id:        envID,
		ActorId:   userID,
		CreatedAt: timestamppb.New(fixedTime(at)),
		Event: &evtv1.Event_UserLeftRoom{
			UserLeftRoom: &evtv1.UserLeftRoomEvent{RoomId: roomID},
		},
	}
}

func callStartedTimelineEvent(envID, roomID, userID, callID string, at int) *evtv1.Event {
	return &evtv1.Event{
		Id:        envID,
		ActorId:   userID,
		CreatedAt: timestamppb.New(fixedTime(at)),
		Event: &evtv1.Event_VoiceCallStarted{
			VoiceCallStarted: &evtv1.CallStartedEvent{RoomId: roomID, CallId: callID},
		},
	}
}

func callParticipantJoinedTimelineEvent(envID, roomID, userID, callID string, at int) *evtv1.Event {
	return &evtv1.Event{
		Id:        envID,
		ActorId:   userID,
		CreatedAt: timestamppb.New(fixedTime(at)),
		Event: &evtv1.Event_VoiceCallParticipantJoined{
			VoiceCallParticipantJoined: &evtv1.CallParticipantJoinedEvent{RoomId: roomID, CallId: callID},
		},
	}
}

func callParticipantLeftTimelineEvent(envID, roomID, userID, callID string, at int) *evtv1.Event {
	return &evtv1.Event{
		Id:        envID,
		ActorId:   userID,
		CreatedAt: timestamppb.New(fixedTime(at)),
		Event: &evtv1.Event_VoiceCallParticipantLeft{
			VoiceCallParticipantLeft: &evtv1.CallParticipantLeftEvent{RoomId: roomID, CallId: callID},
		},
	}
}

func callEndedTimelineEvent(envID, roomID, userID, callID string, at int) *evtv1.Event {
	return &evtv1.Event{
		Id:        envID,
		ActorId:   userID,
		CreatedAt: timestamppb.New(fixedTime(at)),
		Event: &evtv1.Event_VoiceCallEnded{
			VoiceCallEnded: &evtv1.CallEndedEvent{RoomId: roomID, CallId: callID},
		},
	}
}

func roomCreatedTimelineEvent(envID, roomID, name string, at int) *evtv1.Event {
	return &evtv1.Event{
		Id:        envID,
		ActorId:   "SYSTEM",
		CreatedAt: timestamppb.New(fixedTime(at)),
		Event: &evtv1.Event_RoomCreated{
			RoomCreated: &evtv1.RoomCreatedEvent{
				RoomId: roomID,
				Name:   name,
				Kind:   evtv1.RoomKind_ROOM_KIND_CHANNEL,
			},
		},
	}
}

func attachmentDeclaredEvent(roomID, attachmentID, contentType string) *evtv1.Event {
	return &evtv1.Event{
		Id: "ENV-DECLARED-" + attachmentID,
		Event: &evtv1.Event_AssetCreated{
			AssetCreated: &evtv1.AssetCreatedEvent{
				OriginalBinaryAvailable: true,
				Asset: &evtv1.AssetRecord{
					Id:          attachmentID,
					ContentType: contentType,
				},
				RoomId: roomID,
			},
		},
	}
}

// =============================================================================
// RoomTimelineProjection
// =============================================================================

func TestRoomTimeline_Empty(t *testing.T) {
	p := NewRoomTimelineProjection()
	if got := p.RoomEvents("R1", 50, 0); len(got) != 0 {
		t.Errorf("RoomEvents on empty = %d entries, want 0", len(got))
	}
	if got := p.RoomEventCount("R1"); got != 0 {
		t.Errorf("RoomEventCount on empty = %d, want 0", got)
	}
	if _, ok := p.Get("nope"); ok {
		t.Error("Get on empty should return ok=false")
	}
}

func TestRoomTimeline_AppendsVisibleEventKinds(t *testing.T) {
	p := NewRoomTimelineProjection()
	applyAll(t, p, []*evtv1.Event{
		roomCreatedTimelineEvent("ENV-CREATE", "R1", "general", 1),
		joinedEvent("ENV-JOIN-U1", "R1", "U1", 2),
		postedEvent(postedOpts{envelopeID: "ENV-M1", eventID: "M1", roomID: "R1", actorID: "U1", body: "hello", at: 3}),
		editedEvent("ENV-EDIT-M1", "ENV-M1", "R1", "U1", "hello (edited)", 4),
		joinedEvent("ENV-JOIN-U2", "R1", "U2", 5),
		postedEvent(postedOpts{envelopeID: "ENV-M2", eventID: "M2", roomID: "R1", actorID: "U2", body: "hi", at: 6}),
		retractedEvent("ENV-RETRACT-M2", "ENV-M2", "R1", "MOD", "spam", 7),
		leftEvent("ENV-LEFT-U2", "R1", "U2", 8),
		callStartedTimelineEvent("ENV-CALL-STARTED", "R1", "U1", "CALL1", 9),
		callEndedTimelineEvent("ENV-CALL-ENDED", "R1", "U1", "CALL1", 10),
		{
			Id:      "ENV-THREADING-MODE",
			ActorId: "U1",
			Event: &evtv1.Event_RoomThreadingModeChanged{
				RoomThreadingModeChanged: &evtv1.RoomThreadingModeChangedEvent{
					RoomId: "R1", ThreadingMode: evtv1.RoomThreadingMode_ROOM_THREADING_MODE_ENCOURAGED,
				},
			},
		},
	})

	if got := p.RoomEventCount("R1"); got != 9 {
		t.Errorf("RoomEventCount = %d, want 9 visible room entries", got)
	}

	// Newest-first ordering.
	got := p.RoomEvents("R1", 50, 0)
	if len(got) != 9 {
		t.Fatalf("RoomEvents len = %d, want 9", len(got))
	}
	wantOrder := []string{"ENV-THREADING-MODE", "ENV-CALL-ENDED", "ENV-CALL-STARTED", "ENV-LEFT-U2", "ENV-M2", "ENV-JOIN-U2", "ENV-M1", "ENV-JOIN-U1", "ENV-CREATE"}
	for i, e := range got {
		if e.EventID != wantOrder[i] {
			t.Errorf("entry[%d] envelope id = %q, want %q", i, e.EventID, wantOrder[i])
		}
	}
}

func TestRoomTimeline_RoomIsolation(t *testing.T) {
	p := NewRoomTimelineProjection()
	applyAll(t, p, []*evtv1.Event{
		postedEvent(postedOpts{envelopeID: "ENV-A", eventID: "A", roomID: "R1", actorID: "U1", at: 1}),
		postedEvent(postedOpts{envelopeID: "ENV-B", eventID: "B", roomID: "R2", actorID: "U1", at: 2}),
		postedEvent(postedOpts{envelopeID: "ENV-C", eventID: "C", roomID: "R1", actorID: "U1", at: 3}),
	})

	if got := p.RoomEventCount("R1"); got != 2 {
		t.Errorf("R1 count = %d, want 2", got)
	}
	if got := p.RoomEventCount("R2"); got != 1 {
		t.Errorf("R2 count = %d, want 1", got)
	}
	r1 := p.RoomEvents("R1", 10, 0)
	if len(r1) != 2 || r1[0].EventID != "ENV-C" || r1[1].EventID != "ENV-A" {
		t.Errorf("R1 timeline = %+v, want [ENV-C, ENV-A]", timelineEventIDs(r1))
	}
}

func TestRoomTimeline_PaginationByStreamSeq(t *testing.T) {
	p := NewRoomTimelineProjection()
	applyAll(t, p, []*evtv1.Event{
		postedEvent(postedOpts{envelopeID: "ENV-1", eventID: "M1", roomID: "R1", actorID: "U1", at: 1}),
		postedEvent(postedOpts{envelopeID: "ENV-2", eventID: "M2", roomID: "R1", actorID: "U1", at: 2}),
		postedEvent(postedOpts{envelopeID: "ENV-3", eventID: "M3", roomID: "R1", actorID: "U1", at: 3}),
	})

	// limit
	if got := p.RoomEvents("R1", 1, 0); len(got) != 1 || got[0].EventID != "ENV-3" {
		t.Errorf("limit=1 = %v, want [ENV-3]", timelineEventIDs(got))
	}
	// beforeStreamSeq excludes seq>=given
	if got := p.RoomEvents("R1", 10, 3); len(got) != 2 || got[0].EventID != "ENV-2" || got[1].EventID != "ENV-1" {
		t.Errorf("before=3 = %v, want [ENV-2, ENV-1]", timelineEventIDs(got))
	}
	// beforeStreamSeq=1 means strictly older than seq 1 → empty
	if got := p.RoomEvents("R1", 10, 1); len(got) != 0 {
		t.Errorf("before=1 = %v, want []", timelineEventIDs(got))
	}
}

func TestRoomTimeline_LookupByEnvelopeID(t *testing.T) {
	p := NewRoomTimelineProjection()
	applyAll(t, p, []*evtv1.Event{
		postedEvent(postedOpts{envelopeID: "ENV-M1", eventID: "M1", roomID: "R1", actorID: "U1", body: "hello", at: 1}),
		editedEvent("ENV-EDIT-M1", "ENV-M1", "R1", "U1", "hello (edited)", 2),
	})

	// Original post lookup.
	entry, ok := p.Get("ENV-M1")
	if !ok || entry.EventID != "ENV-M1" || !entry.IsMessagePost() {
		t.Errorf("Get(ENV-M1) = %v, want the post", entry)
	}
	if _, ok := p.Get("ENV-EDIT-M1"); ok {
		t.Error("folded edit event should not be returned by Get")
	}
	// Unknown.
	if _, ok := p.Get("nope"); ok {
		t.Error("Get(nope) should be ok=false")
	}
}

func TestRoomTimeline_RetainsOnlyVisibleEntriesAndMessagePostLookups(t *testing.T) {
	p := NewRoomTimelineProjection()
	applyAll(t, p, []*evtv1.Event{
		roomCreatedTimelineEvent("ENV-CREATE", "R1", "general", 1),
		postedEvent(postedOpts{envelopeID: "ENV-ROOT", roomID: "R1", actorID: "U1", body: "root", at: 2}),
		threadCreatedEvent("ENV-THREAD-CREATED", "R1", "ENV-ROOT", "U1", 3),
		postedEvent(postedOpts{envelopeID: "ENV-REPLY", roomID: "R1", actorID: "U2", body: "reply", inThread: "ENV-ROOT", at: 4}),
		postedEvent(postedOpts{envelopeID: "ENV-ECHO", roomID: "R1", actorID: "U2", body: "echo", echoOfEventID: "ENV-REPLY", echoFromThreadRootEventID: "ENV-ROOT", at: 5}),
		editedEvent("ENV-EDIT-ROOT", "ENV-ROOT", "R1", "U1", "root edited", 6),
		retractedEvent("ENV-RETRACT-ROOT", "ENV-ROOT", "R1", "U1", "", 7),
		reactionAddedEvent("ENV-REACT", "R1", "ENV-ROOT", "U2", "thumbsup"),
		callStartedTimelineEvent("ENV-CALL-STARTED", "R1", "U1", "CALL1", 9),
		callParticipantJoinedTimelineEvent("ENV-CALL-JOINED", "R1", "U2", "CALL1", 10),
		callParticipantLeftTimelineEvent("ENV-CALL-LEFT", "R1", "U2", "CALL1", 11),
		callEndedTimelineEvent("ENV-CALL-ENDED", "R1", "U1", "CALL1", 12),
		attachmentDeclaredEvent("R1", "A1", "image/png"),
	})

	events := p.RoomEvents("R1", 20, 0)
	if got := timelineEventIDs(events); !slices.Equal(got, []string{
		"ENV-CALL-ENDED",
		"ENV-CALL-STARTED",
		"ENV-ECHO",
		"ENV-ROOT",
		"ENV-CREATE",
	}) {
		t.Fatalf("RoomEvents retained IDs = %v", got)
	}
	if got := p.RoomEventCount("R1"); got != 5 {
		t.Fatalf("RoomEventCount = %d, want 5 visible entries", got)
	}

	for _, eventID := range []string{"ENV-CREATE", "ENV-ROOT", "ENV-REPLY", "ENV-ECHO", "ENV-CALL-STARTED", "ENV-CALL-ENDED"} {
		if _, ok := p.Get(eventID); !ok {
			t.Fatalf("Get(%s) ok=false, want true", eventID)
		}
	}
	for _, eventID := range []string{
		"ENV-THREAD-CREATED",
		"ENV-EDIT-ROOT",
		"ENV-RETRACT-ROOT",
		"ENV-REACT",
		"ENV-CALL-JOINED",
		"ENV-CALL-LEFT",
		"ENV-DECLARED-A1",
	} {
		if _, ok := p.Get(eventID); ok {
			t.Fatalf("Get(%s) ok=true, want false for folded event", eventID)
		}
	}
	reply, _ := p.Get("ENV-REPLY")
	if reply.InThreadEventID != "ENV-ROOT" || reply.ThreadRootEventID != "ENV-ROOT" {
		t.Fatalf("reply routing = %q/%q, want ENV-ROOT", reply.InThreadEventID, reply.ThreadRootEventID)
	}
	echo, _ := p.Get("ENV-ECHO")
	if echo.EchoOfEventID != "ENV-REPLY" || echo.ThreadRootEventID != "ENV-ROOT" {
		t.Fatalf("echo routing = %q/%q, want ENV-REPLY/ENV-ROOT", echo.EchoOfEventID, echo.ThreadRootEventID)
	}
}

func TestRoomTimeline_LastRoomMessageEntryIncludesThreadReplies(t *testing.T) {
	p := NewRoomTimelineProjection()
	applyAll(t, p, []*evtv1.Event{
		postedEvent(postedOpts{envelopeID: "ENV-ROOT", roomID: "R1", actorID: "U1", body: "root", at: 1}),
		postedEvent(postedOpts{envelopeID: "ENV-REPLY", roomID: "R1", actorID: "U2", body: "reply", inThread: "ENV-ROOT", at: 2}),
	})

	visibleLast, ok := p.LastVisibleRoomEntry("R1", 0, func(entry *TimelineEntry) bool {
		return entry.IsMessagePost()
	})
	if !ok || visibleLast.EventID != "ENV-ROOT" {
		t.Fatalf("LastVisibleRoomEntry message = %v, want root because replies are folded out", eventIDOrEmpty(visibleLast))
	}
	lastMessage, ok := p.LastRoomMessageEntry("R1")
	if !ok || lastMessage.EventID != "ENV-REPLY" {
		t.Fatalf("LastRoomMessageEntry = %v, want thread reply", eventIDOrEmpty(lastMessage))
	}
}

func TestRoomTimeline_LastRoomMessageEntrySkipsHiddenEchoes(t *testing.T) {
	p := NewRoomTimelineProjection()
	applyAll(t, p, []*evtv1.Event{
		postedEvent(postedOpts{envelopeID: "ENV-ROOT", roomID: "R1", actorID: "U1", body: "root", at: 1}),
		postedEvent(postedOpts{envelopeID: "ENV-REPLY", roomID: "R1", actorID: "U2", body: "reply", inThread: "ENV-ROOT", at: 2}),
		postedEvent(postedOpts{envelopeID: "ENV-ECHO", roomID: "R1", actorID: "U2", body: "echo", echoOfEventID: "ENV-REPLY", echoFromThreadRootEventID: "ENV-ROOT", at: 3}),
	})

	lastMessage, ok := p.LastRoomMessageEntry("R1")
	if !ok || lastMessage.EventID != "ENV-ECHO" {
		t.Fatalf("LastRoomMessageEntry before hiding echo = %v, want echo", eventIDOrEmpty(lastMessage))
	}

	if err := p.Apply(retractedEvent("ENV-RETRACT-ECHO", "ENV-ECHO", "R1", "U2", "", 4), 4); err != nil {
		t.Fatalf("Apply retract echo: %v", err)
	}
	lastMessage, ok = p.LastRoomMessageEntry("R1")
	if !ok || lastMessage.EventID != "ENV-REPLY" {
		t.Fatalf("LastRoomMessageEntry after hiding echo = %v, want original reply", eventIDOrEmpty(lastMessage))
	}
}

func TestRoomTimeline_ReturnsDetachedEntries(t *testing.T) {
	p := NewRoomTimelineProjection()
	applyAll(t, p, []*evtv1.Event{
		postedEvent(postedOpts{envelopeID: "ENV-M1", roomID: "R1", actorID: "U1", body: "one", at: 1}),
	})

	entry, ok := p.Get("ENV-M1")
	if !ok {
		t.Fatal("Get ok=false, want projected entry")
	}
	entry.EventID = "mutated"
	page := p.RoomEvents("R1", 1, 0)
	if len(page) != 1 {
		t.Fatalf("RoomEvents count = %d, want 1", len(page))
	}
	page[0].RoomID = "mutated"

	entry, ok = p.Get("ENV-M1")
	if !ok || entry.EventID != "ENV-M1" || entry.RoomID != "R1" {
		t.Fatalf("Get after caller mutations = %+v, want unchanged projection entry", entry)
	}
}

func TestRoomTimeline_LatestBodyReferenceReturnsDetachedMetadata(t *testing.T) {
	p := NewRoomTimelineProjection()
	post := bodylessPostedEvent("ENV-M1", "R1", "U1", 1)
	bodyEvent := bodyEventWithAssets("ENV-BODY-M1", "ENV-M1", "R1", "U1", "one", []string{"A1"}, 2)
	applyAll(t, p, []*evtv1.Event{post, bodyEvent})

	body, retracted, ok := p.LatestBodyReference("ENV-M1")
	if !ok || retracted || body.StreamSeq == 0 {
		t.Fatalf("LatestBodyReference ok=%v retracted=%v, want active body", ok, retracted)
	}
	body.BodyEventID = "mutated"
	body.AttachmentCount = 0

	body, retracted, ok = p.LatestBodyReference("ENV-M1")
	if !ok || retracted || body.StreamSeq == 0 {
		t.Fatalf("LatestBodyReference after returned value mutation = (%+v, %v, %v), want active body", body, retracted, ok)
	}
	if body.BodyEventID != "ENV-BODY-M1" {
		t.Fatalf("body event ID = %q, want ENV-BODY-M1", body.BodyEventID)
	}
	if body.AttachmentCount != 1 {
		t.Fatalf("attachment count = %d, want 1", body.AttachmentCount)
	}
}

func TestRoomTimeline_ApplyDoesNotMutateMessageBodyEvent(t *testing.T) {
	p := NewRoomTimelineProjection()
	bodyEvent := bodyEventWithAssets("ENV-BODY-M1", "ENV-M1", "R1", "U1", "one", []string{"A1"}, 1)
	bodyEvent.GetMessageBody().Body.BodyEventId = ""

	assertApplyDoesNotMutateEvent(t, p, bodyEvent, 1)
	if got := bodyEvent.GetMessageBody().Body.GetBodyEventId(); got != "" {
		t.Fatalf("input body event id = %q, want unchanged empty value", got)
	}

	if err := p.Apply(bodylessPostedEvent("ENV-M1", "R1", "U1", 2), 2); err != nil {
		t.Fatalf("Apply post: %v", err)
	}
	body, retracted, ok := p.LatestBodyReference("ENV-M1")
	if !ok || retracted || body.StreamSeq == 0 {
		t.Fatalf("LatestBodyReference = (%+v, %v, %v), want active body", body, retracted, ok)
	}
	if got := body.BodyEventID; got != "ENV-BODY-M1" {
		t.Fatalf("projected body event id = %q, want ENV-BODY-M1", got)
	}
}

func TestRoomTimeline_MessageBodyLifecycleRejectsLegacyLateBody(t *testing.T) {
	p := NewRoomTimelineProjection()

	if err := p.Apply(bodyEvent("ENV-BODY-1", "ENV-M1", "R1", "U1", "one", 1), 1); err != nil {
		t.Fatalf("Apply body event before post: %v", err)
	}
	if body, retracted, ok := p.LatestBodyReference("ENV-M1"); ok || retracted || body.StreamSeq != 0 {
		t.Fatalf("LatestBody before post = (%v, %v, %v), want not found", body, retracted, ok)
	}

	if err := p.Apply(bodylessPostedEvent("ENV-M1", "R1", "U1", 2), 2); err != nil {
		t.Fatalf("Apply post: %v", err)
	}
	if got := p.RoomEventCount("R1"); got != 1 {
		t.Fatalf("RoomEventCount = %d, want 1 (body event stays private)", got)
	}
	if _, ok := p.Get("ENV-BODY-1"); ok {
		t.Fatal("private body event should not be returned by Get")
	}
	body, retracted, ok := p.LatestBodyReference("ENV-M1")
	if !ok || retracted || body.StreamSeq != 1 || body.BodyEventID != "ENV-BODY-1" {
		t.Fatalf("LatestBodyReference after post = (%+v, %v, %v), want body sequence 1", body, retracted, ok)
	}
	seqs, current, ok := p.BodyEventSeqs("ENV-M1")
	if !ok || current != 1 || len(seqs) != 1 || seqs[0] != 1 {
		t.Fatalf("BodyEventSeqs = (%v, %d, %v), want ([1], 1, true)", seqs, current, ok)
	}
	if got := p.bodyHistoryLocked("ENV-M1"); got != nil {
		t.Fatalf("first body superseded sequences = %v, want nil", got)
	}

	if err := p.Apply(bodyEvent("ENV-BODY-2", "ENV-M1", "R1", "U1", "two", 3), 3); err != nil {
		t.Fatalf("Apply replacement body event: %v", err)
	}
	body, retracted, ok = p.LatestBodyReference("ENV-M1")
	if !ok || retracted || body.StreamSeq != 3 || body.BodyEventID != "ENV-BODY-2" {
		t.Fatalf("LatestBodyReference after replacement = (%+v, %v, %v), want body sequence 3", body, retracted, ok)
	}
	if got := p.ObsoleteBodyEventSeqs("ENV-M1"); !slices.Equal(got, []uint64{1}) {
		t.Fatalf("ObsoleteBodyEventSeqs active = %v, want [1]", got)
	}
	if got := p.AllObsoleteBodyEventSeqs(); !slices.Equal(got, []uint64{1}) {
		t.Fatalf("AllObsoleteBodyEventSeqs active = %v, want [1]", got)
	}
	if got := p.bodyHistoryLocked("ENV-M1"); !slices.Equal(got, []uint64{1}) {
		t.Fatalf("edited body superseded sequences = %v, want [1]", got)
	}

	if err := p.Apply(retractedEvent("ENV-RETRACT-M1", "ENV-M1", "R1", "U1", "", 4), 4); err != nil {
		t.Fatalf("Apply retraction: %v", err)
	}
	if _, retracted, ok := p.LatestBodyReference("ENV-M1"); !ok || !retracted {
		t.Fatalf("LatestBody after retraction ok=%v retracted=%v, want retracted", ok, retracted)
	}
	if got := p.ObsoleteBodyEventSeqs("ENV-M1"); !slices.Equal(got, []uint64{1, 3}) {
		t.Fatalf("ObsoleteBodyEventSeqs retracted = %v, want [1 3]", got)
	}

	lateBody := bodyEvent("ENV-BODY-LATE", "ENV-M1", "R1", "U1", "late", 5)
	lateBody.GetMessageBody().GetBody().AssetIds = []string{"A-LATE"}
	if err := p.Apply(lateBody, 5); err != nil {
		t.Fatalf("Apply late body after retraction: %v", err)
	}
	if body, retracted, ok := p.LatestBodyReference("ENV-M1"); body.StreamSeq != 0 || !retracted || !ok {
		t.Fatalf("LatestBody after late body = (%v, %v, %v), want retracted", body, retracted, ok)
	}
	if got := p.ObsoleteBodyEventSeqs("ENV-M1"); !slices.Equal(got, []uint64{1, 3, 5}) {
		t.Fatalf("ObsoleteBodyEventSeqs after late body = %v, want [1 3 5]", got)
	}
	if got := p.AllObsoleteBodyEventSeqs(); !slices.Equal(got, []uint64{1, 3, 5}) {
		t.Fatalf("AllObsoleteBodyEventSeqs after late body = %v, want [1 3 5]", got)
	}
	if got := bodyStateForTest(p, "ENV-M1").active(); got {
		t.Fatal("late body reference remained active after retraction")
	}
	if got := p.CurrentRoomAttachmentMessages("R1"); len(got) != 0 {
		t.Fatalf("CurrentRoomAttachmentMessages after late body = %v, want empty", got)
	}
}

func TestRoomTimeline_SnapshotPreservesBodyLifecycle(t *testing.T) {
	p := NewRoomTimelineProjection()
	lateBody := bodyEvent("ENV-BODY-LATE", "ENV-M1", "R1", "U1", "late", 5)
	lateBody.GetMessageBody().GetBody().AssetIds = []string{"A-LATE"}
	applyAll(t, p, []*evtv1.Event{
		bodyEvent("ENV-BODY-1", "ENV-M1", "R1", "U1", "one", 1),
		bodylessPostedEvent("ENV-M1", "R1", "U1", 2),
		bodyEvent("ENV-BODY-2", "ENV-M1", "R1", "U1", "two", 3),
		retractedEvent("ENV-RETRACT-M1", "ENV-M1", "R1", "U1", "", 4),
		lateBody,
	})

	payload, err := p.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	restored := NewRoomTimelineProjection()
	if err := restored.Restore(payload); err != nil {
		t.Fatalf("Restore: %v", err)
	}

	seqs, current, ok := restored.BodyEventSeqs("ENV-M1")
	if !ok || current != 5 || !slices.Equal(seqs, []uint64{1, 3, 5}) {
		t.Fatalf("BodyEventSeqs after restore = (%v, %d, %v), want ([1 3 5], 5, true)", seqs, current, ok)
	}
	if got := restored.ObsoleteBodyEventSeqs("ENV-M1"); !slices.Equal(got, []uint64{1, 3, 5}) {
		t.Fatalf("ObsoleteBodyEventSeqs after restore = %v, want [1 3 5]", got)
	}
	if body, retracted, ok := restored.LatestBodyReference("ENV-M1"); body.StreamSeq != 0 || !retracted || !ok {
		t.Fatalf("LatestBody after restore = (%v, %v, %v), want retracted", body, retracted, ok)
	}
	if got := bodyStateForTest(restored, "ENV-M1").active(); got {
		t.Fatal("restored snapshot retained an active late body reference after retraction")
	}
	if got := restored.CurrentRoomAttachmentMessages("R1"); len(got) != 0 {
		t.Fatalf("CurrentRoomAttachmentMessages after restore = %v, want empty", got)
	}
}

func bodyStateForTest(p *RoomTimelineProjection, eventID string) timelineBodyState {
	state, _ := p.bodyStateLocked(eventID)
	return state
}

func TestRoomTimeline_OrphanEditHistoryAndBodyAuthorSurviveRestore(t *testing.T) {
	p := NewRoomTimelineProjection()
	for sequence, event := range []*evtv1.Event{
		bodyEvent("B1", "M1", "R1", "U2", "first", 1),
		bodyEvent("B2", "M1", "R1", "U2", "second", 2),
	} {
		if err := p.Apply(event, uint64(sequence+1)); err != nil {
			t.Fatalf("Apply sequence %d: %v", sequence+1, err)
		}
	}
	orphanPayload, err := p.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot orphan history: %v", err)
	}
	restoredOrphan := NewRoomTimelineProjection()
	if err := restoredOrphan.Restore(orphanPayload); err != nil {
		t.Fatalf("Restore orphan history: %v", err)
	}
	for _, projection := range []*RoomTimelineProjection{p, restoredOrphan} {
		if err := projection.Apply(bodylessPostedEvent("M1", "R1", "U1", 3), 3); err != nil {
			t.Fatalf("Apply post: %v", err)
		}
		if err := projection.Apply(bodyEvent("B3", "M1", "R1", "U2", "third", 4), 4); err != nil {
			t.Fatalf("Apply third body: %v", err)
		}
	}
	payload, err := p.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot indexed history: %v", err)
	}
	restored := NewRoomTimelineProjection()
	if err := restored.Restore(payload); err != nil {
		t.Fatalf("Restore indexed history: %v", err)
	}
	for _, projection := range []*RoomTimelineProjection{p, restoredOrphan, restored} {
		seqs, current, ok := projection.BodyEventSeqs("M1")
		if !ok || current != 4 || !slices.Equal(seqs, []uint64{1, 2, 4}) {
			t.Fatalf("BodyEventSeqs = (%v, %d, %v), want ([1 2 4], 4, true)", seqs, current, ok)
		}
		if got := projection.ObsoleteBodyEventSeqs("M1"); !slices.Equal(got, []uint64{1, 2}) {
			t.Fatalf("ObsoleteBodyEventSeqs = %v, want [1 2]", got)
		}
		body, retracted, ok := projection.LatestBodyReference("M1")
		if !ok || retracted || body.AuthorID != "U2" || body.BodyEventID != "B3" {
			t.Fatalf("LatestBodyReference = (%+v, %v, %v), want B3 by U2", body, retracted, ok)
		}
	}
}

func TestRoomTimeline_InterleavedBodyHistoriesStayWithTheirMessages(t *testing.T) {
	p := NewRoomTimelineProjection()
	applyAll(t, p, []*evtv1.Event{
		bodyEvent("B1", "M1", "R1", "U1", "first R1 body", 1),
		bodyEvent("B2", "M2", "R2", "U2", "first R2 body", 2),
		bodyEvent("B3", "M1", "R1", "U1", "second R1 body", 3),
		bodylessPostedEvent("M2", "R2", "U2", 4),
		bodylessPostedEvent("M1", "R1", "U1", 5),
		bodyEvent("B4", "M2", "R2", "U2", "second R2 body", 6),
		bodyEvent("B5", "M1", "R1", "U1", "third R1 body", 7),
	})
	payload, err := p.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	restored := NewRoomTimelineProjection()
	if err := restored.Restore(payload); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	for _, projection := range []*RoomTimelineProjection{p, restored} {
		for _, tc := range []struct {
			messageID string
			roomID    string
			authorID  string
			bodyID    string
			sequences []uint64
			obsolete  []uint64
		}{
			{"M1", "R1", "U1", "B5", []uint64{1, 3, 7}, []uint64{1, 3}},
			{"M2", "R2", "U2", "B4", []uint64{2, 6}, []uint64{2}},
		} {
			body, retracted, ok := projection.LatestBodyReference(tc.messageID)
			if !ok || retracted || body.RoomID != tc.roomID || body.AuthorID != tc.authorID || body.BodyEventID != tc.bodyID {
				t.Fatalf("LatestBodyReference(%s) = (%+v, %v, %v)", tc.messageID, body, retracted, ok)
			}
			seqs, current, ok := projection.BodyEventSeqs(tc.messageID)
			if !ok || current != tc.sequences[len(tc.sequences)-1] || !slices.Equal(seqs, tc.sequences) {
				t.Fatalf("BodyEventSeqs(%s) = (%v, %d, %v), want %v", tc.messageID, seqs, current, ok, tc.sequences)
			}
			if got := projection.ObsoleteBodyEventSeqs(tc.messageID); !slices.Equal(got, tc.obsolete) {
				t.Fatalf("ObsoleteBodyEventSeqs(%s) = %v, want %v", tc.messageID, got, tc.obsolete)
			}
		}
		shred := &evtv1.Event{
			Id: "SHRED-U1", CreatedAt: timestamppb.New(fixedTime(8)),
			Event: &evtv1.Event_UserKeyShredded{
				UserKeyShredded: &evtv1.UserKeyShreddedEvent{UserId: "U1"},
			},
		}
		if err := projection.Apply(shred, 8); err != nil {
			t.Fatalf("Apply U1 shred: %v", err)
		}
		if _, retracted, ok := projection.LatestBodyReference("M1"); !ok || !retracted {
			t.Fatal("M1 remained readable after its author's key was shredded")
		}
		if body, retracted, ok := projection.LatestBodyReference("M2"); !ok || retracted || body.BodyEventID != "B4" {
			t.Fatalf("unrelated M2 changed after U1 shred: (%+v, %v, %v)", body, retracted, ok)
		}
		if got := projection.ObsoleteBodyEventSeqs("M1"); !slices.Equal(got, []uint64{1, 3, 7}) {
			t.Fatalf("obsolete M1 bodies after U1 shred = %v, want [1 3 7]", got)
		}
		obsolete := projection.AllObsoleteBodyEventSeqs()
		slices.Sort(obsolete)
		if !slices.Equal(obsolete, []uint64{1, 2, 3, 7}) {
			t.Fatalf("all obsolete bodies after U1 shred = %v, want [1 2 3 7]", obsolete)
		}
	}
}

func TestRoomTimeline_SnapshotPreservesVisibleThreadingModeChanges(t *testing.T) {
	p := NewRoomTimelineProjection()
	event := &evtv1.Event{
		Id:      "THREADING-MODE-CHANGED",
		ActorId: "U1",
		Event: &evtv1.Event_RoomThreadingModeChanged{
			RoomThreadingModeChanged: &evtv1.RoomThreadingModeChangedEvent{
				RoomId: "R1", ThreadingMode: evtv1.RoomThreadingMode_ROOM_THREADING_MODE_REQUIRED,
			},
		},
	}
	if err := p.Apply(event, 41); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	payload, err := p.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	restored := NewRoomTimelineProjection()
	if err := restored.Restore(payload); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	events := restored.RoomEvents("R1", 10, 0)
	if len(events) != 1 || events[0].EventID != event.GetId() {
		t.Fatalf("restored room events = %+v, want threading mode change", events)
	}
}

func TestRoomTimeline_LatestOriginalPostIndexSurvivesMutationAndRestore(t *testing.T) {
	p := NewRoomTimelineProjection()
	applyAll(t, p, []*evtv1.Event{
		postedEvent(postedOpts{envelopeID: "M1", roomID: "R1", actorID: "U1", at: 1}),
		postedEvent(postedOpts{envelopeID: "ECHO", roomID: "R1", actorID: "U1", echoOfEventID: "M1", at: 2}),
		editedEvent("EDIT", "M1", "R1", "U1", "edited", 3),
		retractedEvent("RETRACT", "M1", "R1", "U1", "", 4),
		postedEvent(postedOpts{envelopeID: "M2", roomID: "R2", actorID: "U1", at: 5}),
		postedEvent(postedOpts{envelopeID: "M3", roomID: "R1", actorID: "U2", at: 6}),
	})

	if got, ok := p.LatestRootPostAt("R1", "U1"); !ok || !got.Equal(fixedTime(1)) {
		t.Fatalf("latest R1/U1 post = (%v, %v), want %v", got, ok, fixedTime(1))
	}
	if got, ok := p.LatestRootPostAt("R2", "U1"); !ok || !got.Equal(fixedTime(5)) {
		t.Fatalf("latest R2/U1 post = (%v, %v), want %v", got, ok, fixedTime(5))
	}
	if got, ok := p.LatestRootPostAt("R1", "U2"); !ok || !got.Equal(fixedTime(6)) {
		t.Fatalf("latest R1/U2 post = (%v, %v), want %v", got, ok, fixedTime(6))
	}

	payload, err := p.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	restored := NewRoomTimelineProjection()
	if err := restored.Restore(payload); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if got, ok := restored.LatestRootPostAt("R1", "U1"); !ok || !got.Equal(fixedTime(1)) {
		t.Fatalf("restored latest R1/U1 post = (%v, %v), want %v", got, ok, fixedTime(1))
	}
}

func TestRoomTimeline_IndependentSlowModeReadsRestore(t *testing.T) {
	p := NewRoomTimelineProjection()
	imported := postedEvent(postedOpts{envelopeID: "IMPORT", roomID: "R", actorID: "U", inThread: "ROOT", at: 8})
	imported.GetMessagePosted().HistoricalImport = true
	threads := NewThreadProjection()
	facts := []*evtv1.Event{
		postedEvent(postedOpts{envelopeID: "ROOT", roomID: "R", actorID: "U", at: 1}),
		postedEvent(postedOpts{envelopeID: "OTHER", roomID: "R", actorID: "U", at: 2}),
		postedEvent(postedOpts{envelopeID: "REPLY", roomID: "R", actorID: "U", inThread: "ROOT", at: 3}),
		postedEvent(postedOpts{envelopeID: "ECHO", roomID: "R", actorID: "U", echoOfEventID: "REPLY", echoFromThreadRootEventID: "ROOT", at: 4}),
		editedEvent("EDIT", "REPLY", "R", "U", "edited", 5),
		retractedEvent("DELETE", "REPLY", "R", "U", "", 6),
		imported,
		postedEvent(postedOpts{envelopeID: "PEER", roomID: "R", actorID: "V", inThread: "ROOT", at: 9}),
		retractedEvent("DELETE-ROOT", "ROOT", "R", "U", "", 10),
	}
	applyAll(t, p, facts)
	for i, fact := range facts {
		if err := threads.Apply(fact, uint64(i+1)); err != nil {
			t.Fatal(err)
		}
	}
	check := func(p *RoomTimelineProjection, threads *ThreadProjection) {
		t.Helper()
		root, ok := p.LatestRootPostAt("R", "U")
		if !ok || !root.Equal(fixedTime(2)) {
			t.Fatalf("root timestamp = %v", root)
		}
		thread, ok := threads.latestPostAt(p, "R", "ROOT", "U")
		if !ok || !thread.Equal(fixedTime(3)) {
			t.Fatalf("thread timestamp = %v", thread)
		}
		other, ok := threads.latestPostAt(p, "R", "OTHER", "U")
		if !ok || !other.Equal(fixedTime(2)) {
			t.Fatalf("other thread timestamp = %v", other)
		}
		for _, query := range [][3]string{{"WRONG", "ROOT", "U"}, {"R", "ROOT", "ABSENT"}, {"R", "UNKNOWN", "U"}, {"R", "IMPORT", "U"}, {"R", "EDIT", "U"}} {
			if _, ok := threads.latestPostAt(p, query[0], query[1], query[2]); ok {
				t.Fatalf("unexpected cooldown for %v", query)
			}
		}
	}
	check(p, threads)
	data, err := p.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	restored := NewRoomTimelineProjection()
	if err := restored.Restore(data); err != nil {
		t.Fatal(err)
	}
	threadData, err := threads.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	restoredThreads := NewThreadProjection()
	if err := restoredThreads.Restore(threadData); err != nil {
		t.Fatal(err)
	}
	check(restored, restoredThreads)
}

func TestRoomTimeline_MessageDeletedAtTracksRetractionsAndEchoes(t *testing.T) {
	p := NewRoomTimelineProjection()
	root := postedEvent(postedOpts{envelopeID: "ENV-ROOT", roomID: "R1", actorID: "U1", at: 1})
	reply := postedEvent(postedOpts{
		envelopeID: "ENV-REPLY",
		roomID:     "R1",
		actorID:    "U2",
		inReplyTo:  "ENV-ROOT",
		inThread:   "ENV-ROOT",
		at:         2,
	})
	echo := postedEvent(postedOpts{
		envelopeID:                "ENV-ECHO",
		roomID:                    "R1",
		actorID:                   "U2",
		echoOfEventID:             "ENV-REPLY",
		echoFromThreadRootEventID: "ENV-ROOT",
		at:                        3,
	})
	applyAll(t, p, []*evtv1.Event{
		bodyEvent("BODY-ROOT", "ENV-ROOT", "R1", "U1", "root", 1),
		root,
		bodyEvent("BODY-REPLY", "ENV-REPLY", "R1", "U2", "reply", 2),
		reply,
		bodyEvent("BODY-ECHO", "ENV-ECHO", "R1", "U2", "reply", 3),
		echo,
		retractedEvent("RETRACT-REPLY", "ENV-REPLY", "R1", "U2", "", 4),
	})

	if _, ok := p.MessageDeletedAt("ENV-ROOT"); ok {
		t.Fatal("active root unexpectedly has tombstone timestamp")
	}
	if got, ok := p.MessageDeletedAt("ENV-REPLY"); !ok || !got.Equal(fixedTime(4)) {
		t.Fatalf("reply tombstoned at = %v/%v, want %v", got, ok, fixedTime(4))
	}
	if got, ok := p.MessageDeletedAt("ENV-ECHO"); !ok || !got.Equal(fixedTime(4)) {
		t.Fatalf("echo inherited tombstoned at = %v/%v, want %v", got, ok, fixedTime(4))
	}

	state := p.MessageHydrationState("ENV-REPLY")
	if !state.HasDeletedAt || !state.DeletedAt.Equal(fixedTime(4)) {
		t.Fatalf("hydration deleted_at = %v/%v, want %v/true", state.DeletedAt, state.HasDeletedAt, fixedTime(4))
	}
	if state.ChannelEchoEventID != "ENV-ECHO" {
		t.Fatalf("hydration channel echo = %q, want ENV-ECHO", state.ChannelEchoEventID)
	}

	applyAll(t, p, []*evtv1.Event{
		retractedEvent("RETRACT-ECHO", "ENV-ECHO", "R1", "U2", "", 5),
	})
	if got := p.MessageHydrationState("ENV-REPLY").ChannelEchoEventID; got != "" {
		t.Fatalf("hydration channel echo after echo retraction = %q, want empty", got)
	}
	if state.ChannelEchoEventID != "ENV-ECHO" {
		t.Fatalf("detached hydration state changed to %q, want ENV-ECHO", state.ChannelEchoEventID)
	}
}

func TestRoomTimeline_MessageDeletedAtUsesUserKeyShredRequestTime(t *testing.T) {
	p := NewRoomTimelineProjection()
	applyAll(t, p, []*evtv1.Event{
		bodyEvent("BODY-M1", "ENV-M1", "R1", "U1", "message", 1),
		postedEvent(postedOpts{envelopeID: "ENV-M1", roomID: "R1", actorID: "U1", at: 1}),
		{
			Id:        "SHRED-U1",
			CreatedAt: timestamppb.New(fixedTime(5)),
			Event: &evtv1.Event_UserKeyShreddingRequested{
				UserKeyShreddingRequested: &evtv1.UserKeyShreddingRequestedEvent{UserId: "U1"},
			},
		},
	})

	if got, ok := p.MessageDeletedAt("ENV-M1"); !ok || !got.Equal(fixedTime(5)) {
		t.Fatalf("tombstoned at = %v/%v, want key shred time %v", got, ok, fixedTime(5))
	}
}

func TestRoomTimeline_MessageDeletedAtHandlesKeyShredBeforeMessageReplay(t *testing.T) {
	p := NewRoomTimelineProjection()
	applyAll(t, p, []*evtv1.Event{
		{
			Id:        "SHRED-U1",
			CreatedAt: timestamppb.New(fixedTime(5)),
			Event: &evtv1.Event_UserKeyShredded{
				UserKeyShredded: &evtv1.UserKeyShreddedEvent{UserId: "U1"},
			},
		},
		bodyEvent("BODY-M1", "ENV-M1", "R1", "U1", "message", 1),
		postedEvent(postedOpts{envelopeID: "ENV-M1", roomID: "R1", actorID: "U1", at: 1}),
	})

	if got, ok := p.MessageDeletedAt("ENV-M1"); !ok || !got.Equal(fixedTime(5)) {
		t.Fatalf("tombstoned at = %v/%v, want prior key shred time %v", got, ok, fixedTime(5))
	}
	if _, retracted, ok := p.LatestBodyReference("ENV-M1"); !ok || !retracted {
		t.Fatalf("LatestBody after prior key shred ok=%v retracted=%v, want retracted", ok, retracted)
	}
}

func TestRoomTimeline_MessageDeletedAtKeepsEarliestDeletionFact(t *testing.T) {
	p := NewRoomTimelineProjection()
	applyAll(t, p, []*evtv1.Event{
		bodyEvent("BODY-M1", "ENV-M1", "R1", "U1", "message", 1),
		postedEvent(postedOpts{envelopeID: "ENV-M1", roomID: "R1", actorID: "U1", at: 1}),
		retractedEvent("RETRACT-5", "ENV-M1", "R1", "U1", "", 5),
		retractedEvent("RETRACT-7", "ENV-M1", "R1", "U1", "", 7),
		retractedEvent("RETRACT-3", "ENV-M1", "R1", "U1", "", 3),
	})

	if got, ok := p.MessageDeletedAt("ENV-M1"); !ok || !got.Equal(fixedTime(3)) {
		t.Fatalf("tombstoned at = %v/%v, want earliest deletion time %v", got, ok, fixedTime(3))
	}
}

func TestRoomTimeline_EchoIndexedAfterRetractionInheritsDeletionTime(t *testing.T) {
	p := NewRoomTimelineProjection()
	applyAll(t, p, []*evtv1.Event{
		bodyEvent("BODY-REPLY", "ENV-REPLY", "R1", "U1", "reply", 1),
		postedEvent(postedOpts{envelopeID: "ENV-REPLY", roomID: "R1", actorID: "U1", at: 1}),
		retractedEvent("RETRACT-REPLY", "ENV-REPLY", "R1", "U1", "", 4),
		postedEvent(postedOpts{
			envelopeID:                "ENV-ECHO",
			roomID:                    "R1",
			actorID:                   "U1",
			echoOfEventID:             "ENV-REPLY",
			echoFromThreadRootEventID: "ENV-ROOT",
			at:                        2,
		}),
	})

	if got, ok := p.MessageDeletedAt("ENV-ECHO"); !ok || !got.Equal(fixedTime(4)) {
		t.Fatalf("late echo tombstoned at = %v/%v, want original deletion time %v", got, ok, fixedTime(4))
	}
}

func TestRoomTimeline_RejectsMismatchedMessageBodyEventID(t *testing.T) {
	p := NewRoomTimelineProjection()
	bad := bodyEvent("ENV-BODY-1", "ENV-M1", "R1", "U1", "one", 1)
	bad.GetMessageBody().Body.BodyEventId = "OTHER-BODY"
	applyAll(t, p, []*evtv1.Event{
		bad,
		bodylessPostedEvent("ENV-M1", "R1", "U1", 2),
	})
	if body, retracted, ok := p.LatestBodyReference("ENV-M1"); !ok || retracted || body.StreamSeq != 0 {
		t.Fatalf("LatestBody after mismatched body event = (%+v, %v, %v), want no body", body, retracted, ok)
	}
	if seqs, current, ok := p.BodyEventSeqs("ENV-M1"); !ok || current != 0 || len(seqs) != 0 {
		t.Fatalf("BodyEventSeqs after mismatched body event = (%v, %d, %v), want empty current", seqs, current, ok)
	}
}

func TestRoomTimeline_RetractingEchoHidesEchoOnly(t *testing.T) {
	p := NewRoomTimelineProjection()
	applyAll(t, p, []*evtv1.Event{
		postedEvent(postedOpts{envelopeID: "ENV-ROOT", roomID: "R1", actorID: "U1", body: "root", at: 1}),
		postedEvent(postedOpts{envelopeID: "ENV-REPLY", roomID: "R1", actorID: "U1", body: "reply", inThread: "ENV-ROOT", at: 2}),
		postedEvent(postedOpts{envelopeID: "ENV-ECHO", roomID: "R1", actorID: "U1", body: "reply", echoOfEventID: "ENV-REPLY", echoFromThreadRootEventID: "ENV-ROOT", at: 3}),
		retractedEvent("ENV-RETRACT-ECHO", "ENV-ECHO", "R1", "U1", "", 4),
	})

	if !p.IsHiddenEcho("ENV-ECHO") {
		t.Fatal("echo should be marked hidden")
	}
	visible := p.VisibleRoomTimeline("R1", 10, 0, 0, func(entry *TimelineEntry) bool { return entry.InThreadEventID == "" })
	if got := timelineEventIDs(visible); len(got) != 1 || got[0] != "ENV-ROOT" {
		t.Fatalf("visible room timeline = %v, want only root", got)
	}
	if _, retracted, ok := p.LatestBodyReference("ENV-REPLY"); !ok || retracted {
		t.Fatal("original reply should remain readable after hiding echo")
	}
}

func TestRoomTimeline_DerivedVisibleTimelineSkipsFoldedEntries(t *testing.T) {
	p := NewRoomTimelineProjection()
	applyAll(t, p, []*evtv1.Event{
		postedEvent(postedOpts{envelopeID: "ENV-ROOT", roomID: "R1", actorID: "U1", body: "root", at: 1}),
		postedEvent(postedOpts{envelopeID: "ENV-REPLY", roomID: "R1", actorID: "U1", body: "reply", inThread: "ENV-ROOT", at: 2}),
		postedEvent(postedOpts{envelopeID: "ENV-ECHO", roomID: "R1", actorID: "U1", body: "reply", echoOfEventID: "ENV-REPLY", echoFromThreadRootEventID: "ENV-ROOT", at: 3}),
		editedEvent("ENV-EDIT-ROOT", "ENV-ROOT", "R1", "U1", "root edited", 4),
		retractedEvent("ENV-RETRACT-ECHO", "ENV-ECHO", "R1", "U1", "", 5),
		joinedEvent("ENV-JOIN-U2", "R1", "U2", 6),
	})

	if got := p.RoomEventCount("R1"); got != 2 {
		t.Fatalf("RoomEventCount = %d, want 2 visible entries", got)
	}
	if got := p.VisibleRoomEventCount("R1"); got != 2 {
		t.Fatalf("VisibleRoomEventCount = %d, want 2", got)
	}
	visible := p.VisibleRoomTimeline("R1", 10, 0, 0, nil)
	if got := timelineEventIDs(visible); !slices.Equal(got, []string{"ENV-JOIN-U2", "ENV-ROOT"}) {
		t.Fatalf("derived visible timeline = %v, want join and root only", got)
	}
}

func TestRoomTimeline_CallLifecycleVisibility(t *testing.T) {
	p := NewRoomTimelineProjection()
	applyAll(t, p, []*evtv1.Event{
		postedEvent(postedOpts{envelopeID: "ENV-M1", roomID: "R1", actorID: "U1", body: "root", at: 1}),
		callStartedTimelineEvent("ENV-CALL-STARTED", "R1", "U1", "CALL1", 2),
		callParticipantJoinedTimelineEvent("ENV-CALL-JOINED", "R1", "U1", "CALL1", 3),
		callParticipantLeftTimelineEvent("ENV-CALL-LEFT", "R1", "U1", "CALL1", 4),
		callEndedTimelineEvent("ENV-CALL-ENDED", "R1", "U1", "CALL1", 5),
	})

	if got := p.RoomEventCount("R1"); got != 3 {
		t.Fatalf("RoomEventCount = %d, want 3 visible entries", got)
	}
	if got := p.VisibleRoomEventCount("R1"); got != 3 {
		t.Fatalf("VisibleRoomEventCount = %d, want 3", got)
	}
	visible := p.VisibleRoomTimeline("R1", 10, 0, 0, nil)
	if got := timelineEventIDs(visible); !slices.Equal(got, []string{"ENV-CALL-ENDED", "ENV-CALL-STARTED", "ENV-M1"}) {
		t.Fatalf("derived visible timeline = %v, want call lifecycle and message", got)
	}
}

func TestRoomTimeline_RetractingOriginalTombstonesEchoBody(t *testing.T) {
	p := NewRoomTimelineProjection()
	applyAll(t, p, []*evtv1.Event{
		postedEvent(postedOpts{envelopeID: "ENV-ROOT", roomID: "R1", actorID: "U1", body: "root", at: 1}),
		postedEvent(postedOpts{envelopeID: "ENV-REPLY", roomID: "R1", actorID: "U1", body: "reply", inThread: "ENV-ROOT", at: 2}),
		postedEvent(postedOpts{envelopeID: "ENV-ECHO", roomID: "R1", actorID: "U1", body: "reply", echoOfEventID: "ENV-REPLY", echoFromThreadRootEventID: "ENV-ROOT", at: 3}),
		retractedEvent("ENV-RETRACT-REPLY", "ENV-REPLY", "R1", "U1", "", 4),
	})

	if p.IsHiddenEcho("ENV-ECHO") {
		t.Fatal("echo should stay visible when original is retracted")
	}
	visible := p.VisibleRoomTimeline("R1", 10, 0, 0, func(entry *TimelineEntry) bool { return entry.InThreadEventID == "" })
	if got := timelineEventIDs(visible); len(got) != 2 || got[0] != "ENV-ECHO" || got[1] != "ENV-ROOT" {
		t.Fatalf("visible room timeline = %v, want echo and root", got)
	}
	if _, retracted, ok := p.LatestBodyReference("ENV-ECHO"); !ok || !retracted {
		t.Fatal("echo body should read as retracted when original is retracted")
	}
}

func TestRoomTimeline_VisibleRoomTimelineAroundUsesVisibleIndex(t *testing.T) {
	p := NewRoomTimelineProjection()
	applyAll(t, p, []*evtv1.Event{
		postedEvent(postedOpts{envelopeID: "M1", roomID: "R1", actorID: "U1", body: "1", at: 1}),
		postedEvent(postedOpts{envelopeID: "REPLY-M1", roomID: "R1", actorID: "U1", body: "reply", inThread: "M1", at: 2}),
		postedEvent(postedOpts{envelopeID: "M2", roomID: "R1", actorID: "U1", body: "2", at: 3}),
		editedEvent("EDIT-M2", "M2", "R1", "U1", "2 edited", 4),
		postedEvent(postedOpts{envelopeID: "M3", roomID: "R1", actorID: "U1", body: "3", at: 5}),
		postedEvent(postedOpts{envelopeID: "M4", roomID: "R1", actorID: "U1", body: "4", at: 6}),
	})

	entries, targetIndex, hasOlder, hasNewer, ok := p.VisibleRoomTimelineAround("R1", "M2", 3, 0, nil)
	if !ok {
		t.Fatal("VisibleRoomTimelineAround ok=false, want true")
	}
	if got := timelineEventIDs(entries); !slices.Equal(got, []string{"M1", "M2", "M3"}) {
		t.Fatalf("around entries = %v, want M1/M2/M3", got)
	}
	if targetIndex != 1 {
		t.Fatalf("targetIndex = %d, want 1", targetIndex)
	}
	if hasOlder {
		t.Fatal("hasOlder = true, want false")
	}
	if !hasNewer {
		t.Fatal("hasNewer = false, want true")
	}
}

func TestRoomTimeline_AdminProjectionEstimateCoversDerivedIndexes(t *testing.T) {
	p := NewRoomTimelineProjection()
	post := postedEvent(postedOpts{envelopeID: "ENV-M1", roomID: "R1", actorID: "U1", body: "1", at: 1})
	applyAll(t, p, []*evtv1.Event{
		post,
		bodyEventWithAssets("ENV-BODY-M1", "ENV-M1", "R1", "U1", "1 edited", []string{"A-video"}, 2),
		bodyEventWithAssets("ENV-BODY-M1-2", "ENV-M1", "R1", "U1", "1 edited again", []string{"A-video"}, 3),
		postedEvent(postedOpts{envelopeID: "ENV-REPLY", roomID: "R1", actorID: "U2", body: "reply", inThread: "ENV-M1", at: 6}),
		postedEvent(postedOpts{envelopeID: "ENV-ECHO", roomID: "R1", actorID: "U2", body: "echo", echoOfEventID: "ENV-REPLY", echoFromThreadRootEventID: "ENV-M1", at: 7}),
		retractedEvent("ENV-RETRACT-ECHO", "ENV-ECHO", "R1", "U2", "", 8),
		{
			Id:        "ENV-PIN-M1",
			ActorId:   "U1",
			CreatedAt: timestamppb.New(fixedTime(9)),
			Event: &evtv1.Event_MessagePinned{
				MessagePinned: &evtv1.MessagePinnedEvent{RoomId: "R1", MessageEventId: "ENV-M1"},
			},
		},
	})

	entries, bytes, metrics := p.adminProjectionEstimate()
	if entries == 0 || bytes == 0 {
		t.Fatalf("adminProjectionEstimate entries=%d bytes=%d, want non-zero", entries, bytes)
	}
	for _, name := range []string{
		"event_id_retained_entries",
		"message_posts_by_room_index",
		"applied_event_ids",
		"body_state_index",
		"superseded_body_event_seqs",
		"hidden_echoes",
		"tombstoned_at_index",
		"pinned_messages",
		"latest_pin_by_room",
	} {
		metric := projectionMetricByName(metrics, name)
		if metric == nil {
			t.Fatalf("missing metric %q", name)
		}
		if metric.Value == 0 {
			t.Fatalf("metric %q value = 0, want non-zero", name)
		}
		// Reply rows are already included in timeline_entries bytes; the
		// retained-entry metric counts them without charging them twice.
		if metric.Bytes == 0 && name != "event_id_retained_entries" {
			t.Fatalf("metric %q bytes = 0, want non-zero", name)
		}
	}
	retainedEntries := projectionMetricByName(metrics, "event_id_retained_entries")
	if retainedEntries.Value != 1 {
		t.Fatalf("event_id_retained_entries value = %d, want 1 thread reply retained only by event ID", retainedEntries.Value)
	}
	messagePostIndex := projectionMetricByName(metrics, "message_posts_by_room_index")
	if messagePostIndex.Value != 3 {
		t.Fatalf("message_posts_by_room_index value = %d, want 3 indexed message posts", messagePostIndex.Value)
	}
}

func TestRoomTimeline_Idempotency(t *testing.T) {
	p := NewRoomTimelineProjection()
	e := postedEvent(postedOpts{envelopeID: "ENV-M1", eventID: "M1", roomID: "R1", actorID: "U1", at: 1})
	if err := p.Apply(e, 1); err != nil {
		t.Fatalf("first Apply: %v", err)
	}
	if err := p.Apply(e, 1); err != nil {
		t.Fatalf("second Apply: %v", err)
	}
	if got := p.RoomEventCount("R1"); got != 1 {
		t.Errorf("RoomEventCount after duplicate Apply = %d, want 1", got)
	}
}

func TestRoomTimeline_NonRoomEventsSkipped(t *testing.T) {
	// ServerMemberDeletedEvent is in the proto's "Room membership" block
	// (oneof tag 320) but carries no room_id. It's published to
	// server.member.> in practice, never to evt.room.>, but if one ever
	// slipped through the filter, roomIDOfEvent would return "" and the
	// entry would be skipped rather than crashing.
	p := NewRoomTimelineProjection()
	stray := &evtv1.Event{
		Id:        "ENV-STRAY",
		CreatedAt: timestamppb.New(fixedTime(1)),
		Event: &evtv1.Event_ServerMemberDeleted{
			ServerMemberDeleted: &evtv1.ServerMemberDeletedEvent{UserId: "U1"},
		},
	}
	if err := p.Apply(stray, 1); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if got := p.RoomEventCount("R1"); got != 0 {
		t.Errorf("non-room event should not land in any room timeline, got count=%d", got)
	}
}

func TestRoomTimeline_IgnoredRoomEventsDoNotRetainIdempotencyIDs(t *testing.T) {
	p := NewRoomTimelineProjection()
	ignored := []*evtv1.Event{
		{
			Id:        "ENV-REACTION",
			CreatedAt: timestamppb.New(fixedTime(1)),
			Event: &evtv1.Event_ReactionAdded{
				ReactionAdded: &evtv1.ReactionAddedEvent{RoomId: "R1", MessageEventId: "M1", Emoji: "wave"},
			},
		},
		{
			Id:        "ENV-CALL",
			CreatedAt: timestamppb.New(fixedTime(2)),
			Event: &evtv1.Event_VoiceCallParticipantJoined{
				VoiceCallParticipantJoined: &evtv1.CallParticipantJoinedEvent{RoomId: "R1", CallId: "C1"},
			},
		},
	}

	applyAll(t, p, ignored)
	if got := len(p.replayGuard.retainedEventIDs()); got != 0 {
		t.Fatalf("appliedEventIDs after ignored events = %d, want 0", got)
	}
	if got := p.RoomEventCount("R1"); got != 0 {
		t.Fatalf("RoomEventCount after ignored events = %d, want 0", got)
	}
	if got := p.eventIDs.Len(); got != 0 {
		t.Fatalf("event IDs after ignored events = %d, want 0", got)
	}
}

func TestRoomTimeline_HandledEventsRemainIdempotent(t *testing.T) {
	p := NewRoomTimelineProjection()
	event := &evtv1.Event{
		Id:        "ENV-MESSAGE",
		ActorId:   "U1",
		CreatedAt: timestamppb.New(fixedTime(1)),
		Event: &evtv1.Event_MessagePosted{
			MessagePosted: &evtv1.MessagePostedEvent{RoomId: "R1"},
		},
	}

	if err := p.Apply(event, 1); err != nil {
		t.Fatalf("Apply first: %v", err)
	}
	if err := p.Apply(event, 2); err != nil {
		t.Fatalf("Apply duplicate: %v", err)
	}
	p.CompleteStartupReplay()
	if err := p.Apply(event, 3); err != nil {
		t.Fatalf("Apply duplicate after replay: %v", err)
	}
	if got := len(p.replayGuard.retainedEventIDs()); got != 1 {
		t.Fatalf("appliedEventIDs after duplicate message = %d, want 1", got)
	}
	if got := p.RoomEventCount("R1"); got != 1 {
		t.Fatalf("RoomEventCount after duplicate message = %d, want 1", got)
	}
	if !p.replayGuard.compatibilityMode {
		t.Fatal("duplicate replay did not retain compatibility mode")
	}
}

func TestRoomTimeline_SubjectFilter(t *testing.T) {
	subjects := NewRoomTimelineProjection().Subjects()
	want := map[string]bool{
		evtstream.RoomSubjectFilter():                                           true,
		evtstream.UserEventTypeFilter(evtstream.EventUserKeyShreddingRequested): true,
		evtstream.UserEventTypeFilter(evtstream.EventUserKeyShredded):           true,
	}
	if len(subjects) != len(want) {
		t.Fatalf("expected %d subject filters, got %d", len(want), len(subjects))
	}
	for subject := range want {
		if !slices.Contains(subjects, subject) {
			t.Errorf("missing subject filter %q", subject)
		}
	}
	if slices.Contains(subjects, evtstream.UserSubjectFilter()) {
		t.Errorf("unexpected broad user subject filter %q", evtstream.UserSubjectFilter())
	}
}

// =============================================================================
// Helpers for assertion noise
// =============================================================================

func projectionMetricByName(metrics []ProjectionAdminMetric, name string) *ProjectionAdminMetric {
	for i := range metrics {
		if metrics[i].Name == name {
			return &metrics[i]
		}
	}
	return nil
}

// This test does not call t.Parallel: testing.AllocsPerRun counts allocations
// of the whole process, so concurrent tests would change the result.
func TestRoomTimeline_KeyShreddingDoesNotAllocatePerRow(t *testing.T) {
	p := NewRoomTimelineProjection()
	events := []*evtv1.Event{roomCreatedTimelineEvent("ROOM", "R1", "room", 1)}
	for i := range 500 {
		events = append(events, postedEvent(postedOpts{envelopeID: fmt.Sprintf("M%d", i), roomID: "R1", actorID: "AUTHOR", at: i + 2}))
	}
	events = append(events, postedEvent(postedOpts{envelopeID: "SHREDDED-POST", roomID: "R1", actorID: "SHREDDED", at: 600}))
	applyAll(t, p, events)

	p.Lock()
	p.applyUserKeyShreddedLocked("SHREDDED", fixedTime(700))
	allocs := testing.AllocsPerRun(10, func() {
		p.applyUserKeyShreddedLocked("SHREDDED", fixedTime(700))
	})
	p.Unlock()

	// Repeating the shred touches only the shredded author's single post.
	if allocs > 2 {
		t.Fatalf("key shredding allocated %.0f times per run, want a constant independent of timeline size", allocs)
	}
	if !p.MessageTombstoned("SHREDDED-POST") {
		t.Fatal("shredded author's post is not tombstoned")
	}
	if p.MessageTombstoned("M0") {
		t.Fatal("another author's post was tombstoned")
	}
}

func TestRoomTimeline_LastPostedMessageTimes(t *testing.T) {
	p := NewRoomTimelineProjection()
	assertTimes := func(p *RoomTimelineProjection, message, root time.Time) {
		t.Helper()
		gotMessage, gotRoot := p.LastPostedMessageTimes("R1", 0, nil)
		if !gotMessage.Equal(message) || !gotRoot.Equal(root) {
			t.Fatalf("posting times = %v / %v, want %v / %v", gotMessage, gotRoot, message, root)
		}
	}
	assertTimes(p, time.Time{}, time.Time{})
	applyAll(t, p, []*evtv1.Event{
		postedEvent(postedOpts{envelopeID: "root", roomID: "R1", actorID: "U1", at: 1}),
		postedEvent(postedOpts{envelopeID: "reply", roomID: "R1", actorID: "U2", inThread: "root", at: 2}),
	})
	assertTimes(p, fixedTime(2), fixedTime(1))
	imported := postedEvent(postedOpts{envelopeID: "import", roomID: "R1", actorID: "U1", at: 5})
	imported.GetMessagePosted().HistoricalImport = true
	for i, event := range []*evtv1.Event{
		editedEvent("edit", "reply", "R1", "U2", "edited", 3),
		retractedEvent("retract", "reply", "R1", "U2", "", 4),
		imported,
	} {
		if err := p.Apply(event, uint64(i+3)); err != nil {
			t.Fatal(err)
		}
	}
	assertTimes(p, fixedTime(2), fixedTime(1))
	for i, event := range []*evtv1.Event{
		postedEvent(postedOpts{envelopeID: "echo", roomID: "R1", actorID: "U2", echoOfEventID: "reply", echoFromThreadRootEventID: "root", at: 6}),
		retractedEvent("hide-echo", "echo", "R1", "U2", "", 7),
	} {
		if err := p.Apply(event, uint64(i+6)); err != nil {
			t.Fatal(err)
		}
	}
	assertTimes(p, fixedTime(6), fixedTime(6))
	data, err := p.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	restored := NewRoomTimelineProjection()
	if err := restored.Restore(data); err != nil {
		t.Fatal(err)
	}
	assertTimes(restored, fixedTime(6), fixedTime(6))
	if err := restored.Apply(postedEvent(postedOpts{envelopeID: "tail", roomID: "R1", actorID: "U1", inThread: "root", at: 8}), 8); err != nil {
		t.Fatal(err)
	}
	assertTimes(restored, fixedTime(8), fixedTime(6))
}

func TestRoomTimeline_LastPostedMessageTimesVisibility(t *testing.T) {
	p := NewRoomTimelineProjection()
	imported := postedEvent(postedOpts{envelopeID: "import", roomID: "R1", actorID: "U1", at: 5})
	imported.GetMessagePosted().HistoricalImport = true
	applyAll(t, p, []*evtv1.Event{
		postedEvent(postedOpts{envelopeID: "related", roomID: "R1", actorID: "U1", at: 1}),
		postedEvent(postedOpts{envelopeID: "reply", roomID: "R1", actorID: "U2", inThread: "related", at: 2}),
		postedEvent(postedOpts{envelopeID: "unrelated", roomID: "R1", actorID: "U1", at: 3}),
		postedEvent(postedOpts{envelopeID: "other-reply", roomID: "R1", actorID: "U2", inThread: "unrelated", at: 4}),
		imported,
		editedEvent("edit", "reply", "R1", "U2", "edited", 6),
		retractedEvent("retract", "related", "R1", "U1", "", 7),
	})
	for _, tc := range []struct {
		name, rootID  string
		message, root time.Time
	}{
		{name: "related thread", rootID: "related", message: fixedTime(2), root: fixedTime(1)},
		{name: "other thread", rootID: "unrelated", message: fixedTime(4), root: fixedTime(3)},
		{name: "no relationship", rootID: "absent"},
		{name: "historical import", rootID: "import"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			message, root := p.LastPostedMessageTimes("R1", 0, func(entry *TimelineEntry) bool {
				return entry.ThreadRootEventID == tc.rootID
			})
			if !message.Equal(tc.message) || !root.Equal(tc.root) {
				t.Fatalf("posting times = %v / %v, want %v / %v", message, root, tc.message, tc.root)
			}
		})
	}
}

// LatestPinEventID returns the opaque identity of the latest durable pin fact
// for a room. Unpinning does not move this marker backwards.
func (p *RoomTimelineProjection) LatestPinEventID(roomID string) string {
	p.RLock()
	defer p.RUnlock()
	return p.latestPinByRoom[roomID].PinEventID
}

// PinnedMessages returns one room's active pins in newest-pin-first order.
func (p *RoomTimelineProjection) PinnedMessages(roomID string) []PinnedMessageState {
	pins, _ := p.PinnedMessagesWithLatest(roomID)
	return pins
}

// RoomEvents returns up to `limit` entries from a room's timeline in
// newest-first order, optionally bounded by an exclusive
// stream-sequence cursor (beforeStreamSeq == 0 means "from the
// newest"). It returns detached compact references that callers can inspect
// without holding the projection lock.
//
// Entries are the room-visible timeline; folded state such as edits, reactions,
// thread replies, asset processing, and directly hidden echoes is excluded.
func (p *RoomTimelineProjection) RoomEvents(roomID string, limit int, beforeStreamSeq uint64) []*TimelineEntry {
	if limit <= 0 {
		return nil
	}
	p.RLock()
	defer p.RUnlock()
	entryIndexes := p.byRoom[roomID]
	if len(entryIndexes) == 0 {
		return nil
	}
	out := make([]*TimelineEntry, 0, limit)
	for i := len(entryIndexes) - 1; i >= 0 && len(out) < limit; i-- {
		e := p.entryAtLocked(int(entryIndexes[i]))
		if e == nil {
			continue
		}
		if beforeStreamSeq > 0 && e.StreamSeq >= beforeStreamSeq {
			continue
		}
		out = append(out, e)
	}
	return out
}

// RoomEventCount returns the total number of non-hidden visible timeline
// entries in the room.
func (p *RoomTimelineProjection) RoomEventCount(roomID string) int {
	return p.VisibleRoomEventCount(roomID)
}

// VisibleRoomEventCount returns the total number of room-visible timeline
// entries in the room. Hidden echoes may still be present in the room slice and
// are excluded by the visible timeline readers.
func (p *RoomTimelineProjection) VisibleRoomEventCount(roomID string) int {
	p.RLock()
	defer p.RUnlock()
	n := 0
	for _, idx := range p.byRoom[roomID] {
		entry := p.entryAtLocked(int(idx))
		if !p.visibleEntryLocked(entry, nil) {
			continue
		}
		n++
	}
	return n
}

// Stats returns aggregate counts useful for import/rollout diagnostics.
func (p *RoomTimelineProjection) Stats() (rooms int, entries int, messagePosts int) {
	p.RLock()
	defer p.RUnlock()
	rooms = len(p.byRoom)
	for _, roomEntries := range p.byRoom {
		entries += len(roomEntries)
	}
	for _, roomEntries := range p.messagePostsByRoom {
		messagePosts += len(roomEntries)
	}
	return rooms, entries, messagePosts
}

// MessageDeletedAt returns when the message first became unavailable through
// retraction or account key shredding. Echoes inherit the original message's
// timestamp.
func (p *RoomTimelineProjection) MessageDeletedAt(eventID string) (time.Time, bool) {
	p.RLock()
	defer p.RUnlock()
	return p.messageTombstonedAtLocked(eventID)
}
