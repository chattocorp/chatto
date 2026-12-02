// Package app composes Authling's standalone runtime.
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/chattocorp/chatto/authling/internal/accounts"
	"github.com/chattocorp/chatto/authling/internal/authentication"
	"github.com/chattocorp/chatto/authling/internal/authorizations"
	"github.com/chattocorp/chatto/authling/internal/config"
	"github.com/chattocorp/chatto/authling/internal/email"
	"github.com/chattocorp/chatto/authling/internal/emailchange"
	"github.com/chattocorp/chatto/authling/internal/erasure"
	"github.com/chattocorp/chatto/authling/internal/evtstream"
	"github.com/chattocorp/chatto/authling/internal/issuer"
	"github.com/chattocorp/chatto/authling/internal/keyvault"
	"github.com/chattocorp/chatto/authling/internal/natsruntime"
	"github.com/chattocorp/chatto/authling/internal/oidcprovider"
	"github.com/chattocorp/chatto/authling/internal/passwordreset"
	"github.com/chattocorp/chatto/authling/internal/pictures"
	"github.com/chattocorp/chatto/authling/internal/registration"
	"github.com/chattocorp/chatto/authling/internal/sessions"
	"github.com/chattocorp/chatto/authling/internal/sitesettings"
	"github.com/chattocorp/chatto/authling/internal/storage"
	"github.com/chattocorp/chatto/authling/internal/web"
	"github.com/chattocorp/chatto/pkg/events"
	"github.com/chattocorp/chatto/pkg/jobs"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"golang.org/x/sync/errgroup"
)

// Runtime owns Authling's NATS connection, event stream, projections, and
// domain services.
type Runtime struct {
	connection       *natsruntime.Connection
	projectors       []*events.Projector
	issuer           *issuer.Service
	erasureProjector *events.Projector
	jobs             *jobs.Queue
	jobsConsumer     jetstream.Consumer
	mailConsumer     jetstream.Consumer
	mailSender       *email.QueueSender
	mailQueue        *jobs.Queue
	pictureCleanup   *pictures.Cleanup
	// Erasure resumes durable account key destruction.
	Erasure *erasure.Service

	// Pictures accepts profile-picture uploads.
	Pictures *pictures.Service
	// Accounts is Authling's account command and read boundary.
	Accounts *accounts.Service
	// SiteSettings owns live public presentation configuration.
	SiteSettings *sitesettings.Service
	// Registration owns the verified-email signup workflow.
	Registration *registration.Service
	// PasswordReset owns verified-email password recovery.
	PasswordReset *passwordreset.Service
	// EmailChange owns signed-in verified email-address replacement.
	EmailChange *emailchange.Service
	// Authentication owns local login throttling and credential verification.
	Authentication *authentication.Service
	// Sessions owns first-party browser session runtime state.
	Sessions *sessions.Service
	// Authorizations owns durable account grants to OIDC clients.
	Authorizations *authorizations.Service
	// OIDC provides standards-based identity to configured and CIMD clients.
	OIDC *oidcprovider.Service
}

// New creates Authling's storage and model wiring without starting background
// projection consumption.
func New(
	ctx context.Context,
	cfg config.Config,
	logger *slog.Logger,
) (*Runtime, error) {
	return newRuntime(ctx, cfg, logger, email.NewMailer(cfg.SMTP))
}

func newRuntime(ctx context.Context, cfg config.Config, logger *slog.Logger, sender email.Sender) (*Runtime, error) {
	return newRuntimeWithEmailChangeOptions(ctx, cfg, logger, sender)
}

func newRuntimeWithEmailChangeOptions(ctx context.Context, cfg config.Config, logger *slog.Logger, sender email.Sender, emailChangeOptions ...emailchange.Option) (*Runtime, error) {
	return newRuntimeWithOptions(ctx, cfg, logger, sender, emailChangeOptions, nil)
}

func newRuntimeWithIssuerOptions(ctx context.Context, cfg config.Config, logger *slog.Logger, sender email.Sender, issuerOptions ...issuer.Option) (*Runtime, error) {
	return newRuntimeWithOptions(ctx, cfg, logger, sender, nil, issuerOptions)
}

