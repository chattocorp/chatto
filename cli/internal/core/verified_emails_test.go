package core

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/cli/internal/testutil"
)

// ============================================================================
// Email Verification Tests
// ============================================================================

func TestChattoCore_VerifyEmailCode(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	t.Run("verifies email successfully", func(t *testing.T) {
		user, err := core.CreateUser(ctx, "system", "verify-test-user", "Test User", "password123")
		if err != nil {
			t.Fatalf("Failed to create user: %v", err)
		}

		code, err := core.CreateEmailVerificationCode(ctx, user.Id, "verify@example.com")
		if err != nil {
			t.Fatalf("Failed to create code: %v", err)
		}

		userID, err := core.VerifyEmailCode(ctx, user.Id, "verify@example.com", code)
		if err != nil {
			t.Fatalf("Failed to verify email: %v", err)
		}
		if userID != user.Id {
			t.Errorf("Expected userID %s, got %s", user.Id, userID)
		}

		// Check email is now verified
		hasVerified, err := core.HasVerifiedEmail(ctx, user.Id)
		if err != nil {
			t.Fatalf("Failed to check verified email: %v", err)
		}
		if !hasVerified {
			t.Error("Expected user to have verified email")
		}
	})

	t.Run("returns error for missing code record", func(t *testing.T) {
		_, err := core.VerifyEmailCode(ctx, "missing-user", "missing@example.com", "123456")
		if !errors.Is(err, ErrTokenNotFound) {
			t.Errorf("Expected ErrTokenNotFound, got %v", err)
		}
	})

	t.Run("returns error when email already claimed by another user", func(t *testing.T) {
		// Create first user and verify email
		user1 := mustCreateUser(t, ctx, core, "system", "claim-test-user1", "User 1", "password123")
		if err := core.AddVerifiedEmailDirect(ctx, user1.Id, "claimed@example.com"); err != nil {
			t.Fatalf("Failed to verify email for user1: %v", err)
		}

		// Create second user and try to verify same email
		user2 := mustCreateUser(t, ctx, core, "system", "claim-test-user2", "User 2", "password123")
		code, _ := core.CreateEmailVerificationCode(ctx, user2.Id, "claimed@example.com")

		_, err := core.VerifyEmailCode(ctx, user2.Id, "claimed@example.com", code)
		if err != ErrEmailAlreadyVerified {
			t.Errorf("Expected ErrEmailAlreadyVerified, got %v", err)
		}
	})

	t.Run("idempotent verification does not delete existing claim on error", func(t *testing.T) {
		// This test verifies the fix for Issue 1:
		// If a user already has a claim and addVerifiedEmail fails,
		// we should not delete the existing claim.

		user := mustCreateUser(t, ctx, core, "system", "idempotent-test-user", "Test User", "password123")

		// First verification succeeds
		code1, _ := core.CreateEmailVerificationCode(ctx, user.Id, "idempotent@example.com")
		_, err := core.VerifyEmailCode(ctx, user.Id, "idempotent@example.com", code1)
		if err != nil {
			t.Fatalf("First verification failed: %v", err)
		}

		// Verify email is claimed
		claimed, _ := core.IsEmailClaimed(ctx, "idempotent@example.com")
		if !claimed {
			t.Fatal("Email should be claimed after first verification")
		}

		// Second verification with same email (idempotent case)
		// This should succeed without deleting the claim
		code2, _ := core.CreateEmailVerificationCode(ctx, user.Id, "idempotent@example.com")
		_, err = core.VerifyEmailCode(ctx, user.Id, "idempotent@example.com", code2)
		if err != nil {
			t.Fatalf("Idempotent verification failed: %v", err)
		}

		// Email should still be claimed
		claimed, _ = core.IsEmailClaimed(ctx, "idempotent@example.com")
		if !claimed {
			t.Error("Email should still be claimed after idempotent verification")
		}
	})

	t.Run("unknown code does not consume valid code", func(t *testing.T) {
		user := mustCreateUser(t, ctx, core, "system", "unknown-email-user", "Unknown User", "password123")
		code, err := core.CreateEmailVerificationCode(ctx, user.Id, "unknown-email@example.com")
		if err != nil {
			t.Fatalf("CreateEmailVerificationCode: %v", err)
		}
		wrongCode := "000000"
		if code == wrongCode {
			wrongCode = "111111"
		}

		_, err = core.VerifyEmailCode(ctx, user.Id, "unknown-email@example.com", wrongCode)
		if !errors.Is(err, ErrEmailVerificationCodeInvalid) {
			t.Fatalf("wrong code error = %v, want ErrEmailVerificationCodeInvalid", err)
		}
		if _, err := core.VerifyEmailCode(ctx, user.Id, "unknown-email@example.com", code); err != nil {
			t.Fatalf("valid code should still verify after wrong code: %v", err)
		}
	})

	t.Run("invalid attempts exhaust code", func(t *testing.T) {
		user := mustCreateUser(t, ctx, core, "system", "attempt-email-user", "Attempt User", "password123")
		code, err := core.CreateEmailVerificationCode(ctx, user.Id, "attempt-email@example.com")
		if err != nil {
			t.Fatalf("CreateEmailVerificationCode: %v", err)
		}
		wrongCode := "000000"
		if code == wrongCode {
			wrongCode = "111111"
		}

		for i := 1; i < core.emailOTPMaxAttempts(); i++ {
			_, err := core.VerifyEmailCode(ctx, user.Id, "attempt-email@example.com", wrongCode)
			if !errors.Is(err, ErrEmailVerificationCodeInvalid) {
				t.Fatalf("attempt %d error = %v, want ErrEmailVerificationCodeInvalid", i, err)
			}
		}
		_, err = core.VerifyEmailCode(ctx, user.Id, "attempt-email@example.com", wrongCode)
		if !errors.Is(err, ErrEmailVerificationCodeExhausted) {
			t.Fatalf("exhaustion error = %v, want ErrEmailVerificationCodeExhausted", err)
		}
		if _, err := core.VerifyEmailCode(ctx, user.Id, "attempt-email@example.com", code); !errors.Is(err, ErrEmailVerificationCodeExhausted) {
			t.Fatalf("valid code after exhaustion error = %v, want ErrEmailVerificationCodeExhausted", err)
		}
		if _, err := core.CreateEmailVerificationCode(ctx, user.Id, "attempt-email@example.com"); !errors.Is(err, ErrEmailVerificationCodeExhausted) {
			t.Fatalf("new code after exhaustion error = %v, want ErrEmailVerificationCodeExhausted", err)
		}
	})

	t.Run("concurrent valid code consumes once", func(t *testing.T) {
		user := mustCreateUser(t, ctx, core, "system", "parallel-email-user", "Parallel User", "password123")
		code, err := core.CreateEmailVerificationCode(ctx, user.Id, "parallel-email@example.com")
		if err != nil {
			t.Fatalf("CreateEmailVerificationCode: %v", err)
		}

		var wg sync.WaitGroup
		errs := make(chan error, 5)
		for range 5 {
			wg.Go(func() {
				_, err := core.VerifyEmailCode(ctx, user.Id, "parallel-email@example.com", code)
				errs <- err
			})
		}
		wg.Wait()
		close(errs)

		successes := 0
		for err := range errs {
			switch {
			case err == nil:
				successes++
			case errors.Is(err, ErrEmailVerificationCodeInvalid):
			case errors.Is(err, ErrTokenNotFound):
			default:
				t.Fatalf("unexpected concurrent verification error: %v", err)
			}
		}
		if successes != 1 {
			t.Fatalf("successful verifications = %d, want exactly one", successes)
		}
	})

	t.Run("multiple requests remain valid until success", func(t *testing.T) {
		user := mustCreateUser(t, ctx, core, "system", "resend-email-user", "Resend User", "password123")
		firstCode, err := core.CreateEmailVerificationCode(ctx, user.Id, "resend-email@example.com")
		if err != nil {
			t.Fatalf("first CreateEmailVerificationCode: %v", err)
		}
		secondCode, err := core.CreateEmailVerificationCode(ctx, user.Id, "resend-email@example.com")
		if err != nil {
			t.Fatalf("second CreateEmailVerificationCode: %v", err)
		}

		if _, err := core.VerifyEmailCode(ctx, user.Id, "resend-email@example.com", firstCode); err != nil {
			t.Fatalf("first code should verify: %v", err)
		}
		if _, err := core.VerifyEmailCode(ctx, user.Id, "resend-email@example.com", secondCode); !errors.Is(err, ErrTokenNotFound) {
			t.Fatalf("second code after challenge success error = %v, want ErrTokenNotFound", err)
		}
	})

	t.Run("active code limit", func(t *testing.T) {
		user := mustCreateUser(t, ctx, core, "system", "limit-email-user", "Limit User", "password123")

		for i := 0; i < core.emailOTPMaxDeliveredCodes(); i++ {
			if _, err := core.CreateEmailVerificationCode(ctx, user.Id, "limit-email@example.com"); err != nil {
				t.Fatalf("CreateEmailVerificationCode %d: %v", i+1, err)
			}
		}
		if _, err := core.CreateEmailVerificationCode(ctx, user.Id, "limit-email@example.com"); !errors.Is(err, ErrEmailVerificationCodeLimitExceeded) {
			t.Fatalf("extra CreateEmailVerificationCode error = %v, want ErrEmailVerificationCodeLimitExceeded", err)
		}
	})
}

