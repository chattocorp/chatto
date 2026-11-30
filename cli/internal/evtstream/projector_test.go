package evtstream

import (
	"github.com/chattocorp/chatto/pkg/events"
	"github.com/nats-io/nats.go/jetstream"
)

// NewProjector binds a Chatto core-event projection to the generic ordered
// projector lifecycle.
func NewProjector(
	js jetstream.JetStream,
	stream jetstream.Stream,
	projection Projection,
	opts events.ProjectorOptions,
) (*events.Projector, error) {
	return events.NewDecodedProjector(js, stream, projection, decodeEvent, opts)
}
