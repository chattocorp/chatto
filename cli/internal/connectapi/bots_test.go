package connectapi

import (
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/core"
	adminv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/admin/v1"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
)

func TestBotServiceLifecycleAndCanonicalPermissionMatrix(t *testing.T) {
	env := newConnectAPITestEnv(t)
	service := &botService{api: env.api}
	ctx := withCaller(env.ctx, env.viewer)

	allowBotCreation(t, env.ctx, env.core, env.viewer.Id)
	created, err := service.CreateBot(ctx, connect.NewRequest(&apiv1.CreateBotRequest{Login: "connect-helper", DisplayName: "Connect Bot"}))
	if err != nil {
		t.Fatalf("CreateBot: %v", err)
	}
	require.Equal(t, "no-store", created.Header().Get("Cache-Control"))
	bot := created.Msg.GetBot()
	if bot.GetUser().GetBot() == nil || bot.GetOwnerUserId() != env.viewer.GetId() {
		t.Fatalf("created bot = %+v", bot)
	}
	if created.Msg.GetApiKey() == "" {
		t.Fatal("CreateBot API key is empty")
	}
	if metadata := created.Msg.GetApiKeyMetadata(); metadata.GetId() == "" || metadata.GetName() != "Default key" || len(bot.GetApiKeys()) != 1 {
		t.Fatalf("created API-key metadata = %+v; keys = %+v", metadata, bot.GetApiKeys())
	}

	listed, err := service.ListBots(ctx, connect.NewRequest(&apiv1.ListBotsRequest{}))
	if err != nil || len(listed.Msg.GetBots()) != 1 || listed.Msg.GetPage().GetTotalCount() != 1 {
		t.Fatalf("ListBots = %+v, %v", listed, err)
	}
	got, err := service.GetBot(ctx, connect.NewRequest(&apiv1.GetBotRequest{BotUserId: bot.GetUser().GetId()}))
	if err != nil || got.Msg.GetBot().GetUser().GetLogin() != "connect-helper" {
		t.Fatalf("GetBot = %+v, %v", got, err)
	}
	keys := &apiKeyService{api: env.api}
	create := func() *apiv1.CreateApiKeyResponse {
		t.Helper()
		res, err := keys.CreateApiKey(ctx, connect.NewRequest(&apiv1.CreateApiKeyRequest{Owner: &apiv1.CreateApiKeyRequest_BotUserId{BotUserId: bot.User.Id}, Name: "CI"}))
		require.NoError(t, err)
		require.Equal(t, "no-store", res.Header().Get("Cache-Control"))
		require.NotEmpty(t, res.Msg.Secret)
		require.Equal(t, "CI", res.Msg.Key.Name)
		return res.Msg
	}
	firstKey, secondKey := create(), create()
	require.NotEqual(t, firstKey.Key.Id, secondKey.Key.Id)
	list := func() []*apiv1.ApiKey {
		t.Helper()
		res, err := keys.ListApiKeys(ctx, connect.NewRequest(&apiv1.ListApiKeysRequest{Owner: &apiv1.ListApiKeysRequest_BotUserId{BotUserId: bot.User.Id}}))
		require.NoError(t, err)
		require.Empty(t, res.Msg.AvailableProtectedRoleNames)
		return res.Msg.Keys
	}
	require.Len(t, list(), 3)
	_, err = keys.RevokeApiKey(ctx, connect.NewRequest(&apiv1.RevokeApiKeyRequest{Owner: &apiv1.RevokeApiKeyRequest_BotUserId{BotUserId: bot.User.Id}, KeyId: firstKey.Key.Id}))
	require.NoError(t, err)
	require.Len(t, list(), 2)
	if _, err := env.core.ValidateBotAPIKey(env.ctx, firstKey.Secret); err == nil {
		t.Fatal("revoked named API key still authenticates")
	}
	if _, err := env.core.ValidateBotAPIKey(env.ctx, secondKey.Secret); err != nil {
		t.Fatalf("unrelated named API key: %v", err)
	}
	env.api.config.Webserver.URL = "https://configured.example"
	webhookCtx := WithRequestBaseURL(ctx, "https://alias.example")
	webhook, err := service.CreateBotIncomingWebhook(webhookCtx, connect.NewRequest(&apiv1.CreateBotIncomingWebhookRequest{BotUserId: bot.GetUser().GetId(), Name: "CI"}))
	if err != nil || len(webhook.Msg.GetBot().GetIncomingWebhooks()) != 1 || webhook.Msg.GetWebhookUrl() == "" {
		t.Fatalf("CreateBotIncomingWebhook = %+v, %v", webhook, err)
	}
	webhookID := webhook.Msg.GetBot().GetIncomingWebhooks()[0].GetId()
	if got := webhook.Msg.GetBot().GetIncomingWebhooks()[0].GetLastUsedState(); got != apiv1.CredentialLastUsedState_CREDENTIAL_LAST_USED_STATE_NO_USE_RECORDED {
		t.Fatalf("new webhook last-used state = %v", got)
	}
	got, err = service.GetBot(ctx, connect.NewRequest(&apiv1.GetBotRequest{BotUserId: bot.GetUser().GetId()}))
	if err != nil {
		t.Fatalf("GetBot after webhook creation: %v", err)
	}
	if state := got.Msg.GetBot().GetIncomingWebhooks()[0].GetLastUsedState(); state != apiv1.CredentialLastUsedState_CREDENTIAL_LAST_USED_STATE_NO_USE_RECORDED {
		t.Fatalf("missing webhook usage record state = %v", state)
	}
	if wantPrefix := "https://alias.example/webhooks/incoming/cht_IW_"; len(webhook.Msg.GetWebhookUrl()) < len(wantPrefix) || webhook.Msg.GetWebhookUrl()[:len(wantPrefix)] != wantPrefix {
		t.Fatalf("webhook URL = %q, want prefix %q", webhook.Msg.GetWebhookUrl(), wantPrefix)
	}
	secondWebhook, err := service.CreateBotIncomingWebhook(webhookCtx, connect.NewRequest(&apiv1.CreateBotIncomingWebhookRequest{BotUserId: bot.GetUser().GetId(), Name: "Deployments"}))
	if err != nil || len(secondWebhook.Msg.GetBot().GetIncomingWebhooks()) != 2 {
		t.Fatalf("second CreateBotIncomingWebhook = %+v, %v", secondWebhook, err)
	}
	for _, item := range secondWebhook.Msg.GetBot().GetIncomingWebhooks() {
		want := apiv1.CredentialLastUsedState_CREDENTIAL_LAST_USED_STATE_UNSPECIFIED
		if item.GetName() == "Deployments" {
			want = apiv1.CredentialLastUsedState_CREDENTIAL_LAST_USED_STATE_NO_USE_RECORDED
		}
		if item.GetLastUsedState() != want {
			t.Fatalf("second creation webhook %q state = %v, want %v", item.GetId(), item.GetLastUsedState(), want)
		}
	}
	revokedWebhook, err := service.RevokeBotIncomingWebhook(ctx, connect.NewRequest(&apiv1.RevokeBotIncomingWebhookRequest{BotUserId: bot.GetUser().GetId(), WebhookId: webhookID}))
	if err != nil || len(revokedWebhook.Msg.GetBot().GetIncomingWebhooks()) != 1 {
		t.Fatalf("RevokeBotIncomingWebhook = %+v, %v", revokedWebhook, err)
	}
	botCore, err := env.core.GetUser(env.ctx, bot.GetUser().GetId())
	if err != nil {
		t.Fatalf("GetUser bot: %v", err)
	}
	updated, err := env.users.UpdateUserProfile(withCaller(env.ctx, botCore), connect.NewRequest(&apiv1.UpdateUserProfileRequest{
		UserId:      botCore.GetId(),
		Login:       new("updated-connect-helper"),
		DisplayName: new("Updated Connect Bot"),
		Bio:         new("**Build helper**"),
	}))
	if err != nil {
		t.Fatalf("bot UpdateUserProfile: %v", err)
	}
	if user := updated.Msg.GetUser(); user.GetLogin() != "updated-connect-helper" || user.GetDisplayName() != "Updated Connect Bot" || user.GetBio() != "**Build helper**" {
		t.Fatalf("updated bot user = %+v", user)
	}
	ownerUpdated, err := env.users.UpdateUserProfile(ctx, connect.NewRequest(&apiv1.UpdateUserProfileRequest{
		UserId: bot.GetUser().GetId(),
		Bio:    new("Maintained by its owner."),
	}))
	if err != nil {
		t.Fatalf("owner UpdateUserProfile bot: %v", err)
	}
	if user := ownerUpdated.Msg.GetUser(); user.GetBio() != "Maintained by its owner." || user.GetLogin() != "updated-connect-helper" {
		t.Fatalf("owner-updated bot user = %+v", user)
	}
	// The bot's own rename above started its username cooldown. It also
	// applies to the owner, and bot reads expose it.
	if _, err := env.users.UpdateUserProfile(ctx, connect.NewRequest(&apiv1.UpdateUserProfileRequest{
		UserId: bot.GetUser().GetId(),
		Login:  new("owner-renamed-helper"),
	})); errorCode(err) != connect.CodeFailedPrecondition {
		t.Fatalf("owner rename during bot cooldown code = %v, want failed precondition", errorCode(err))
	}
	cooldownBot, err := service.GetBot(ctx, connect.NewRequest(&apiv1.GetBotRequest{BotUserId: bot.GetUser().GetId()}))
	if err != nil || cooldownBot.Msg.GetBot().GetLastLoginChange() == nil {
		t.Fatalf("GetBot during cooldown = %+v, %v; want last_login_change", cooldownBot, err)
	}
	recipient, err := env.core.CreateUser(env.ctx, core.SystemActorID, "connect-recipient", "Connect Recipient", "password123")
	if err != nil {
		t.Fatalf("CreateUser recipient: %v", err)
	}
	if _, err := env.users.UpdateUserProfile(withCaller(env.ctx, recipient), connect.NewRequest(&apiv1.UpdateUserProfileRequest{
		UserId: bot.GetUser().GetId(),
		Bio:    new("Not my bot."),
	})); errorCode(err) != connect.CodePermissionDenied {
		t.Fatalf("stranger UpdateUserProfile bot code = %v, want permission denied", errorCode(err))
	}
	_, err = service.ReassignBotOwner(ctx, connect.NewRequest(&apiv1.ReassignBotOwnerRequest{
		BotUserId: bot.GetUser().GetId(), OwnerUserId: recipient.GetId(),
	}))
	if errorCode(err) != connect.CodePermissionDenied {
		t.Fatalf("owner-only ReassignBotOwner code = %v, want permission denied", errorCode(err))
	}
	if err := env.core.GrantUserPermission(env.ctx, core.SystemActorID, env.viewer.GetId(), core.PermBotManage); err != nil {
		t.Fatalf("GrantUserPermission bot.manage: %v", err)
	}
	reassigned, err := service.ReassignBotOwner(ctx, connect.NewRequest(&apiv1.ReassignBotOwnerRequest{
		BotUserId: bot.GetUser().GetId(), OwnerUserId: recipient.GetId(),
	}))
	if err != nil || reassigned.Msg.GetBot().GetOwnerUserId() != recipient.GetId() {
		t.Fatalf("ReassignBotOwner = %+v, %v", reassigned, err)
	}

	_, err = env.permissions.SetUserPermission(ctx, connect.NewRequest(&adminv1.SetUserPermissionRequest{
		UserId: bot.GetUser().GetId(), Permission: string(core.PermMessagePost),
		Scope:    &adminv1.PermissionScope{Kind: adminv1.PermissionScopeKind_PERMISSION_SCOPE_KIND_SERVER},
		Decision: adminv1.PermissionDecision_PERMISSION_DECISION_ALLOW,
	}))
	if err != nil {
		t.Fatalf("SetUserPermission: %v", err)
	}
	matrix, err := env.permissions.GetUserPermissionMatrix(ctx, connect.NewRequest(&adminv1.GetUserPermissionMatrixRequest{UserId: bot.GetUser().GetId()}))
	if err != nil || matrix.Msg.GetMatrix().GetUserId() != bot.GetUser().GetId() {
		t.Fatalf("GetUserPermissionMatrix = %+v, %v", matrix, err)
	}
	cell := findAPIPermissionCell(matrix.Msg.GetMatrix().GetCells(), "server", string(core.PermMessagePost))
	if cell == nil || cell.GetOverride() != adminv1.PermissionDecision_PERMISSION_DECISION_ALLOW || cell.GetEffective() != adminv1.PermissionDecision_PERMISSION_DECISION_ALLOW || cell.AllowPermitted == nil || !cell.GetAllowPermitted() {
		t.Fatalf("bot user permission matrix cell = %+v", cell)
	}
	viewer, err := env.viewerService.GetViewer(withCaller(env.ctx, botCore), connect.NewRequest(&apiv1.GetViewerRequest{}))
	if err != nil {
		t.Fatalf("GetViewer bot: %v", err)
	}
	if profile := viewer.Msg.GetUser().GetProfile(); profile.GetBot() == nil {
		t.Fatalf("bot viewer profile = %+v", profile)
	}
	if !apiPermissionGranted(viewer.Msg.GetViewerPermissions().GetPermissions(), string(core.PermMessagePost)) {
		t.Fatal("explicit bot message.post permission is not granted")
	}
	for _, permission := range []core.Permission{core.PermRoomList, core.PermBotCreate, core.PermBotManage} {
		if apiPermissionGranted(viewer.Msg.GetViewerPermissions().GetPermissions(), string(permission)) {
			t.Fatalf("bot unexpectedly granted %s", permission)
		}
	}
	if apiCapabilityGranted(viewer.Msg.GetCapabilities().GetGrants(), viewerCapabilityAdminView) {
		t.Fatal("bot unexpectedly granted admin.view capability")
	}
	if !apiCapabilityGranted(viewer.Msg.GetCapabilities().GetGrants(), viewerCapabilityDMStart) {
		t.Fatal("bot with message.post missing dm.start capability")
	}

	listed, err = service.ListBots(withCaller(env.ctx, botCore), connect.NewRequest(&apiv1.ListBotsRequest{}))
	require.NoError(t, err)
	require.Empty(t, listed.Msg.GetBots(), "an ungranted bot owns no bots and cannot list other bots")
	if _, err := service.CreateBotIncomingWebhook(withCaller(env.ctx, botCore), connect.NewRequest(&apiv1.CreateBotIncomingWebhookRequest{BotUserId: bot.GetUser().GetId(), Name: "Denied"})); errorCode(err) != connect.CodePermissionDenied {
		t.Fatalf("ungranted bot caller CreateBotIncomingWebhook code = %v, want permission denied", errorCode(err))
	}

	deleted, err := service.DeleteBot(ctx, connect.NewRequest(&apiv1.DeleteBotRequest{BotUserId: bot.GetUser().GetId()}))
	if err != nil || !deleted.Msg.GetDeleted() {
		t.Fatalf("DeleteBot = %+v, %v", deleted, err)
	}
}

