package core

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chattocorp/chatto/cli/internal/readmodel"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/nats-io/nats.go/jetstream"
)

func TestChattoCore_CreateRoom(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	// First create a space

	// Create a room
	room, err := core.CreateRoom(ctx, "test-user", KindChannel, "", "General", "General discussion")
	if err != nil {
		t.Fatalf("Failed to create room: %v", err)
	}

	// Verify room was created
	if room.Id == "" {
		t.Error("Room ID should not be empty")
	}
	if KindOfRoom(room) != KindChannel {
		t.Errorf("Room kind = %s, want %s", KindOfRoom(room), KindChannel)
	}
	if room.Name != "General" {
		t.Errorf("Room Name = %s, want General", room.Name)
	}
	if room.Description != "General discussion" {
		t.Errorf("Room Description = %s, want 'General discussion'", room.Description)
	}

	// Verify room can be retrieved
	retrievedRoom, err := core.GetRoom(ctx, KindChannel, room.Id)
	if err != nil {
		t.Fatalf("Failed to retrieve room: %v", err)
	}

	if retrievedRoom.Id != room.Id {
		t.Errorf("Retrieved room ID = %s, want %s", retrievedRoom.Id, room.Id)
	}
}

// TestChattoCore_GetRoomReportsMissesAsErrNotFound pins GetRoom's error
// contract: a missing room and a room of another kind are core.ErrNotFound,
// not a storage error.
func TestChattoCore_GetRoomReportsMissesAsErrNotFound(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	room, err := core.CreateRoom(ctx, "test-user", KindChannel, "", "General", "")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}

	for name, lookup := range map[string]func() error{
		"missing room": func() error { _, err := core.GetRoom(ctx, KindChannel, "R-missing"); return err },
		"other kind":   func() error { _, err := core.GetRoom(ctx, KindDM, room.Id); return err },
	} {
		err := lookup()
		if !errors.Is(err, ErrNotFound) || errors.Is(err, jetstream.ErrKeyNotFound) {
			t.Errorf("%s: GetRoom error = %v, want ErrNotFound and not jetstream.ErrKeyNotFound", name, err)
		}
	}
}

func TestChattoCore_CreateAnnouncementsRoomCommitsDefaultPermissionsWithCreation(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	room, err := core.CreateRoom(ctx, SystemActorID, KindChannel, "", AnnouncementsRoomName, "", WithAnnouncementsRoomDefaults())
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	if got := core.rbacModel.decision(ScopeRoom, room.Id, RoleEveryone, PermMessagePost); got != DecisionDeny {
		t.Fatalf("message.post decision on return = %s, want %s", got, DecisionDeny)
	}
	for _, role := range []string{RoleAdmin, RoleOwner} {
		if got := core.rbacModel.decision(ScopeRoom, room.Id, role, PermMessagePost); got != DecisionAllow {
			t.Fatalf("%s message.post decision on return = %s, want %s", role, got, DecisionAllow)
		}
	}

	created, createdSeq, err := core.EventPublisher.SubjectEvents(
		ctx,
		evtstream.RoomAggregate(room.Id).Subject(evtstream.EventRoomCreated),
	)
	if err != nil {
		t.Fatalf("read RoomCreated event: %v", err)
	}
	denied, deniedSeq, err := core.EventPublisher.SubjectEvents(
		ctx,
		evtstream.RBACScopedAggregate(room.Id).Subject(evtstream.EventRBACPermissionDenied),
	)
	if err != nil {
		t.Fatalf("read room default denial: %v", err)
	}
	granted, grantedSeq, err := core.EventPublisher.SubjectEvents(
		ctx,
		evtstream.RBACScopedAggregate(room.Id).Subject(evtstream.EventRBACPermissionGranted),
	)
	if err != nil {
		t.Fatalf("read room default grant: %v", err)
	}
	added, addedSeq, err := core.EventPublisher.SubjectEvents(
		ctx,
		evtstream.GroupAggregate(room.GetGroupId()).Subject(evtstream.EventRoomAddedToGroup),
	)
	if err != nil {
		t.Fatalf("read room group membership: %v", err)
	}
	if len(created) != 1 || len(added) != 1 || len(denied) != 1 || len(granted) != 2 {
		t.Fatalf("created events = %d, added events = %d, denied events = %d, granted events = %d; want 1, 1, 1, 2", len(created), len(added), len(denied), len(granted))
	}
	// Defaults are ordered by role: admin grant, everyone denial, owner grant.
	if addedSeq != createdSeq+1 || deniedSeq != addedSeq+2 || grantedSeq != deniedSeq+1 {
		t.Fatalf("room creation sequences = created %d, added %d, denied %d, granted %d; want one contiguous batch", createdSeq, addedSeq, deniedSeq, grantedSeq)
	}
}

func TestChattoCore_CreateRoom_NameDoesNotApplyAnnouncementsDefaults(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	room, err := core.CreateRoom(ctx, SystemActorID, KindChannel, "", AnnouncementsRoomName, "")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	if got := core.rbacModel.decision(ScopeRoom, room.Id, RoleEveryone, PermMessagePost); got != DecisionNone {
		t.Fatalf("message.post decision = %s, want %s", got, DecisionNone)
	}
	if got := core.rbacModel.decision(ScopeRoom, room.Id, RoleAdmin, PermMessagePost); got != DecisionNone {
		t.Fatalf("admin message.post decision = %s, want %s", got, DecisionNone)
	}
}

