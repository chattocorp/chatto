package connectapi

import (
	"context"
	"encoding/base64"
	"math"
	"net/http"
	"sync"
	"time"

	"connectrpc.com/connect"
	"connectrpc.com/validate"
	"github.com/bluesky-social/indigo/atproto/identity"
	"github.com/chattocorp/chatto/cli/internal/assets"
	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/core"
	"github.com/chattocorp/chatto/cli/internal/email"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/admin/v1/adminv1connect"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1/apiv1connect"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/auth/v1/authv1connect"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/discovery/v1/discoveryv1connect"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/operator/v1/operatorv1connect"
	searchv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/search/v1"
)

// Prefix is the HTTP mount point for Chatto's ConnectRPC public API.
const Prefix = "/api/connect"

// MaxRequestMessageBytes caps individual inbound protobuf messages. ConnectRPC
// defaults to unlimited reads, so keep this explicit for every public handler.
const MaxRequestMessageBytes = 1 << 20 // 1 MiB

const maxConnectAPIHydrationConcurrency = 16

// AuthPolicy describes whether the HTTP edge should require authentication
// before forwarding a request to a generated Connect handler.
type AuthPolicy string

const (
	AuthPolicyPublic            AuthPolicy = "public"
	AuthPolicyAuthenticatedUser AuthPolicy = "authenticated_user"
)

// Handler is one generated Connect service handler, its generated service path,
// and the auth policy the HTTP server must enforce before serving it.
type Handler struct {
	ServicePath string
	Handler     http.Handler
	AuthPolicy  AuthPolicy
}

// API owns Chatto's ConnectRPC service implementations. It deliberately has no
// dependency on the Gin HTTP server so API methods stay transport-package local.
type API struct {
	core           *core.ChattoCore
	config         config.ChattoConfig
	version        string
	searchProvider MessageSearchProviderClient
	emailQueue     email.Queue
	// atprotoDirectory shares cached handle lookups across profile reads on this replica.
	atprotoDirectory func() identity.Directory
}

// MessageSearchProviderClient calls the trusted provider contract used behind
// the authorized public MessageSearchService.
type MessageSearchProviderClient interface {
	Query(context.Context, *searchv1.QueryRequest) (*searchv1.QueryResponse, error)
	GetStatus(context.Context) (*searchv1.GetStatusResponse, error)
}

// APIOption supplies an optional transport dependency to the public API.
type APIOption func(*API)

// WithMessageSearchProviderClient connects the public MessageSearchService to
// the trusted NATS provider boundary.
func WithMessageSearchProviderClient(client MessageSearchProviderClient) APIOption {
	return func(api *API) { api.searchProvider = client }
}

// WithEmailQueue supplies the transactional email queue to account methods.
func WithEmailQueue(queue email.Queue) APIOption {
	return func(api *API) { api.emailQueue = queue }
}

func New(core *core.ChattoCore, config config.ChattoConfig, version string, options ...APIOption) *API {
	api := &API{core: core, config: config, version: version, atprotoDirectory: sync.OnceValue(identity.DefaultDirectory)}
	for _, option := range options {
		if option != nil {
			option(api)
		}
	}
	return api
}

// HandlerOptionsForWebserver returns the common Connect handler options for
// Chatto's public API, with the webserver's response-compression policy
// applied. HTTP middleware that writes Connect errors should use the same
// options so errors are encoded consistently with the generated handlers.
func HandlerOptionsForWebserver(webserver config.WebserverConfig) []connect.HandlerOption {
	return handlerOptionsWithReadMax(MaxRequestMessageBytes, webserver)
}