func TestBotServiceRejectsInvalidLoginAndOwnerCeiling(t *testing.T) {
	env := newConnectAPITestEnv(t)
	service := &botService{api: env.api}
	ctx := withCaller(env.ctx, env.viewer)

	allowBotCreation(t, env.ctx, env.core, env.viewer.Id)
	if _, err := service.CreateBot(ctx, connect.NewRequest(&apiv1.CreateBotRequest{Login: "invalid!", DisplayName: "Invalid"})); errorCode(err) != connect.CodeInvalidArgument {
		t.Fatalf("CreateBot invalid login code = %v", errorCode(err))
	}
	created, err := service.CreateBot(ctx, connect.NewRequest(&apiv1.CreateBotRequest{Login: "no-suffix", DisplayName: "Ceiling Bot"}))
	if err != nil {
		t.Fatalf("CreateBot: %v", err)
	}
	_, err = env.permissions.SetUserPermission(ctx, connect.NewRequest(&adminv1.SetUserPermissionRequest{
		UserId: created.Msg.GetBot().GetUser().GetId(), Permission: string(core.PermRoomCreate),
		Scope:    &adminv1.PermissionScope{Kind: adminv1.PermissionScopeKind_PERMISSION_SCOPE_KIND_SERVER},
		Decision: adminv1.PermissionDecision_PERMISSION_DECISION_ALLOW,
	}))
	if errorCode(err) != connect.CodeFailedPrecondition {
		t.Fatalf("over-ceiling code = %v, want failed precondition", errorCode(err))
	}
}