func TestChattoCore_CreateRoom_Validation(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	// First create a space

	t.Run("empty name", func(t *testing.T) {
		_, err := core.CreateRoom(ctx, "test-user", KindChannel, "", "", "Description")
		if err == nil {
			t.Error("Expected error for empty room name")
		}
		if err.Error() != "room name is required" {
			t.Errorf("Expected 'room name is required' error, got: %v", err)
		}
	})

	t.Run("whitespace only name", func(t *testing.T) {
		_, err := core.CreateRoom(ctx, "test-user", KindChannel, "", "   ", "Description")
		if err == nil {
			t.Error("Expected error for whitespace-only room name")
		}
		if err.Error() != "room name is required" {
			t.Errorf("Expected 'room name is required' error, got: %v", err)
		}
	})

	t.Run("name too long", func(t *testing.T) {
		longName := string(make([]byte, 31)) // 31 characters
		for i := range longName {
			longName = longName[:i] + "a" + longName[i+1:]
		}
		_, err := core.CreateRoom(ctx, "test-user", KindChannel, "", longName, "Description")
		if err == nil {
			t.Error("Expected error for room name that is too long")
		}
		if err.Error() != "room name must be 30 characters or less" {
			t.Errorf("Expected 'room name must be 30 characters or less' error, got: %v", err)
		}
	})

	t.Run("description too long", func(t *testing.T) {
		longDesc := string(make([]byte, 501)) // 501 characters
		for i := range longDesc {
			longDesc = longDesc[:i] + "a" + longDesc[i+1:]
		}
		_, err := core.CreateRoom(ctx, "test-user", KindChannel, "", "ValidName", longDesc)
		if err == nil {
			t.Error("Expected error for room description that is too long")
		}
		if err.Error() != "room description must be 500 characters or less" {
			t.Errorf("Expected 'room description must be 500 characters or less' error, got: %v", err)
		}
	})

	t.Run("valid name at max length", func(t *testing.T) {
		maxName := string(make([]byte, 30)) // exactly 30 characters
		for i := range maxName {
			maxName = maxName[:i] + "a" + maxName[i+1:]
		}
		room, err := core.CreateRoom(ctx, "test-user", KindChannel, "", maxName, "Description")
		if err != nil {
			t.Errorf("Expected success for room name at max length, got: %v", err)
		}
		if room == nil {
			t.Error("Expected room to be created")
		}
	})

	t.Run("valid Unicode name at max length", func(t *testing.T) {
		maxName := strings.Repeat("室", RoomNameMaxLength)
		room, err := core.CreateRoom(ctx, "test-user", KindChannel, "", maxName, "Description")
		if err != nil {
			t.Errorf("Expected success for Unicode room name at max length, got: %v", err)
		}
		if room == nil {
			t.Error("Expected room to be created")
		}
	})

	t.Run("Unicode name over max length", func(t *testing.T) {
		_, err := core.CreateRoom(
			ctx,
			"test-user",
			KindChannel,
			"",
			strings.Repeat("室", RoomNameMaxLength+1),
			"Description",
		)
		if err == nil || err.Error() != "room name must be 30 characters or less" {
			t.Errorf("Expected Unicode room name length error, got: %v", err)
		}
	})

	t.Run("valid description at max length", func(t *testing.T) {
		maxDesc := string(make([]byte, 500)) // exactly 500 characters
		for i := range maxDesc {
			maxDesc = maxDesc[:i] + "a" + maxDesc[i+1:]
		}
		room, err := core.CreateRoom(ctx, "test-user", KindChannel, "", "ValidName2", maxDesc)
		if err != nil {
			t.Errorf("Expected success for room description at max length, got: %v", err)
		}
		if room == nil {
			t.Error("Expected room to be created")
		}
	})

	t.Run("name with leading/trailing whitespace is trimmed", func(t *testing.T) {
		room, err := core.CreateRoom(ctx, "test-user", KindChannel, "", "  TrimmedName  ", "Description")
		if err != nil {
			t.Errorf("Expected success, got: %v", err)
		}
		if room.Name != "TrimmedName" {
			t.Errorf("Expected name to be trimmed, got: %s", room.Name)
		}
	})

	t.Run("name is NFC-normalized", func(t *testing.T) {
		room, err := core.CreateRoom(ctx, "test-user", KindChannel, "", "Ku\u0308che", "Description")
		if err != nil {
			t.Errorf("Expected success, got: %v", err)
		}
		if room.Name != "Küche" {
			t.Errorf("Expected NFC-normalized name, got: %q", room.Name)
		}
	})
}

func TestValidateRoomName(t *testing.T) {
	tests := []struct {
		name      string
		input     string
		wantError string
	}{
		{"empty string", "", "room name is required"},
		{"whitespace only", "   ", "room name is required"},
		{"tabs only", "\t\t", "room name is required"},
		{"valid name", "General", ""},
		{"valid name with hyphen", "general-discussion", ""},
		{"valid name with underscore", "general_discussion", ""},
		{"valid mixed case", "GeneralDiscussion", ""},
		{"valid with numbers", "room123", ""},
		{"valid Traditional Chinese (zh-TW)", "繁體中文", ""},
		{"valid German umlauts", "Küche_Über", ""},
		{"valid decomposed umlaut after normalization", "Ku\u0308che", ""},
		{"valid single char", "A", ""},
		{"valid 30 chars", string(make([]byte, 30)), ""}, // will be replaced below
		{"too long 31 chars", string(make([]byte, 31)), "room name must be 30 characters or less"},
		{"valid with spaces", "General Discussion", ""},
		{"valid with slash", "general/discussion", ""},
		{"valid with dot", "general.discussion", ""},
		{"valid with punctuation", "general@discussion!", ""},
		{"valid with emoji", "general 💬", ""},
		{"valid emoji sequence", "Developers 👩‍💻", ""},
		{"valid embedded formatting mark", "room\u200ename", ""},
		{"invalid control", "general\x00discussion", "room name must not contain control characters or line breaks"},
		{"invalid embedded newline", "General\nDiscussion", "room name must not contain control characters or line breaks"},
		{"invalid line separator", "General\u2028Discussion", "room name must not contain control characters or line breaks"},
		{"invalid paragraph separator", "General\u2029Discussion", "room name must not contain control characters or line breaks"},
		{"format-only", "\u200e\u200f", "room name must contain at least one visible character"},
	}

	// Fix the 30-char test case
	for i, tt := range tests {
		if tt.name == "valid 30 chars" {
			validName := ""
			for range 30 {
				validName += "a"
			}
			tests[i].input = validName
		}
		if tt.name == "too long 31 chars" {
			longName := ""
			for range 31 {
				longName += "a"
			}
			tests[i].input = longName
		}
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateRoomName(tt.input)
			if tt.wantError == "" {
				if err != nil {
					t.Errorf("ValidateRoomName(%q) = %v, want nil", tt.input, err)
				}
			} else {
				if err == nil {
					t.Errorf("ValidateRoomName(%q) = nil, want error %q", tt.input, tt.wantError)
				} else if err.Error() != tt.wantError {
					t.Errorf("ValidateRoomName(%q) = %q, want %q", tt.input, err.Error(), tt.wantError)
				}
			}
		})
	}
}

