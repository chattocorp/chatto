package core

import (
	"sync"
	"testing"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/pkg/events"
	"github.com/stretchr/testify/require"
)

func TestPermissionSplits(t *testing.T) {
	for _, pair := range []struct{ from, to Permission }{{PermUserInvite, PermUserManageInvites}, {PermUserManageAccounts, PermUserManageIdentities}} {
		t.Run(string(pair.to), func(t *testing.T) {
			testPermissionUpgrade(t, pair.from, pair.to)
			testEmptyUpgrade(t, pair.from, pair.to)
		})
	}
}

func testPermissionUpgrade(t *testing.T, from, to Permission) {
	h := newTestEventHarness(t)
	ctx := testContext(t)
	decisions := []rbacSeedDecision{
		{scope: ScopeServer, subject: RoleAdmin, permission: from, decision: DecisionAllow},
		{scope: ScopeServer, subject: RoleEveryone, permission: from, decision: DecisionDeny},
		{scope: ScopeServer, subjectKind: evtv1.RbacPermissionSubjectKind_RBAC_PERMISSION_SUBJECT_KIND_USER, subject: "Udenied", permission: from, decision: DecisionDeny},
	}
	entries := rbacSeedEntries(defaultRBACRoles(), nil, decisions)
	entries[0].Expect = events.ExpectFilterSeq(evtstream.RBACSubjectFilter(), 0)
	_, err := h.publisher.AppendBatch(ctx, entries)
	require.NoError(t, err)
	c := &ChattoCore{EventPublisher: h.publisher}
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for range 2 {
		wg.Go(func() { results <- c.splitServerPermission(ctx, from, to) })
	}
	wg.Wait()
	close(results)
	for err := range results {
		require.NoError(t, err)
	}
	rbac, _ := replayRBACLog(t, h)
	for _, decision := range decisions {
		require.Equal(t, decision.decision, rbac.GetDecision(ScopeServer, "", decision.subject, to))
		require.Equal(t, decision.decision, rbac.GetDecision(ScopeServer, "", decision.subject, from))
	}
	clear := newEvent(SystemActorID, &evtv1.Event{Event: &evtv1.Event_RbacPermissionCleared{
		RbacPermissionCleared: rbacPermissionClearedEvent(ScopeServer, "", evtv1.RbacPermissionSubjectKind_RBAC_PERMISSION_SUBJECT_KIND_ROLE, RoleAdmin, to),
	}})
	_, seq := replayRBACLog(t, h)
	_, err = h.publisher.AppendBatch(ctx, []evtstream.BatchEntry{{Subject: rbacSubjectForEvent(clear), Event: clear, Expect: events.ExpectFilterSeq(evtstream.RBACSubjectFilter(), seq)}})
	require.NoError(t, err)
	_, before := replayRBACLog(t, h)
	require.NoError(t, c.splitServerPermission(ctx, from, to))
	rbac, after := replayRBACLog(t, h)
	require.Equal(t, before, after)
	require.Equal(t, DecisionNone, rbac.GetDecision(ScopeServer, "", RoleAdmin, to))
}

func testEmptyUpgrade(t *testing.T, from, to Permission) {
	h := newTestEventHarness(t)
	ctx := testContext(t)
	c := &ChattoCore{EventPublisher: h.publisher}
	require.NoError(t, c.splitServerPermission(ctx, from, to))
	entries := rbacSeedEntries(nil, nil, []rbacSeedDecision{
		{scope: ScopeServer, subject: RoleEveryone, permission: from, decision: DecisionAllow},
	})
	_, seq := replayRBACLog(t, h)
	entries[0].Expect = events.ExpectFilterSeq(evtstream.RBACSubjectFilter(), seq)
	_, err := h.publisher.AppendBatch(ctx, entries)
	require.NoError(t, err)
	require.NoError(t, c.splitServerPermission(ctx, from, to))
	rbac, _ := replayRBACLog(t, h)
	require.Equal(t, DecisionNone, rbac.GetDecision(ScopeServer, "", RoleEveryone, to))
}

func TestInvitationPermissionBootstrap(t *testing.T) {
	require.Contains(t, DefaultAdminPermissions(), PermUserInvite)
	require.Contains(t, DefaultAdminPermissions(), PermUserManageInvites)
	require.NotContains(t, DefaultEveryonePermissions(), PermUserInvite)
	require.NotContains(t, DefaultEveryonePermissions(), PermUserManageInvites)
}

func TestIdentityPermissionFreshBootstrap(t *testing.T) {
	h := newTestEventHarness(t)
	ctx := testContext(t)
	c := &ChattoCore{EventPublisher: h.publisher, logger: testCoreLogger()}
	for range 2 {
		require.NoError(t, c.seedDefaultRBAC(ctx))
		require.NoError(t, c.splitServerPermission(ctx, PermUserManageAccounts, PermUserManageIdentities))
		rbac, _ := replayRBACLog(t, h)
		require.Equal(t, DecisionAllow, rbac.GetDecision(ScopeServer, "", RoleAdmin, PermUserManageAccounts))
		for _, role := range []string{RoleAdmin, RoleEveryone} {
			require.Equal(t, DecisionNone, rbac.GetDecision(ScopeServer, "", role, PermUserManageIdentities))
		}
	}
}
