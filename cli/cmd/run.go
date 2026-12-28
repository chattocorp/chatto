package cmd

import (
	"context"
	"errors"
	"fmt"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/core/notification/v1"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/core/runtime_state/v1"
	"net"
	"os"
	"os/signal"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/log"
	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/connectapi"
	"github.com/chattocorp/chatto/cli/internal/core"
	"github.com/chattocorp/chatto/cli/internal/embedded_nats"
	"github.com/chattocorp/chatto/cli/internal/exporter"
	"github.com/chattocorp/chatto/cli/internal/http_server"
	"github.com/chattocorp/chatto/cli/internal/memlimit"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/cli/internal/push"
	"github.com/chattocorp/chatto/cli/internal/runtimeunit"
	searchbleve "github.com/chattocorp/chatto/cli/internal/search/bleve"
	"github.com/chattocorp/chatto/cli/internal/video"
	"github.com/chattocorp/chatto/pkg/natsruntime"
	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/spf13/cobra"
	"golang.org/x/sync/errgroup"
	"golang.org/x/term"
)

// devStartupHook is called after core is initialized. Set by build-tagged init().
// Receives the loaded config so dev-only setup paths can read sections like
// `[bootstrap]` without a separate env-var or sidecar file. In bootstrap-tag
// builds this applies the [bootstrap] section from chatto.toml; in release
// builds this is a no-op.
var devStartupHook func(ctx context.Context, core *core.ChattoCore, cfg config.ChattoConfig)

const (
	optionalRuntimeUnitInitialRetry = time.Second
	optionalRuntimeUnitMaxRetry     = 30 * time.Second
)

func init() {
	gin.SetMode(gin.ReleaseMode)
}

var banner = `
   ::::::::  :::    :::     ::: ::::::::::: ::::::::::: ::::::::
  :+:    :+: :+:    :+:   :+: :+:   :+:         :+:    :+:    :+:
  +:+        +:+    +:+  +:+   +:+  +:+         +:+    +:+    +:+
  +#+        +#++:++#++ +#++:++#++: +#+         +#+    +#+    +:+
  +#+        +#+    +#+ +#+     +#+ +#+         +#+    +#+    +#+
  #+#    #+# #+#    #+# #+#     #+# #+#         #+#    #+#    #+#
   ########  ###    ### ###     ### ###         ###     ########
`

var configFile string

// runtimeUnitRegistrations lists the optional units of `chatto run`. The
// embedded search provider records its health in searchHealth, which the
// metrics listener exports.
func runtimeUnitRegistrations(searchHealth *searchbleve.Health) []runtimeunit.Registration {
	return []runtimeunit.Registration{
		{
			Unit: exporter.Unit{},
			StartWithRun: func(cfg config.ChattoConfig) bool {
				return cfg.Exporter.Enabled
			},
		},
		{
			Unit: searchbleve.Unit{Health: searchHealth},
			StartWithRun: func(cfg config.ChattoConfig) bool {
				return cfg.SearchProvider.Enabled
			},
		},
	}
}

var runCmd = &cobra.Command{
	Use:     "run",
	Aliases: []string{"start"},
	Short:   "Runs the chatto server",
	Run: func(cmd *cobra.Command, args []string) {
		if code := runServer(configFile); code != 0 {
			os.Exit(code)
		}
	},
}

func init() {
	rootCmd.AddCommand(runCmd)
	runCmd.Flags().StringVarP(&configFile, "config", "c", "", "path to configuration file (default: chatto.toml)")
}