func TestValidateRoomNameInternationalScripts(t *testing.T) {
	validNames := map[string]string{
		"Arabic with Arabic-Indic digits":       "غرفة_١٢٣",
		"Armenian":                              "սենյակ",
		"Traditional Chinese (zh-TW)":           "繁體中文聊天室",
		"Cyrillic":                              "Комната",
		"Deseret supplementary-plane letters":   "𐐀𐐨",
		"Ethiopic":                              "ክፍል",
		"Georgian":                              "ოთახი",
		"Greek":                                 "Δωμάτιο",
		"Hebrew":                                "חדר",
		"Japanese hiragana":                     "ひらがな",
		"Japanese kanji":                        "会議室",
		"Japanese katakana":                     "カタカナ",
		"Korean Hangul":                         "회의실",
		"Latin with Vietnamese diacritics":      "Phòng",
		"Turkish dotted capital I":              "İstanbul",
		"Devanagari decimal digits":             "room_१२३",
		"fullwidth decimal digits":              "部屋１２３",
		"30 supplementary-plane code points":    strings.Repeat("𐐀", RoomNameMaxLength),
		"mixed scripts with allowed separators": "Küche_聊天室-١٢٣",
	}
	for name, input := range validNames {
		t.Run("accepts "+name, func(t *testing.T) {
			if err := ValidateRoomName(input); err != nil {
				t.Errorf("ValidateRoomName(%q) = %v, want nil", input, err)
			}
		})
	}

	flexibleNames := map[string]string{
		"combining mark that remains after NFC": "room\u0338",
		"Devanagari vowel mark":                 "कमरा",
		"emoji sequence":                        "room👩‍💻",
		"left-to-right formatting mark":         "room\u200ename",
		"non-decimal superscript number":        "room²",
		"Thai combining mark":                   "ห้อง",
		"zero-width joiner":                     "room\u200dname",
	}
	for name, input := range flexibleNames {
		t.Run("accepts "+name, func(t *testing.T) {
			if err := ValidateRoomName(input); err != nil {
				t.Errorf("ValidateRoomName(%q) = %v, want nil", input, err)
			}
		})
	}

	t.Run("rejects 31 supplementary-plane code points", func(t *testing.T) {
		input := strings.Repeat("𐐀", RoomNameMaxLength+1)
		err := ValidateRoomName(input)
		if err == nil || err.Error() != "room name must be 30 characters or less" {
			t.Errorf("ValidateRoomName(%q) = %v, want length error", input, err)
		}
	})
}

