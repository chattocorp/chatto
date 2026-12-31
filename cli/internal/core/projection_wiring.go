package core

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/charmbracelet/log"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	"github.com/chattocorp/chatto/cli/internal/logbridge"
	"github.com/chattocorp/chatto/cli/internal/notificationstream"
	"github.com/chattocorp/chatto/cli/internal/projectionsnapshot"
	"github.com/chattocorp/chatto/pkg/events"
)

// coreProjections is the complete construction result for core-owned
// projections. Its registration slice is the single source used by runtime
// lifecycle, readiness, and operator diagnostics.
type coreProjections struct {
	reports         events.ProjectionHandle[*ModerationProjection]
	roomInvitations events.ProjectionHandle[*RoomInvitationProjection]
	botWebhooks     events.ProjectionHandle[*botWebhookProjection]
	registrations   []projectionRegistration
	snapshotJobs    []projectionSnapshotJob
	contentView     *ServerContentView

	roomDirectory         events.ProjectionHandle[*RoomDirectoryProjection]
	notificationDecisions events.ProjectionHandle[*NotificationSourceProjection]
	notifications         events.ProjectionHandle[*NotificationProjection]
	serverConfig          events.ProjectionHandle[*ConfigProjection]
	roomGroupLayout       events.ProjectionHandle[*RoomGroupLayoutProjection]
	roomTimeline          events.ProjectionHandle[*RoomTimelineProjection]
	callState             events.ProjectionHandle[*CallStateProjection]
	assets                events.ProjectionHandle[*AssetProjection]
	threads               events.ProjectionHandle[*ThreadProjection]
	reactions             events.ProjectionHandle[*ReactionProjection]
	users                 events.ProjectionHandle[*UserProjection]
	userAuth              events.ProjectionHandle[*UserAuthProjection]
	userDirectoryChanges  events.ProjectionHandle[*UserDirectoryChangeProjection]
	contentKeys           events.ProjectionHandle[*ContentKeyProjection]
	rbac                  events.ProjectionHandle[*RBACProjection]
	mentionables          events.ProjectionHandle[*MentionablesProjection]
	invitations           events.ProjectionHandle[*InvitationProjection]
	oauthClients          events.ProjectionHandle[*OAuthClientProjection]
}

type projectionSnapshotPolicy bool

const (
	coldReplayOnly  projectionSnapshotPolicy = false
	sharedSnapshots projectionSnapshotPolicy = true
)

// projectionRegistrar keeps projector construction and diagnostic
// registration atomic so those inventories cannot drift apart.
type projectionRegistrar struct {
	ctx           context.Context
	infra         *coreInfrastructure
	logger        *log.Logger
	registrations []projectionRegistration
}

// projectorOptions returns the construction options of a registered
// projection: its logger, consumer identity, and snapshot restore when the
// repository exists and the policy allows it. A componentized projection, such
// as ServerContentView, keeps its components in cohort storage. A
// single-payload projection keeps its payload in single-generation storage.
func (r *projectionRegistrar) projectorOptions(
	componentized bool,
	key string,
	name string,
	identityResolver events.StreamIdentityResolver,
	snapshotPolicy projectionSnapshotPolicy,
) events.ProjectorOptions {
	loggerName := strings.ReplaceAll(name, " ", "") + "Projector"
	opts := events.ProjectorOptions{
		Logger:              logbridge.Slog(r.logger.WithPrefix("core." + loggerName)),
		ConsumerName:        key,
		ConsumerDescription: name,
	}
	if r.infra.snapshotRepository == nil || snapshotPolicy == coldReplayOnly {
		return opts
	}
	var source events.ProjectionSnapshotSource = projectionSnapshotSource{repository: r.infra.snapshotRepository, outcome: &snapshotRestoreObservation{}}
	if componentized {
		source = projectionSnapshotCohortSource{repository: r.infra.snapshotRepository, outcome: &snapshotRestoreObservation{}}
	}
	opts.Snapshots = &events.SnapshotOptions{Key: key, Source: source, ResolveStreamIdentity: identityResolver}
	return opts
}

type projectionStream struct {
	name     string
	identity events.StreamIdentityResolver
	checks   *events.ProjectionSourceChecks
}

func newProjectionStream(name string, identity events.StreamIdentityResolver) projectionStream {
	return projectionStream{name: name, identity: identity, checks: events.NewProjectionSourceChecks(identity)}
}