func TestBotOwnerMembershipThroughRoomAPI(t *testing.T) {
	env := newConnectAPITestEnv(t)
	ctx := withCaller(env.ctx, env.viewer)
	allowBotCreation(t, env.ctx, env.core, env.viewer.Id)
	bot, err := env.core.CreateBot(env.ctx, env.viewer.Id, "room_api_bot", "Room API Bot")
	require.NoError(t, err)
	room, err := env.core.CreateRoom(env.ctx, core.SystemActorID, core.KindChannel, "", "bot-room-api", "")
	require.NoError(t, err)
	_, err = env.rooms.GetMember(ctx, connect.NewRequest(&apiv1.GetMemberRequest{RoomId: room.Id, UserId: bot.User.Id}))
	require.Equal(t, connect.CodeNotFound, errorCode(err), "owner can inspect its bot before joining")
	_, err = env.rooms.GetMember(ctx, connect.NewRequest(&apiv1.GetMemberRequest{RoomId: room.Id, UserId: env.viewer.Id}))
	require.Equal(t, connect.CodePermissionDenied, errorCode(err), "bot ownership must not authorize human lookups")
	add := connect.NewRequest(&apiv1.AddMemberRequest{RoomId: room.Id, UserId: bot.User.Id})
	_, err = env.rooms.JoinRoom(withCaller(env.ctx, bot.User), connect.NewRequest(&apiv1.JoinRoomRequest{RoomId: room.Id}))
	require.Equal(t, connect.CodePermissionDenied, errorCode(err), "bot cannot join itself without a grant")
	added, err := env.rooms.AddMember(ctx, add)
	require.NoError(t, err)
	require.NotNil(t, added.Msg.Member)
	member, err := env.rooms.GetMember(ctx, connect.NewRequest(&apiv1.GetMemberRequest{RoomId: room.Id, UserId: bot.User.Id}))
	require.NoError(t, err)
	require.Equal(t, bot.User.Id, member.Msg.Member.User.Id)
	batch, err := env.rooms.BatchGetMembers(ctx, connect.NewRequest(&apiv1.BatchGetMembersRequest{RoomId: room.Id, UserIds: []string{bot.User.Id, bot.User.Id}}))
	require.NoError(t, err)
	require.Len(t, batch.Msg.Members, 1)
	_, err = env.rooms.BatchGetMembers(ctx, connect.NewRequest(&apiv1.BatchGetMembersRequest{RoomId: room.Id, UserIds: []string{bot.User.Id, env.viewer.Id}}))
	require.Equal(t, connect.CodePermissionDenied, errorCode(err), "mixed lookups cannot expose other accounts")
	require.NoError(t, env.core.SetUserPermissionState(env.ctx, env.viewer.Id, bot.User.Id,
		core.PermissionTargetScope{Kind: core.MatrixScopeRoom, ID: room.Id}, core.PermRoomJoin, core.PermissionStateNone))
	removed, err := env.rooms.RemoveMember(ctx, connect.NewRequest(&apiv1.RemoveMemberRequest{RoomId: room.Id, UserId: bot.User.Id}))
	require.NoError(t, err)
	require.True(t, removed.Msg.Removed)
}