func TestNormalizeRoomNameInternationalComposition(t *testing.T) {
	tests := map[string]struct {
		input string
		want  string
	}{
		"German umlaut":      {input: "Ku\u0308che", want: "Küche"},
		"Japanese dakuten":   {input: "は\u3099", want: "ば"},
		"Vietnamese accents": {input: "Pho\u0300ng", want: "Phòng"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			if got := normalizeRoomName(tt.input); got != tt.want {
				t.Errorf("normalizeRoomName(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestValidateRoomDescription(t *testing.T) {
	tests := []struct {
		name      string
		input     string
		wantError string
	}{
		{"empty string", "", ""},
		{"valid description", "This is a room for general discussion", ""},
		{"valid 500 chars", "", ""}, // will be replaced below
		{"too long 501 chars", "", "room description must be 500 characters or less"},
	}

	// Fix the test cases with dynamic strings
	for i, tt := range tests {
		if tt.name == "valid 500 chars" {
			validDesc := ""
			for range 500 {
				validDesc += "a"
			}
			tests[i].input = validDesc
		}
		if tt.name == "too long 501 chars" {
			longDesc := ""
			for range 501 {
				longDesc += "a"
			}
			tests[i].input = longDesc
		}
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateRoomDescription(tt.input)
			if tt.wantError == "" {
				if err != nil {
					t.Errorf("ValidateRoomDescription(%q) = %v, want nil", tt.input, err)
				}
			} else {
				if err == nil {
					t.Errorf("ValidateRoomDescription(%q) = nil, want error %q", tt.input, tt.wantError)
				} else if err.Error() != tt.wantError {
					t.Errorf("ValidateRoomDescription(%q) = %q, want %q", tt.input, err.Error(), tt.wantError)
				}
			}
		})
	}
}

func TestChattoCore_GetRoom_NotFound(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	// Create a space first

	_, err := core.GetRoom(ctx, KindChannel, "nonexistent")
	if err == nil {
		t.Error("Expected error when getting nonexistent room")
	}
}

func TestChattoCore_CreateRoom_DuplicateName(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	// Create a space

	// Create first room
	_, err := core.CreateRoom(ctx, "test-user", KindChannel, "", "General", "General discussion")
	if err != nil {
		t.Fatalf("Failed to create first room: %v", err)
	}

	// Try to create another room with the same name
	_, err = core.CreateRoom(ctx, "test-user", KindChannel, "", "General", "Another general room")
	if !errors.Is(err, ErrRoomNameExists) {
		t.Errorf("Expected ErrRoomNameExists, got: %v", err)
	}
}

func TestChattoCore_CreateRoom_ConcurrentDuplicateName(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	successes := make(chan *readmodel.Room, 8)

	for range 8 {
		wg.Go(func() {
			<-start
			room, err := core.CreateRoom(ctx, "test-user", KindChannel, "", "concurrent-name", "")
			if err != nil {
				errs <- err
				return
			}
			successes <- room
		})
	}
	close(start)
	wg.Wait()
	close(errs)
	close(successes)

	if got := len(successes); got != 1 {
		t.Fatalf("concurrent CreateRoom successes = %d, want 1", got)
	}
	for err := range errs {
		if !errors.Is(err, ErrRoomNameExists) {
			t.Fatalf("concurrent CreateRoom error = %v, want ErrRoomNameExists", err)
		}
	}
}

func TestChattoCore_CreateRoom_DuplicateName_WithWhitespace(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	// Create a room
	_, err := core.CreateRoom(ctx, "test-user", KindChannel, "", "General", "General discussion")
	if err != nil {
		t.Fatalf("Failed to create first room: %v", err)
	}

	// Try to create with whitespace around the name - should be trimmed and detected as duplicate
	_, err = core.CreateRoom(ctx, "test-user", KindChannel, "", "  General  ", "With whitespace")
	if err == nil {
		t.Error("Expected error for duplicate name with whitespace")
	}
}

func TestChattoCore_CreateRoom_DuplicateName_CaseInsensitive(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	// Create a room with lowercase
	_, err := core.CreateRoom(ctx, "test-user", KindChannel, "", "general", "General discussion")
	if err != nil {
		t.Fatalf("Failed to create first room: %v", err)
	}

	// Create room with different case - should fail (case-insensitive)
	_, err = core.CreateRoom(ctx, "test-user", KindChannel, "", "General", "General discussion uppercase")
	if !errors.Is(err, ErrRoomNameExists) {
		t.Errorf("Expected ErrRoomNameExists for different case, got: %v", err)
	}

	// Create room with all caps - should also fail
	_, err = core.CreateRoom(ctx, "test-user", KindChannel, "", "GENERAL", "General discussion allcaps")
	if !errors.Is(err, ErrRoomNameExists) {
		t.Errorf("Expected ErrRoomNameExists for all caps, got: %v", err)
	}
}

func TestChattoCore_CreateRoom_DuplicateUnicodeName(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	_, err := core.CreateRoom(ctx, "test-user", KindChannel, "", "Küche", "")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}

	for _, duplicate := range []string{"KÜCHE", "Ku\u0308che"} {
		_, err = core.CreateRoom(ctx, "test-user", KindChannel, "", duplicate, "")
		if !errors.Is(err, ErrRoomNameExists) {
			t.Errorf("CreateRoom(%q) error = %v, want ErrRoomNameExists", duplicate, err)
		}
	}
}

func TestCanonicalRoomNameUsesCompatibilityNormalizationAndCaseFolding(t *testing.T) {
	t.Run("preserves spacing in existing lookup keys", func(t *testing.T) {
		if canonicalRoomName("Team  chat") == canonicalRoomName("Team chat") {
			t.Fatal("existing names must remain distinct")
		}
	})

	t.Run("normalizes composed and decomposed umlauts", func(t *testing.T) {
		if canonicalRoomName("KÜCHE") != canonicalRoomName("Ku\u0308che") {
			t.Fatal("canonicalRoomName should normalize and lowercase equivalent umlauts")
		}
	})

	t.Run("applies full case-fold expansions", func(t *testing.T) {
		if canonicalRoomName("Straße") != canonicalRoomName("STRASSE") {
			t.Fatal("canonicalRoomName should fold sharp s to ss")
		}
	})

	t.Run("collapses compatibility variants", func(t *testing.T) {
		for _, equivalent := range []string{"ｇｅｎｅｒａｌ", "ℊℯ𝓃ℯ𝓇𝒶𝓁"} {
			if canonicalRoomName("general") != canonicalRoomName(equivalent) {
				t.Fatalf("canonicalRoomName(%q) should match general", equivalent)
			}
		}
	})

	t.Run("keeps cross-script homoglyphs distinct", func(t *testing.T) {
		if canonicalRoomName("a") == canonicalRoomName("а") {
			t.Fatal("Latin a and Cyrillic a must remain distinct")
		}
	})
}

func TestChattoCore_CreateRoom_DuplicateCompatibilityName(t *testing.T) {
	for _, tt := range []struct {
		name      string
		first     string
		duplicate string
	}{
		{name: "case fold expansion", first: "Straße", duplicate: "STRASSE"},
		{name: "fullwidth", first: "general", duplicate: "ｇｅｎｅｒａｌ"},
		{name: "styled letters", first: "general", duplicate: "ℊℯ𝓃ℯ𝓇𝒶𝓁"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			core, _ := setupTestCore(t)
			ctx := testContext(t)
			if _, err := core.CreateRoom(ctx, "test-user", KindChannel, "", tt.first, ""); err != nil {
				t.Fatalf("CreateRoom(%q): %v", tt.first, err)
			}
			if _, err := core.CreateRoom(ctx, "test-user", KindChannel, "", tt.duplicate, ""); !errors.Is(err, ErrRoomNameExists) {
				t.Fatalf("CreateRoom(%q) error = %v, want ErrRoomNameExists", tt.duplicate, err)
			}
		})
	}
}

func TestChattoCore_RoomNameExists(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	// Create a space

	// Check non-existent room name
	exists, err := core.RoomNameExists(ctx, KindChannel, "General")
	if err != nil {
		t.Fatalf("Failed to check room name existence: %v", err)
	}
	if exists {
		t.Error("Room name should not exist yet")
	}

	// Create a room
	_, err = core.CreateRoom(ctx, "test-user", KindChannel, "", "General", "General discussion")
	if err != nil {
		t.Fatalf("Failed to create room: %v", err)
	}

	// Check existing room name
	exists, err = core.RoomNameExists(ctx, KindChannel, "General")
	if err != nil {
		t.Fatalf("Failed to check room name existence after creation: %v", err)
	}
	if !exists {
		t.Error("Room name should exist after creation")
	}

	// Check case-insensitive match (lowercase query for uppercase room)
	exists, err = core.RoomNameExists(ctx, KindChannel, "general")
	if err != nil {
		t.Fatalf("Failed to check lowercase room name: %v", err)
	}
	if !exists {
		t.Error("Room name 'general' should match existing 'General' (case-insensitive)")
	}

	// Check case-insensitive match (uppercase query)
	exists, err = core.RoomNameExists(ctx, KindChannel, "GENERAL")
	if err != nil {
		t.Fatalf("Failed to check uppercase room name: %v", err)
	}
	if !exists {
		t.Error("Room name 'GENERAL' should match existing 'General' (case-insensitive)")
	}

	// Check non-existent room name
	exists, err = core.RoomNameExists(ctx, KindChannel, "Random")
	if err != nil {
		t.Fatalf("Failed to check non-existent room name: %v", err)
	}
	if exists {
		t.Error("Non-existent room name should not exist")
	}
}