func runServer(configPath string) int {
	startupStartedAt := time.Now()
	cfg, err := config.ReadServerConfig(configPath)
	if err != nil {
		return serverExitCode(context.Background(), fmt.Errorf("read configuration: %w", err), log.Default())
	}

	configureLogging(cfg.General)
	if cfg.OperatorAPI.Enabled {
		log.Warn("The Operator API is deprecated and will be removed in 0.8.0. Migrate to public ConnectRPC with a system API key.")
	}
	if cfg.Video.MaxUploadSize > 0 {
		log.Warn("video.max_upload_size / CHATTO_VIDEO_MAX_UPLOAD_SIZE is deprecated; the larger upload limit now applies to all files. Set core.assets.max_upload_size / CHATTO_CORE_ASSETS_MAX_UPLOAD_SIZE and remove the video size setting")
	}
	if cfg.Auth.DirectRegistrationOrDefault() && !cfg.Auth.DirectLoginOrDefault() {
		log.Warn("auth.direct_registration has no effect while auth.direct_login is false; direct registration is disabled")
	}
	log.Info("Starting Chatto", "version", Version)
	if limit, err := memlimit.FromContainer(); err != nil {
		log.Warn("Failed to set the Go memory limit from the container memory limit", "error", err)
	} else if limit > 0 {
		log.Info("Set the Go memory limit from the container memory limit", "go_memory_limit_bytes", limit)
	}
	if shouldPrintBanner(cfg.General.LogFormat, isLogOutputTerminal()) {
		printBanner()
	}

	// Conductor stops foreground run scripts with SIGHUP before escalating.
	// Chatto has no reload-on-HUP behavior, so treat it as graceful shutdown
	// alongside the usual terminal and supervisor stop signals.
	shutdownSignals := runtimeunit.ShutdownSignals()
	signalLog := make(chan os.Signal, 1)
	stopSignalLog := make(chan struct{})
	signal.Notify(signalLog, shutdownSignals...)
	defer func() {
		signal.Stop(signalLog)
		close(stopSignalLog)
	}()
	go func() {
		select {
		case sig := <-signalLog:
			log.Info("Received shutdown signal", "signal", sig.String())
		case <-stopSignalLog:
		}
	}()

	signalCtx, stop := signal.NotifyContext(context.Background(), shutdownSignals...)
	defer stop()

	err = runConfiguredServer(signalCtx, cfg, startupStartedAt)
	return serverExitCode(signalCtx, err, log.Default())
}

// Only the signal context can identify a requested shutdown. The service
// group also cancels its own context on failure.
func serverExitCode(signalCtx context.Context, err error, logger *log.Logger) int {
	if err == nil || errors.Is(err, signalCtx.Err()) {
		return 0
	}
	logger.Error("Server failed", "error", runtimeLogError(err))
	return 1
}

// Connection errors can contain credentials, query strings and dial addresses.
var connectionDetails = regexp.MustCompile(`[a-zA-Z][a-zA-Z0-9+.-]*://\S+|\b(?:\d{1,3}\.){3}\d{1,3}\b|\[[0-9a-fA-F:]*:[0-9a-fA-F:.%]+\]`)

func runtimeLogError(err error) string {
	return connectionDetails.ReplaceAllString(connectapi.LogSafeError(err), "[redacted]")
}