func TestChattoCore_PrimaryVerifiedEmail(t *testing.T) {
	chattoCore, _ := setupTestCore(t)
	ctx := testContext(t)
	user, err := chattoCore.CreateUser(ctx, SystemActorID, "primary-email-user", "Primary Email User", "password123")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	// The first verified address becomes primary. Adding a second address must
	// not redirect future account email without an explicit user choice.
	if err := chattoCore.AddVerifiedEmailDirect(ctx, user.Id, "first@example.com"); err != nil {
		t.Fatalf("AddVerifiedEmailDirect first: %v", err)
	}
	if err := chattoCore.AddVerifiedEmailDirect(ctx, user.Id, "second@example.com"); err != nil {
		t.Fatalf("AddVerifiedEmailDirect second: %v", err)
	}
	primary, ok, err := chattoCore.PrimaryVerifiedEmail(ctx, user.Id)
	if err != nil {
		t.Fatalf("PrimaryVerifiedEmail: %v", err)
	}
	if !ok || primary.Email != "first@example.com" {
		t.Fatalf("primary = %+v, %t; want first@example.com", primary, ok)
	}

	// The user can select any address they have already verified.
	if err := chattoCore.SetPrimaryVerifiedEmail(ctx, user.Id, " SECOND@example.com "); err != nil {
		t.Fatalf("SetPrimaryVerifiedEmail: %v", err)
	}
	primary, ok, err = chattoCore.PrimaryVerifiedEmail(ctx, user.Id)
	if err != nil {
		t.Fatalf("PrimaryVerifiedEmail after change: %v", err)
	}
	if !ok || primary.Email != "second@example.com" {
		t.Fatalf("primary after change = %+v, %t; want second@example.com", primary, ok)
	}

	// An unverified address cannot become primary.
	if err := chattoCore.SetPrimaryVerifiedEmail(ctx, user.Id, "unknown@example.com"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("SetPrimaryVerifiedEmail unknown error = %v, want ErrNotFound", err)
	}
}