func TestUpdatePreservesExistingRoomSpacing(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	const id, name = "legacy-spacing", "Team  chat"
	event := newEvent(SystemActorID, roomCreatedEvent(id, name, "", evtv1.RoomKind_ROOM_KIND_CHANNEL))
	if _, err := core.roomModel.appendDirectoryEventually(ctx, core.EventPublisher, evtstream.RoomAggregate(id), event); err != nil {
		t.Fatal(err)
	}
	manager := newRoomManagerForTest(t, ctx, core, "legacy-manager", id)
	updated, err := core.RoomCommands().UpdateRoom(ctx, RoomUpdateInput{
		ActorID: manager, RoomID: id, Name: new(name), Description: new("edited"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != name || updated.Description != "edited" {
		t.Fatal("description edit must keep the original room name")
	}
}

func TestRoomNameSpacing(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	room, err := core.CreateRoom(ctx, "test-user", KindChannel, "", "  Team   chat ", "")
	if err != nil {
		t.Fatal(err)
	}
	if room.Name != "Team chat" {
		t.Fatalf("created name = %q", room.Name)
	}
	manager := newRoomManagerForTest(t, ctx, core, "spacing-manager", room.Id)
	updated, err := core.RoomCommands().UpdateRoom(ctx, RoomUpdateInput{
		ActorID: manager, RoomID: room.Id, Name: new("  Team\u00a0 \u2003plans  "),
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != "Team plans" {
		t.Fatalf("renamed room = %q", updated.Name)
	}
	if _, err := core.CreateRoom(ctx, "test-user", KindChannel, "", "Team  plans", ""); !errors.Is(err, ErrRoomNameExists) {
		t.Fatalf("duplicate name error = %v, want ErrRoomNameExists", err)
	}
}

func TestChattoCore_UpdateRoom_DuplicateName(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	// Create two rooms
	_, err := core.CreateRoom(ctx, "test-user", KindChannel, "", "Room-A", "First room")
	if err != nil {
		t.Fatalf("Failed to create first room: %v", err)
	}
	roomB, err := core.CreateRoom(ctx, "test-user", KindChannel, "", "Room-B", "Second room")
	if err != nil {
		t.Fatalf("Failed to create second room: %v", err)
	}
	managerID := newRoomManagerForTest(t, ctx, core, "duplicate-name-manager", roomB.Id)
	rename := func(name string) error {
		_, err := core.RoomCommands().UpdateRoom(ctx, RoomUpdateInput{
			ActorID: managerID, RoomID: roomB.Id, Name: new(name), Description: new("Updated description"),
		})
		return err
	}

	// Try to rename Room-B to Room-A - should fail
	err = rename("Room-A")
	if !errors.Is(err, ErrRoomNameExists) {
		t.Errorf("Expected ErrRoomNameExists when renaming to existing name, got: %v", err)
	}

	// Try to rename Room-B to "room-a" (case-insensitive match) - should fail
	err = rename("room-a")
	if !errors.Is(err, ErrRoomNameExists) {
		t.Errorf("Expected ErrRoomNameExists for case-insensitive match, got: %v", err)
	}
}

func TestChattoCore_UpdateRoom_SameName_DifferentCase(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	// Create a room
	room, err := core.CreateRoom(ctx, "test-user", KindChannel, "", "General", "General discussion")
	if err != nil {
		t.Fatalf("Failed to create room: %v", err)
	}

	// Update room to same name with different casing - should succeed
	managerID := newRoomManagerForTest(t, ctx, core, "same-name-manager", room.Id)
	updated, err := core.RoomCommands().UpdateRoom(ctx, RoomUpdateInput{
		ActorID: managerID, RoomID: room.Id, Name: new("GENERAL"), Description: new("Updated description"),
	})
	if err != nil {
		t.Fatalf("Expected success when updating to same name with different case, got: %v", err)
	}
	if updated.Name != "GENERAL" {
		t.Errorf("Expected name 'GENERAL', got '%s'", updated.Name)
	}
}

func TestChattoCore_UpdateRoom_PreservesArchived(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	room := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "original-name", "Description")

	if _, err := core.ArchiveRoom(ctx, "test-user", KindChannel, room.Id); err != nil {
		t.Fatalf("Failed to archive room: %v", err)
	}

	managerID := newRoomManagerForTest(t, ctx, core, "archived-room-manager", room.Id)
	updated, err := core.RoomCommands().UpdateRoom(ctx, RoomUpdateInput{
		ActorID: managerID, RoomID: room.Id, Name: new("new-name"), Description: new("New description"),
	})
	if err != nil {
		t.Fatalf("Failed to update room: %v", err)
	}

	if updated.Name != "new-name" {
		t.Errorf("Expected name 'new-name', got '%s'", updated.Name)
	}
	if !updated.Archived {
		t.Error("Expected archived to be preserved as true after UpdateRoom")
	}

	retrieved, err := core.GetRoom(ctx, KindChannel, room.Id)
	if err != nil {
		t.Fatalf("Failed to get room: %v", err)
	}
	if !retrieved.Archived {
		t.Error("Expected archived to persist as true")
	}
}

func TestChattoCore_RoomNameExistsExcluding(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	// Create rooms
	roomA := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "Room-A", "First room")
	roomB := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "Room-B", "Second room")

	// Check if "Room-A" exists excluding roomA - should return false
	exists, err := core.RoomNameExistsExcluding(ctx, KindChannel, "Room-A", roomA.Id)
	if err != nil {
		t.Fatalf("Failed to check: %v", err)
	}
	if exists {
		t.Error("Should not find Room-A when excluding roomA")
	}

	// Check if "Room-A" exists excluding roomB - should return true
	exists, err = core.RoomNameExistsExcluding(ctx, KindChannel, "Room-A", roomB.Id)
	if err != nil {
		t.Fatalf("Failed to check: %v", err)
	}
	if !exists {
		t.Error("Should find Room-A when excluding roomB")
	}

	// Check case-insensitive match with exclusion
	exists, err = core.RoomNameExistsExcluding(ctx, KindChannel, "room-a", roomA.Id)
	if err != nil {
		t.Fatalf("Failed to check: %v", err)
	}
	if exists {
		t.Error("Should not find 'room-a' when excluding roomA (case-insensitive)")
	}
}

func TestChattoCore_DeleteRoom(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	// Create space and room
	room := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "ToDelete", "Will be deleted")

	// Verify room exists
	_, err := core.GetRoom(ctx, KindChannel, room.Id)
	if err != nil {
		t.Fatalf("Room should exist: %v", err)
	}

	// Delete the room
	err = core.roomCommands.DeleteRoom(ctx, "test-user", KindChannel, room.Id)
	if err != nil {
		t.Fatalf("Failed to delete room: %v", err)
	}

	// Verify it's gone
	_, err = core.GetRoom(ctx, KindChannel, room.Id)
	if err == nil {
		t.Error("Expected error when getting deleted room")
	}

	_, deletedSeq, err := core.EventPublisher.SubjectEvents(
		ctx,
		evtstream.RoomAggregate(room.Id).Subject(evtstream.EventRoomDeleted),
	)
	if err != nil {
		t.Fatalf("read RoomDeleted event: %v", err)
	}
	_, removedSeq, err := core.EventPublisher.SubjectEvents(
		ctx,
		evtstream.GroupAggregate(room.GetGroupId()).Subject(evtstream.EventRoomRemovedFromGroup),
	)
	if err != nil {
		t.Fatalf("read RoomRemovedFromGroup event: %v", err)
	}
	if removedSeq != deletedSeq+1 {
		t.Fatalf("room deletion sequences = deleted %d, removed %d; want one contiguous batch", deletedSeq, removedSeq)
	}
}

// TestChattoCore_RoomName_ReuseAfterDelete verifies that deleting a room frees its name
// for reuse. Without index cleanup in DeleteRoom this would leak the name forever.
func TestChattoCore_RoomName_ReuseAfterDelete(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	room, err := core.CreateRoom(ctx, "test-user", KindChannel, "", "general", "")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}

	if err := core.roomCommands.DeleteRoom(ctx, "test-user", KindChannel, room.Id); err != nil {
		t.Fatalf("DeleteRoom: %v", err)
	}

	// Same name (and case-variant) must be available again.
	if _, err := core.CreateRoom(ctx, "test-user", KindChannel, "", "General", ""); err != nil {
		t.Fatalf("re-create after delete should succeed, got: %v", err)
	}
}