func handlerOptionsWithReadMax(readMaxBytes int, webserver config.WebserverConfig) []connect.HandlerOption {
	compressionMinBytes := webserver.APICompressionMinBytesOrDefault()
	if !webserver.APICompressionEnabled() {
		// Keep gzip request decoding available while making response compression
		// unreachable for any message representable by Connect's int-sized buffer.
		compressionMinBytes = math.MaxInt
	}
	return []connect.HandlerOption{
		connect.WithReadMaxBytes(readMaxBytes),
		sharedGzipCompression,
		connect.WithCompressMinBytes(compressionMinBytes),
		connect.WithInterceptors(
			internalErrorLoggingInterceptor(),
			errorMappingInterceptor(),
			dekRequestCacheInterceptor(),
			updateMaskInterceptor(),
			validate.NewInterceptor(),
		),
	}
}

func (a *API) Handlers() []Handler {
	options := a.publicHandlerOptions(MaxRequestMessageBytes)
	uploadOptions := options
	assetUploadOptions := options
	if a.core != nil {
		uploadOptions = a.publicHandlerOptions(uploadRequestMaxBytes(a.core.AssetsConfig().MaxUploadSize))
		assetUploadOptions = a.publicHandlerOptions(assetUploadRequestMaxBytes())
	}

	accountPath, accountHandler := apiv1connect.NewMyAccountServiceHandler(&accountService{api: a}, uploadOptions...)
	effectivePermissionPath, effectivePermissionHandler := apiv1connect.NewPermissionServiceHandler(&effectivePermissionService{api: a}, options...)
	keyPath, keyHandler := apiv1connect.NewApiKeyServiceHandler(&apiKeyService{api: a}, options...)
	// Connect JSON encodes bytes as base64. Assets enforces the decoded limit.
	emojiReadLimit := uploadRequestMaxBytes(int64(base64.StdEncoding.EncodedLen(assets.MaxEmojiUploadBytes)))
	emojiPath, emojiHandler := apiv1connect.NewCustomEmojiServiceHandler(&customEmojiService{api: a}, a.publicHandlerOptions(emojiReadLimit)...)
	botPath, botHandler := apiv1connect.NewBotServiceHandler(&botService{api: a}, options...)
	assetPath, assetHandler := apiv1connect.NewAssetServiceHandler(&assetService{api: a}, options...)
	assetUploadPath, assetUploadHandler := apiv1connect.NewAssetUploadServiceHandler(&assetUploadService{api: a}, assetUploadOptions...)
	assetUploadHandler = newUploadChunkLimiter(assetUploadHandler, assetUploadOptions...)
	jobsPath, jobsHandler := adminv1connect.NewAdminJobServiceHandler(&adminJobService{api: a}, options...)
	adminDiagnosticsPath, adminDiagnosticsHandler := adminv1connect.NewAdminDiagnosticsServiceHandler(&adminDiagnosticsService{api: a}, options...)
	adminEventLogPath, adminEventLogHandler := adminv1connect.NewAdminEventLogServiceHandler(&adminEventLogService{api: a}, options...)
	invitationCodePath, invitationCodeHandler := adminv1connect.NewAdminInvitationCodeServiceHandler(&adminInvitationCodeService{api: a}, options...)
	adminOAuthClientPath, adminOAuthClientHandler := adminv1connect.NewAdminOAuthClientServiceHandler(&adminOAuthClientService{api: a}, options...)
	adminRoomPath, adminRoomHandler := adminv1connect.NewAdminRoomServiceHandler(&adminRoomService{api: a}, options...)
	adminExternalIdentityPath, adminExternalIdentityHandler := adminv1connect.NewAdminExternalIdentityServiceHandler(&adminExternalIdentityService{api: a}, options...)
	imports := &adminImportService{api: a}
	adminImportPath, standardImportHandler := adminv1connect.NewAdminImportServiceHandler(imports, options...)
	avatarOptions := a.publicHandlerOptions(core.MaxHistoricalAvatarBytes*4/3 + MaxRequestMessageBytes)
	_, avatarImportHandler := adminv1connect.NewAdminImportServiceHandler(imports, avatarOptions...)
	// Only the avatar method may buffer a large image. Use a separate pool
	// with the same limits so imports cannot consume the upload chunk slots.
	avatarImportHandler = newUploadChunkLimiter(avatarImportHandler, avatarOptions...)
	adminImportHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == adminv1connect.AdminImportServiceImportUserAvatarProcedure {
			avatarImportHandler.ServeHTTP(w, r)
			return
		}
		standardImportHandler.ServeHTTP(w, r)
	})
	adminMemberPath, adminMemberHandler := adminv1connect.NewAdminUserServiceHandler(&adminUserManagementService{api: a}, options...)
	adminServerPath, adminServerHandler := adminv1connect.NewAdminServerServiceHandler(&serverService{api: a}, uploadOptions...)
	setupPath, setupHandler := authv1connect.NewServerSetupServiceHandler(&serverSetupService{api: a}, options...)
	serverDiscoveryPath, serverDiscoveryHandler := discoveryv1connect.NewServerDiscoveryServiceHandler(&serverDiscoveryService{api: a}, options...)
	serverPath, serverHandler := apiv1connect.NewServerServiceHandler(&serverService{api: a}, options...)
	userService := &userService{api: a}
	userPath, standardUserHandler := apiv1connect.NewUserServiceHandler(userService, options...)
	_, userUploadHandler := apiv1connect.NewUserServiceHandler(userService, uploadOptions...)
	// Only UploadAvatar needs the configured image upload limit. Keep the other
	// user methods at the standard request limit.
	userHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == apiv1connect.UserServiceUploadAvatarProcedure {
			userUploadHandler.ServeHTTP(w, r)
			return
		}
		standardUserHandler.ServeHTTP(w, r)
	})
	viewerPath, viewerHandler := apiv1connect.NewViewerServiceHandler(&viewerService{api: a}, options...)
	externalAuthPath, externalAuthHandler := authv1connect.NewExternalIdentityAuthServiceHandler(&externalIdentityAuthService{api: a}, options...)
	pushCleanupPath, pushCleanupHandler := authv1connect.NewPushSubscriptionCleanupServiceHandler(&pushSubscriptionCleanupService{api: a}, options...)
	permissionPath, permissionHandler := adminv1connect.NewAdminPermissionServiceHandler(&permissionService{api: a}, options...)
	moderationPath, moderationHandler := apiv1connect.NewModerationServiceHandler(&moderationService{api: a}, options...)
	messagePath, messageHandler := apiv1connect.NewMessageServiceHandler(&messageService{api: a}, options...)
	messageSearchPath, messageSearchHandler := apiv1connect.NewMessageSearchServiceHandler(&messageSearchService{api: a}, options...)
	notificationPath, notificationHandler := apiv1connect.NewNotificationServiceHandler(&notificationService{api: a}, options...)
	notificationPolicyPath, notificationPolicyHandler := apiv1connect.NewNotificationPolicyServiceHandler(&notificationPolicyService{api: a}, options...)
	pushPath, pushHandler := apiv1connect.NewPushNotificationServiceHandler(&pushNotificationService{api: a}, options...)
	adminRolePath, adminRoleHandler := adminv1connect.NewAdminRoleServiceHandler(&roleService{api: a}, options...)
	rolePath, roleHandler := apiv1connect.NewRoleServiceHandler(&publicRoleService{api: a}, options...)
	roomInvitationPath, roomInvitationHandler := apiv1connect.NewRoomInvitationServiceHandler(&roomInvitationService{api: a}, options...)
	roomPath, roomHandler := apiv1connect.NewRoomServiceHandler(&roomService{api: a}, options...)
	roomDirectoryPath, roomDirectoryHandler := apiv1connect.NewRoomDirectoryServiceHandler(&roomDirectoryService{api: a}, options...)
	adminRoomLayoutPath, adminRoomLayoutHandler := adminv1connect.NewAdminRoomLayoutServiceHandler(&adminRoomLayoutService{api: a}, options...)
	threadPath, threadHandler := apiv1connect.NewThreadServiceHandler(&threadService{api: a}, options...)
	voicePath, voiceHandler := apiv1connect.NewVoiceCallServiceHandler(&voiceCallService{api: a, now: time.Now}, options...)
	handlers := []Handler{
		{ServicePath: roomInvitationPath, Handler: roomInvitationHandler, AuthPolicy: AuthPolicyAuthenticatedUser},
		{ServicePath: setupPath, Handler: setupHandler, AuthPolicy: AuthPolicyPublic},
		{ServicePath: accountPath, Handler: accountHandler, AuthPolicy: AuthPolicyAuthenticatedUser},
		{ServicePath: keyPath, Handler: keyHandler, AuthPolicy: AuthPolicyAuthenticatedUser},
		{ServicePath: emojiPath, Handler: emojiHandler, AuthPolicy: AuthPolicyAuthenticatedUser},
		{ServicePath: botPath, Handler: botHandler, AuthPolicy: AuthPolicyAuthenticatedUser},
		{ServicePath: effectivePermissionPath, Handler: effectivePermissionHandler, AuthPolicy: AuthPolicyAuthenticatedUser},
		{ServicePath: assetPath, Handler: assetHandler, AuthPolicy: AuthPolicyAuthenticatedUser},
		{ServicePath: assetUploadPath, Handler: assetUploadHandler, AuthPolicy: AuthPolicyAuthenticatedUser},
		{ServicePath: jobsPath, Handler: jobsHandler, AuthPolicy: AuthPolicyAuthenticatedUser},
		{ServicePath: adminDiagnosticsPath, Handler: adminDiagnosticsHandler, AuthPolicy: AuthPolicyAuthenticatedUser},
		{ServicePath: adminEventLogPath, Handler: adminEventLogHandler, AuthPolicy: AuthPolicyAuthenticatedUser},
		{ServicePath: invitationCodePath, Handler: invitationCodeHandler, AuthPolicy: AuthPolicyAuthenticatedUser},
		{ServicePath: adminOAuthClientPath, Handler: adminOAuthClientHandler, AuthPolicy: AuthPolicyAuthenticatedUser},
		{ServicePath: adminServerPath, Handler: adminServerHandler, AuthPolicy: AuthPolicyAuthenticatedUser},
		{ServicePath: adminRoomLayoutPath, Handler: adminRoomLayoutHandler, AuthPolicy: AuthPolicyAuthenticatedUser},
		{ServicePath: adminRoomPath, Handler: adminRoomHandler, AuthPolicy: AuthPolicyAuthenticatedUser},
		{ServicePath: adminExternalIdentityPath, Handler: adminExternalIdentityHandler, AuthPolicy: AuthPolicyAuthenticatedUser},
		{ServicePath: adminImportPath, Handler: adminImportHandler, AuthPolicy: AuthPolicyAuthenticatedUser},
		{ServicePath: adminMemberPath, Handler: adminMemberHandler, AuthPolicy: AuthPolicyAuthenticatedUser},
		{ServicePath: externalAuthPath, Handler: externalAuthHandler, AuthPolicy: AuthPolicyPublic},
		{ServicePath: pushCleanupPath, Handler: pushCleanupHandler, AuthPolicy: AuthPolicyPublic},
		{ServicePath: moderationPath, Handler: moderationHandler, AuthPolicy: AuthPolicyAuthenticatedUser},
		{ServicePath: messagePath, Handler: messageHandler, AuthPolicy: AuthPolicyAuthenticatedUser},
		{ServicePath: messageSearchPath, Handler: messageSearchHandler, AuthPolicy: AuthPolicyAuthenticatedUser},
		{ServicePath: notificationPath, Handler: notificationHandler, AuthPolicy: AuthPolicyAuthenticatedUser},
		{ServicePath: notificationPolicyPath, Handler: notificationPolicyHandler, AuthPolicy: AuthPolicyAuthenticatedUser},
		{ServicePath: serverDiscoveryPath, Handler: serverDiscoveryHandler, AuthPolicy: AuthPolicyPublic},
		{ServicePath: serverPath, Handler: serverHandler, AuthPolicy: AuthPolicyAuthenticatedUser},
		{ServicePath: userPath, Handler: userHandler, AuthPolicy: AuthPolicyAuthenticatedUser},
		{ServicePath: viewerPath, Handler: viewerHandler, AuthPolicy: AuthPolicyAuthenticatedUser},
		{ServicePath: permissionPath, Handler: permissionHandler, AuthPolicy: AuthPolicyAuthenticatedUser},
		{ServicePath: pushPath, Handler: pushHandler, AuthPolicy: AuthPolicyAuthenticatedUser},
		{ServicePath: adminRolePath, Handler: adminRoleHandler, AuthPolicy: AuthPolicyAuthenticatedUser},
		{ServicePath: rolePath, Handler: roleHandler, AuthPolicy: AuthPolicyAuthenticatedUser},
		{ServicePath: roomPath, Handler: roomHandler, AuthPolicy: AuthPolicyAuthenticatedUser},
		{ServicePath: roomDirectoryPath, Handler: roomDirectoryHandler, AuthPolicy: AuthPolicyAuthenticatedUser},
		{ServicePath: threadPath, Handler: threadHandler, AuthPolicy: AuthPolicyAuthenticatedUser},
		{ServicePath: voicePath, Handler: voiceHandler, AuthPolicy: AuthPolicyAuthenticatedUser},
	}
	handlers = append(handlers, a.developmentHandlers()...)
	return append(handlers, reflectionHandlers(options, serviceNames(handlers))...)
}