func TestChattoCore_ListUsersWithVerifiedEmail(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	t.Run("returns empty list when no users have verified emails", func(t *testing.T) {
		// Create user without verified email
		_, err := core.CreateUser(ctx, "system", "no-email-user", "No Email", "password123")
		if err != nil {
			t.Fatalf("Failed to create user: %v", err)
		}

		users, err := core.ListUsersWithVerifiedEmail(ctx)
		if err != nil {
			t.Fatalf("Failed to list users: %v", err)
		}

		// Should not include the user without verified email
		for _, u := range users {
			if u == "no-email-user" {
				t.Error("User without verified email should not be in list")
			}
		}
	})

	t.Run("returns users with verified emails", func(t *testing.T) {
		user1 := mustCreateUser(t, ctx, core, "system", "list-email-user1", "User 1", "password123")
		user2 := mustCreateUser(t, ctx, core, "system", "list-email-user2", "User 2", "password123")

		// Verify emails for both users
		if err := core.AddVerifiedEmailDirect(ctx, user1.Id, "list1@example.com"); err != nil {
			t.Fatalf("Failed to verify email for user1: %v", err)
		}
		if err := core.AddVerifiedEmailDirect(ctx, user2.Id, "list2@example.com"); err != nil {
			t.Fatalf("Failed to verify email for user2: %v", err)
		}

		users, err := core.ListUsersWithVerifiedEmail(ctx)
		if err != nil {
			t.Fatalf("Failed to list users: %v", err)
		}

		// Check both users are in the list
		userSet := make(map[string]bool)
		for _, u := range users {
			userSet[u] = true
		}

		if !userSet[user1.Id] {
			t.Errorf("User1 (%s) not found in verified users list", user1.Id)
		}
		if !userSet[user2.Id] {
			t.Errorf("User2 (%s) not found in verified users list", user2.Id)
		}
	})
}

