package exporter

import (
	"fmt"
	"testing"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	cachestatev1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/cache_state/v1"
	"github.com/chattocorp/chatto/cli/internal/testutil"
	"github.com/chattocorp/chatto/pkg/jetstreamutil"
)

func TestPresenceSnapshot(t *testing.T) {
	_, nc := testutil.StartNATS(t)
	ctx := t.Context()
	js, err := jetstream.New(nc)
	require.NoError(t, err)
	bucket, err := js.CreateKeyValue(ctx, jetstream.KeyValueConfig{Bucket: "MEMORY_CACHE", Storage: jetstream.MemoryStorage})
	require.NoError(t, err)
	kv, err := jetstreamutil.NewKeyValue(js, bucket)
	require.NoError(t, err)
	s := &Server{memoryKV: kv}
	check := func(online, away, dnd int) {
		t.Helper()
		before := nc.Stats().OutMsgs
		counts, err := s.presenceSnapshot(ctx)
		require.NoError(t, err)
		require.Equal(t, map[string]int{"online": online, "away": away, "do_not_disturb": dnd}, counts)
		require.Equal(t, uint64(2), nc.Stats().OutMsgs-before, "one snapshot, no per-user requests")
	}
	put := func(id int, status cachestatev1.UserPresenceStatus) {
		t.Helper()
		value, err := proto.Marshal(&cachestatev1.UserPresence{Status: status})
		require.NoError(t, err)
		_, err = kv.Put(ctx, fmt.Sprintf("presence.U%d", id), value)
		require.NoError(t, err)
	}
	check(0, 0, 0)
	_, err = kv.Put(ctx, "unrelated", []byte{0xff})
	require.NoError(t, err)
	for i := range 100 {
		put(i, cachestatev1.UserPresenceStatus_USER_PRESENCE_STATUS_ONLINE)
	}
	put(0, cachestatev1.UserPresenceStatus_USER_PRESENCE_STATUS_AWAY)
	put(1, cachestatev1.UserPresenceStatus_USER_PRESENCE_STATUS_DO_NOT_DISTURB)
	require.NoError(t, kv.Delete(ctx, "presence.U2"))
	check(97, 1, 1)
	_, err = kv.Put(ctx, "presence.corrupt", []byte{0xff})
	require.NoError(t, err)
	counts, err := s.presenceSnapshot(ctx)
	require.Error(t, err)
	require.Nil(t, counts)
}
