// SPDX-FileCopyrightText: 2026-present Chatto contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package evtstream

import (
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/cli/internal/testutil"
)

func TestScopedRoleFrame(t *testing.T) {
	// Freeze the complete persisted records independently of the generated schema.
	for _, tc := range []struct{ role, record string }{
		{"owner", testutil.ScopedOwnerRecord},
		{"muted", testutil.ScopedDenialRecord},
	} {
		t.Run(tc.role, func(t *testing.T) {
			data := []byte(tc.record)
			// A pre-frame binary calls proto.Unmarshal directly. It must not
			// succeed with an unset oneof and silently skip an assignment.
			require.Error(t, proto.Unmarshal(data, &evtv1.Event{}))
			var event evtv1.Event
			require.NoError(t, DecodeEvent(data, &event))
			a := event.GetRbacScopedRoleAssigned().GetAssignment()
			require.Equal(t, tc.role, a.GetRoleName())
			require.Equal(t, "U1", a.GetUserId())
			require.Equal(t, "R1", a.GetTarget().GetRoomId())
			encoded, err := marshalEvent(&event)
			require.NoError(t, err)
			require.Equal(t, data, encoded)
			_, err = encodeEvent(&event)
			require.ErrorIs(t, err, ErrInvalidEvent)
			for _, bad := range [][]byte{data[2:], data[:1], data[:2], data[:len(data)-1], {0, 128}, append([]byte{0, 2}, data[2:]...), {0, 1, 10, 1, 'X', 250, 50, 0}} {
				require.Error(t, DecodeEvent(bad, &evtv1.Event{}))
			}
			revoke := &evtv1.Event{Id: "revoke", Event: &evtv1.Event_RbacScopedRoleRevoked{RbacScopedRoleRevoked: &evtv1.RbacScopedRoleRevokedEvent{Assignment: a}}}
			wire, err := marshalEvent(revoke)
			require.NoError(t, err)
			require.Error(t, proto.Unmarshal(wire, &evtv1.Event{}))
			decoded, err := decodeEventData(wire)
			require.NoError(t, err)
			require.True(t, proto.Equal(revoke, decoded))
			_, err = encodeEvent(revoke)
			require.ErrorIs(t, err, ErrInvalidEvent)
		})
	}
}

func TestScopedRoleFrameRejectsInvalidTargets(t *testing.T) {
	for _, target := range []*evtv1.RbacRoleAssignmentTarget{
		nil, {}, {Target: &evtv1.RbacRoleAssignmentTarget_RoomId{}},
		{Target: &evtv1.RbacRoleAssignmentTarget_GroupId{GroupId: "server"}},
		{Target: &evtv1.RbacRoleAssignmentTarget_RoomId{RoomId: "dm"}},
		{Target: &evtv1.RbacRoleAssignmentTarget_GroupId{GroupId: "G.>"}},
		{Target: &evtv1.RbacRoleAssignmentTarget_Thread{Thread: &evtv1.RbacThreadTarget{RoomId: "R1"}}},
		{Target: &evtv1.RbacRoleAssignmentTarget_Thread{Thread: &evtv1.RbacThreadTarget{RootEventId: "root"}}},
	} {
		a := &evtv1.RbacScopedRoleAssignment{UserId: "U", RoleName: "owner", Target: target}
		event := &evtv1.Event{Id: "bad", Event: &evtv1.Event_RbacScopedRoleAssigned{RbacScopedRoleAssigned: &evtv1.RbacScopedRoleAssignedEvent{Assignment: a}}}
		_, err := marshalEvent(event)
		require.ErrorIs(t, err, ErrInvalidEvent)
		data, err := proto.Marshal(event)
		require.NoError(t, err)
		require.ErrorIs(t, DecodeEvent(append([]byte{0, 1}, data...), &evtv1.Event{}), ErrInvalidEvent)
	}
}
