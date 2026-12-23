package core

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSetRolePermissionStateRejectsUnknownRole(t *testing.T) {
	c, _ := setupTestCore(t)
	ctx := testContext(t)
	owner, err := c.CreateUser(ctx, SystemActorID, "manager", "Manager", "password123")
	require.NoError(t, err)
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
