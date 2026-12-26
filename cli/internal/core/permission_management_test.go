package core

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
)

func TestSetRolePermissionStateRejectsUnknownRole(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	owner := mustCreateUser(t, ctx, c, SystemActorID, "manager", "Manager", "password123")
	require.NoError(t, c.AssignOwnerRole(ctx, owner.Id))

	group, err := c.roomLayout.CreateRoomGroup(ctx, SystemActorID, "Group", "")
	require.NoError(t, err)
	room, err := c.CreateRoom(ctx, SystemActorID, KindChannel, "", "channel", "")
	require.NoError(t, err)
	for _, scope := range []PermissionTargetScope{
		{Kind: MatrixScopeServer},
		{Kind: MatrixScopeDM},
		{Kind: MatrixScopeGroup, ID: group.Id},
		{Kind: MatrixScopeRoom, ID: room.Id},
	} {
		t.Run(string(scope.Kind), func(t *testing.T) {
			for _, state := range []PermissionState{PermissionStateNone, PermissionStateDeny, PermissionStateAllow} {
				err := c.SetRolePermissionState(ctx, owner.Id, "helper", scope, PermMessagePost, state)
				assert.ErrorIs(t, err, ErrRoleNotFound, "state %s", state)
			}
		})
	}

	// Read the projected decisions. The creation response always has empty permission lists.
	_, err = c.AdminCreateServerRole(ctx, owner.Id, AdminRoleInput{Name: "helper", DisplayName: "Helper"})
	require.NoError(t, err)
	require.Empty(t, c.rbacModel.rolePermissionDecisions("helper"))
}

func TestPermissionStateStoresOneEventPerChange(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	owner := mustCreateUser(t, ctx, c, SystemActorID, "manager", "Manager", "password123")
	require.NoError(t, c.AssignOwnerRole(ctx, owner.Id))
	user := mustCreateUser(t, ctx, c, SystemActorID, "target", "Target", "password123")
	scope := PermissionTargetScope{Kind: MatrixScopeServer}

	for _, tc := range []struct {
		kind evtv1.RbacPermissionSubjectKind
		id   string
		set  func(context.Context, string, string, PermissionTargetScope, Permission, PermissionState) error
	}{
		{evtv1.RbacPermissionSubjectKind_RBAC_PERMISSION_SUBJECT_KIND_ROLE, RoleModerator, c.SetRolePermissionState},
		{evtv1.RbacPermissionSubjectKind_RBAC_PERMISSION_SUBJECT_KIND_USER, user.Id, c.SetUserPermissionState},
	} {
		t.Run(tc.kind.String(), func(t *testing.T) {
			filter := evtstream.RBACSubjectFilter()
			before, err := c.EventPublisher.LastSubjectSeq(ctx, filter)
			require.NoError(t, err)
			for _, state := range []PermissionState{PermissionStateAllow, PermissionStateDeny, PermissionStateNone} {
				for range 2 {
					require.NoError(t, tc.set(ctx, owner.Id, tc.id, scope, PermRoomCreate, state))
				}
			}
			history, _, err := c.EventPublisher.SubjectEventsAfter(ctx, filter, before)
			require.NoError(t, err)
			require.Len(t, history, 3)
			for _, subject := range []*evtv1.RbacPermissionSubject{
				history[0].GetRbacPermissionGranted().GetSubject(),
				history[1].GetRbacPermissionDenied().GetSubject(),
				history[2].GetRbacPermissionCleared().GetSubject(),
			} {
				require.Equal(t, tc.kind, subject.GetKind())
				require.Equal(t, tc.id, subject.GetId())
			}
		})
	}
}

func TestRolePermissionMatrixAppliesMessageReadInclusion(t *testing.T) {
	scope := PermissionMatrixScope{ID: "server", Kind: MatrixScopeServer}

	t.Run("broad allow wins over narrow deny", func(t *testing.T) {
		cell, ok := buildRolePermissionCell(
			PermMessageReadInteractions,
			scope,
			[]Permission{PermMessageRead},
			[]Permission{PermMessageReadInteractions},
			nil, nil,
			nil, nil, nil, nil, nil,
		)
		if !ok {
			t.Fatal("narrow permission did not apply at server scope")
		}
		if cell.Override != MatrixDecisionDeny || cell.Effective != MatrixDecisionAllow {
			t.Fatalf("cell = %+v, want deny override and allow effective decision", cell)
		}
	})

	t.Run("narrow allow is independent of broad deny", func(t *testing.T) {
		cell, ok := buildRolePermissionCell(
			PermMessageReadInteractions,
			scope,
			[]Permission{PermMessageReadInteractions},
			[]Permission{PermMessageRead},
			nil, nil,
			nil, nil, nil, nil, nil,
		)
		if !ok {
			t.Fatal("narrow permission did not apply at server scope")
		}
		if cell.Override != MatrixDecisionAllow || cell.Effective != MatrixDecisionAllow {
			t.Fatalf("cell = %+v, want allow override and effective decision", cell)
		}
	})
}

