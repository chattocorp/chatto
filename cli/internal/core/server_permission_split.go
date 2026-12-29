package core

import (
	"context"
	"errors"
	"fmt"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/pkg/events"
	"google.golang.org/protobuf/proto"
)

func (c *ChattoCore) splitInvitationPermissions(ctx context.Context) error {
	return c.splitServerPermission(ctx, PermUserInvite, PermUserManageInvites)
}

// splitServerPermission copies current role and user decisions once. The first
// destination decision, even a clear, permanently closes the gate. The RBAC
// tail protects the atomic copy from concurrent edits and replica startup.
func (c *ChattoCore) splitServerPermission(ctx context.Context, from, to Permission) error {
	for range maxRBACMutationRetries {
		replay := NewRBACProjection()
		var seq uint64
		for {
			page, err := c.EventPublisher.SubjectRecordsAfterPage(ctx, evtstream.RBACSubjectFilter(), seq, 500, 1<<20)
			if err != nil {
				return err
			}
			for _, record := range page.Records {
				event := &evtv1.Event{}
				if err := proto.Unmarshal(record.Data, event); err != nil {
					return fmt.Errorf("decode RBAC permission history: %w", err)
				}
				permission, _, _ := rbacUpgradeDecision(event)
				if Permission(permission) == to {
					return nil
				}
				if err := replay.Apply(event, record.Sequence); err != nil {
					return err
				}
			}
			seq = page.LastSequence
			if !page.More {
				break
			}
		}
		var decisions []rbacSeedDecision
		for _, decision := range replay.Decisions() {
			if decision.permission == from && decision.scope == ScopeServer {
				decision.permission = to
				decisions = append(decisions, decision)
			}
		}
		entries := rbacSeedEntries(nil, nil, decisions)
		if len(entries) == 0 {
			entries = []evtstream.BatchEntry{permissionSplitMarker(to)}
		}
		entries[0].Expect = events.ExpectFilterSeq(evtstream.RBACSubjectFilter(), seq)
		if _, err := c.EventPublisher.AppendBatch(ctx, entries); err != nil {
			if errors.Is(err, events.ErrConflict) {
				continue
			}
			return err
		}
		return nil
	}
	return fmt.Errorf("split %s into %s: %w", from, to, events.ErrConflict)
}

// A clear records completion without granting or denying any authority.
func permissionSplitMarker(to Permission) evtstream.BatchEntry {
	event := newEvent(SystemActorID, &evtv1.Event{Event: &evtv1.Event_RbacPermissionCleared{
		RbacPermissionCleared: rbacPermissionClearedEvent(ScopeServer, "", evtv1.RbacPermissionSubjectKind_RBAC_PERMISSION_SUBJECT_KIND_ROLE, RoleEveryone, to),
	}})
	return evtstream.BatchEntry{Subject: rbacSubjectForEvent(event), Event: event}
}
