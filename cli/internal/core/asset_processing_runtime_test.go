package core

import (
	"io"
	"testing"

	"github.com/charmbracelet/log"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/require"

	"github.com/chattocorp/chatto/pkg/events"

	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/testutil"
)

func TestAssetProcessingRuntimeChecksUnchangedStreamOnce(t *testing.T) {
	c, nc := newTestCore(t)
	ctx := testContext(t)
	worker, err := NewAssetProcessingRuntime(ctx, nc, c.js, c.config, testCoreLogger())
	require.NoError(t, err)
	// Exercise the same source checks as the periodic tick without a timer.
	projector := worker.assets.Projector()
	require.NoError(t, events.WaitForProjectionsCurrent(ctx, projector))
	before := nc.Stats().OutMsgs
	require.NoError(t, events.WaitForProjectionsCurrent(ctx, projector))
	require.Equal(t, uint64(1), nc.Stats().OutMsgs-before)
}

func TestAssetProcessingRuntimeDoesNotEnableVideoUploads(t *testing.T) {
	_, nc := testutil.StartNATS(t)
	js, err := jetstream.New(nc)
	if err != nil {
		t.Fatal(err)
	}
	ctx := testContext(t)
	if _, err := js.CreateStream(ctx, jetstream.StreamConfig{Name: "EVT", Subjects: []string{"evt.>"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := js.CreateObjectStore(ctx, jetstream.ObjectStoreConfig{Bucket: "SERVER_ASSETS"}); err != nil {
		t.Fatal(err)
	}

	runtime, err := NewAssetProcessingRuntime(ctx, nc, js,
		config.CoreConfig{Assets: config.AssetsConfig{MaxUploadSize: 10}},
		log.New(io.Discard),
	)
	if err != nil {
		t.Fatal(err)
	}

	if runtime.Core().VideoUploadsEnabled {
		t.Fatal("asset processing runtime must not enable user video uploads")
	}
}