func TestBotServiceOutboundWebhookPatchPresence(t *testing.T) {
	env := newConnectAPITestEnv(t)
	service := &botService{api: env.api}
	ctx := withCaller(env.ctx, env.viewer)
	// Empty patches are rejected before target lookup, but after authentication.
	request := &apiv1.UpdateBotOutboundWebhookRequest{BotUserId: "missing", WebhookId: "missing"}
	_, err := service.UpdateBotOutboundWebhook(env.ctx, connect.NewRequest(request))
	requireConnectCode(t, err, connect.CodeUnauthenticated)
	_, err = service.UpdateBotOutboundWebhook(ctx, connect.NewRequest(request))
	requireConnectCode(t, err, connect.CodeInvalidArgument)

	allowBotCreation(t, env.ctx, env.core, env.viewer.Id)
	bot, err := service.CreateBot(ctx, connect.NewRequest(&apiv1.CreateBotRequest{Login: "patch_bot", DisplayName: "Patch Bot"}))
	require.NoError(t, err)
	created, err := service.CreateBotOutboundWebhook(ctx, connect.NewRequest(&apiv1.CreateBotOutboundWebhookRequest{
		BotUserId: bot.Msg.GetBot().GetUser().GetId(), Name: "Patch", Url: "https://example.com/webhook", Authorization: "test-credential",
	}))
	require.NoError(t, err)
	request.BotUserId = bot.Msg.GetBot().GetUser().GetId()
	request.WebhookId = created.Msg.GetWebhook().GetId()
	_, err = service.UpdateBotOutboundWebhook(ctx, connect.NewRequest(request))
	requireConnectCode(t, err, connect.CodeInvalidArgument)
	request.Enabled = new(bool)
	updated, err := service.UpdateBotOutboundWebhook(ctx, connect.NewRequest(request))
	require.NoError(t, err)
	require.False(t, updated.Msg.GetWebhook().GetEnabled())
	require.Equal(t, "https://example.com/webhook", updated.Msg.GetWebhook().GetUrl())
	require.True(t, updated.Msg.GetWebhook().GetHasAuthorization())
	request.Enabled = nil
	request.Authorization = new(string)
	updated, err = service.UpdateBotOutboundWebhook(ctx, connect.NewRequest(request))
	require.NoError(t, err)
	require.False(t, updated.Msg.GetWebhook().GetHasAuthorization())
	require.False(t, updated.Msg.GetWebhook().GetEnabled())
	require.Equal(t, "https://example.com/webhook", updated.Msg.GetWebhook().GetUrl())
}