// This test does not call t.Parallel: installTestPermissionInclusion changes
// the package-wide permission catalog.
func TestRolePermissionMatrixAppliesExplicitInclusion(t *testing.T) {
	broad, narrow := installTestPermissionInclusion(t)
	cell, ok := buildRolePermissionCell(
		narrow,
		PermissionMatrixScope{ID: "server", Kind: MatrixScopeServer},
		[]Permission{broad},
		[]Permission{narrow},
		nil, nil,
		nil, nil, nil, nil, nil,
	)
	if !ok {
		t.Fatal("narrow permission did not apply at server scope")
	}
	if cell.Override != MatrixDecisionDeny || cell.Effective != MatrixDecisionAllow {
		t.Fatalf("cell = %+v, want deny override and included allow", cell)
	}
}

func TestRoomManagerCannotDelegateBeyondAuthority(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	group := mustCreateRoomGroup(t, ctx, c, SystemActorID, "Scope", "")
	room := mustCreateRoom(t, ctx, c, SystemActorID, KindChannel, group.Id, "local", "")
	manager := newRoomManagerForTest(t, ctx, c, "local-editor", room.Id)
	require.NoError(t, c.GrantUserGroupPermission(ctx, SystemActorID, group.Id, manager, PermRoomManage))
	_, err := c.CreateServerRole(ctx, SystemActorID, "helper", "Helper", "")
	require.NoError(t, err)
	require.NoError(t, c.AssignServerRole(ctx, SystemActorID, manager, "helper"))
	roomTarget := PermissionTargetScope{Kind: MatrixScopeRoom, ID: room.Id}
	groupTarget := PermissionTargetScope{Kind: MatrixScopeGroup, ID: group.Id}
	for _, target := range []PermissionTargetScope{roomTarget, groupTarget} {
		for _, role := range []string{"helper", RoleEveryone} {
			change := func(state PermissionState) error {
				return c.SetRolePermissionState(ctx, manager, role, target, PermRoomMemberRemove, state)
			}
			require.ErrorIs(t, change(PermissionStateAllow), ErrPermissionDenied)
			require.NoError(t, change(PermissionStateDeny))
			require.ErrorIs(t, change(PermissionStateNone), ErrPermissionDenied)
			require.ErrorIs(t, change(PermissionStateAllow), ErrPermissionDenied)
		}
	}
	// A personal exception in one room restricts delegation to the group.
	require.NoError(t, c.GrantUserGroupPermission(ctx, SystemActorID, group.Id, manager, PermMessagePin))
	require.NoError(t, c.DenyUserRoomPermission(ctx, SystemActorID, room.Id, manager, PermMessagePin))
	require.ErrorIs(t, c.SetRolePermissionState(ctx, manager, "helper", groupTarget, PermMessagePin, PermissionStateAllow), ErrPermissionDenied)
	require.NoError(t, c.ClearUserRoomPermissionState(ctx, SystemActorID, room.Id, manager, PermMessagePin))
	require.NoError(t, c.SetRolePermissionState(ctx, manager, "helper", groupTarget, PermMessagePin, PermissionStateAllow))
	require.NoError(t, c.GrantUserPermission(ctx, SystemActorID, manager, PermRoleManage))
	require.NoError(t, c.SetRolePermissionState(ctx, manager, "helper", roomTarget, PermRoomMemberRemove, PermissionStateNone))
	require.NoError(t, c.SetRolePermissionState(ctx, manager, RoleEveryone, roomTarget, PermRoomMemberRemove, PermissionStateAllow))
}

func TestLocalRoleAssignmentMatrixGate(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	owner := mustCreateUser(t, ctx, c, SystemActorID, "matrix-owner", "Owner", "password123")
	require.NoError(t, c.AssignOwnerRole(ctx, owner.Id))
	group := mustCreateRoomGroup(t, ctx, c, SystemActorID, "Matrix", "")
	room := mustCreateRoom(t, ctx, c, SystemActorID, KindChannel, group.Id, "matrix", "")
	for _, target := range []PermissionTargetScope{{Kind: MatrixScopeGroup, ID: group.Id}, {Kind: MatrixScopeRoom, ID: room.Id}} {
		require.ErrorIs(t, c.SetRolePermissionState(ctx, owner.Id, RoleEveryone, target, PermRoleAssign, PermissionStateAllow), ErrScopedRolesUnsupported)
		require.ErrorIs(t, c.SetUserPermissionState(ctx, owner.Id, owner.Id, target, PermRoleAssign, PermissionStateAllow), ErrScopedRolesUnsupported)
	}
	for _, ids := range [][2]string{{"", group.Id}, {room.Id, ""}} {
		tier, err := c.GetRolePermissionTierMatrix(ctx, owner.Id, ids[0], ids[1])
		require.NoError(t, err)
		require.NotContains(t, tier.ApplicablePermissions, string(PermRoleAssign))
	}
	tier, err := c.GetRolePermissionTierMatrix(ctx, owner.Id, "", "")
	require.NoError(t, err)
	require.Contains(t, tier.ApplicablePermissions, string(PermRoleAssign))
}