// registerProjection opens a separate stream handle for each projector and
// registers it for lifecycle, readiness, diagnostics, and snapshot publication.
func registerProjection[P events.SubjectProjection](
	r *projectionRegistrar,
	source projectionStream,
	newHandle func(jetstream.JetStream, jetstream.Stream, P, events.ProjectorOptions) (events.ProjectionHandle[P], error),
	projection P,
	key, name string,
	estimate func() (int64, int64, []ProjectionAdminMetric),
	snapshotPolicy projectionSnapshotPolicy,
) (events.ProjectionHandle[P], error) {
	stream, err := r.infra.js.Stream(r.ctx, source.name)
	if err != nil {
		return events.ProjectionHandle[P]{}, fmt.Errorf("open stream for %s: %w", name, err)
	}
	_, componentSnapshots := any(projection).(events.ComponentSnapshotProjection)
	opts := r.projectorOptions(componentSnapshots, key, name, source.identity, snapshotPolicy)
	opts.SourceChecks = source.checks
	handle, err := newHandle(r.infra.js, stream, projection, opts)
	if err != nil {
		return events.ProjectionHandle[P]{}, fmt.Errorf("construct %s projector: %w", key, err)
	}
	r.registrations = append(r.registrations, projectionRegistration{
		key:                key,
		name:               name,
		projector:          handle.Projector(),
		subjects:           slices.Clone(projection.Subjects()),
		snapshotPolicy:     snapshotPolicy,
		snapshotEnabled:    opts.Snapshots != nil,
		snapshotOutcome:    snapshotOutcomeFromOptions(opts),
		componentSnapshots: componentSnapshots,
		streamName:         source.name,
		identityResolver:   source.identity,
		estimator:          &projectionEstimator{estimate: estimate},
	})
	return handle, nil
}

type contentModel[T any] interface {
	evtstream.ProjectionPointer[T]
	events.SnapshotComponentModel
	adminProjectionEstimate() (int64, int64, []ProjectionAdminMetric)
}

func infallibleComponent[T any, P contentModel[T]](key string, model P, target *events.ProjectionHandle[P]) serverContentComponent {
	c := newInfallibleServerContentComponent(key, model, model.Apply)
	c.bind = func(p *events.Projector) { *target = evtstream.BindProjectionHandle(model, p) }
	return c
}

func preparedComponent[T any, P interface {
	contentModel[T]
	evtstream.PreparedProjection
}](key string, model P, target *events.ProjectionHandle[P]) serverContentComponent {
	c := newServerContentComponent(key, model, model)
	c.bind = func(p *events.Projector) { *target = evtstream.BindProjectionHandle(model, p) }
	return c
}