// TestChattoCore_RoomName_ReuseAfterRename verifies that renaming a room frees its old
// name so another room can claim it.
func TestChattoCore_RoomName_ReuseAfterRename(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	room, err := core.CreateRoom(ctx, "test-user", KindChannel, "", "old-name", "")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}

	managerID := newRoomManagerForTest(t, ctx, core, "rename-room-manager", room.Id)
	if _, err := core.RoomCommands().UpdateRoom(ctx, RoomUpdateInput{
		ActorID: managerID, RoomID: room.Id, Name: new("new-name"),
	}); err != nil {
		t.Fatalf("UpdateRoom rename: %v", err)
	}

	// The old name should now be free for a different room.
	if _, err := core.CreateRoom(ctx, "test-user", KindChannel, "", "old-name", ""); err != nil {
		t.Fatalf("create with freed name should succeed, got: %v", err)
	}

	// And the new name should still be taken by the renamed room.
	if _, err := core.CreateRoom(ctx, "test-user", KindChannel, "", "new-name", ""); !errors.Is(err, ErrRoomNameExists) {
		t.Errorf("expected ErrRoomNameExists for taken new name, got: %v", err)
	}
}

// (TestChattoCore_RoomName_BackfillFromBareRoom removed in ADR-035
// phase 6 — the KV name index has been retired in favor of the
// RoomCatalog projection's FindByName; there's no backfill path left
// to exercise.)

func TestChattoCore_ListRoomsByKind(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	// Create a space

	// Initially should be empty
	rooms, err := core.ListRooms(ctx, KindChannel)
	if err != nil {
		t.Fatalf("Failed to list rooms: %v", err)
	}
	if len(rooms) != 0 {
		t.Errorf("Expected 0 rooms, got %d", len(rooms))
	}

	// Create some rooms
	room1 := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "room-1", "First room")
	room2 := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "room-2", "Second room")
	room3 := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "room-3", "Third room")

	// List should return all rooms
	rooms, err = core.ListRooms(ctx, KindChannel)
	if err != nil {
		t.Fatalf("Failed to list rooms: %v", err)
	}
	if len(rooms) != 3 {
		t.Errorf("Expected 3 rooms, got %d", len(rooms))
	}

	// Verify all rooms are present
	ids := make(map[string]bool)
	for _, room := range rooms {
		ids[room.Id] = true
	}
	if !ids[room1.Id] || !ids[room2.Id] || !ids[room3.Id] {
		t.Error("Not all created rooms were returned by ListRooms")
	}
}