func TestChattoCore_ApplyConfigOwners(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	owner, err := core.CreateVerifiedUser(ctx, SystemActorID, "config-owner", "Config Owner", "password123", "Owner@Example.com")
	if err != nil {
		t.Fatalf("create owner candidate: %v", err)
	}
	regular, err := core.CreateVerifiedUser(ctx, SystemActorID, "config-regular", "Config Regular", "password123", "regular@example.com")
	if err != nil {
		t.Fatalf("create regular user: %v", err)
	}

	if isOwner, err := core.IsServerOwner(ctx, owner.Id); err != nil || isOwner {
		t.Fatalf("owner candidate should not start as owner, owner=%v err=%v", isOwner, err)
	}

	core.config.Owners = config.OwnersConfig{Emails: []string{" owner@example.com "}}
	if err := core.applyConfigOwners(ctx); err != nil {
		t.Fatalf("apply config owners: %v", err)
	}

	if isOwner, err := core.IsServerOwner(ctx, owner.Id); err != nil || !isOwner {
		t.Fatalf("matching verified email should get owner role, owner=%v err=%v", isOwner, err)
	}
	if isOwner, err := core.IsServerOwner(ctx, regular.Id); err != nil || isOwner {
		t.Fatalf("non-matching verified email should not get owner role, owner=%v err=%v", isOwner, err)
	}

	eventsAfterApply := eventStreamMsgCount(t, core)
	if err := core.applyConfigOwners(ctx); err != nil {
		t.Fatalf("second apply config owners: %v", err)
	}
	eventsAfterSecondApply := eventStreamMsgCount(t, core)
	if eventsAfterSecondApply != eventsAfterApply {
		t.Fatalf("expected applyConfigOwners to be idempotent, got %d -> %d events", eventsAfterApply, eventsAfterSecondApply)
	}
}

func TestConfiguredOwnerVerificationAssignsRole(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)
	core.config.Owners = config.OwnersConfig{Emails: []string{"owner@example.com"}}
	user, err := core.CreateUser(ctx, SystemActorID, "new-config-owner", "New Config Owner", "password123")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if err := core.AddVerifiedEmailDirect(ctx, user.Id, "OWNER@example.com"); err != nil {
		t.Fatalf("AddVerifiedEmailDirect: %v", err)
	}
	if owner, err := core.IsServerOwner(ctx, user.Id); err != nil || !owner {
		t.Fatalf("owner after successful verification = %v, err=%v", owner, err)
	}
	if !core.rbacModel.hasRole(user.Id, RoleOwner) {
		t.Fatal("successful configured-owner verification returned without durable owner role")
	}
}

// TestConfiguredOwnerRepair covers an owner whose email was stored without the
// role, as after an interrupted verification.
func TestConfiguredOwnerRepair(t *testing.T) {
	for name, repair := range map[string]func(*ChattoCore, context.Context, string) error{
		"sign-in": func(c *ChattoCore, ctx context.Context, userID string) error {
			c.RepairConfiguredOwnerAtSignIn(ctx, userID)
			return nil
		},
		"repeated verification": func(c *ChattoCore, ctx context.Context, userID string) error {
			return c.AddVerifiedEmailDirect(ctx, userID, "owner@example.com")
		},
	} {
		t.Run(name, func(t *testing.T) {
			core, _ := setupTestCore(t)
			ctx := testContext(t)
			owner, err := core.CreateVerifiedUser(ctx, SystemActorID, "config-owner", "Config Owner", "password123", "owner@example.com")
			require.NoError(t, err)
			regular, err := core.CreateVerifiedUser(ctx, SystemActorID, "config-regular", "Config Regular", "password123", "regular@example.com")
			require.NoError(t, err)
			core.config.Owners = config.OwnersConfig{Emails: []string{"owner@example.com"}}
			require.False(t, core.rbacModel.hasRole(owner.Id, RoleOwner))

			require.NoError(t, repair(core, ctx, owner.Id))
			require.True(t, core.rbacModel.hasRole(owner.Id, RoleOwner))
			core.RepairConfiguredOwnerAtSignIn(ctx, regular.Id)
			require.False(t, core.rbacModel.hasRole(regular.Id, RoleOwner))

			before := eventStreamMsgCount(t, core)
			core.RepairConfiguredOwnerAtSignIn(ctx, owner.Id)
			require.Equal(t, before, eventStreamMsgCount(t, core))
		})
	}
}