func initializeCoreProjections(
	ctx context.Context,
	infra *coreInfrastructure,
	logger *log.Logger,
) (*coreProjections, error) {
	registrar := &projectionRegistrar{ctx: ctx, infra: infra, logger: logger}
	projections := &coreProjections{}

	evt := newProjectionStream(infra.storage.serverEvtStream.CachedInfo().Config.Name, evtstream.IdentityFromInfo)
	notificationLog := newProjectionStream(infra.storage.notificationStream.CachedInfo().Config.Name, notificationstream.IdentityFromInfo)

	// The content components and the independent occurrence projection
	// intern each message ID once per process.
	eventIDs := newEventIDTable()
	roomTimeline := newRoomTimelineProjection(eventIDs)
	threads := newThreadProjection(eventIDs)
	users := newUserProjectionWithDEKResolver(infra.dekResolver)
	reactions := newReactionProjection(eventIDs)
	reactions.actorErased = users.erased
	userAuth := newUserAuthProjection()
	contentKeys := NewContentKeyProjection()
	// The content-key projection is the authority on shredded users for this
	// replica, also after a snapshot restore. The resolver returns no key for
	// such a user. When the projection applies a shredding fact, it also
	// frees the user's unwrapped keys.
	infra.dekResolver.userRevoked = contentKeys.UserShredded
	contentKeys.onUserKeysCleared = infra.dekResolver.ForgetUser

	// This order determines the snapshot contract and the commit order.
	// Notification decisions check for first replies and duplicate posts
	// before Threads and Room Timeline apply the post.
	components := []serverContentComponent{
		infallibleComponent(projectionsnapshot.ProjectionNotificationDecisionsKey, newNotificationSourceProjection(threads, roomTimeline), &projections.notificationDecisions),
		infallibleComponent(projectionsnapshot.ProjectionRoomInvitationsKey, NewRoomInvitationProjection(), &projections.roomInvitations),
		preparedComponent(projectionsnapshot.ProjectionRoomDirectoryKey, NewRoomDirectoryProjection(), &projections.roomDirectory),
		preparedComponent(projectionsnapshot.ProjectionServerConfigKey, NewConfigProjection(), &projections.serverConfig),
		infallibleComponent(projectionsnapshot.ProjectionRoomGroupLayoutKey, NewRoomGroupLayoutProjection(), &projections.roomGroupLayout),
		infallibleComponent(projectionsnapshot.ProjectionRoomTimelineKey, roomTimeline, &projections.roomTimeline),
		infallibleComponent(projectionsnapshot.ProjectionCallStateKey, NewCallStateProjection(), &projections.callState),
		infallibleComponent(projectionsnapshot.ProjectionAssetsKey, NewAssetProjection(), &projections.assets),
		infallibleComponent(projectionsnapshot.ProjectionThreadsKey, threads, &projections.threads),
		infallibleComponent(projectionsnapshot.ProjectionReactionsKey, reactions, &projections.reactions),
		preparedComponent(projectionsnapshot.ProjectionUsersKey, users, &projections.users),
		infallibleComponent(projectionsnapshot.ProjectionContentKeysKey, contentKeys, &projections.contentKeys),
		infallibleComponent(projectionsnapshot.ProjectionRBACKey, NewRBACProjection(), &projections.rbac),
		preparedComponent(projectionsnapshot.ProjectionMentionablesKey, newMentionablesProjectionWithDEKResolver(infra.dekResolver), &projections.mentionables),
	}
	contentView := newServerContentView(components...)
	models := make([]events.SnapshotComponentModel, len(components))
	contentHandle, err := registerProjection(
		registrar, evt, evtstream.NewPreparedProjectionHandle,
		contentView, projectionsnapshot.ProjectionServerContentViewKey,
		"Server Content View",
		func() (int64, int64, []ProjectionAdminMetric) {
			return contentView.adminProjectionEstimate(eventIDs, models...)
		},
		sharedSnapshots,
	)
	if err != nil {
		return nil, err
	}
	contentView.projector = contentHandle.Projector()
	projections.contentView = contentView
	for i, component := range components {
		component.bind(contentView.projector)
		models[i] = component.model
	}

	notifications := NewNotificationProjection(eventIDs)
	projections.notifications, err = registerProjection(
		registrar, notificationLog, notificationstream.NewProjectionHandle,
		notifications, projectionsnapshot.ProjectionNotificationsKey, "Notifications",
		notifications.adminProjectionEstimate, sharedSnapshots,
	)
	if err != nil {
		return nil, err
	}

	projections.userAuth, err = registerProjection(
		registrar, evt, evtstream.NewProjectionHandle,
		userAuth, "user_auth", "User Auth", userAuth.adminProjectionEstimate, coldReplayOnly,
	)
	if err != nil {
		return nil, err
	}

	userDirectoryChanges := newUserDirectoryChangeProjection()
	projections.userDirectoryChanges, err = registerProjection(
		registrar, evt, evtstream.NewProjectionHandle,
		userDirectoryChanges, "user_directory_changes", "User Directory Changes",
		userDirectoryChanges.adminProjectionEstimate, coldReplayOnly,
	)
	if err != nil {
		return nil, err
	}

	reports := &ModerationProjection{}
	projections.reports, err = registerProjection(
		registrar, evt, evtstream.NewProjectionHandle,
		reports, "moderation", "Moderation", reports.estimate, coldReplayOnly,
	)
	if err != nil {
		return nil, err
	}
	invitations := NewInvitationProjection()
	projections.invitations, err = registerProjection(
		registrar, evt, evtstream.NewProjectionHandle,
		invitations, "invitations", "Invitations", invitations.adminProjectionEstimate, coldReplayOnly,
	)
	if err != nil {
		return nil, err
	}

	oauthClients := NewOAuthClientProjection()
	projections.oauthClients, err = registerProjection(
		registrar, evt, evtstream.NewProjectionHandle,
		oauthClients, "oauth_clients", "OAuth Clients", oauthClients.adminProjectionEstimate, coldReplayOnly,
	)
	if err != nil {
		return nil, err
	}

	webhooks := newBotWebhookProjection()
	projections.botWebhooks, err = registerProjection(
		registrar, evt, evtstream.NewProjectionHandle,
		webhooks, "bot_webhooks", "Bot Webhooks", webhooks.estimate, coldReplayOnly,
	)
	if err != nil {
		return nil, err
	}
	projections.registrations = registrar.registrations
	projections.snapshotJobs = projectionSnapshotJobs(infra.snapshotRepository, projections.registrations)
	return projections, nil
}

// projectionSnapshotJobs returns one snapshot publication job for each
// registered projection that restores from snapshots.
func projectionSnapshotJobs(repository *projectionsnapshot.Repository, registrations []projectionRegistration) []projectionSnapshotJob {
	var jobs []projectionSnapshotJob
	for _, registration := range registrations {
		if !registration.snapshotEnabled {
			continue
		}
		jobs = append(jobs, projectionSnapshotJob{
			projector:     registration.projector,
			repository:    repository,
			projectionKey: registration.key,
			streamName:    registration.streamName,
			componentized: registration.componentSnapshots,
		})
	}
	return jobs
}