func runConfiguredServer(ctx context.Context, cfg config.ChattoConfig, startupStartedAt time.Time) error {
	stopStartupCPUProfile := sync.OnceFunc(startStartupCPUProfile(cfg.Diagnostics.StartupCPUProfile))
	defer stopStartupCPUProfile()

	// Start embedded NATS if enabled (must be ready before other services)
	var embeddedNATS *natsruntime.Server
	if cfg.NATS.Embedded.Enabled {
		var err error
		embeddedNATS, err = embedded_nats.StartServer(&cfg.NATS.Embedded)
		if err != nil {
			return fmt.Errorf("start embedded NATS server: %w", err)
		}
		defer embedded_nats.ShutdownServer(embeddedNATS)
	}

	// Connect to NATS
	nc, err := runtimeunit.ConnectToNATS(ctx, cfg, embeddedNATS)
	if err != nil {
		return fmt.Errorf("connect to NATS: %w", err)
	}
	defer runtimeunit.CloseNATSConnection(nc)

	// Create Chatto core
	cfg.Core.AuthTokenTTL = cfg.Auth.TokenTTLOrDefault()
	cfg.Core.AuthProviders = cfg.Auth.Providers
	cfg.Core.AuthDirectLoginDisabled = !cfg.Auth.DirectLoginOrDefault()
	cfg.Core.AuthAccessTokenTTL = cfg.Auth.AccessTokenTTLOrDefault()
	cfg.Core.AuthLoopbackClientEnabled = cfg.Auth.LoopbackClientEnabled
	cfg.Core.EmailOTP = cfg.Auth.EmailOTP
	cfg.Core.Replicas = cfg.NATS.ReplicasOrDefault()
	cfg.Core.Owners = cfg.Owners
	cfg.Core.Version = Version
	cfg.Core.ServerOrigins = cfg.Webserver.ServerOrigins()
	chattoCore, err := core.NewChattoCore(ctx, nc, cfg.Core)
	if err != nil {
		return fmt.Errorf("create Chatto core: %w", err)
	}
	chattoCore.VideoUploadsEnabled = cfg.Video.Enabled
	if cfg.AssetProcessing.Enabled {
		newProcessor := func() (*video.Service, error) {
			return video.NewService(chattoCore, cfg.AssetProcessing, log.WithPrefix("MediaJobs"))
		}
		startupProcessor, processingErr := newProcessor()
		if processingErr != nil {
			log.Warn("Media processing tools unavailable; jobs will remain retryable")
		}
		// Startup stays available when a processing tool is absent. Each
		// attempt then looks the tools up again.
		processor := func() (*video.Service, error) {
			if startupProcessor != nil {
				return startupProcessor, nil
			}
			processor, err := newProcessor()
			if err != nil {
				return nil, errors.New("media processing tools unavailable")
			}
			return processor, nil
		}
		chattoCore.SetMediaJobHandler(func(ctx context.Context, assetID, messageID string) error {
			processor, err := processor()
			if err != nil {
				return err
			}
			return chattoCore.ProcessMediaJob(ctx, assetID, messageID, processor.ProcessAsset)
		}, cfg.AssetProcessing.MaxConcurrentJobsOrDefault())
		chattoCore.SetLinkPreviewMediaJobHandler(func(ctx context.Context, assetID string) error {
			processor, err := processor()
			if err != nil {
				return err
			}
			return chattoCore.ProcessLinkPreviewMediaJob(ctx, assetID, processor.ConvertLinkPreviewGIF)
		})
	}

	chattoCore.ConfigureLiveKitDiagnostics(cfg.LiveKit, cfg.Webserver.URL)
	if err := chattoCore.ConfigureLiveKitCalls(cfg.LiveKit); err != nil {
		return fmt.Errorf("configure LiveKit calls: %w", err)
	}

	// Set up push notification callback if push is enabled
	setupPushNotifications(chattoCore, cfg)

	return runServerServices(ctx, chattoCore, stopStartupCPUProfile, func(ctx context.Context, g *errgroup.Group) error {
		// Run dev startup hook (auto-bootstrap in dev builds, no-op in prod)
		devStartupHook(ctx, chattoCore, cfg)
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := chattoCore.CompleteBootstrappedSetup(ctx); err != nil {
			return fmt.Errorf("complete bootstrapped setup: %w", err)
		}

		searchHealth := searchbleve.NewHealth()
		unitRegistrations := runtimeUnitRegistrations(searchHealth)
		if err := runtimeunit.ValidateRegistrations(unitRegistrations); err != nil {
			return fmt.Errorf("configure runtime units: %w", err)
		}
		for _, registration := range unitRegistrations {
			if !registration.Enabled(cfg) {
				continue
			}
			unit := registration.Unit
			env, err := runtimeunit.NewEnv(ctx, cfg, nc, log.WithPrefix(unit.Name()), Version)
			if err != nil {
				return fmt.Errorf("create %s runtime unit environment: %w", unit.Name(), err)
			}
			g.Go(func() error {
				return runOptionalRuntimeUnit(ctx, env, unit)
			})
		}

		// Create and run HTTP server
		addr := net.JoinHostPort(cfg.Webserver.BindAddress, fmt.Sprint(cfg.Webserver.EffectivePort()))
		httpServer, err := http_server.NewHTTPServer(http_server.HTTPServerConfig{
			Config:            cfg,
			NC:                nc,
			Core:              chattoCore,
			Addr:              addr,
			Version:           Version,
			StartupStartedAt:  startupStartedAt,
			MetricsCollectors: embeddedSearchMetrics(cfg, searchHealth),
		})
		if err != nil {
			return fmt.Errorf("create HTTP server: %w", err)
		}
		return httpServer.Run(ctx)
	})
}