func newRuntimeWithOptions(ctx context.Context, cfg config.Config, logger *slog.Logger, sender email.Sender, emailChangeOptions []emailchange.Option, issuerOptions []issuer.Option) (*Runtime, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if logger == nil {
		return nil, fmt.Errorf("event logger is required")
	}
	if settings := cfg.SMTP.InsecureTransportSettings(); len(settings) > 0 {
		logger.Warn("Insecure SMTP transport configured; verification and password-reset codes can be intercepted on the network", "settings", strings.Join(settings, ", "))
	}
	connection, err := natsruntime.Open(ctx, cfg.NATS)
	if err != nil {
		return nil, err
	}
	closeOnError := func(err error) (*Runtime, error) {
		if closeErr := connection.Close(); closeErr != nil {
			return nil, errors.Join(err, closeErr)
		}
		return nil, err
	}

	js, stream, err := storage.Open(ctx, connection.NATS, cfg.NATS.ReplicasOrDefault())
	if err != nil {
		return closeOnError(err)
	}
	eventLog := events.NewEncodedEventLog(js, stream, logger)
	stores, err := storage.OpenStores(ctx, js, cfg.NATS.ReplicasOrDefault())
	if err != nil {
		return closeOnError(err)
	}
	jobStream, err := storage.OpenJobs(ctx, js, cfg.NATS.ReplicasOrDefault())
	if err != nil {
		return closeOnError(err)
	}
	jobQueue, err := jobs.New(js, jobStream, jobs.Options{SubjectPrefix: storage.JobSubjectPrefix, SucceededRetention: storage.JobSucceededRetention, Logger: logger})
	if err != nil {
		return closeOnError(fmt.Errorf("open job queue: %w", err))
	}
	jobsConsumer, err := jobStream.CreateOrUpdateConsumer(ctx, jetstream.ConsumerConfig{
		Name: storage.JobsConsumerName, Durable: storage.JobsConsumerName, Description: "Authling background jobs",
		FilterSubjects: jobQueue.FilterSubjects(erasure.JobType, pictures.CleanupJobType), AckPolicy: jetstream.AckExplicitPolicy,
		// A job that waits for a retry holds a delivery, so pending
		// acknowledgements have no limit.
		AckWait: 2 * time.Minute, MaxAckPending: -1, MaxDeliver: -1, DeliverPolicy: jetstream.DeliverAllPolicy,
	})
	if err != nil {
		return closeOnError(fmt.Errorf("ensure job consumer: %w", err))
	}
	mailConsumer, err := jobStream.CreateOrUpdateConsumer(ctx, jetstream.ConsumerConfig{
		Name: storage.MailJobsConsumerName, Durable: storage.MailJobsConsumerName, Description: "Authling email jobs",
		FilterSubjects: jobQueue.FilterSubjects(email.JobType), AckPolicy: jetstream.AckExplicitPolicy,
		AckWait: time.Minute, MaxAckPending: -1, MaxDeliver: -1, DeliverPolicy: jetstream.DeliverAllPolicy,
	})
	if err != nil {
		return closeOnError(fmt.Errorf("ensure email job consumer: %w", err))
	}
	pictureStore, err := storage.OpenProfilePictures(ctx, js, cfg.NATS.ReplicasOrDefault(), cfg.ProfilePictures.StoreMaxBytes)
	if err != nil {
		return closeOnError(err)
	}
	pictureObjects := pictures.NewObjects(pictureStore, storage.ProfilePictureStore)
	vault := keyvault.New(stores.Keys)
	workflowKey, err := vault.WorkflowKey(ctx)
	if err != nil {
		return closeOnError(fmt.Errorf("open workflow key: %w", err))
	}
	// Mail has an expiry and no operator retry UI. Bound its failure history;
	// account erasure keeps its existing indefinite retention on the same stream.
	mailQueue, err := jobs.New(js, jobStream, jobs.Options{SubjectPrefix: storage.JobSubjectPrefix, SucceededRetention: storage.JobSucceededRetention, FailedRetention: storage.JobSucceededRetention, Logger: logger})
	if err != nil {
		return closeOnError(fmt.Errorf("open mail queue: %w", err))
	}
	mailSender := email.NewQueueSender(stores.RuntimeState, workflowKey, mailQueue, sender)
	sender = mailSender
	publisher := evtstream.NewPublisher(eventLog)
	projectorOptions := events.ProjectorOptions{Logger: logger}
	erasureHandle, err := events.NewDecodedProjectionHandle(js, stream, erasure.NewProjection(), evtstream.Decode, projectorOptions)
	if err != nil {
		return closeOnError(fmt.Errorf("construct erasure projector: %w", err))
	}
	erasureService := erasure.New(publisher, erasureHandle, vault)
	projection := accounts.NewProjection(vault, workflowKey)
	projection.SetErasureChecker(erasureService.IsRequested)
	handle, err := events.NewDecodedProjectionHandle(js, stream, projection, evtstream.Decode, projectorOptions)
	if err != nil {
		return closeOnError(fmt.Errorf("construct account projector: %w", err))
	}
	accountService, err := accounts.NewService(ctx, publisher, handle, vault, cfg.Authentication.PasswordMinimumLengthOrDefault(), pictureObjects)
	if err != nil {
		return closeOnError(fmt.Errorf("open account service: %w", err))
	}
	sessionService := sessions.New(stores.RuntimeState, workflowKey, accountService.AuthenticationVersion)
	issuerProjection := issuer.NewProjection()
	issuerHandle, err := events.NewDecodedProjectionHandle(js, stream, issuerProjection, evtstream.Decode, projectorOptions)
	if err != nil {
		return closeOnError(fmt.Errorf("construct issuer projector: %w", err))
	}
	issuerService := issuer.NewService(publisher, issuerHandle, vault, cfg.HTTP.PublicURLOrDefault(), cfg.OIDC.SigningKeyRotationInterval(), issuerOptions...)
	authorizationProjection := authorizations.NewProjection()
	authorizationHandle, err := events.NewDecodedProjectionHandle(js, stream, authorizationProjection, evtstream.Decode, projectorOptions)
	if err != nil {
		return closeOnError(fmt.Errorf("construct authorization projector: %w", err))
	}
	authorizationService, err := authorizations.NewService(publisher, authorizationHandle, workflowKey, vault)
	if err != nil {
		return closeOnError(fmt.Errorf("open authorization grant service: %w", err))
	}
	if err := erasureService.ConfigureWorker(ctx, stream, jobQueue, logger, func(ctx context.Context, state erasure.State) error {
		if err := handle.Projector().WaitFor(ctx, events.SubjectPosition(evtstream.AccountRegistrySubject(), state.ReleaseSequence)); err != nil {
			return err
		}
		subject, err := evtstream.AccountSubject(state.AccountID)
		if err != nil {
			return err
		}
		return authorizationHandle.Projector().WaitFor(ctx, events.SubjectPosition(subject, state.RequestSequence))
	}); err != nil {
		return closeOnError(fmt.Errorf("configure account erasure: %w", err))
	}
	pictureCleanup, err := pictures.ConfigureCleanup(ctx, stream, jobQueue, pictureObjects, logger)
	if err != nil {
		return closeOnError(fmt.Errorf("configure profile picture cleanup: %w", err))
	}
	var cimd *oidcprovider.CIMDResolver
	if cfg.OIDC.AllowUnregisteredClients {
		cimd, err = oidcprovider.NewCIMDResolver(
			cfg.HTTP.PublicURLOrDefault(),
			nil,
			cfg.OIDC.TrustedPrivateCIMDHosts(),
			cfg.OIDC.TrustedLoopbackCIMDHosts(),
		)
		if err != nil {
			return closeOnError(fmt.Errorf("construct CIMD resolver: %w", err))
		}
	}
	if err := oidcprovider.CheckGrantCapacity(cfg); err != nil {
		return closeOnError(err)
	}
	clients := oidcprovider.NewResolver(cfg, cimd)
	oidcStorage := oidcprovider.NewStorage(stores.RuntimeState, workflowKey, clients, issuerService, func(ctx context.Context, accountID string) (oidcprovider.ProfileClaims, error) {
		profile, err := accountService.Profile(ctx, accountID)
		return oidcprovider.ProfileClaims{
			PreferredUsername: profile.PreferredUsername, Name: profile.FullName,
			Picture: pictures.URL(cfg.HTTP.PublicURLOrDefault(), profile.PictureID),
		}, err
	}, accountService.RequireActive, accountService.EmailAddress)
	oidcService := oidcprovider.New(cfg, issuerService, oidcStorage, authorizationService, vault)
	authenticationService := authentication.New(stores.RuntimeState, workflowKey, accountService)
	siteHandle, err := events.NewDecodedProjectionHandle(js, stream, sitesettings.NewProjection(), evtstream.Decode, projectorOptions)
	if err != nil {
		return closeOnError(fmt.Errorf("construct site settings projector: %w", err))
	}
	siteService := sitesettings.New(publisher, siteHandle, cfg.Site.Resolve(cfg.HTTP.PublicURLOrDefault()), func(ctx context.Context, actor string) error {
		access, err := accountService.Administrator(ctx, actor, cfg.Administration.AdminEmails)
		if err != nil {
			return err
		}
		if !access.Allowed() {
			return sitesettings.ErrForbidden
		}
		return nil
	})
	return &Runtime{
		connection:       connection,
		erasureProjector: erasureHandle.Projector(),
		jobs:             jobQueue,
		jobsConsumer:     jobsConsumer,
		mailConsumer:     mailConsumer,
		mailSender:       mailSender,
		mailQueue:        mailQueue,
		pictureCleanup:   pictureCleanup,
		Pictures:         pictures.NewService(accountService, stores.RuntimeState, workflowKey),
		Erasure:          erasureService,
		projectors:       []*events.Projector{handle.Projector(), issuerHandle.Projector(), authorizationHandle.Projector(), siteHandle.Projector()},
		issuer:           issuerService,
		Accounts:         accountService,
		SiteSettings:     siteService,
		Registration:     registration.New(stores.RuntimeState, workflowKey, sender, accountService, siteService),
		PasswordReset:    passwordreset.New(stores.RuntimeState, workflowKey, sender, accountService, siteService),
		EmailChange:      emailchange.New(stores.RuntimeState, workflowKey, sender, accountService, authenticationService, siteService, emailChangeOptions...),
		Authentication:   authenticationService,
		Sessions:         sessionService,
		Authorizations:   authorizationService,
		OIDC:             oidcService,
	}, nil
}

