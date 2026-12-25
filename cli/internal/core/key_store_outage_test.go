// SPDX-FileCopyrightText: 2026-present Chatto contributors
//
// SPDX-License-Identifier: AGPL-3.0-or-later

package core

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/nats-io/nats.go"
	"github.com/stretchr/testify/require"

	"github.com/chattocorp/chatto/cli/internal/kms"
	"github.com/chattocorp/chatto/cli/internal/testutil"
)

// interruptedKeyWrapper times out for the next failures unwraps.
type interruptedKeyWrapper struct {
	kms.KeyWrapper
	failures atomic.Int32
}

func (w *interruptedKeyWrapper) UnwrapContentKey(ctx context.Context, keyRef string, wrapped kms.WrappedContentKey, aad []byte) ([]byte, error) {
	if w.failures.Add(-1) >= 0 {
		return nil, nats.ErrTimeout
	}
	return w.KeyWrapper.UnwrapContentKey(ctx, keyRef, wrapped, aad)
}

// A replica must survive a key store that does not answer for a short time
// while it applies events of another replica.
func TestReplicaContinuesAfterKeyStoreInterruption(t *testing.T) {
	ns, _ := testutil.StartNATS(t)
	writer := startReplica(t, ns, testCoreConfig())
	replica, err := NewChattoCore(testContext(t), newReplicaConn(t, ns), testCoreConfig())
	require.NoError(t, err)
	keys := &interruptedKeyWrapper{KeyWrapper: replica.dekResolver.keyWrapper}
	replica.dekResolver.keyWrapper = keys
	startCoreServices(t, replica)
	ctx := testContext(t)

	keys.failures.Store(3)
	user, err := writer.CreateUser(ctx, SystemActorID, "signup", "Sign Up", "password123")
	require.NoError(t, err)

	require.NoError(t, replica.userModel.users.Projector().WaitForCurrent(ctx))
	require.Negative(t, keys.failures.Load(), "the replica must have met the interruption")
	require.NoError(t, replica.ProjectionHealthError())
	found, ok, err := replica.userModel.users.Projection().GetByLoginContext(ctx, "signup")
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, user.Id, found.Id)
}