type serverCore interface {
	Run(context.Context) error
	WaitForBoot(context.Context) error
	SeedDefaultRooms(context.Context) error
}

// Boot, seeding and listener setup belong to the same group as the services.
// The first error stops the other work. Wait joins it all before the caller
// drains the connection and shuts down embedded NATS.
func runServerServices(parent context.Context, c serverCore, booted func(), start func(context.Context, *errgroup.Group) error) error {
	g, ctx := errgroup.WithContext(parent)
	g.Go(func() error { return c.Run(ctx) })
	g.Go(func() error {
		// Seeding needs the default group and a running membership projector.
		if err := c.WaitForBoot(ctx); err != nil {
			return fmt.Errorf("wait for core boot: %w", err)
		}
		booted()
		if err := c.SeedDefaultRooms(ctx); err != nil {
			return fmt.Errorf("seed default rooms: %w", err)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		return start(ctx, g)
	})
	return g.Wait()
}

// embeddedSearchMetrics returns the health collector of the embedded search
// provider when `chatto run` starts one.
func embeddedSearchMetrics(cfg config.ChattoConfig, searchHealth *searchbleve.Health) []prometheus.Collector {
	if !cfg.SearchProvider.Enabled {
		return nil
	}
	return []prometheus.Collector{searchHealth.Collector()}
}

func runOptionalRuntimeUnit(ctx context.Context, env runtimeunit.Env, unit runtimeunit.Unit) error {
	return superviseOptionalRuntimeUnit(ctx, env, unit, optionalRuntimeUnitRetryDelay)
}

func superviseOptionalRuntimeUnit(
	ctx context.Context,
	env runtimeunit.Env,
	unit runtimeunit.Unit,
	retryDelay func(int) time.Duration,
) error {
	for attempt := 1; ; attempt++ {
		err := runtimeunit.Run(ctx, env, unit)
		if ctx.Err() != nil {
			return nil
		}
		delay := retryDelay(attempt)
		if err != nil {
			env.Logger.Error("Optional runtime unit stopped; restarting", "error", runtimeLogError(err), "restart_attempt", attempt, "retry_delay", delay)
		} else {
			env.Logger.Warn("Optional runtime unit stopped unexpectedly; restarting", "restart_attempt", attempt, "retry_delay", delay)
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
	}
}

func optionalRuntimeUnitRetryDelay(attempt int) time.Duration {
	if attempt <= 1 {
		return optionalRuntimeUnitInitialRetry
	}
	delay := optionalRuntimeUnitInitialRetry
	for range attempt - 1 {
		if delay >= optionalRuntimeUnitMaxRetry/2 {
			return optionalRuntimeUnitMaxRetry
		}
		delay *= 2
	}
	return min(delay, optionalRuntimeUnitMaxRetry)
}

func printBanner() {
	for line := range strings.SplitSeq(banner, "\n") {
		log.Info(line)
	}
}

func configureLogging(cfg config.GeneralConfig) {
	setLogFormat(cfg.LogFormat, isLogOutputTerminal())
	setLogLevel(cfg.LogLevel)
}

func setLogFormat(format string, outputIsTerminal bool) {
	switch effectiveLogFormat(format, outputIsTerminal) {
	case "json":
		log.SetFormatter(log.JSONFormatter)
	case "logfmt":
		log.SetFormatter(log.LogfmtFormatter)
	default:
		log.SetFormatter(log.TextFormatter)
	}
}

func effectiveLogFormat(format string, outputIsTerminal bool) string {
	switch strings.ToLower(format) {
	case "", "auto":
		if outputIsTerminal {
			return "text"
		}
		return "json"
	case "json", "logfmt", "text":
		return strings.ToLower(format)
	default:
		return "text"
	}
}

func shouldPrintBanner(format string, outputIsTerminal bool) bool {
	return effectiveLogFormat(format, outputIsTerminal) == "text"
}

func isLogOutputTerminal() bool {
	return term.IsTerminal(int(os.Stderr.Fd()))
}

func setLogLevel(level string) {
	switch strings.ToLower(level) {
	case "debug":
		log.SetLevel(log.DebugLevel)
	case "info":
		log.SetLevel(log.InfoLevel)
	case "warn":
		log.SetLevel(log.WarnLevel)
	case "error":
		log.SetLevel(log.ErrorLevel)
	default:
		log.Warn("Unknown log level in configuration, defaulting to 'info'", "log_level", level)
		log.SetLevel(log.InfoLevel)
	}
}

// setupPushNotifications configures the push notification callback if push is enabled.
func setupPushNotifications(chattoCore *core.ChattoCore, cfg config.ChattoConfig) {
	if !cfg.Push.IsConfigured() {
		return
	}

	logger := log.WithPrefix("push")
	sender := push.NewSender(cfg.Push, logger)
	if sender == nil {
		return
	}

	logger.Info("Push notifications enabled")

	chattoCore.OnPushTestRequested = pushTestHandler(chattoCore, cfg, sender, logger)
	chattoCore.SetNotificationAlertHandler(notificationAlertHandler(chattoCore, cfg, sender, logger))
}

func pushTestHandler(chattoCore *core.ChattoCore, cfg config.ChattoConfig, sender notificationPushSender, logger *log.Logger) func(context.Context, string) error {
	return func(ctx context.Context, userID string) error {
		testLog := logger.With("user_id", userID)
		records, err := chattoCore.GetUserPushSubscriptions(ctx, userID)
		if err != nil {
			testLog.Warn("Push test failed", "stage", "subscription_lookup")
			return err
		}
		if len(records) == 0 {
			testLog.Warn("Push test failed", "stage", "subscription_lookup", "subscription_count", 0)
			return errors.New("no push subscriptions registered")
		}
		subscriptions, sent, err := filterOwnedPushSubscriptions(ctx, chattoCore, userID, records, nil)
		if err != nil {
			testLog.Warn("Push test failed", "stage", "ownership_check")
			return fmt.Errorf("revalidate push endpoint ownership: %w", err)
		}
		if len(subscriptions) == 0 {
			testLog.Warn("Push test failed", "stage", "ownership_check", "subscription_count", 0)
			return errors.New("no current push subscriptions registered")
		}
		results := sender.SendToManyMapped(ctx, subscriptions, func(subscription *runtimestatev1.PushSubscription) *push.Payload {
			return &push.Payload{
				Title: "Test notification",
				Body:  "Push notifications are working.",
				URL:   push.NavigationBaseURL(subscription, cfg.Webserver.URL, cfg.Webserver.ServerOrigins()...),
				Icon:  "/icons/icon-192.png",
				Badge: "/icons/notification-badge.png",
				Tag:   "push-test",
			}
		})
		var sendErr error
		accepted := false
		for _, result := range results {
			logPushTestDelivery(testLog, len(subscriptions), result)
			if result.Gone {
				if err := chattoCore.DeletePushSubscriptionRevision(ctx, userID, sent[result.Endpoint]); err != nil {
					testLog.Warn("Failed to remove gone push subscription",
						"endpoint_hash", push.EndpointLogID(result.Endpoint))
				}
			}
			if result.Error == nil && result.Success {
				accepted = true
			}
			if result.Error != nil {
				sendErr = result.Error
			}
		}
		if accepted {
			return nil
		}
		if sendErr != nil {
			return sendErr
		}
		return errors.New("push provider did not accept the test notification")
	}
}

// logPushTestDelivery records only controlled outcomes. Endpoints and error
// messages can contain subscription credentials.
func logPushTestDelivery(logger *log.Logger, count int, result *push.SendResult) {
	fields := []any{"subscription_count", count, "endpoint_hash", push.EndpointLogID(result.Endpoint)}
	if result.HTTPStatus != 0 {
		fields = append(fields, "http_status", result.HTTPStatus)
	}
	outcome := "request_failed"
	switch {
	case result.Success:
		logger.Info("Push test delivery", append(fields, "outcome", "accepted")...)
		return
	case result.Gone:
		outcome = "subscription_gone"
	case result.HTTPStatus != 0:
		outcome = "provider_rejected"
	case errors.Is(result.Error, context.DeadlineExceeded):
		outcome = "timeout"
	case errors.Is(result.Error, context.Canceled):
		outcome = "canceled"
	}
	logger.Warn("Push test delivery", append(fields, "outcome", outcome)...)
}

type notificationPushSender interface {
	SendToManyMapped(context.Context, []*runtimestatev1.PushSubscription, func(*runtimestatev1.PushSubscription) *push.Payload) []*push.SendResult
}

// notificationAlertHandler keeps the production provider seam independently
// testable while ChattoCore owns durable signal consumption and terminal occurrence state.
func notificationAlertHandler(chattoCore *core.ChattoCore, cfg config.ChattoConfig, sender notificationPushSender, logger *log.Logger) func(context.Context, *notificationv1.NotificationOccurrence) error {
	return func(ctx context.Context, occurrence *notificationv1.NotificationOccurrence) error {
		if core.NotificationOccurrenceHasUnsupportedSignal(occurrence) {
			return core.ErrUnsupportedNotificationSignal
		}
		if core.NotificationOccurrenceRoomID(occurrence) == "" {
			return core.ErrNotificationAlertSuppressed
		}
		records, err := chattoCore.GetUserPushSubscriptions(ctx, occurrence.GetRecipientId())
		if err != nil {
			return fmt.Errorf("get push subscriptions: %w", err)
		}
		if len(records) == 0 {
			return core.ErrNotificationAlertSuppressed
		}
		actorName := "Someone"
		if occurrence.GetActorId() != "" {
			if actor, actorErr := chattoCore.GetUser(ctx, occurrence.GetActorId()); actorErr == nil && actor != nil {
				actorName = actor.DisplayName
				if actorName == "" {
					actorName = actor.Login
				}
			}
		}
		payloadCtx := fetchOccurrencePayloadContext(ctx, chattoCore, occurrence, logger)

		// Revalidate after hydration so a concurrent delete or visibility purge
		// cannot overtake a slow alert preparation.
		eligible, err := chattoCore.NotificationAlertEligible(ctx, occurrence)
		if err != nil {
			return err
		}
		if !eligible {
			return core.ErrNotificationAlertSuppressed
		}
		subscriptions, sent, err := filterOwnedPushSubscriptions(ctx, chattoCore, occurrence.GetRecipientId(), records, occurrence)
		if err != nil {
			return fmt.Errorf("revalidate push endpoint ownership: %w", err)
		}
		if len(subscriptions) == 0 {
			return core.ErrNotificationAlertSuppressed
		}
		status, err := chattoCore.GetUserPresence(ctx, occurrence.GetRecipientId())
		if err != nil {
			return fmt.Errorf("revalidate notification presence before delivery: %w", err)
		}
		if status == core.PresenceStatusDoNotDisturb {
			return core.ErrNotificationAlertSuppressed
		}
		if payloadCtx != nil && strings.Contains(payloadCtx.MessagePreview, "<t:") {
			if settings, err := chattoCore.GetUserSettings(ctx, occurrence.GetRecipientId()); err == nil {
				payloadCtx.PreviewTimezone = settings.GetTimezone()
				payloadCtx.PreviewHour12 = settings.GetTimeFormat() == evtv1.TimeFormat_TIME_FORMAT_12H
			}
		}
		alertDeadline := core.NotificationAlertDeadline(occurrence)
		remaining := time.Until(alertDeadline)
		if remaining <= 0 {
			return core.ErrNotificationAlertSuppressed
		}
		sendCtx, cancel := context.WithDeadline(ctx, alertDeadline)
		defer cancel()
		results := sender.SendToManyMapped(sendCtx, subscriptions, func(subscription *runtimestatev1.PushSubscription) *push.Payload {
			payload := push.BuildPayloadFromOccurrenceForSubscription(
				occurrence,
				actorName,
				cfg.Webserver.URL,
				subscription,
				payloadCtx,
				cfg.Webserver.ServerOrigins()...,
			)
			payload.DeliveryDeadline = alertDeadline
			return payload
		})
		var sendErr error
		accepted := false
		var rejected []core.PushSubscriptionRecord
		for _, result := range results {
			if result.AuthorizationRejected() {
				rejected = append(rejected, sent[result.Endpoint])
				continue
			}
			if result.Gone {
				if err := chattoCore.DeletePushSubscriptionRevision(ctx, occurrence.GetRecipientId(), sent[result.Endpoint]); err != nil {
					logger.Warn("Failed to remove gone push subscription",
						"endpoint_hash", push.EndpointLogID(result.Endpoint))
				}
				continue
			}
			if result.Success {
				accepted = true
				continue
			}
			if result.Error != nil {
				sendErr = result.Error
			}
		}
		// Delivery is occurrence-scoped: once any current device accepts the
		// alert, complete delivery. Retrying the whole occurrence for another
		// failing endpoint would duplicate alerts on every successful device.
		if accepted {
			return nil
		}
		if sendErr == nil {
			return core.ErrNotificationAlertSuppressed
		}
		if len(rejected) > 0 {
			cacheCtx, cancel := context.WithTimeout(sendCtx, time.Second)
			defer cancel()
			for _, record := range rejected {
				chattoCore.RememberPushRejection(cacheCtx, occurrence, record)
			}
		}
		return sendErr
	}
}

func filterOwnedPushSubscriptions(
	ctx context.Context,
	chattoCore *core.ChattoCore,
	userID string,
	records []core.PushSubscriptionRecord,
	occurrence *notificationv1.NotificationOccurrence,
) ([]*runtimestatev1.PushSubscription, map[string]core.PushSubscriptionRecord, error) {
	// Limit the cost of a cache outage across the entire fan-out.
	cacheCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	owned := make([]*runtimestatev1.PushSubscription, 0, len(records))
	sent := make(map[string]core.PushSubscriptionRecord, len(records))
	for _, record := range records {
		if occurrence != nil && chattoCore.PushAlertRejected(cacheCtx, occurrence, record) {
			continue
		}
		isOwned, err := chattoCore.PushSubscriptionCurrentForUser(ctx, userID, record)
		if err != nil {
			return nil, nil, err
		}
		if !isOwned {
			continue
		}
		owned = append(owned, record.PushSubscription)
		sent[record.GetEndpoint()] = record
	}
	return owned, sent, nil
}

// fetchOccurrencePayloadContext builds a best-effort message preview and room
// name for an occurrence-backed push payload.
func fetchOccurrencePayloadContext(ctx context.Context, chattoCore *core.ChattoCore, occurrence *notificationv1.NotificationOccurrence, logger *log.Logger) *push.PayloadContext {
	if invitation := occurrence.GetSignal().GetRoomInvitationReceived(); invitation != nil {
		room, err := chattoCore.FindRoomByID(ctx, invitation.GetRoomId())
		if err != nil {
			return nil
		}
		return &push.PayloadContext{RoomName: room.GetName()}
	}
	target := core.NotificationOccurrenceMessageReference(occurrence)
	if target == nil {
		return nil
	}
	roomID := target.GetRoomId()
	eventID := target.GetEventId()

	if eventID == "" {
		return nil
	}

	payloadCtx := &push.PayloadContext{}

	kind, err := chattoCore.FindRoomKind(ctx, roomID)
	if err != nil {
		logger.Debug("Failed to resolve room kind for push notification preview",
			"room_id", roomID, "error", err)
		return nil
	}

	// Fetch the message to get its body
	event, err := chattoCore.GetRoomEventByEventID(ctx, kind, roomID, eventID)
	if err != nil {
		logger.Debug("Failed to fetch event for push notification preview",
			"event_id", eventID,
			"error", err)
		return nil
	}
	if event == nil {
		return nil
	}

	// Extract message body from the event
	if _, ok := event.Event.(*evtv1.Event_MessagePosted); ok {
		body, err := chattoCore.GetMessageBody(ctx, event.Id)
		if err != nil {
			logger.Debug("Failed to fetch message body for push notification preview",
				"event_id", event.Id,
				"error", err)
		} else {
			payloadCtx.MessagePreview = body
		}
	}

	if kind != core.KindDM {
		room, err := chattoCore.GetRoom(ctx, kind, roomID)
		if err != nil {
			logger.Debug("Failed to fetch room for push notification",
				"room_id", roomID,
				"error", err)
		} else if room != nil {
			payloadCtx.RoomName = room.Name
			payloadCtx.IsConversation = kind == core.KindChannel && room.Private && room.GetGroupId() == ""
		}
	}

	return payloadCtx
}