func TestChattoCore_ListMemberRooms(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	user, err := core.CreateUser(ctx, "actor1", "memberrooms", "Member Rooms", "password")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	other, err := core.CreateUser(ctx, "actor1", "memberrooms2", "Member Rooms 2", "password")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	room1, err := core.CreateRoom(ctx, user.Id, KindChannel, "", "member-room-1", "First")
	if err != nil {
		t.Fatalf("CreateRoom room1: %v", err)
	}
	room2, err := core.CreateRoom(ctx, user.Id, KindChannel, "", "member-room-2", "Second")
	if err != nil {
		t.Fatalf("CreateRoom room2: %v", err)
	}
	room3, err := core.CreateRoom(ctx, user.Id, KindChannel, "", "member-room-3", "Third")
	if err != nil {
		t.Fatalf("CreateRoom room3: %v", err)
	}

	if _, err := core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room1.Id); err != nil {
		t.Fatalf("JoinRoom room1: %v", err)
	}
	if _, err := core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room2.Id); err != nil {
		t.Fatalf("JoinRoom room2: %v", err)
	}
	if _, _, err := core.FindOrCreateDM(ctx, user.Id, []string{other.Id}); err != nil {
		t.Fatalf("FindOrCreateDM: %v", err)
	}

	channelRooms, err := core.ListMemberRooms(ctx, KindChannel, user.Id, MemberRoomListOptions{})
	if err != nil {
		t.Fatalf("ListMemberRooms channel: %v", err)
	}
	if len(channelRooms) != 2 {
		t.Fatalf("Expected 2 channel member rooms, got %d", len(channelRooms))
	}
	ids := make(map[string]bool, len(channelRooms))
	for _, room := range channelRooms {
		ids[room.Id] = true
	}
	if !ids[room1.Id] || !ids[room2.Id] || ids[room3.Id] {
		t.Fatalf("ListMemberRooms returned wrong channel room set: %#v", ids)
	}

	dmRooms, err := core.ListMemberRooms(ctx, KindDM, user.Id, MemberRoomListOptions{})
	if err != nil {
		t.Fatalf("ListMemberRooms dm: %v", err)
	}
	if len(dmRooms) != 1 {
		t.Fatalf("Expected 1 DM member room, got %d", len(dmRooms))
	}

	if _, err := core.PostMessage(ctx, KindChannel, room2.Id, user.Id, "newer", nil, "", "", nil, false); err != nil {
		t.Fatalf("PostMessage room2: %v", err)
	}

	activeRooms, err := core.ListMemberRooms(ctx, KindChannel, user.Id, MemberRoomListOptions{
		RequireLastMessage:    true,
		SortByLastMessageDesc: true,
	})
	if err != nil {
		t.Fatalf("ListMemberRooms active channel: %v", err)
	}
	if len(activeRooms) != 1 || activeRooms[0].Id != room2.Id {
		t.Fatalf("Expected only room2 after RequireLastMessage, got %#v", activeRooms)
	}
}

func TestChattoCore_ListMemberRoomsSortsByThreadReplyRecency(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	user, err := core.CreateUser(ctx, "actor1", "thread-recency-user", "Thread Recency", "password")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	roomWithReply, err := core.CreateRoom(ctx, user.Id, KindChannel, "", "thread-recency-older-root", "Older root")
	if err != nil {
		t.Fatalf("CreateRoom roomWithReply: %v", err)
	}
	roomWithNewerRoot, err := core.CreateRoom(ctx, user.Id, KindChannel, "", "thread-recency-newer-root", "Newer root")
	if err != nil {
		t.Fatalf("CreateRoom roomWithNewerRoot: %v", err)
	}
	if _, err := core.JoinRoom(ctx, user.Id, KindChannel, user.Id, roomWithReply.Id); err != nil {
		t.Fatalf("JoinRoom roomWithReply: %v", err)
	}
	if _, err := core.JoinRoom(ctx, user.Id, KindChannel, user.Id, roomWithNewerRoot.Id); err != nil {
		t.Fatalf("JoinRoom roomWithNewerRoot: %v", err)
	}

	root, err := core.PostMessage(ctx, KindChannel, roomWithReply.Id, user.Id, "older root", nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("PostMessage root: %v", err)
	}
	time.Sleep(time.Millisecond)
	if _, err := core.PostMessage(ctx, KindChannel, roomWithNewerRoot.Id, user.Id, "newer root", nil, "", "", nil, false); err != nil {
		t.Fatalf("PostMessage newer root: %v", err)
	}
	time.Sleep(time.Millisecond)
	if _, err := core.PostMessage(ctx, KindChannel, roomWithReply.Id, user.Id, "fresh reply", nil, root.Id, "", nil, false); err != nil {
		t.Fatalf("PostMessage reply: %v", err)
	}

	replyRoomLast, err := core.roomModel.GetRoomLastMessageAt(ctx, KindChannel, roomWithReply.Id)
	if err != nil {
		t.Fatalf("GetRoomLastMessageAt roomWithReply: %v", err)
	}
	rootRoomLast, err := core.roomModel.GetRoomLastMessageAt(ctx, KindChannel, roomWithNewerRoot.Id)
	if err != nil {
		t.Fatalf("GetRoomLastMessageAt roomWithNewerRoot: %v", err)
	}
	if !replyRoomLast.After(rootRoomLast) {
		t.Fatalf("roomWithReply last message = %s, want after newer-root room %s", replyRoomLast, rootRoomLast)
	}

	rooms, err := core.ListMemberRooms(ctx, KindChannel, user.Id, MemberRoomListOptions{
		RequireLastMessage:    true,
		SortByLastMessageDesc: true,
	})
	if err != nil {
		t.Fatalf("ListMemberRooms: %v", err)
	}
	if len(rooms) != 2 {
		t.Fatalf("ListMemberRooms len = %d, want 2", len(rooms))
	}
	if rooms[0].Id != roomWithReply.Id {
		t.Fatalf("first sorted room = %s, want room with fresh thread reply %s", rooms[0].Id, roomWithReply.Id)
	}
}

// ============================================================================
// ArchiveRoom Tests
// ============================================================================