// Webhook administration belongs to the API contract, independent of any receiver.
func TestBotServiceOutboundWebhookLifecycle(t *testing.T) {
	env := newConnectAPITestEnv(t)
	service := &botService{api: env.api}
	ctx := withCaller(env.ctx, env.viewer)
	allowBotCreation(t, env.ctx, env.core, env.viewer.Id)
	bot, err := service.CreateBot(ctx, connect.NewRequest(&apiv1.CreateBotRequest{Login: "webhook_bot", DisplayName: "Webhook Bot"}))
	require.NoError(t, err)
	botID := bot.Msg.GetBot().GetUser().GetId()
	created, err := service.CreateBotOutboundWebhook(ctx, connect.NewRequest(&apiv1.CreateBotOutboundWebhookRequest{
		BotUserId: botID, Name: "Active", Url: "https://example.com/active", Enabled: true,
	}))
	require.NoError(t, err)
	paused, err := service.CreateBotOutboundWebhook(ctx, connect.NewRequest(&apiv1.CreateBotOutboundWebhookRequest{
		BotUserId: botID, Name: "Paused", Url: "https://example.com/paused", Enabled: false,
	}))
	require.NoError(t, err)
	activeID := created.Msg.GetWebhook().GetId()
	pausedID := paused.Msg.GetWebhook().GetId()
	require.NotEmpty(t, activeID)
	require.NotEmpty(t, pausedID)
	require.NotEqual(t, activeID, pausedID)
	require.NotEmpty(t, created.Msg.GetSigningSecret())
	require.NotEmpty(t, paused.Msg.GetSigningSecret())
	require.NotEqual(t, created.Msg.GetSigningSecret(), paused.Msg.GetSigningSecret())
	require.False(t, paused.Msg.GetWebhook().GetEnabled())

	listed, err := service.ListBotOutboundWebhooks(ctx, connect.NewRequest(&apiv1.ListBotOutboundWebhooksRequest{BotUserId: botID}))
	require.NoError(t, err)
	ids := make([]string, 0, len(listed.Msg.GetWebhooks()))
	for _, webhook := range listed.Msg.GetWebhooks() {
		ids = append(ids, webhook.GetId())
	}
	require.ElementsMatch(t, []string{activeID, pausedID}, ids)

	for _, enabled := range []bool{false, true} {
		updated, err := service.UpdateBotOutboundWebhook(ctx, connect.NewRequest(&apiv1.UpdateBotOutboundWebhookRequest{
			BotUserId: botID, WebhookId: activeID, Enabled: &enabled,
		}))
		require.NoError(t, err)
		require.Equal(t, enabled, updated.Msg.GetWebhook().GetEnabled())
		encoded, err := protojson.Marshal(updated.Msg)
		require.NoError(t, err)
		require.NotContains(t, string(encoded), "signingSecret")
		fetched, err := service.GetBotOutboundWebhook(ctx, connect.NewRequest(&apiv1.GetBotOutboundWebhookRequest{BotUserId: botID, WebhookId: activeID}))
		require.NoError(t, err)
		require.Equal(t, enabled, fetched.Msg.GetWebhook().GetEnabled())
	}

	_, err = service.RevokeBotOutboundWebhook(ctx, connect.NewRequest(&apiv1.RevokeBotOutboundWebhookRequest{BotUserId: botID, WebhookId: pausedID}))
	require.NoError(t, err)
	listed, err = service.ListBotOutboundWebhooks(ctx, connect.NewRequest(&apiv1.ListBotOutboundWebhooksRequest{BotUserId: botID}))
	require.NoError(t, err)
	require.Len(t, listed.Msg.GetWebhooks(), 1)
	require.Equal(t, activeID, listed.Msg.GetWebhooks()[0].GetId())
	_, err = service.GetBotOutboundWebhook(ctx, connect.NewRequest(&apiv1.GetBotOutboundWebhookRequest{BotUserId: botID, WebhookId: pausedID}))
	requireConnectCode(t, err, connect.CodeNotFound)
}

func TestApiKeyReadsReleasedBotMetadata(t *testing.T) {
	// v0.6 Bot.api_keys (7) with BotApiKey fields 1 through 5.
	wire := []byte{0x3a, 16, 0x0a, 1, 'K', 0x12, 1, 'N', 0x1a, 2, 8, 1, 0x20, 2, 0x2a, 2, 8, 3}
	var bot apiv1.Bot
	require.NoError(t, proto.Unmarshal(wire, &bot))
	require.Len(t, bot.ApiKeys, 1)
	key := bot.ApiKeys[0]
	require.Equal(t, "K", key.Id)
	require.Equal(t, "N", key.Name)
	require.EqualValues(t, 1, key.CreatedAt.Seconds)
	require.Equal(t, apiv1.CredentialLastUsedState_CREDENTIAL_LAST_USED_STATE_RECORDED, key.LastUsedState)
	require.EqualValues(t, 3, key.LastUsedAt.Seconds)
	require.Nil(t, key.ExpiresAt)
	require.Empty(t, key.ProtectedRoleNames)
}