// Run starts Authling's required projection lifecycle and blocks until the
// context ends or the projection fails.
func (r *Runtime) Run(ctx context.Context) error {
	group, groupContext := errgroup.WithContext(ctx)
	group.Go(func() error { return r.erasureProjector.Run(groupContext) })
	group.Go(func() error { return r.mailQueue.Work(groupContext, r.mailConsumer, r.mailSender.Deliver, 8) })
	group.Go(func() error { return r.Erasure.Run(groupContext) })
	group.Go(func() error {
		// Erasure jobs ran one at a time before the queue existed; keep that.
		// Authling shows no jobs, so it does not run the job view.
		return r.jobs.Work(groupContext, r.jobsConsumer, func(ctx context.Context, job jobs.Job) error {
			if job.Type == pictures.CleanupJobType {
				return r.pictureCleanup.Effect().Handle(ctx, job)
			}
			return r.Erasure.Effect().Handle(ctx, job)
		}, 1)
	})
	group.Go(func() error { return r.pictureCleanup.Run(groupContext) })
	for _, projector := range r.projectors {
		projector := projector
		group.Go(func() error {
			if err := r.erasureProjector.WaitForStartup(groupContext); err != nil {
				return err
			}
			return projector.Run(groupContext)
		})
	}
	group.Go(func() error { return r.issuer.Run(groupContext) })
	group.Go(func() error { return r.Sessions.RunInventory(groupContext) })
	return group.Wait()
}