func TestChattoCore_ArchiveRoom(t *testing.T) {
	t.Run("sets archived flag", func(t *testing.T) {
		core, _ := setupTestCore(t)
		ctx := testContext(t)

		room := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "general", "")

		_, err := core.ArchiveRoom(ctx, "test-user", KindChannel, room.Id)
		if err != nil {
			t.Fatalf("ArchiveRoom failed: %v", err)
		}

		retrieved, err := core.GetRoom(ctx, KindChannel, room.Id)
		if err != nil {
			t.Fatalf("GetRoom failed: %v", err)
		}
		if !retrieved.Archived {
			t.Error("Expected room to be archived")
		}
	})

	t.Run("returns updated room", func(t *testing.T) {
		core, _ := setupTestCore(t)
		ctx := testContext(t)

		room := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "general", "General chat")

		result, err := core.ArchiveRoom(ctx, "test-user", KindChannel, room.Id)
		if err != nil {
			t.Fatalf("ArchiveRoom failed: %v", err)
		}
		if !result.Archived {
			t.Error("Expected returned room to have Archived=true")
		}
		if result.Id != room.Id {
			t.Errorf("Expected room ID %q, got %q", room.Id, result.Id)
		}
		if result.Name != "general" {
			t.Errorf("Expected room name 'general', got %q", result.Name)
		}
	})

	t.Run("idempotent on already-archived room", func(t *testing.T) {
		core, _ := setupTestCore(t)
		ctx := testContext(t)

		room := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "general", "")

		_, err := core.ArchiveRoom(ctx, "test-user", KindChannel, room.Id)
		if err != nil {
			t.Fatalf("First ArchiveRoom failed: %v", err)
		}

		result, err := core.ArchiveRoom(ctx, "test-user", KindChannel, room.Id)
		if err != nil {
			t.Fatalf("Second ArchiveRoom failed: %v", err)
		}
		if !result.Archived {
			t.Error("Expected room to still be archived after second archive")
		}
	})

	t.Run("nonexistent room returns error", func(t *testing.T) {
		core, _ := setupTestCore(t)
		ctx := testContext(t)

		_, err := core.ArchiveRoom(ctx, "test-user", KindChannel, "bogus-room-id")
		if err == nil {
			t.Error("Expected error when archiving nonexistent room")
		}
	})

	t.Run("preserves room's group position", func(t *testing.T) {
		core, _ := setupTestCore(t)
		ctx := testContext(t)

		_ = mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "keep", "")
		room2 := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "archive-me", "")

		// Both rooms land in the seed group via CreateRoom's
		// default-group lookup.
		if _, err := core.ArchiveRoom(ctx, "test-user", KindChannel, room2.Id); err != nil {
			t.Fatalf("ArchiveRoom failed: %v", err)
		}

		groups, err := core.ListRoomGroupsOrdered(ctx, KindChannel)
		if err != nil {
			t.Fatalf("ListRoomGroupsOrdered failed: %v", err)
		}
		if len(groups) == 0 {
			t.Fatal("Expected at least the seed group to still exist")
		}
		if len(groups[0].RoomIds) != 2 {
			t.Fatalf("Expected room to stay in its group after archive (2 rooms), got %d", len(groups[0].RoomIds))
		}
	})

	t.Run("no layout exists", func(t *testing.T) {
		core, _ := setupTestCore(t)
		ctx := testContext(t)

		room := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "general", "")

		// Archive when no layout exists — should not error
		_, err := core.ArchiveRoom(ctx, "test-user", KindChannel, room.Id)
		if err != nil {
			t.Fatalf("ArchiveRoom without layout should not error: %v", err)
		}
	})
}

// ============================================================================
// UnarchiveRoom Tests
// ============================================================================

func TestChattoCore_UnarchiveRoom(t *testing.T) {
	t.Run("clears archived flag", func(t *testing.T) {
		core, _ := setupTestCore(t)
		ctx := testContext(t)

		room := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "general", "")

		_, err := core.ArchiveRoom(ctx, "test-user", KindChannel, room.Id)
		if err != nil {
			t.Fatalf("ArchiveRoom failed: %v", err)
		}

		_, err = core.UnarchiveRoom(ctx, "test-user", KindChannel, room.Id)
		if err != nil {
			t.Fatalf("UnarchiveRoom failed: %v", err)
		}

		retrieved, err := core.GetRoom(ctx, KindChannel, room.Id)
		if err != nil {
			t.Fatalf("GetRoom failed: %v", err)
		}
		if retrieved.Archived {
			t.Error("Expected room to be unarchived")
		}
	})

	t.Run("returns updated room", func(t *testing.T) {
		core, _ := setupTestCore(t)
		ctx := testContext(t)

		room := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "general", "")

		core.ArchiveRoom(ctx, "test-user", KindChannel, room.Id)

		result, err := core.UnarchiveRoom(ctx, "test-user", KindChannel, room.Id)
		if err != nil {
			t.Fatalf("UnarchiveRoom failed: %v", err)
		}
		if result.Archived {
			t.Error("Expected returned room to have Archived=false")
		}
		if result.Id != room.Id {
			t.Errorf("Expected room ID %q, got %q", room.Id, result.Id)
		}
	})

	t.Run("idempotent on non-archived room", func(t *testing.T) {
		core, _ := setupTestCore(t)
		ctx := testContext(t)

		room := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "general", "")

		// Unarchive a room that is not archived — should succeed
		result, err := core.UnarchiveRoom(ctx, "test-user", KindChannel, room.Id)
		if err != nil {
			t.Fatalf("UnarchiveRoom on non-archived room failed: %v", err)
		}
		if result.Archived {
			t.Error("Expected room to remain unarchived")
		}
	})

	t.Run("nonexistent room returns error", func(t *testing.T) {
		core, _ := setupTestCore(t)
		ctx := testContext(t)

		_, err := core.UnarchiveRoom(ctx, "test-user", KindChannel, "bogus-room-id")
		if err == nil {
			t.Error("Expected error when unarchiving nonexistent room")
		}
	})

	t.Run("preserves room's set position across archive/unarchive", func(t *testing.T) {
		// Archive/unarchive only toggles the archived flag — the room keeps
		// its set position so an operator can find and unarchive it via the
		// admin UI without losing where it lived in the layout.
		core, _ := setupTestCore(t)
		ctx := testContext(t)

		_ = mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "keep", "")
		room2 := mustCreateRoom(t, ctx, core, "test-user", KindChannel, "", "archive-and-unarchive", "")

		// Both rooms land in the seed group via CreateRoom's default-group lookup.
		if _, err := core.ArchiveRoom(ctx, "test-user", KindChannel, room2.Id); err != nil {
			t.Fatalf("ArchiveRoom failed: %v", err)
		}
		if _, err := core.UnarchiveRoom(ctx, "test-user", KindChannel, room2.Id); err != nil {
			t.Fatalf("UnarchiveRoom failed: %v", err)
		}

		groups, err := core.ListRoomGroupsOrdered(ctx, KindChannel)
		if err != nil {
			t.Fatalf("ListRoomGroupsOrdered failed: %v", err)
		}
		if len(groups) == 0 {
			t.Fatal("Expected at least the seed group to still exist")
		}
		if len(groups[0].RoomIds) != 2 {
			t.Fatalf("Expected both rooms to be in the group, got %d", len(groups[0].RoomIds))
		}
	})
}
