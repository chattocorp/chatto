package core

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/chattocorp/chatto/cli/internal/core/subjects"
	pubsubv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/pubsub/v1"
)

// sharedMentionCases are the mention extraction cases that the server and the
// bundled frontend (apps/frontend/src/lib/markdownMentions.test.ts) both run,
// so that a message notifies exactly the handles that it shows as mentions.
const sharedMentionCases = "../../../testdata/mentions/extraction.json"

func TestExtractMentionUsernames(t *testing.T) {
	data, err := os.ReadFile(sharedMentionCases)
	if err != nil {
		t.Fatalf("read shared mention cases: %v", err)
	}
	var fixture struct {
		Cases []struct {
			Name     string   `json:"name"`
			Body     string   `json:"body"`
			Mentions []string `json:"mentions"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatalf("decode shared mention cases: %v", err)
	}
	if len(fixture.Cases) == 0 {
		t.Fatal("shared mention cases are empty")
	}

	for _, tc := range fixture.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			got := ExtractMentionUsernames(tc.Body)
			if len(got) != len(tc.Mentions) || (len(got) > 0 && !slices.Equal(got, tc.Mentions)) {
				t.Errorf("ExtractMentionUsernames(%q) = %q, want %q", tc.Body, got, tc.Mentions)
			}
		})
	}
}

func TestExtractMentionUsernamesPreservesLinkEscapeBehavior(t *testing.T) {
	for _, tt := range []struct {
		name string
		body string
	}{
		{name: "parenthesis in destination", body: `[@alice](/a\) @bob`},
		{name: "quote in title", body: `[@alice](/a "x\") @bob"`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			// The server treats backslashes as literal when identifying mentions.
			want := []string{"bob"}
			if got := ExtractMentionUsernames(tt.body); !slices.Equal(got, want) {
				t.Errorf("ExtractMentionUsernames(%q) = %q, want %q", tt.body, got, want)
			}
		})
	}
}

func TestLinkifiedURLRanges(t *testing.T) {
	tests := []struct {
		name   string
		source string
		want   []string
	}{
		{"scheme URL", "see https://example.social/@alice/1 now", []string{"https://example.social/@alice/1"}},
		{"www URL", "www.example.com/@alice.", []string{"www.example.com/@alice"}},
		{"bare domain with IANA TLD", "see social.5f9.de/@alice", nil},
		{"bare domain with pseudo TLD", "see social.example/@alice", nil},
		{"unsupported scheme", "ssh://example.com/@alice", nil},
		{"unsupported FTP scheme", "ftp://example.com/@alice", nil},
		{"bare domain after at sign", "@alice.dev/@bob", nil},
		{"bare domain after slash", "either/example.com", nil},
		{"email address", "user@example.com", nil},
		{"bare domain with port", "example.com:8443/@alice", nil},
		{"uppercase scheme", "HTTPS://example.com/@alice", []string{"HTTPS://example.com/@alice"}},
		{"mailto", "mailto:alice@example.com", []string{"mailto:alice@example.com"}},
		{"protocol-relative URL", "(//localhost/@alice)", nil},
		{"protocol-relative URL after letter", "a//example.com/@alice", nil},
		{"protocol-relative URL with single-label host", "a //x/@alice", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			source := []byte(tt.source)
			var got []string
			for _, r := range linkifiedURLRanges(source, 0, len(source)) {
				got = append(got, string(source[r.start:r.end]))
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("linkifiedURLRanges(%q) = %q, want %q", tt.source, got, tt.want)
			}
		})
	}
}

// ============================================================================
// Integration Tests
// ============================================================================

func TestChattoCore_ResolveMentions(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	// Create users
	alice, err := core.CreateUser(ctx, "system", "alice", "Alice", "password123")
	if err != nil {
		t.Fatalf("Failed to create alice: %v", err)
	}

	bob, err := core.CreateUser(ctx, "system", "bob", "Bob", "password123")
	if err != nil {
		t.Fatalf("Failed to create bob: %v", err)
	}

	// Create a space with alice as owner

	t.Run("empty usernames returns nil", func(t *testing.T) {
		result, err := core.ResolveMentions(ctx, nil)
		if err != nil {
			t.Fatalf("ResolveMentions failed: %v", err)
		}
		if result != nil {
			t.Errorf("Expected nil, got %v", result)
		}
	})

	t.Run("resolves valid member usernames", func(t *testing.T) {
		result, err := core.ResolveMentions(ctx, []string{"alice", "bob"})
		if err != nil {
			t.Fatalf("ResolveMentions failed: %v", err)
		}
		if len(result) != 2 {
			t.Fatalf("Expected 2 user IDs, got %d", len(result))
		}
		// Check both IDs are present (order may vary)
		hasAlice := result[0] == alice.Id || result[1] == alice.Id
		hasBob := result[0] == bob.Id || result[1] == bob.Id
		if !hasAlice || !hasBob {
			t.Errorf("Expected alice and bob IDs, got %v", result)
		}
	})

	t.Run("silently ignores invalid usernames", func(t *testing.T) {
		result, err := core.ResolveMentions(ctx, []string{"alice", "nonexistent", "bob"})
		if err != nil {
			t.Fatalf("ResolveMentions failed: %v", err)
		}
		if len(result) != 2 {
			t.Errorf("Expected 2 user IDs (ignoring invalid), got %d: %v", len(result), result)
		}
	})

	t.Run("resolves every authenticated user", func(t *testing.T) {
		// Post-#330 there's no "non-member" — every authenticated user is part
		// of the server. ResolveMentions returns all valid login matches.
		charlie, err := core.CreateUser(ctx, "system", "charlie", "Charlie", "password123")
		if err != nil {
			t.Fatalf("Failed to create charlie: %v", err)
		}

		result, err := core.ResolveMentions(ctx, []string{"alice", "charlie"})
		if err != nil {
			t.Fatalf("ResolveMentions failed: %v", err)
		}
		if len(result) != 2 {
			t.Errorf("Expected 2 user IDs, got %d: %v", len(result), result)
		}
		seen := map[string]bool{result[0]: true}
		if len(result) > 1 {
			seen[result[1]] = true
		}
		if !seen[alice.Id] || !seen[charlie.Id] {
			t.Errorf("Expected alice and charlie, got %v", result)
		}
	})
}

func TestChattoCore_ResolveRoomMentions(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	owner, err := core.CreateUser(ctx, "system", "owneruser", "Owner User", "password123")
	if err != nil {
		t.Fatalf("CreateUser owner: %v", err)
	}
	alice, err := core.CreateUser(ctx, "system", "alice-room", "Alice", "password123")
	if err != nil {
		t.Fatalf("CreateUser alice: %v", err)
	}
	bob, err := core.CreateUser(ctx, "system", "bob-room", "Bob", "password123")
	if err != nil {
		t.Fatalf("CreateUser bob: %v", err)
	}
	carol, err := core.CreateUser(ctx, "system", "carol-room", "Carol", "password123")
	if err != nil {
		t.Fatalf("CreateUser carol: %v", err)
	}
	outsider, err := core.CreateUser(ctx, "system", "outsider-room", "Outsider", "password123")
	if err != nil {
		t.Fatalf("CreateUser outsider: %v", err)
	}
	roleUser, err := core.CreateUser(ctx, "system", "role-user", "Role User", "password123")
	if err != nil {
		t.Fatalf("CreateUser role user: %v", err)
	}
	adminUser, err := core.CreateUser(ctx, "system", "admin-user", "Admin User", "password123")
	if err != nil {
		t.Fatalf("CreateUser admin user: %v", err)
	}
	moderatorUser, err := core.CreateUser(ctx, "system", "moderator-user", "Moderator User", "password123")
	if err != nil {
		t.Fatalf("CreateUser moderator user: %v", err)
	}

	room, err := core.CreateRoom(ctx, owner.Id, KindChannel, "", "mentions-room", "Mentions")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	for _, userID := range []string{owner.Id, alice.Id, bob.Id, carol.Id, roleUser.Id, adminUser.Id, moderatorUser.Id} {
		if _, err := core.JoinRoom(ctx, userID, KindChannel, userID, room.Id); err != nil {
			t.Fatalf("JoinRoom %s: %v", userID, err)
		}
	}

	if err := core.AssignServerRole(ctx, SystemActorID, owner.Id, RoleOwner); err != nil {
		t.Fatalf("AssignServerRole owner: %v", err)
	}
	if err := core.AssignServerRole(ctx, SystemActorID, adminUser.Id, RoleAdmin); err != nil {
		t.Fatalf("AssignServerRole adminUser: %v", err)
	}
	if err := core.AssignServerRole(ctx, SystemActorID, moderatorUser.Id, RoleModerator); err != nil {
		t.Fatalf("AssignServerRole moderatorUser: %v", err)
	}
	if _, err := core.CreateServerRole(ctx, SystemActorID, "support", "Support", "Support team", true); err != nil {
		t.Fatalf("CreateServerRole: %v", err)
	}
	if _, err := core.CreateServerRole(ctx, SystemActorID, "quiet", "Quiet", "Quiet team"); err != nil {
		t.Fatalf("CreateServerRole quiet: %v", err)
	}
	if err := core.AssignServerRole(ctx, SystemActorID, roleUser.Id, "support"); err != nil {
		t.Fatalf("AssignServerRole roleUser: %v", err)
	}
	if err := core.AssignServerRole(ctx, SystemActorID, outsider.Id, "support"); err != nil {
		t.Fatalf("AssignServerRole outsider: %v", err)
	}
	if err := core.AssignServerRole(ctx, SystemActorID, roleUser.Id, "quiet"); err != nil {
		t.Fatalf("AssignServerRole quiet roleUser: %v", err)
	}
	if err := core.SetPresence(ctx, alice.Id, PresenceStatusOnline); err != nil {
		t.Fatalf("SetPresence alice: %v", err)
	}
	if err := core.SetPresence(ctx, bob.Id, PresenceStatusAway); err != nil {
		t.Fatalf("SetPresence bob: %v", err)
	}

	t.Run("direct users must be room members", func(t *testing.T) {
		got, err := core.ResolveRoomMentions(ctx, KindChannel, room.Id, []string{"alice-room", "outsider-room"})
		if err != nil {
			t.Fatalf("ResolveRoomMentions: %v", err)
		}
		if len(got) != 1 || got[0] != alice.Id {
			t.Fatalf("ResolveRoomMentions direct users = %v, want [%s]", got, alice.Id)
		}
	})

	t.Run("role mentions intersect role users with room members", func(t *testing.T) {
		got, err := core.ResolveRoomMentions(ctx, KindChannel, room.Id, []string{"support"})
		if err != nil {
			t.Fatalf("ResolveRoomMentions role: %v", err)
		}
		requireUserIDs(t, got, roleUser.Id)
	})

	t.Run("direct room mentions ignore role and broadcast handles", func(t *testing.T) {
		got, err := core.ResolveDirectRoomMentions(ctx, KindChannel, room.Id, []string{"alice-room", "support", "all", "here", "outsider-room"})
		if err != nil {
			t.Fatalf("ResolveDirectRoomMentions: %v", err)
		}
		requireUserIDs(t, got, alice.Id)
	})

	t.Run("non-pingable role mentions are ignored", func(t *testing.T) {
		got, err := core.ResolveRoomMentions(ctx, KindChannel, room.Id, []string{"quiet"})
		if err != nil {
			t.Fatalf("ResolveRoomMentions quiet role: %v", err)
		}
		requireUserIDs(t, got)
	})

	t.Run("system role mentions require explicit pingability and assignment", func(t *testing.T) {
		ownerMention, err := core.ResolveRoomMentions(ctx, KindChannel, room.Id, []string{RoleOwner})
		if err != nil {
			t.Fatalf("ResolveRoomMentions owner: %v", err)
		}
		requireUserIDs(t, ownerMention)

		adminMention, err := core.ResolveRoomMentions(ctx, KindChannel, room.Id, []string{RoleAdmin})
		if err != nil {
			t.Fatalf("ResolveRoomMentions admin: %v", err)
		}
		requireUserIDs(t, adminMention)

		moderatorMention, err := core.ResolveRoomMentions(ctx, KindChannel, room.Id, []string{RoleModerator})
		if err != nil {
			t.Fatalf("ResolveRoomMentions moderator: %v", err)
		}
		requireUserIDs(t, moderatorMention, moderatorUser.Id)
	})

	t.Run("all and here expand from room membership and presence", func(t *testing.T) {
		all, err := core.ResolveRoomMentions(ctx, KindChannel, room.Id, []string{"all"})
		if err != nil {
			t.Fatalf("ResolveRoomMentions all: %v", err)
		}
		requireUserIDs(t, all, owner.Id, alice.Id, bob.Id, carol.Id, roleUser.Id, adminUser.Id, moderatorUser.Id)

		here, err := core.ResolveRoomMentions(ctx, KindChannel, room.Id, []string{"here"})
		if err != nil {
			t.Fatalf("ResolveRoomMentions here: %v", err)
		}
		requireUserIDs(t, here, alice.Id, bob.Id)
	})
}

func requireUserIDs(t *testing.T, got []string, want ...string) {
	t.Helper()

	if len(got) != len(want) {
		t.Fatalf("got user IDs %v, want %v", got, want)
	}

	seen := make(map[string]struct{}, len(got))
	for _, userID := range got {
		seen[userID] = struct{}{}
	}
	for _, userID := range want {
		if _, ok := seen[userID]; !ok {
			t.Fatalf("got user IDs %v, want %v", got, want)
		}
	}
}

func TestChattoCore_BroadMentionPostsNormally(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	author, err := core.CreateUser(ctx, "system", "large-author", "Large Author", "password123")
	if err != nil {
		t.Fatalf("CreateUser author: %v", err)
	}
	room, err := core.CreateRoom(ctx, author.Id, KindChannel, "", "large-mentions", "Large Mentions")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}

	const targetCount = 12
	for i := range targetCount {
		user, err := core.CreateUser(ctx, "system", "large-target-"+string(rune('a'+i)), "Target", "password123")
		if err != nil {
			t.Fatalf("CreateUser target %d: %v", i, err)
		}
		if _, err := core.JoinRoom(ctx, user.Id, KindChannel, user.Id, room.Id); err != nil {
			t.Fatalf("JoinRoom target %d: %v", i, err)
		}
	}

	if _, err := core.PostMessage(ctx, KindChannel, room.Id, author.Id, "@all important", nil, "", "", nil, false); err != nil {
		t.Fatalf("PostMessage with broad mention: %v", err)
	}

	if _, err := core.PostMessage(ctx, KindChannel, room.Id, author.Id, "```\n@all\n```", nil, "", "", nil, false); err != nil {
		t.Fatalf("PostMessage with @all inside fenced code block: %v", err)
	}
}

func TestChattoCore_MentionCreatesNotificationWithoutMentionStatus(t *testing.T) {
	core, nc := setupTestCore(t)
	ctx := testContext(t)

	mentioned, err := core.CreateUser(ctx, "system", "mentioneduser", "Mentioned User", "password123")
	if err != nil {
		t.Fatalf("CreateUser mentioned: %v", err)
	}
	mentioner, err := core.CreateUser(ctx, "system", "mentionauthor", "Mention Author", "password123")
	if err != nil {
		t.Fatalf("CreateUser mentioner: %v", err)
	}
	room, err := core.CreateRoom(ctx, mentioned.Id, KindChannel, "", "mentions", "Mentions")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	if _, err := core.JoinRoom(ctx, mentioner.Id, KindChannel, mentioner.Id, room.Id); err != nil {
		t.Fatalf("JoinRoom mentioner: %v", err)
	}
	if _, err := core.JoinRoom(ctx, mentioned.Id, KindChannel, mentioned.Id, room.Id); err != nil {
		t.Fatalf("JoinRoom mentioned: %v", err)
	}

	if _, err := core.PostMessage(ctx, KindChannel, room.Id, mentioner.Id, "hello @mentioneduser", nil, "", "", nil, false); err != nil {
		t.Fatalf("PostMessage: %v", err)
	}

	notifications := testNotificationOccurrences(t, core, mentioned.Id)
	if len(notifications) != 1 || !testOccurrenceHasKind(notifications[0], notificationTestSignalDirectMention) {
		t.Fatalf("expected one mention notification, got %#v", notifications)
	}

	if err := core.SetPresence(ctx, mentioned.Id, PresenceStatusDoNotDisturb); err != nil {
		t.Fatalf("SetPresence DND: %v", err)
	}
	sub, err := nc.SubscribeSync(subjects.LiveSyncUserEvent(mentioned.Id, "notification_v2"))
	if err != nil {
		t.Fatalf("SubscribeSync notification_v2: %v", err)
	}
	defer sub.Unsubscribe()
	if err := nc.Flush(); err != nil {
		t.Fatalf("Flush subscription: %v", err)
	}

	if _, err := core.PostMessage(ctx, KindChannel, room.Id, mentioner.Id, "dnd hello @mentioneduser", nil, "", "", nil, false); err != nil {
		t.Fatalf("PostMessage DND: %v", err)
	}
	msg, err := sub.NextMsg(2 * time.Second)
	if err != nil {
		t.Fatalf("waiting for DND notification occurrence change: %v", err)
	}
	var pubsub pubsubv1.PubSubEvent
	if err := proto.Unmarshal(msg.Data, &pubsub); err != nil {
		t.Fatalf("unmarshal pubsub event: %v", err)
	}
	event := pubsub.GetNotificationOccurrencesChanged()
	if event == nil {
		t.Fatalf("expected NotificationOccurrencesChangedEvent, got %T", pubsub.Event)
	}
	if event.GetCreatedNotificationId() == "" {
		t.Fatal("NotificationOccurrencesChangedEvent must report creation during DND")
	}
	notifications = testNotificationOccurrences(t, core, mentioned.Id)
	if len(notifications) != 2 {
		t.Fatalf("notifications after DND mention = %d, want 2", len(notifications))
	}
	if _, err := core.NotificationOccurrences().Get(ctx, mentioned.Id, event.GetCreatedNotificationId()); err != nil {
		t.Fatalf("read created notification: %v", err)
	}
}

func TestChattoCore_MentionInsideMarkdownCodeDoesNotNotify(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	mentioned, err := core.CreateUser(ctx, "system", "code-mentioned", "Code Mentioned", "password123")
	if err != nil {
		t.Fatalf("CreateUser mentioned: %v", err)
	}
	mentioner, err := core.CreateUser(ctx, "system", "code-mentionauthor", "Code Mention Author", "password123")
	if err != nil {
		t.Fatalf("CreateUser mentioner: %v", err)
	}
	room, err := core.CreateRoom(ctx, mentioned.Id, KindChannel, "", "code-mentions", "Code Mentions")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	if _, err := core.JoinRoom(ctx, mentioner.Id, KindChannel, mentioner.Id, room.Id); err != nil {
		t.Fatalf("JoinRoom mentioner: %v", err)
	}
	if _, err := core.JoinRoom(ctx, mentioned.Id, KindChannel, mentioned.Id, room.Id); err != nil {
		t.Fatalf("JoinRoom mentioned: %v", err)
	}

	for _, body := range []string{"`@code-mentioned`", "\\`@code-mentioned\\`"} {
		t.Run(body, func(t *testing.T) {
			event, err := core.PostMessage(ctx, KindChannel, room.Id, mentioner.Id, body, nil, "", "", nil, false)
			if err != nil {
				t.Fatalf("PostMessage: %v", err)
			}
			if got := event.GetMessagePosted().GetMentionedUserIds(); len(got) != 0 {
				t.Fatalf("mentioned_user_ids = %v, want none", got)
			}

			notifications := testNotificationOccurrences(t, core, mentioned.Id)
			if len(notifications) != 0 {
				t.Fatalf("expected no mention notification, got %#v", notifications)
			}
		})
	}
}

func TestChattoCore_MentionImmediatelyAfterMarkdownCodeNotifies(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	mentioned, err := core.CreateUser(ctx, "system", "post-code-mentioned", "Post Code Mentioned", "password123")
	if err != nil {
		t.Fatalf("CreateUser mentioned: %v", err)
	}
	mentioner, err := core.CreateUser(ctx, "system", "post-code-author", "Post Code Author", "password123")
	if err != nil {
		t.Fatalf("CreateUser mentioner: %v", err)
	}
	room, err := core.CreateRoom(ctx, mentioned.Id, KindChannel, "", "post-code-mentions", "Post Code Mentions")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	if _, err := core.JoinRoom(ctx, mentioner.Id, KindChannel, mentioner.Id, room.Id); err != nil {
		t.Fatalf("JoinRoom mentioner: %v", err)
	}
	if _, err := core.JoinRoom(ctx, mentioned.Id, KindChannel, mentioned.Id, room.Id); err != nil {
		t.Fatalf("JoinRoom mentioned: %v", err)
	}

	event, err := core.PostMessage(ctx, KindChannel, room.Id, mentioner.Id, "`cmd`@post-code-mentioned", nil, "", "", nil, false)
	if err != nil {
		t.Fatalf("PostMessage: %v", err)
	}
	requireUserIDs(t, event.GetMessagePosted().GetMentionedUserIds(), mentioned.Id)

	notifications := testNotificationOccurrences(t, core, mentioned.Id)
	if len(notifications) != 1 || !testOccurrenceHasKind(notifications[0], notificationTestSignalDirectMention) {
		t.Fatalf("expected one mention notification, got %#v", notifications)
	}
}

func TestChattoCore_MentionSplitByMarkdownFormattingDoesNotNotify(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	alice, err := core.CreateUser(ctx, "system", "format-alice", "Format Alice", "password123")
	if err != nil {
		t.Fatalf("CreateUser alice: %v", err)
	}
	author, err := core.CreateUser(ctx, "system", "format-author", "Format Author", "password123")
	if err != nil {
		t.Fatalf("CreateUser author: %v", err)
	}
	room, err := core.CreateRoom(ctx, alice.Id, KindChannel, "", "format-mentions", "Format Mentions")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	if _, err := core.JoinRoom(ctx, author.Id, KindChannel, author.Id, room.Id); err != nil {
		t.Fatalf("JoinRoom author: %v", err)
	}
	if _, err := core.JoinRoom(ctx, alice.Id, KindChannel, alice.Id, room.Id); err != nil {
		t.Fatalf("JoinRoom alice: %v", err)
	}

	for _, body := range []string{"@format-al*ice*", "@*format-alice*"} {
		t.Run(body, func(t *testing.T) {
			event, err := core.PostMessage(ctx, KindChannel, room.Id, author.Id, body, nil, "", "", nil, false)
			if err != nil {
				t.Fatalf("PostMessage: %v", err)
			}
			for _, mentionedUserID := range event.GetMessagePosted().GetMentionedUserIds() {
				if mentionedUserID == alice.Id {
					t.Fatalf("mentioned_user_ids includes formatted handle target %s", alice.Id)
				}
			}

			notifications := testNotificationOccurrences(t, core, alice.Id)
			if len(notifications) != 0 {
				t.Fatalf("expected no mention notification, got %#v", notifications)
			}
		})
	}
}
