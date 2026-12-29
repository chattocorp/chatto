package evtstream_test

import (
	"context"
	"testing"

	. "github.com/chattocorp/chatto/cli/internal/evtstream"
	. "github.com/chattocorp/chatto/pkg/events"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

func TestImporterPublisher(t *testing.T) {
	js, stream := setupTestStream(t)
	p := NewPublisher(js, stream, testLogger())
	base := testContext(t)
	ctx := WithImporter(base, "importer")
	subject := RoomAggregate("R-audit").Subject(EventUserJoinedRoom)
	check := func(seq uint64, name string) {
		t.Helper()
		stored, err := stream.GetMsg(base, seq)
		require.NoError(t, err)
		got := makeEvent("R-audit", "U2")
		require.NoError(t, proto.Unmarshal(stored.Data, got))
		require.Equal(t, name, got.ImporterId)
	}
	e := makeEvent("R-audit", "U3")
	e.ImporterId = "forged"
	seq, err := p.AppendEventually(base, subject, e)
	require.NoError(t, err)
	check(seq, "")
	require.Equal(t, "forged", e.ImporterId)
	seq, err = p.AppendAt(ctx, subject, makeEvent("R-audit", "U4"), ExpectSubjectSeq(seq))
	require.NoError(t, err)
	check(seq, "importer")
	batch := []BatchEntry{{Subject: subject, Event: makeEvent("R-audit", "U5"), Expect: ExpectSubjectSeq(seq)}}
	seqs, err := p.AppendBatch(ctx, batch)
	require.NoError(t, err)
	check(seqs[0], "importer")
	require.Empty(t, batch[0].Event.ImporterId)
	entries := []MutationEntry{{Subject: subject, Event: makeEvent("R-audit", "U6")}}
	first := true
	result, err := p.ExecuteMutation(ctx, AtSubject(subject), func(context.Context, MutationAttempt) ([]MutationEntry, error) {
		if first {
			first = false
			seq, err := p.AppendEventually(ctx, subject, makeEvent("R-audit", "U1"))
			require.NoError(t, err)
			check(seq, "importer")
		}
		return entries, nil
	})
	require.NoError(t, err)
	require.Equal(t, 2, result.Attempts)
	check(result.Sequences[0], "importer")
	require.Empty(t, entries[0].Event.ImporterId)
}
