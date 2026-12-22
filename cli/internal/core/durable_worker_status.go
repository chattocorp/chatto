package core

import (
	"slices"

	"github.com/chattocorp/chatto/cli/internal/natsresources"
	"github.com/chattocorp/chatto/cli/internal/notificationstream"
)

// DurableWorkerHealth is broker-derived health for a known durable queue.
type DurableWorkerHealth int

const (
	DurableWorkerHealthInactive DurableWorkerHealth = iota
	DurableWorkerHealthHealthy
	DurableWorkerHealthWorking
	DurableWorkerHealthUnconfirmed
	DurableWorkerHealthStalled
	DurableWorkerHealthUnavailable
)

// DurableWorkerAdminStatus contains owner-only operational queue metadata.
type DurableWorkerAdminStatus struct {
	Key                   string
	Health                DurableWorkerHealth
	PendingCount          uint64
	AckPendingCount       uint64
	WaitingCount          int
	RedeliveredCount      int
	LastDeliveredSequence uint64
	AckFloorSequence      uint64
}

type durableWorkerDiagnosticSpec struct {
	key          string
	streamName   string
	consumerName string
	required     bool
	// stalledAttempts is the number of attempts of one unacknowledged delivery
	// from which the worker counts as stalled. Zero disables the rule. Set it
	// only for a consumer with one delivery in flight: there, the deliveries
	// since the acknowledgement floor are the attempts of that delivery, and
	// all later work waits for it.
	stalledAttempts uint64
}

// durableWorkerDiagnosticSpecs lists every durable consumer that Chatto
// creates. Add each new durable consumer here so operators can see its health.
// Media jobs need a worker only while video uploads are enabled; the worker
// can run in this server or in a standalone media process.
func durableWorkerDiagnosticSpecs(videoUploadsEnabled bool) []durableWorkerDiagnosticSpec {
	specs := []durableWorkerDiagnosticSpec{
		{key: "effect_handoff", streamName: natsresources.EVT, consumerName: effectHandoffConsumerName, required: true},
		{key: "notification_materializer", streamName: natsresources.EVT, consumerName: notificationWorkerConsumerName, required: true, stalledAttempts: notificationWorkerStalledAttempts},
		{key: "notification_alert_delivery", streamName: notificationstream.StreamName, consumerName: notificationAlertConsumerName, required: true},
		{key: "bot_webhook_source", streamName: natsresources.EVT, consumerName: botWebhookSourceConsumer, required: true},
	}
	for _, pool := range jobPools() {
		specs = append(specs, durableWorkerDiagnosticSpec{key: pool.key, streamName: natsresources.Jobs, consumerName: pool.consumer, required: !isMediaJobPool(pool) || videoUploadsEnabled})
	}
	return specs
}

// isMediaJobPool reports whether pool runs ffmpeg work, which needs a worker
// only while video uploads are enabled.
func isMediaJobPool(pool jobPool) bool {
	return slices.Equal(pool.types, []string{JobTypeMedia}) || slices.Equal(pool.types, []string{JobTypeLinkPreviewMedia})
}

// jobWorkerKey is the diagnostic key of the JOBS consumer of one job type.
func jobWorkerKey(kind string) string { return kind + "_jobs" }

func durableWorkerAdminStatuses(stats *JetStreamStats, videoUploadsEnabled bool) []DurableWorkerAdminStatus {
	specs := durableWorkerDiagnosticSpecs(videoUploadsEnabled)
	type consumerCoordinate struct{ stream, name string }
	consumers := make(map[consumerCoordinate]ConsumerStats)
	if stats != nil {
		for _, consumer := range stats.Consumers {
			consumers[consumerCoordinate{stream: consumer.Stream, name: consumer.Name}] = consumer
		}
	}

	statuses := make([]DurableWorkerAdminStatus, 0, len(specs))
	for _, spec := range specs {
		consumer, found := consumers[consumerCoordinate{stream: spec.streamName, name: spec.consumerName}]
		if !found {
			health := DurableWorkerHealthInactive
			if spec.required {
				health = DurableWorkerHealthUnavailable
			}
			statuses = append(statuses, DurableWorkerAdminStatus{Key: spec.key, Health: health})
			continue
		}

		pendingCount := consumer.Pending
		hasUnacknowledgedWork := pendingCount > 0 || consumer.AckPending > 0
		health := DurableWorkerHealthInactive
		switch {
		case !spec.required:
			// An optional consumer without a worker is expected, not stalled.
		case spec.stalledAttempts > 0 && consumer.AckPending > 0 &&
			consumer.DeliveredConsumerSeq >= consumer.AckFloorConsumerSeq+spec.stalledAttempts:
			health = DurableWorkerHealthStalled
		case consumer.Waiting > 0 && hasUnacknowledgedWork:
			health = DurableWorkerHealthWorking
		case consumer.Waiting > 0:
			health = DurableWorkerHealthHealthy
		case consumer.AckPending > 0:
			health = DurableWorkerHealthUnconfirmed
		default:
			health = DurableWorkerHealthStalled
		}
		statuses = append(statuses, DurableWorkerAdminStatus{
			Key:                   spec.key,
			Health:                health,
			PendingCount:          pendingCount,
			AckPendingCount:       uint64(max(consumer.AckPending, 0)),
			WaitingCount:          consumer.Waiting,
			RedeliveredCount:      consumer.Redelivered,
			LastDeliveredSequence: consumer.DeliveredStreamSeq,
			AckFloorSequence:      consumer.AckFloorStreamSeq,
		})
	}
	return statuses
}
