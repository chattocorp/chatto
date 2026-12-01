package core

import (
	"context"
	"errors"
	"fmt"

	"github.com/nats-io/nats.go"
)

// backgroundComponent is one background part of the core that Run starts.
// Run starts all components in one errgroup, so the first failure stops the
// others. A component is not a runtime unit (ADR-041): it has no separate
// supervision and cannot restart.
type backgroundComponent struct {
	// name identifies the component in the error that Run returns.
	name string
	// run blocks until ctx ends or the component fails.
	run func(ctx context.Context) error
	// ready, when set, blocks until the component can serve boot. Boot waits
	// for the ready functions in list order before it makes its repairs.
	ready func(ctx context.Context) error
	// optional marks a component whose failure must not stop the core. Such
	// a component logs its own failure.
	optional bool
}

// start runs the component and names it in its failure. It returns a
// cancellation unchanged, so shutdown looks the same for each component.
func (b backgroundComponent) start(ctx context.Context) error {
	err := b.run(ctx)
	if err == nil || errors.Is(err, context.Canceled) {
		return err
	}
	if b.optional {
		return nil
	}
	return fmt.Errorf("%s: %w", b.name, err)
}

// backgroundComponents lists every background component of the core. Run
// calls it one time, before it starts a component, so a test can replace a
// dependency before Run. Add a new component here; Run needs no other change.
func (c *ChattoCore) backgroundComponents(natsStatus <-chan nats.Status) []backgroundComponent {
	list := []backgroundComponent{{
		name: "NATS recovery",
		run:  func(ctx context.Context) error { return c.runNATSRecovery(ctx, natsStatus) },
	}}
	if c.eventReader != nil {
		list = append(list, backgroundComponent{name: "event reader", run: c.eventReader.Run})
	}
	// The registered projectors stay in c.projections. Boot waits for them
	// with its own steps, because a projector has more than one readiness
	// state.
	for _, projection := range c.projections {
		list = append(list, backgroundComponent{
			name: projection.name + " projection",
			run:  projection.projector.Run,
		})
	}
	list = append(list,
		backgroundComponent{name: "read state index", run: c.readStateModel.Run, ready: c.readStateModel.WaitReady},
		backgroundComponent{name: "notification boundaries", run: c.notificationBoundaries.run},
		backgroundComponent{name: "notification occurrence index", run: c.notificationOccurrences.Run, ready: c.notificationOccurrences.WaitReady},
		backgroundComponent{name: "notification materializer", run: c.notificationMaterializer.Run, ready: c.notificationMaterializer.WaitReady},
		backgroundComponent{name: "notification alert delivery", run: c.notificationAlertDelivery.run},
		backgroundComponent{name: "bot webhooks", run: c.botWebhooks.run},
		backgroundComponent{name: "job pools", run: c.runJobs},
		backgroundComponent{name: "media job source", run: c.runMediaJobSource},
		backgroundComponent{name: "push subscription cleanup", run: c.pushSubscriptionCleanup.Run},
		backgroundComponent{name: "presence", run: c.presenceModel.Run},
		backgroundComponent{name: "my events", run: c.myEventsModel.Run},
		// The call model decides its background work here, before boot
		// starts. Boot closes bootDone, so this read happens before any
		// change after boot.
		backgroundComponent{name: "calls", run: c.callModel.runner()},
		backgroundComponent{name: "assets", run: c.assetModel.Run},
		backgroundComponent{name: "asset upload cleanup", run: c.assetUploadModel.RunCleanup},
		backgroundComponent{name: "key shredding", run: c.keyShredding.Run},
		backgroundComponent{name: "key cache expiry", run: c.dekResolver.RunCacheExpiry},
		backgroundComponent{name: "credential usage", run: c.credentialUsage.Run},
	)
	for _, jobType := range []string{jobTypeRuntimeCredentialCleanup, jobTypeMessageBodyErasure, jobTypeBrandingCleanup} {
		list = append(list, backgroundComponent{
			name: jobType + " job source",
			run:  c.effectJobs[jobType].RunSource,
		})
	}
	// Neighborhood discovery is optional public metadata, and snapshots are
	// disposable acceleration data. Each one waits for boot.
	if c.neighborhoodDiscovery != nil {
		list = append(list, backgroundComponent{
			name:     "neighborhood discovery",
			run:      func(ctx context.Context) error { return c.neighborhoodDiscovery.Run(ctx, c.bootDone) },
			optional: true,
		})
	}
	if c.projectionSnapshotWorker != nil {
		list = append(list, backgroundComponent{
			name:     "projection snapshots",
			run:      func(ctx context.Context) error { return c.projectionSnapshotWorker.Run(ctx, c.bootDone) },
			optional: true,
		})
	}
	return list
}