func TestConfiguredOwnerRoleCannotDivergeFromEffectiveVisibility(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	configuredOwner, err := core.CreateVerifiedUser(ctx, SystemActorID, "configured-visibility-owner", "Configured Visibility Owner", "password123", "owner@example.com")
	if err != nil {
		t.Fatalf("create configured owner: %v", err)
	}
	otherOwner, err := core.CreateUser(ctx, SystemActorID, "other-visibility-owner", "Other Visibility Owner", "password123")
	if err != nil {
		t.Fatalf("create other owner: %v", err)
	}
	if err := core.AssignOwnerRole(ctx, otherOwner.Id); err != nil {
		t.Fatalf("assign other owner: %v", err)
	}
	core.config.Owners = config.OwnersConfig{Emails: []string{"owner@example.com"}}
	if err := core.applyConfigOwners(ctx); err != nil {
		t.Fatalf("apply configured owner: %v", err)
	}

	room, err := core.CreateRoom(ctx, otherOwner.Id, KindChannel, "", "configured-owner-visibility", "")
	if err != nil {
		t.Fatalf("create room: %v", err)
	}
	setRoomUniversalForTest(t, ctx, core, otherOwner.Id, room.Id, true)
	if err := core.DenyRoomPermission(ctx, otherOwner.Id, room.Id, RoleEveryone, PermRoomJoin); err != nil {
		t.Fatalf("deny everyone room.join: %v", err)
	}
	if visible, err := core.RoomMembershipExists(ctx, KindChannel, configuredOwner.Id, room.Id); err != nil || !visible {
		t.Fatalf("configured owner visibility before revoke = (%v, %v), want true", visible, err)
	}

	if err := core.RevokeServerRole(ctx, otherOwner.Id, configuredOwner.Id, RoleOwner); !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("revoke configured owner role error = %v, want ErrPermissionDenied", err)
	}
	if !core.rbacModel.hasRole(configuredOwner.Id, RoleOwner) {
		t.Fatal("configured owner role was revoked")
	}
	if visible, err := core.RoomMembershipExists(ctx, KindChannel, configuredOwner.Id, room.Id); err != nil || !visible {
		t.Fatalf("configured owner visibility after rejected revoke = (%v, %v), want true", visible, err)
	}
}

func TestChattoCore_AddVerifiedEmailDirect(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	t.Run("adds verified email directly", func(t *testing.T) {
		user := mustCreateUser(t, ctx, core, "system", "direct-verify-user", "Direct User", "password123")

		err := core.AddVerifiedEmailDirect(ctx, user.Id, "direct@example.com")
		if err != nil {
			t.Fatalf("Failed to add verified email: %v", err)
		}

		hasVerified, _ := core.HasVerifiedEmail(ctx, user.Id)
		if !hasVerified {
			t.Error("Expected user to have verified email")
		}
	})

	t.Run("is idempotent for same user", func(t *testing.T) {
		user := mustCreateUser(t, ctx, core, "system", "idempotent-direct-user", "Idempotent User", "password123")

		// Add same email twice
		err := core.AddVerifiedEmailDirect(ctx, user.Id, "idempotent-direct@example.com")
		if err != nil {
			t.Fatalf("First add failed: %v", err)
		}

		err = core.AddVerifiedEmailDirect(ctx, user.Id, "idempotent-direct@example.com")
		if err != nil {
			t.Fatalf("Second add should succeed (idempotent): %v", err)
		}
	})

	t.Run("normalizes direct email before storing", func(t *testing.T) {
		user := mustCreateUser(t, ctx, core, "system", "normalized-direct-user", "Normalized User", "password123")

		if err := core.AddVerifiedEmailDirect(ctx, user.Id, " Normalized@Example.COM "); err != nil {
			t.Fatalf("AddVerifiedEmailDirect: %v", err)
		}
		found, err := core.GetUserByVerifiedEmail(ctx, "normalized@example.com")
		if err != nil {
			t.Fatalf("GetUserByVerifiedEmail normalized: %v", err)
		}
		if found.GetId() != user.GetId() {
			t.Fatalf("normalized lookup user = %q, want %q", found.GetId(), user.GetId())
		}
		if claimed, err := core.IsEmailClaimed(ctx, " normalized@example.com "); err != nil || !claimed {
			t.Fatalf("IsEmailClaimed normalized = %t, %v; want true, nil", claimed, err)
		}
	})

	t.Run("returns error when email claimed by another user", func(t *testing.T) {
		user1 := mustCreateUser(t, ctx, core, "system", "direct-claim-user1", "User 1", "password123")
		user2 := mustCreateUser(t, ctx, core, "system", "direct-claim-user2", "User 2", "password123")

		// First user claims email
		err := core.AddVerifiedEmailDirect(ctx, user1.Id, "direct-claimed@example.com")
		if err != nil {
			t.Fatalf("First user failed to add email: %v", err)
		}

		// Second user tries to claim same email
		err = core.AddVerifiedEmailDirect(ctx, user2.Id, "direct-claimed@example.com")
		if err != ErrEmailAlreadyVerified {
			t.Errorf("Expected ErrEmailAlreadyVerified, got %v", err)
		}
	})

	t.Run("returns error when email claimed by another user (case-insensitive)", func(t *testing.T) {
		user1 := mustCreateUser(t, ctx, core, "system", "case-claim-user1", "User 1", "password123")
		user2 := mustCreateUser(t, ctx, core, "system", "case-claim-user2", "User 2", "password123")

		// First user claims email with uppercase
		err := core.AddVerifiedEmailDirect(ctx, user1.Id, "CASE-CLAIMED@EXAMPLE.COM")
		if err != nil {
			t.Fatalf("First user failed to add email: %v", err)
		}

		// Second user tries to claim same email with lowercase
		err = core.AddVerifiedEmailDirect(ctx, user2.Id, "case-claimed@example.com")
		if err != ErrEmailAlreadyVerified {
			t.Errorf("Expected ErrEmailAlreadyVerified for case-insensitive duplicate, got %v", err)
		}
	})

	t.Run("does not claim email for missing user", func(t *testing.T) {
		err := core.AddVerifiedEmailDirect(ctx, "UmissingVerifiedEmail", "missing-direct@example.com")
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("AddVerifiedEmailDirect error = %v, want ErrNotFound", err)
		}
		if claimed, err := core.IsEmailClaimed(ctx, "missing-direct@example.com"); err != nil || claimed {
			t.Fatalf("IsEmailClaimed after missing user add = %t, %v; want false, nil", claimed, err)
		}
	})

}

