// SPDX-FileCopyrightText: 2026-present Chatto contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package core

import (
	"context"
	"slices"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/pkg/events"
)

// AssignScopedRole grants one local assignment. Server roles and provider
// ownership are independent, even when the role name matches.
func (c *ChattoCore) AssignScopedRole(ctx context.Context, actorID, userID, roleName string, target RoleAssignmentTarget) error {
	return c.changeScopedRole(ctx, actorID, scopedRoleAssignment{userID, roleName, target}, false, c.EventPublisher.AppendAt)
}

// RevokeScopedRole removes only the named assignment at the exact target.
func (c *ChattoCore) RevokeScopedRole(ctx context.Context, actorID, userID, roleName string, target RoleAssignmentTarget) error {
	return c.changeScopedRole(ctx, actorID, scopedRoleAssignment{userID, roleName, target}, true, c.EventPublisher.AppendAt)
}

type appendScopedRole func(context.Context, string, *evtv1.Event, events.Expectation) (uint64, error)

func (c *ChattoCore) changeScopedRole(ctx context.Context, actor string, a scopedRoleAssignment, revoke bool, appendAt appendScopedRole) error {
	event := newEvent(actor, a.event(revoke))
	_, err := retryOnConflict(ctx, "change local role assignment", nil, func(int) (struct{}, error) {
		var expect events.Expectation
		if revoke {
			// A deletion also drops the assignment. Revoke needs only RBAC
			// OCC, so chat traffic cannot delay removal of authority.
			seq, err := c.EventPublisher.LastSubjectSeq(ctx, evtstream.RBACSubjectFilter())
			if err != nil {
				return struct{}{}, err
			}
			expect = events.ExpectFilterSeq(evtstream.RBACSubjectFilter(), seq)
		}
		if err := c.roomModel.waitForContentCurrent(ctx); err != nil {
			return struct{}{}, err
		}
		var noop bool
		err := c.ReadServerContentView(ctx, func(readCtx context.Context, seq uint64) error {
			if err := c.scopedRoleAuthority(readCtx, actor, a, revoke); err != nil {
				return err
			}
			roles := c.rbacModel.rbac.Projection().ScopedRoles(a.userID, a.target)
			noop = slices.Contains(roles, a.roleName) != revoke
			if !revoke {
				// One assignment must never follow deletion of its user, role,
				// group or room. A single record cannot guard those aggregates
				// separately. Guard the exact content generation (ADR-068).
				expect = events.ExpectStreamSeq(seq)
			}
			return nil
		})
		if err != nil || noop {
			return struct{}{}, stopRetry(err)
		}
		subject := rbacSubjectForEvent(event)
		seq, err := appendAt(ctx, subject, event, expect)
		if err != nil {
			return struct{}{}, err
		}
		return struct{}{}, c.rbacModel.waitFor(ctx, events.SubjectPosition(subject, seq))
	})
	return err
}

func (a scopedRoleAssignment) event(revoke bool) *evtv1.Event {
	target := roleTargetProto(a.target)
	if revoke {
		return &evtv1.Event{Event: &evtv1.Event_RbacRoleRevoked{RbacRoleRevoked: &evtv1.RbacRoleRevokedEvent{
			UserId: a.userID, RoleName: a.roleName, Target: target,
		}}}
	}
	return &evtv1.Event{Event: &evtv1.Event_RbacRoleAssigned{RbacRoleAssigned: &evtv1.RbacRoleAssignedEvent{
		UserId: a.userID, RoleName: a.roleName, Target: target,
	}}}
}