func (a *API) publicHandlerOptions(readMaxBytes int) []connect.HandlerOption {
	options := handlerOptionsWithReadMax(readMaxBytes, a.config.Webserver)
	if a.core == nil {
		return options
	}
	return append(options, connect.WithInterceptors(connect.UnaryInterceptorFunc(personalKeyInterceptor), a.realtimeConsistencyInterceptor()))
}

// OperatorHandlers returns the local, root-equivalent operator API surface.
// These handlers must only be mounted on the operator Unix socket.
func (a *API) OperatorHandlers() []Handler {
	options := HandlerOptionsForWebserver(a.config.Webserver)
	assetOptions := handlerOptionsWithReadMax(assetUploadRequestMaxBytes(), a.config.Webserver)
	// Allow a bounded avatar payload, including JSON's base64 overhead.
	userOptions := handlerOptionsWithReadMax(core.MaxHistoricalAvatarBytes*4/3+MaxRequestMessageBytes, a.config.Webserver)
	userPath, userHandler := operatorv1connect.NewOperatorUserServiceHandler(&operatorUserService{api: a}, userOptions...)
	roomPath, roomHandler := operatorv1connect.NewOperatorRoomServiceHandler(&operatorRoomService{api: a}, options...)
	assetPath, assetHandler := operatorv1connect.NewOperatorAssetServiceHandler(&operatorAssetService{api: a}, assetOptions...)
	messagePath, messageHandler := operatorv1connect.NewOperatorMessageServiceHandler(&operatorMessageService{api: a}, options...)
	handlers := []Handler{
		{ServicePath: userPath, Handler: userHandler, AuthPolicy: AuthPolicyPublic},
		{ServicePath: roomPath, Handler: roomHandler, AuthPolicy: AuthPolicyPublic},
		{ServicePath: assetPath, Handler: assetHandler, AuthPolicy: AuthPolicyPublic},
		{ServicePath: messagePath, Handler: messageHandler, AuthPolicy: AuthPolicyPublic},
	}
	return append(handlers, a.operatorSeedHandlers()...)
}

func uploadRequestMaxBytes(maxUploadSize int64) int {
	const protobufOverhead = 64 * 1024
	maxInt := int(^uint(0) >> 1)
	if maxUploadSize <= 0 {
		return MaxRequestMessageBytes
	}
	if maxUploadSize > int64(maxInt-protobufOverhead) {
		return maxInt
	}
	return int(maxUploadSize) + protobufOverhead
}

func assetUploadRequestMaxBytes() int {
	const protobufOverhead = 64 * 1024
	return core.DefaultAssetUploadChunkSize + protobufOverhead
}