func TestChattoCore_GetUserByVerifiedEmail(t *testing.T) {
	core, _ := setupTestCore(t)
	ctx := testContext(t)

	t.Run("returns user when email is verified", func(t *testing.T) {
		user := mustCreateUser(t, ctx, core, "system", "lookup-by-email-user", "Lookup User", "password123")
		err := core.AddVerifiedEmailDirect(ctx, user.Id, "lookup@example.com")
		if err != nil {
			t.Fatalf("Failed to add verified email: %v", err)
		}

		found, err := core.GetUserByVerifiedEmail(ctx, "lookup@example.com")
		if err != nil {
			t.Fatalf("Failed to lookup user: %v", err)
		}
		if found.Id != user.Id {
			t.Errorf("Expected user ID %s, got %s", user.Id, found.Id)
		}
	})

	t.Run("returns error when email not found", func(t *testing.T) {
		_, err := core.GetUserByVerifiedEmail(ctx, "nonexistent@example.com")
		if err == nil {
			t.Error("Expected error for nonexistent email")
		}
	})

	t.Run("lookup is case-insensitive", func(t *testing.T) {
		user := mustCreateUser(t, ctx, core, "system", "case-insensitive-user", "Case User", "password123")
		err := core.AddVerifiedEmailDirect(ctx, user.Id, "CaseTest@Example.COM")
		if err != nil {
			t.Fatalf("Failed to add verified email: %v", err)
		}

		// Lookup with different casing
		found, err := core.GetUserByVerifiedEmail(ctx, "casetest@example.com")
		if err != nil {
			t.Fatalf("Failed to lookup user: %v", err)
		}
		if found.Id != user.Id {
			t.Errorf("Expected user ID %s, got %s", user.Id, found.Id)
		}
	})
}