// WaitReady blocks until every required model has replayed its startup
// history.
func (r *Runtime) WaitReady(ctx context.Context) error {
	if err := r.erasureProjector.WaitForStartup(ctx); err != nil {
		return err
	}
	for _, projector := range r.projectors {
		if err := projector.WaitForStartup(ctx); err != nil {
			return err
		}
	}
	if err := r.Sessions.WaitForInventoryStartup(ctx); err != nil {
		return err
	}
	if err := r.issuer.Initialize(ctx); err != nil {
		return err
	}
	return r.OIDC.Initialize(ctx)
}

// Close releases Authling's NATS client and any embedded server. Run must have
// returned before Close is called.
func (r *Runtime) Close() error {
	return r.connection.Close()
}

// Serve runs the standalone Authling process until the context is cancelled.
func Serve(ctx context.Context, cfg config.Config, logger *slog.Logger) (serveErr error) {
	if logger == nil {
		return fmt.Errorf("logger is required")
	}
	runtime, err := New(ctx, cfg, logger)
	if err != nil {
		return err
	}
	defer func() {
		serveErr = errors.Join(serveErr, runtime.Close())
	}()

	return serveRuntime(ctx, cfg, logger, runtime)
}

// serveRuntime owns the running tasks; its caller owns closing runtime storage.
func serveRuntime(ctx context.Context, cfg config.Config, logger *slog.Logger, runtime *Runtime) error {
	runContext, cancel := context.WithCancel(ctx)
	defer cancel()
	runErrors := make(chan error, 1)
	go func() {
		runErrors <- runtime.Run(runContext)
		// Release readiness waits when any required runtime task stops.
		cancel()
	}()

	if err := runtime.WaitReady(runContext); err != nil {
		cancel()
		runErr := <-runErrors
		startupErr := errors.Join(err, runErr)
		var jsErr jetstream.JetStreamError
		var legacyErr nats.JetStreamError
		// KV Watch currently uses the legacy client internally; projectors
		// use the newer JetStream API. Keep both error chains intact.
		missingTier := errors.As(startupErr, &jsErr) && jsErr.APIError() != nil && jsErr.APIError().ErrorCode == 10120
		missingTier = missingTier || (errors.As(startupErr, &legacyErr) && legacyErr.APIError() != nil && legacyErr.APIError().ErrorCode == 10120)
		if missingTier {
			return fmt.Errorf("wait for Authling readiness: check NATS account JetStream tiers; R3 data streams also need an R1 tier for temporary consumers: %w", startupErr)
		}
		return fmt.Errorf("wait for Authling readiness: %w", startupErr)
	}
	if err := bootstrapDevelopment(runContext, cfg, runtime); err != nil {
		cancel()
		<-runErrors
		return fmt.Errorf("bootstrap development data: %w", err)
	}
	listener, err := net.Listen("tcp", cfg.HTTP.BindAddressOrDefault())
	if err != nil {
		cancel()
		<-runErrors
		return fmt.Errorf("listen for HTTP: %w", err)
	}
	httpServer := &http.Server{
		Handler: web.Handler(web.Dependencies{
			Administration:    cfg.Administration,
			Site:              cfg.Site.Resolve(cfg.HTTP.PublicURLOrDefault()),
			SiteSettings:      runtime.SiteSettings,
			Accounts:          runtime.Accounts,
			Pictures:          runtime.Pictures,
			MaxPictureBytes:   cfg.ProfilePictures.MaxUploadBytesOrDefault(),
			Authentication:    runtime.Authentication,
			Registration:      runtime.Registration,
			PasswordReset:     runtime.PasswordReset,
			EmailChange:       runtime.EmailChange,
			Sessions:          runtime.Sessions,
			Authorizations:    runtime.Authorizations,
			OIDC:              runtime.OIDC,
			SecureCookies:     cfg.HTTP.SecureCookies(),
			PublicURL:         cfg.HTTP.PublicURLOrDefault(),
			TrustProxyHeaders: cfg.HTTP.TrustProxyHeaders,
		}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       time.Minute,
	}
	httpErrors := make(chan error, 1)
	go func() {
		httpErrors <- httpServer.Serve(listener)
	}()
	logger.Info("Authling is ready", "http_address", listener.Addr().String())

	select {
	case <-ctx.Done():
		shutdownContext, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
		shutdownErr := httpServer.Shutdown(shutdownContext)
		shutdownCancel()
		httpErr := <-httpErrors
		cancel()
		runErr := <-runErrors
		if errors.Is(httpErr, http.ErrServerClosed) {
			httpErr = nil
		}
		if errors.Is(runErr, context.Canceled) {
			runErr = nil
		}
		return errors.Join(shutdownErr, httpErr, runErr)
	case runErr := <-runErrors:
		closeErr := httpServer.Close()
		httpErr := <-httpErrors
		if errors.Is(httpErr, http.ErrServerClosed) {
			httpErr = nil
		}
		return errors.Join(runErr, closeErr, httpErr)
	case httpErr := <-httpErrors:
		cancel()
		runErr := <-runErrors
		if errors.Is(runErr, context.Canceled) {
			runErr = nil
		}
		return errors.Join(httpErr, runErr)
	}
}
