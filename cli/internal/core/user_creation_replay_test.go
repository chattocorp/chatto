package core

import (
	"context"
	"testing"
	"time"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	"github.com/chattocorp/chatto/cli/internal/testutil"
	"github.com/stretchr/testify/require"
)

func TestAdminCreateUserCancelledAfterCommit(t *testing.T) {
	ns, _ := testutil.StartNATS(t)
	c := startReplica(t, ns, testCoreConfig())
	ctx := testContext(t)
	request, cancel := context.WithCancel(ctx)
	defer cancel()
	const email = "replay@example.org"
	filter := evtstream.UserSubjectFilter()
	before, err := c.EventPublisher.LastSubjectSeq(ctx, filter)
	require.NoError(t, err)
	done := make(chan error, 1)
	// Hold the user projection while the batch commits. The request must
	// return before the projection can advance, just like a lost connection.
	err = c.userModel.users.Projector().WithReadBarrier(func(uint64) error {
		go func() {
			_, err := c.AdminCreateUserAs(request, SystemActorID, AdminCreateUserRequest{Login: "replayed", DisplayName: "Recovered", VerifiedEmail: email, Password: "test-password"})
			done <- err
		}()
		require.Eventually(t, func() bool {
			seq, err := c.EventPublisher.LastSubjectSeq(ctx, filter)
			return err == nil && seq > before
		}, 5*time.Second, 10*time.Millisecond)
		cancel()
		select {
		case err := <-done:
			require.ErrorIs(t, err, context.Canceled)
		case <-time.After(5 * time.Second):
			t.Fatal("cancelled creation did not return")
		}
		return nil
	})
	require.NoError(t, err)
	// A fresh replica cannot use any of the creator's cached plaintext keys.
	replay := startReplica(t, ns, testCoreConfig())
	user, err := replay.GetUserByVerifiedEmail(ctx, email)
	require.NoError(t, err)
	require.Equal(t, "replayed", user.GetLogin())
	require.Equal(t, "Recovered", user.GetDisplayName())
}