func TestRemoveVerifiedEmail(t *testing.T) {
	ns, _ := testutil.StartNATS(t)
	c := startReplica(t, ns, testCoreConfig())
	ctx := testContext(t)
	u := mustCreateUser(t, ctx, c, SystemActorID, "remove-email", "Remove", "password123")
	const primary, secondary = "first@example.com", "second@example.com"
	require.NoError(t, c.AddVerifiedEmailDirect(ctx, u.Id, primary))
	require.ErrorIs(t, c.RemoveVerifiedEmail(ctx, u.Id, primary), ErrPrimaryEmailRemoval)
	require.ErrorIs(t, c.RemoveVerifiedEmail(ctx, u.Id, secondary), ErrNotFound)
	require.NoError(t, c.AddVerifiedEmailDirect(ctx, u.Id, secondary))
	require.ErrorIs(t, c.RemoveVerifiedEmail(ctx, u.Id, primary), ErrPrimaryEmailRemoval)
	token, err := c.CreatePasswordResetToken(ctx, secondary)
	require.NoError(t, err)
	require.NotEmpty(t, token)
	require.NoError(t, c.RemoveVerifiedEmail(ctx, u.Id, " Second@EXAMPLE.COM "))
	_, err = c.ValidatePasswordResetToken(ctx, token)
	require.ErrorIs(t, err, ErrPasswordResetTokenNotFound)
	link, err := c.CreatePasswordResetToken(ctx, secondary)
	require.NoError(t, err)
	require.Empty(t, link)
	_, _, err = c.LoginWithPassword(ctx, secondary, "password123", "")
	require.Error(t, err)
	for _, id := range []string{primary, "remove-email"} {
		_, _, err := c.LoginWithPassword(ctx, id, "password123", "")
		require.NoError(t, err)
	}

	facts, _, err := c.EventPublisher.SubjectEvents(ctx, evtstream.UserAggregate(u.Id).Subject(evtstream.EventUserVerifiedEmailRemoved))
	require.NoError(t, err)
	require.Len(t, facts, 1)
	require.Equal(t, emailHash(secondary), facts[0].GetUserVerifiedEmailRemoved().GetEmailHash())
	raw, err := proto.Marshal(facts[0])
	require.NoError(t, err)
	require.False(t, bytes.Contains(raw, []byte(secondary)))

	// A later verification must not revive the link, even for the same user.
	require.NoError(t, c.AddVerifiedEmailDirect(ctx, u.Id, secondary))
	require.ErrorIs(t, c.ResetPassword(ctx, token, "unused"), ErrPasswordResetTokenNotFound)
	require.NoError(t, c.RemoveVerifiedEmail(ctx, u.Id, secondary))
	other := mustCreateUser(t, ctx, c, SystemActorID, "next-owner", "Next", "password123")
	code, err := c.CreateEmailVerificationCode(ctx, other.Id, secondary)
	require.NoError(t, err)
	_, err = c.VerifyEmailCode(ctx, other.Id, secondary, code)
	require.NoError(t, err)
	require.NoError(t, c.DeleteUser(ctx, SystemActorID, u.Id))
	for _, replica := range []*ChattoCore{c, startReplica(t, ns, testCoreConfig())} {
		owner, err := replica.GetUserByVerifiedEmail(ctx, secondary)
		require.NoError(t, err)
		require.Equal(t, other.Id, owner.Id)
	}
}

func TestRemoveVerifiedEmailRacesPrimarySelection(t *testing.T) {
	ns, _ := testutil.StartNATS(t)
	c := startReplica(t, ns, testCoreConfig())
	ctx := testContext(t)
	u := mustCreateUser(t, ctx, c, SystemActorID, "email-race", "Race", "password123")
	const first, second = "first@example.com", "second@example.com"
	require.NoError(t, c.AddVerifiedEmailDirect(ctx, u.Id, first))
	require.NoError(t, c.AddVerifiedEmailDirect(ctx, u.Id, second))
	peer := startReplica(t, ns, testCoreConfig())
	done := make(chan error, 1)
	go func() { done <- peer.SetPrimaryVerifiedEmail(ctx, u.Id, second) }()
	removed := c.RemoveVerifiedEmail(ctx, u.Id, second)
	selected := <-done
	if removed == nil {
		require.ErrorIs(t, selected, ErrNotFound)
	} else {
		require.ErrorIs(t, removed, ErrPrimaryEmailRemoval)
		require.NoError(t, selected)
	}
}

func TestRemoveVerifiedEmailKeepsGrantedOwnerRole(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	u := mustCreateUser(t, ctx, c, SystemActorID, "configured-owner", "Owner", "password123")
	const owner = "owner@example.com"
	c.config.Owners = config.OwnersConfig{Emails: []string{owner}}
	require.NoError(t, c.AddVerifiedEmailDirect(ctx, u.Id, "first@example.com"))
	require.NoError(t, c.AddVerifiedEmailDirect(ctx, u.Id, owner))
	require.NoError(t, c.RemoveVerifiedEmail(ctx, u.Id, owner))
	configured, err := c.isConfiguredOwner(ctx, u.Id)
	require.NoError(t, err)
	require.False(t, configured)
	require.True(t, c.rbacModel.hasRole(u.Id, RoleOwner))
}

func TestProviderEmailMatchGuards(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	first := mustCreateUser(t, ctx, c, SystemActorID, "first", "First", "password123")
	second := mustCreateUser(t, ctx, c, SystemActorID, "second", "Second", "password123")
	const email = "shared@example.org"
	require.NoError(t, c.AddVerifiedEmailDirect(ctx, first.Id, "primary@example.org"))
	require.NoError(t, c.AddVerifiedEmailDirect(ctx, first.Id, email))
	provider := config.AuthProviderConfig{ID: "company", Type: "oidc", IssuerURL: "https://issuer.example", MatchByVerifiedEmail: true, MatchEmailDomains: []string{"Example.ORG"}}
	require.NoError(t, c.checkProviderEmailMatch(provider, email, first.Id))
	require.NoError(t, c.RemoveVerifiedEmail(ctx, first.Id, email))
	require.NoError(t, c.AddVerifiedEmailDirect(ctx, second.Id, email))
	require.ErrorIs(t, c.checkProviderEmailMatch(provider, email, first.Id), ErrNotAuthenticated)
	require.NoError(t, c.LinkExternalIdentity(ctx, provider.ID, provider.Type, provider.IssuerURL, "known", first.Id))
	user, _, err := c.ResolveProviderLogin(ctx, provider, provider.IssuerURL, "known", email)
	require.NoError(t, err)
	require.Equal(t, first.Id, user.Id)
	require.NoError(t, c.GrantUserPermission(ctx, SystemActorID, first.Id, PermUserManageAccounts))
	require.NoError(t, c.SetUserDeactivated(ctx, first.Id, second.Id, true))
	_, _, err = c.ResolveProviderLogin(ctx, provider, provider.IssuerURL, "new", email)
	require.ErrorIs(t, err, ErrNotAuthenticated)
	linked, err := c.GetUserByExternalIdentity(ctx, provider.IssuerURL, "new")
	require.NoError(t, err)
	require.Nil(t, linked)
}

func TestProviderEmailMatchConcurrentSubjects(t *testing.T) {
	ns, _ := testutil.StartNATS(t)
	first := startReplica(t, ns, testCoreConfig())
	second := startReplica(t, ns, testCoreConfig())
	ctx := testContext(t)
	user := mustCreateUser(t, ctx, first, SystemActorID, "existing", "Existing", "password123")
	const email = "member@example.org"
	require.NoError(t, first.AddVerifiedEmailDirect(ctx, user.Id, email))
	provider := config.AuthProviderConfig{ID: "company", Type: "oidc", IssuerURL: "https://issuer.example", MatchByVerifiedEmail: true}
	results := make(chan error, 2)
	start := make(chan struct{})
	for subject, replica := range map[string]*ChattoCore{"one": first, "two": second} {
		go func() {
			<-start
			matched, _, err := replica.ResolveProviderLogin(ctx, provider, provider.IssuerURL, subject, email)
			if err == nil && (matched == nil || matched.Id != user.Id) {
				err = errors.New("wrong email match")
			}
			results <- err
		}()
	}
	close(start)
	a, b := <-results, <-results
	if a != nil {
		a, b = b, a
	}
	require.NoError(t, a)
	require.ErrorIs(t, b, ErrProviderEmailConflict)
}

func TestProviderEmailMatchOIDCIssuerGuards(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	user := mustCreateUser(t, ctx, c, SystemActorID, "linked", "Linked", "password123")
	const email = "linked@example.org"
	require.NoError(t, c.AddVerifiedEmailDirect(ctx, user.Id, email))
	provider := config.AuthProviderConfig{ID: "company", Type: "oidc", IssuerURL: "https://accounts.google.com", MatchByVerifiedEmail: true}
	require.NoError(t, c.LinkExternalIdentity(ctx, provider.ID, provider.Type, "accounts.google.com", "first", user.Id))
	for _, issuer := range []string{"accounts.google.com", provider.IssuerURL} {
		_, _, err := c.ResolveProviderLogin(ctx, provider, issuer, "replacement", email)
		require.ErrorIs(t, err, ErrProviderEmailConflict)
	}
	provider.IssuerURL = "https://other.example"
	require.NoError(t, c.checkProviderEmailMatch(provider, email, user.Id))
	_, err := c.appendUserEvent(ctx, user.Id, newEvent(SystemActorID, &evtv1.Event{Event: &evtv1.Event_UserOidcSubjectLinked{
		UserOidcSubjectLinked: &evtv1.UserOIDCSubjectLinkedEvent{UserId: user.Id, SubjectHash: ExternalIdentityHash(provider.IssuerURL, "legacy")},
	}}), "", nil)
	require.NoError(t, err)
	_, _, err = c.ResolveProviderLogin(ctx, provider, provider.IssuerURL, "replacement", email)
	require.ErrorIs(t, err, ErrProviderEmailConflict)
}
