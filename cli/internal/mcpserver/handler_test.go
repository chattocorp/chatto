package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/oauth2"

	"github.com/chattocorp/chatto/cli/internal/authctx"
	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/core"
	configv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/config/v1"
	"github.com/chattocorp/chatto/cli/internal/testutil"
)

type staticOAuthHandler struct{ token string }

type canonicalHostTransport struct {
	base http.RoundTripper
	host string
}

func (t canonicalHostTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	clone := request.Clone(request.Context())
	clone.Host = t.host
	return t.base.RoundTrip(clone)
}

func (h staticOAuthHandler) TokenSource(context.Context) (oauth2.TokenSource, error) {
	return oauth2.StaticTokenSource(&oauth2.Token{AccessToken: h.token}), nil
}

func (staticOAuthHandler) Authorize(context.Context, *http.Request, *http.Response) error { return nil }

func TestMCPHandlerListsOnlyVisibleRoomsWithScopedToken(t *testing.T) {
	_, nc := testutil.StartSharedNATS(t)
	chattoCore, err := core.NewChattoCore(context.Background(), nc, config.CoreConfig{
		SecretKey: "test-core-secret",
		Assets:    config.AssetsConfig{SigningSecret: "test-signing-secret"},
	})
	if err != nil {
		t.Fatalf("NewChattoCore: %v", err)
	}
	startTestCore(t, chattoCore)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	viewer, err := chattoCore.CreateUser(ctx, core.SystemActorID, "mcp-viewer", "MCP Viewer", "password")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	group, err := chattoCore.RoomLayout().CreateRoomGroup(ctx, core.SystemActorID, "MCP Rooms", "")
	if err != nil {
		t.Fatalf("CreateRoomGroup: %v", err)
	}
	visible, err := chattoCore.CreateRoom(ctx, core.SystemActorID, core.KindChannel, group.GetId(), "visible-to-mcp", "Visible description")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	secondVisible, err := chattoCore.CreateRoom(ctx, core.SystemActorID, core.KindChannel, group.GetId(), "also-visible-to-mcp", "")
	if err != nil {
		t.Fatalf("CreateRoom second visible: %v", err)
	}
	hidden, err := chattoCore.CreateRoom(ctx, core.SystemActorID, core.KindChannel, group.GetId(), "hidden-from-mcp", "")
	if err != nil {
		t.Fatalf("CreateRoom hidden: %v", err)
	}
	if err := chattoCore.DenyRoomPermission(ctx, core.SystemActorID, hidden.GetId(), core.RoleEveryone, core.PermRoomList); err != nil {
		t.Fatalf("DenyRoomPermission: %v", err)
	}
	generation, err := chattoCore.CurrentAuthGeneration(ctx, viewer.GetId())
	if err != nil {
		t.Fatalf("CurrentAuthGeneration: %v", err)
	}
	const resource = "https://alias.example/mcp"
	credentials, err := chattoCore.CreateOAuthBearerSessionForClientGrant(ctx, viewer.GetId(), "https://agent.example/client.json", resource, config.MCPOAuthScopes(), generation)
	if err != nil {
		t.Fatalf("CreateOAuthBearerSessionForClientGrant: %v", err)
	}
	handler, err := NewHandler(chattoCore, config.ChattoConfig{
		Webserver: config.WebserverConfig{
			URL:            "https://chat.example",
			AllowedOrigins: []string{"https://alias.example"},
		},
		MCP: config.MCPConfig{Enabled: true},
	}, "test")
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}
	if err := chattoCore.ConfigModel().SetServerConfig(ctx, core.SystemActorID, &configv1.ServerConfig{ServerName: "Engineering Chat"}); err != nil {
		t.Fatalf("SetServerConfig: %v", err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()
	httpClient := server.Client()
	httpClient.Transport = canonicalHostTransport{base: httpClient.Transport, host: "alias.example"}

	client := mcp.NewClient(&mcp.Implementation{Name: "chatto-test", Version: "test"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint: server.URL + "/mcp", DisableStandaloneSSE: true,
		HTTPClient:   httpClient,
		OAuthHandler: staticOAuthHandler{token: credentials.AccessToken},
	}, nil)
	if err != nil {
		t.Fatalf("Connect MCP client: %v", err)
	}
	defer session.Close()
	initialize := session.InitializeResult()
	if initialize == nil || initialize.ServerInfo == nil || initialize.ServerInfo.Name != "Chatto" || initialize.ServerInfo.Title != "Engineering Chat" {
		t.Fatalf("server info = %#v, want stable Chatto name and Engineering Chat title", initialize)
	}
	if initialize.Instructions != serverInstructions {
		t.Fatalf("instructions = %q, want %q", initialize.Instructions, serverInstructions)
	}
	if !strings.Contains(initialize.Instructions, "server title advertised by this MCP connection") {
		t.Fatalf("instructions = %q, want advertised-title routing guidance", initialize.Instructions)
	}
	tools, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	wantTools := []string{"get_server_info", "get_current_user", "list_rooms", "list_room_messages", "post_message", "join_room", "leave_room", "get_user", "add_reaction", "remove_reaction", "get_message", "update_message", "delete_message", "send_direct_message"}
	if len(tools.Tools) != len(wantTools) {
		t.Fatalf("tools = %#v, want %v", tools.Tools, wantTools)
	}
	for _, name := range wantTools {
		if !mcpToolsContain(tools.Tools, name) {
			t.Fatalf("tools = %#v, missing %q", tools.Tools, name)
		}
	}
	wantDescriptionParts := map[string][]string{
		"get_server_info":    {"one Chatto server connected through this MCP endpoint", "match a server that the user names"},
		"get_current_user":   {"this MCP connection uses", "connected server"},
		"list_rooms":         {"source of truth for room lists and room counts", "totalCount", "nextAfterRoomId"},
		"list_room_messages": {"connected Chatto server", "nextBeforeEventId"},
		"post_message":       {"connected Chatto server", "idempotency_key", "30 minutes"},
		"join_room":          {"connected Chatto server"},
		"leave_room":         {"connected Chatto server"},
	}
	for name, parts := range wantDescriptionParts {
		tool := mcpToolNamed(tools.Tools, name)
		if tool == nil {
			t.Fatalf("tools = %#v, missing %q", tools.Tools, name)
		}
		for _, part := range parts {
			if !strings.Contains(tool.Description, part) {
				t.Fatalf("%s description = %q, want it to contain %q", name, tool.Description, part)
			}
		}
	}
	serverInfoResult, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "get_server_info"})
	if err != nil {
		t.Fatalf("CallTool get_server_info: %v", err)
	}
	serverInfoRaw, err := json.Marshal(serverInfoResult.StructuredContent)
	if err != nil {
		t.Fatalf("marshal get_server_info structured content: %v", err)
	}
	var serverInfo getServerInfoOutput
	if err := json.Unmarshal(serverInfoRaw, &serverInfo); err != nil {
		t.Fatalf("decode get_server_info output: %v", err)
	}
	if serverInfo.ServerName != "Engineering Chat" || serverInfo.ServerURL != "https://chat.example" || serverInfo.MCPURL != resource || serverInfo.SoftwareVersion != "test" {
		t.Fatalf("get_server_info = %#v", serverInfo)
	}

	canonicalRequest := newRawMCPRequest(credentials.AccessToken, "tools/list", "", `{
		"jsonrpc":"2.0",
		"id":99,
		"method":"tools/list",
		"params":{"_meta":{
			"io.modelcontextprotocol/protocolVersion":"2026-07-28",
			"io.modelcontextprotocol/clientInfo":{"name":"resource-isolation-test","version":"1.0"},
			"io.modelcontextprotocol/clientCapabilities":{}
		}}
	}`)
	canonicalResponse := httptest.NewRecorder()
	handler.ServeHTTP(canonicalResponse, canonicalRequest)
	if canonicalResponse.Code != http.StatusUnauthorized {
		t.Fatalf("alias token on canonical resource status = %d, want %d", canonicalResponse.Code, http.StatusUnauthorized)
	}
	currentUserResult, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "get_current_user"})
	if err != nil {
		t.Fatalf("CallTool get_current_user: %v", err)
	}
	var currentUser getCurrentUserOutput
	decodeStructuredContent(t, currentUserResult.StructuredContent, &currentUser)
	if currentUser.ID != viewer.GetId() || currentUser.DisplayName != viewer.GetDisplayName() || currentUser.AccountType != "human" {
		t.Fatalf("get_current_user = %#v", currentUser)
	}
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "list_rooms", Arguments: map[string]any{"limit": 1}})
	if err != nil {
		t.Fatalf("CallTool list_rooms: %v", err)
	}
	raw, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatalf("marshal structured content: %v", err)
	}
	var output listRoomsOutput
	if err := json.Unmarshal(raw, &output); err != nil {
		t.Fatalf("decode list_rooms output: %v", err)
	}
	if output.ServerName != "Engineering Chat" {
		t.Fatalf("server name = %q, want Engineering Chat", output.ServerName)
	}
	if output.TotalCount != 2 {
		t.Fatalf("total count = %d, want 2 visible rooms", output.TotalCount)
	}
	if len(output.Rooms) != 1 || output.NextAfterRoomID == "" {
		t.Fatalf("first room page = %#v, want one room and a continuation", output)
	}
	secondPageResult, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "list_rooms", Arguments: map[string]any{
		"limit": 1, "after_room_id": output.NextAfterRoomID,
	}})
	if err != nil {
		t.Fatalf("CallTool list_rooms second page: %v", err)
	}
	var secondPage listRoomsOutput
	decodeStructuredContent(t, secondPageResult.StructuredContent, &secondPage)
	if secondPage.TotalCount != 2 || len(secondPage.Rooms) != 1 || secondPage.NextAfterRoomID != "" {
		t.Fatalf("second room page = %#v, want final page with total count 2", secondPage)
	}
	allRooms := append(slices.Clone(output.Rooms), secondPage.Rooms...)
	for _, visibleRoomID := range []string{visible.GetId(), secondVisible.GetId()} {
		if !roomResultsContain(allRooms, visibleRoomID) {
			t.Fatalf("visible room %q missing from %#v", visibleRoomID, allRooms)
		}
	}
	if roomResultsContain(allRooms, hidden.GetId()) {
		t.Fatalf("hidden room %q present in %#v", hidden.GetId(), allRooms)
	}

	joinResult, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "join_room", Arguments: map[string]any{"room_id": visible.GetId()}})
	if err != nil || joinResult.IsError {
		t.Fatalf("CallTool join_room: result=%#v err=%v", joinResult, err)
	}
	var joined joinRoomOutput
	decodeStructuredContent(t, joinResult.StructuredContent, &joined)
	if joined.Room.ID != visible.GetId() || !joined.Room.IsMember {
		t.Fatalf("join_room = %#v", joined)
	}

	postResult, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "post_message", Arguments: map[string]any{
		"room_id": visible.GetId(), "body": "Hello from MCP", "idempotency_key": "cdd8d7d2-a6ab-4bb3-a30a-edcc15266d41",
	}})
	if err != nil || postResult.IsError {
		t.Fatalf("CallTool post_message: result=%#v err=%v", postResult, err)
	}
	var posted postMessageOutput
	decodeStructuredContent(t, postResult.StructuredContent, &posted)
	if posted.Message.RoomID != visible.GetId() || posted.Message.AuthorID != viewer.GetId() || posted.Message.Body != "Hello from MCP" || posted.Message.ID == "" {
		t.Fatalf("post_message = %#v", posted)
	}

	profileResult, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "get_user", Arguments: map[string]any{"username": viewer.GetLogin()}})
	if err != nil || profileResult.IsError {
		t.Fatalf("profile: %v %#v", err, profileResult)
	}
	var profile getUserOutput
	decodeStructuredContent(t, profileResult.StructuredContent, &profile)
	if profile.ID != viewer.GetId() || profile.Username != viewer.GetLogin() {
		t.Fatal("wrong public profile")
	}
	replyResult, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "post_message", Arguments: map[string]any{"room_id": visible.GetId(), "body": "Thread reply", "thread_root_message_id": posted.Message.ID, "in_reply_to_message_id": posted.Message.ID}})
	if err != nil || replyResult.IsError {
		t.Fatalf("thread reply: %v %#v", err, replyResult)
	}
	var reply postMessageOutput
	decodeStructuredContent(t, replyResult.StructuredContent, &reply)
	if reply.Message.ThreadRootMessageID != posted.Message.ID || reply.Message.InReplyToMessageID != posted.Message.ID {
		t.Fatal("lost thread/reply relationship")
	}
	threadResult, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "list_room_messages", Arguments: map[string]any{"room_id": visible.GetId(), "thread_root_message_id": posted.Message.ID, "limit": 1}})
	if err != nil || threadResult.IsError {
		t.Fatalf("thread read: %v %#v", err, threadResult)
	}
	var thread listRoomMessagesOutput
	decodeStructuredContent(t, threadResult.StructuredContent, &thread)
	if len(thread.Messages) != 2 || thread.Messages[0].ID != posted.Message.ID || thread.Messages[1].ID != reply.Message.ID {
		t.Fatalf("thread root and reply missing: %#v", thread)
	}

	secondReplyResult, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "post_message", Arguments: map[string]any{"room_id": visible.Id, "body": "Second thread reply", "thread_root_message_id": posted.Message.ID}})
	if err != nil || secondReplyResult.IsError {
		t.Fatal("second reply failed", err)
	}
	var secondReply postMessageOutput
	decodeStructuredContent(t, secondReplyResult.StructuredContent, &secondReply)
	firstPage, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "list_room_messages", Arguments: map[string]any{"room_id": visible.Id, "thread_root_message_id": posted.Message.ID, "limit": 1}})
	if err != nil || firstPage.IsError {
		t.Fatal("first thread page failed", err)
	}
	decodeStructuredContent(t, firstPage.StructuredContent, &thread)
	if thread.NextBeforeEventID != secondReply.Message.ID || len(thread.Messages) != 2 {
		t.Fatal("thread cursor/root incorrect")
	}
	older, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "list_room_messages", Arguments: map[string]any{"room_id": visible.Id, "thread_root_message_id": posted.Message.ID, "before_event_id": thread.NextBeforeEventID, "limit": 1}})
	if err != nil || older.IsError {
		t.Fatal("older thread page failed", err)
	}
	var olderPage listRoomMessagesOutput
	decodeStructuredContent(t, older.StructuredContent, &olderPage)
	if len(olderPage.Messages) != 1 || olderPage.Messages[0].ID != reply.Message.ID || olderPage.NextBeforeEventID != "" {
		t.Fatalf("bad older page: %#v", olderPage)
	}
	badCursor, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "list_room_messages", Arguments: map[string]any{"room_id": visible.Id, "thread_root_message_id": posted.Message.ID, "before_event_id": posted.Message.ID}})
	if err != nil || !badCursor.IsError {
		t.Fatal("thread accepted non-reply cursor", err)
	}
	changedThread, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "post_message", Arguments: map[string]any{"room_id": visible.Id, "body": "Hello from MCP", "thread_root_message_id": posted.Message.ID, "idempotency_key": "cdd8d7d2-a6ab-4bb3-a30a-edcc15266d41"}})
	if err != nil || !changedThread.IsError {
		t.Fatal("key replay accepted changed thread", err)
	}
	for _, test := range []struct {
		name    string
		changed bool
	}{{"add_reaction", true}, {"add_reaction", false}, {"remove_reaction", true}, {"remove_reaction", false}} {
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: test.name, Arguments: map[string]any{"room_id": visible.GetId(), "message_id": reply.Message.ID, "emoji": "thumbsup"}})
		if err != nil || result.IsError {
			t.Fatalf("reaction: %v %#v", err, result)
		}
		var reaction reactionOutput
		decodeStructuredContent(t, result.StructuredContent, &reaction)
		if reaction.Changed != test.changed {
			t.Fatalf("%s changed=%v", test.name, reaction.Changed)
		}
	}
	replayResult, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "post_message", Arguments: map[string]any{
		"room_id": visible.GetId(), "body": "Hello from MCP", "idempotency_key": "cdd8d7d2-a6ab-4bb3-a30a-edcc15266d41",
	}})
	if err != nil || replayResult.IsError {
		t.Fatalf("replay post_message: result=%#v err=%v", replayResult, err)
	}
	var replayed postMessageOutput
	decodeStructuredContent(t, replayResult.StructuredContent, &replayed)
	if replayed.Message.ID != posted.Message.ID {
		t.Fatalf("replay identity = %q, want %q", replayed.Message.ID, posted.Message.ID)
	}
	mismatchResult, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "post_message", Arguments: map[string]any{
		"room_id": visible.GetId(), "body": "Changed request", "idempotency_key": "cdd8d7d2-a6ab-4bb3-a30a-edcc15266d41",
	}})
	if err != nil {
		t.Fatal(err)
	}
	failure := assertToolFailure(t, mismatchResult, tools, "post_message")
	if failure.Code != "idempotency_conflict" || failure.Outcome != "not_applied" || failure.Retry != "never" {
		t.Fatalf("mismatched send = %#v", failure)
	}
	if err := chattoCore.DenyUserRoomPermission(ctx, core.SystemActorID, visible.GetId(), viewer.GetId(), core.PermMessageRead); err != nil {
		t.Fatal(err)
	}
	deniedReplay, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "post_message", Arguments: map[string]any{
		"room_id": visible.GetId(), "body": "Hello from MCP", "idempotency_key": "cdd8d7d2-a6ab-4bb3-a30a-edcc15266d41",
	}})
	if err != nil {
		t.Fatal(err)
	}
	deniedFailure := assertToolFailure(t, deniedReplay, tools, "post_message")
	if deniedFailure.Outcome != "applied" || deniedFailure.Retry != "never" || deniedFailure.RetrySameRequest {
		t.Fatalf("committed send under revoked read access = %#v", deniedFailure)
	}
	if err := chattoCore.GrantUserRoomPermission(ctx, core.SystemActorID, visible.GetId(), viewer.GetId(), core.PermMessageRead); err != nil {
		t.Fatal(err)
	}

	messagesResult, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "list_room_messages", Arguments: map[string]any{
		"room_id": visible.GetId(), "limit": 10,
	}})
	if err != nil || messagesResult.IsError {
		t.Fatalf("CallTool list_room_messages: result=%#v err=%v", messagesResult, err)
	}
	var messages listRoomMessagesOutput
	decodeStructuredContent(t, messagesResult.StructuredContent, &messages)
	if len(messages.Messages) != 1 || messages.Messages[0].ID != posted.Message.ID || messages.Messages[0].Body != "Hello from MCP" {
		t.Fatalf("list_room_messages = %#v", messages)
	}

	leaveResult, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "leave_room", Arguments: map[string]any{"room_id": visible.GetId()}})
	if err != nil || leaveResult.IsError {
		t.Fatalf("CallTool leave_room: result=%#v err=%v", leaveResult, err)
	}
	var left leaveRoomOutput
	decodeStructuredContent(t, leaveResult.StructuredContent, &left)
	if left.RoomID != visible.GetId() || !left.Left {
		t.Fatalf("leave_room = %#v", left)
	}
	deniedReaction, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "add_reaction", Arguments: map[string]any{"room_id": visible.Id, "message_id": reply.Message.ID, "emoji": "heart"}})
	if err != nil || !deniedReaction.IsError {
		t.Fatal("reaction bypassed membership", err)
	}
	deniedThread, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "list_room_messages", Arguments: map[string]any{"room_id": visible.Id, "thread_root_message_id": posted.Message.ID}})
	if err != nil || !deniedThread.IsError {
		t.Fatal("thread read bypassed membership", err)
	}

}

func TestMCPHandlerServesProtocol20260728OverRawHTTP(t *testing.T) {
	_, nc := testutil.StartSharedNATS(t)
	chattoCore, err := core.NewChattoCore(context.Background(), nc, config.CoreConfig{
		SecretKey: "test-core-secret",
		Assets:    config.AssetsConfig{SigningSecret: "test-signing-secret"},
	})
	if err != nil {
		t.Fatalf("NewChattoCore: %v", err)
	}
	startTestCore(t, chattoCore)
	ctx := context.Background()
	owner, err := chattoCore.CreateUser(ctx, core.SystemActorID, "raw-mcp-owner", "Raw MCP Owner", "password")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	allowBotCreation(t, ctx, chattoCore, owner.GetId())
	bot, err := chattoCore.CreateBot(ctx, owner.GetId(), "raw_mcp_bot", "Raw MCP Bot")
	if err != nil {
		t.Fatalf("CreateBot: %v", err)
	}
	if err := chattoCore.SetUserPermissionState(ctx, owner.GetId(), bot.User.GetId(), core.PermissionTargetScope{Kind: core.MatrixScopeServer}, core.PermRoomList, core.PermissionStateAllow); err != nil {
		t.Fatalf("grant bot room.list: %v", err)
	}
	group, err := chattoCore.RoomLayout().CreateRoomGroup(ctx, core.SystemActorID, "Raw MCP Rooms", "")
	if err != nil {
		t.Fatalf("CreateRoomGroup: %v", err)
	}
	room, err := chattoCore.CreateRoom(ctx, core.SystemActorID, core.KindChannel, group.GetId(), "raw-mcp-visible", "")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}

	handler, err := NewHandler(chattoCore, config.ChattoConfig{
		Webserver: config.WebserverConfig{
			URL:            "https://chat.example",
			AllowedOrigins: []string{"https://alias.example"},
		},
		MCP: config.MCPConfig{Enabled: true},
	}, "test")
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}

	unauthenticated := newRawMCPRequest("", "server/discover", "", `{
		"jsonrpc":"2.0",
		"id":1,
		"method":"server/discover",
		"params":{"_meta":{
			"io.modelcontextprotocol/protocolVersion":"2026-07-28",
			"io.modelcontextprotocol/clientInfo":{"name":"raw-http-test","version":"1.0"},
			"io.modelcontextprotocol/clientCapabilities":{}
		}}
	}`)
	unauthenticatedResponse := httptest.NewRecorder()
	handler.ServeHTTP(unauthenticatedResponse, unauthenticated)
	if unauthenticatedResponse.Code != http.StatusUnauthorized || unauthenticatedResponse.Header().Get("WWW-Authenticate") == "" {
		t.Fatalf("unauthenticated status/challenge = %d/%q, want 401 with WWW-Authenticate", unauthenticatedResponse.Code, unauthenticatedResponse.Header().Get("WWW-Authenticate"))
	}

	legacyShape := newRawMCPRequest(bot.APIKey, "tools/list", "", `{
		"jsonrpc":"2.0",
		"id":2,
		"method":"tools/list",
		"params":{}
	}`)
	legacyShapeResponse := httptest.NewRecorder()
	handler.ServeHTTP(legacyShapeResponse, legacyShape)
	if legacyShapeResponse.Code != http.StatusBadRequest {
		t.Fatalf("2026 request without per-request metadata status = %d, want 400: %s", legacyShapeResponse.Code, legacyShapeResponse.Body.String())
	}

	discover := performRawMCPRequest(t, handler, bot.APIKey, "server/discover", "", `{
		"jsonrpc":"2.0",
		"id":1,
		"method":"server/discover",
		"params":{"_meta":{
			"io.modelcontextprotocol/protocolVersion":"2026-07-28",
			"io.modelcontextprotocol/clientInfo":{"name":"raw-http-test","version":"1.0"},
			"io.modelcontextprotocol/clientCapabilities":{}
		}}
	}`)
	var discovery struct {
		Result struct {
			SupportedVersions []string                   `json:"supportedVersions"`
			Capabilities      map[string]json.RawMessage `json:"capabilities"`
		} `json:"result"`
	}
	decodeMCPResponse(t, discover, &discovery)
	if !slices.Contains(discovery.Result.SupportedVersions, "2026-07-28") {
		t.Fatalf("supportedVersions = %v, want 2026-07-28", discovery.Result.SupportedVersions)
	}
	for _, capability := range []string{"prompts", "resources", "logging"} {
		if _, ok := discovery.Result.Capabilities[capability]; ok {
			t.Fatalf("unexpected capability %q", capability)
		}
	}
	if tools := string(discovery.Result.Capabilities["tools"]); tools != "{}" {
		t.Fatalf("tools capability = %s, want no catalog subscription", tools)
	}
	for _, method := range []string{"prompts/list", "prompts/get", "resources/list", "resources/read", "resources/templates/list", "completion/complete"} {
		t.Run(method, func(t *testing.T) {
			params := map[string]any{"_meta": map[string]any{
				"io.modelcontextprotocol/protocolVersion":    "2026-07-28",
				"io.modelcontextprotocol/clientCapabilities": map[string]any{},
			}}
			name := ""
			if method == "prompts/get" {
				name = "unused"
				params["name"] = name
			}
			if method == "resources/read" {
				name = "test:///unused"
				params["uri"] = name
			}
			body, err := json.Marshal(map[string]any{
				"jsonrpc": "2.0", "id": 17, "method": method,
				"params": params,
			})
			if err != nil {
				t.Fatalf("encode unsupported method: %v", err)
			}
			request := newRawMCPRequest(bot.APIKey, method, name, string(body))
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			var result struct {
				ID    int `json:"id"`
				Error struct {
					Code int `json:"code"`
				} `json:"error"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
				t.Fatalf("decode unsupported method: %v", err)
			}
			if response.Code != http.StatusNotFound || result.ID != 17 || result.Error.Code != -32601 {
				t.Fatalf("unsupported method status/id/code = %d/%d/%d, want 404/17/-32601", response.Code, result.ID, result.Error.Code)
			}
		})
	}

	list := performRawMCPRequest(t, handler, bot.APIKey, "tools/list", "", `{
		"jsonrpc":"2.0",
		"id":2,
		"method":"tools/list",
		"params":{"_meta":{
			"io.modelcontextprotocol/protocolVersion":"2026-07-28",
			"io.modelcontextprotocol/clientInfo":{"name":"raw-http-test","version":"1.0"},
			"io.modelcontextprotocol/clientCapabilities":{}
		}}
	}`)
	var tools struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
	}
	decodeMCPResponse(t, list, &tools)
	wantTools := []string{"get_server_info", "get_current_user", "list_rooms", "list_room_messages", "post_message", "join_room", "leave_room", "get_user", "add_reaction", "remove_reaction", "get_message", "update_message", "delete_message", "send_direct_message"}
	if len(tools.Result.Tools) != len(wantTools) {
		t.Fatalf("tools = %#v, want %v", tools.Result.Tools, wantTools)
	}
	for _, name := range wantTools {
		if !rawMCPToolsContain(tools.Result.Tools, name) {
			t.Fatalf("tools = %#v, missing %q", tools.Result.Tools, name)
		}
	}

	aliasList := newRawMCPRequest(bot.APIKey, "tools/list", "", `{
		"jsonrpc":"2.0",
		"id":20,
		"method":"tools/list",
		"params":{"_meta":{
			"io.modelcontextprotocol/protocolVersion":"2026-07-28",
			"io.modelcontextprotocol/clientInfo":{"name":"alias-bot-test","version":"1.0"},
			"io.modelcontextprotocol/clientCapabilities":{}
		}}
	}`)
	aliasList.Host = "alias.example"
	aliasListResponse := httptest.NewRecorder()
	handler.ServeHTTP(aliasListResponse, aliasList)
	if aliasListResponse.Code != http.StatusOK {
		t.Fatalf("bot API key on alias status = %d, want %d: %s", aliasListResponse.Code, http.StatusOK, aliasListResponse.Body.String())
	}

	call := performRawMCPRequest(t, handler, bot.APIKey, "tools/call", "list_rooms", `{
		"jsonrpc":"2.0",
		"id":3,
		"method":"tools/call",
		"params":{
			"_meta":{
				"io.modelcontextprotocol/protocolVersion":"2026-07-28",
				"io.modelcontextprotocol/clientInfo":{"name":"raw-http-test","version":"1.0"},
				"io.modelcontextprotocol/clientCapabilities":{}
			},
			"name":"list_rooms",
			"arguments":{"limit":10}
		}
	}`)
	var result struct {
		Result struct {
			StructuredContent json.RawMessage `json:"structuredContent"`
		} `json:"result"`
	}
	decodeMCPResponse(t, call, &result)
	var output listRoomsOutput
	if err := json.Unmarshal(result.Result.StructuredContent, &output); err != nil {
		t.Fatalf("decode list_rooms structured content: %v", err)
	}
	if !roomResultsContain(output.Rooms, room.GetId()) {
		t.Fatalf("visible room %q missing from %#v", room.GetId(), output.Rooms)
	}

	denied := performRawMCPRequest(t, handler, bot.APIKey, "tools/call", "join_room", `{
		"jsonrpc":"2.0",
		"id":4,
		"method":"tools/call",
		"params":{
			"_meta":{
				"io.modelcontextprotocol/protocolVersion":"2026-07-28",
				"io.modelcontextprotocol/clientInfo":{"name":"raw-http-test","version":"1.0"},
				"io.modelcontextprotocol/clientCapabilities":{}
			},
			"name":"join_room",
			"arguments":{"room_id":"`+room.GetId()+`"}
		}
	}`)
	var deniedResult struct {
		Result struct {
			IsError bool `json:"isError"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	decodeMCPResponse(t, denied, &deniedResult)
	if !deniedResult.Result.IsError || len(deniedResult.Result.Content) == 0 ||
		!strings.Contains(deniedResult.Result.Content[0].Text, "permission_denied") ||
		!strings.Contains(deniedResult.Result.Content[0].Text, string(core.PermRoomJoin)) {
		t.Fatalf("join_room denial = %#v, want visible missing RBAC permission", deniedResult.Result)
	}
}

func TestMCPHandlerServesConfiguredAliasAndRejectsWrongHostAndCrossOriginBrowserPOST(t *testing.T) {
	_, nc := testutil.StartSharedNATS(t)
	chattoCore, err := core.NewChattoCore(context.Background(), nc, config.CoreConfig{
		SecretKey: "test-core-secret", Assets: config.AssetsConfig{SigningSecret: "test-signing-secret"},
	})
	if err != nil {
		t.Fatalf("NewChattoCore: %v", err)
	}
	handler, err := NewHandler(chattoCore, config.ChattoConfig{
		Webserver: config.WebserverConfig{
			URL:            "https://chat.example",
			AllowedOrigins: []string{"https://alias.example", "*"},
		},
		MCP: config.MCPConfig{Enabled: true},
	}, "test")
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}

	wrongHost := httptest.NewRequest(http.MethodGet, "https://wrong.example/.well-known/oauth-protected-resource/mcp", nil)
	wrongHostResponse := httptest.NewRecorder()
	handler.ServeHTTP(wrongHostResponse, wrongHost)
	if wrongHostResponse.Code != http.StatusMisdirectedRequest {
		t.Fatalf("wrong Host status = %d, want %d", wrongHostResponse.Code, http.StatusMisdirectedRequest)
	}

	aliasMetadata := httptest.NewRequest(http.MethodGet, "https://alias.example/.well-known/oauth-protected-resource/mcp", nil)
	aliasMetadataResponse := httptest.NewRecorder()
	handler.ServeHTTP(aliasMetadataResponse, aliasMetadata)
	if aliasMetadataResponse.Code != http.StatusOK {
		t.Fatalf("alias metadata status = %d, want %d: %s", aliasMetadataResponse.Code, http.StatusOK, aliasMetadataResponse.Body.String())
	}
	var metadata struct {
		Resource             string   `json:"resource"`
		AuthorizationServers []string `json:"authorization_servers"`
	}
	if err := json.Unmarshal(aliasMetadataResponse.Body.Bytes(), &metadata); err != nil {
		t.Fatalf("decode alias metadata: %v", err)
	}
	if metadata.Resource != "https://alias.example/mcp" || !slices.Equal(metadata.AuthorizationServers, []string{"https://chat.example"}) {
		t.Fatalf("alias metadata = %#v", metadata)
	}

	aliasMCP := httptest.NewRequest(http.MethodPost, "https://alias.example/mcp", nil)
	aliasMCPResponse := httptest.NewRecorder()
	handler.ServeHTTP(aliasMCPResponse, aliasMCP)
	if aliasMCPResponse.Code != http.StatusUnauthorized || !strings.Contains(aliasMCPResponse.Header().Get("WWW-Authenticate"), "https://alias.example/.well-known/oauth-protected-resource/mcp") {
		t.Fatalf("alias MCP status/challenge = %d/%q, want alias-specific 401 challenge", aliasMCPResponse.Code, aliasMCPResponse.Header().Get("WWW-Authenticate"))
	}

	crossOrigin := httptest.NewRequest(http.MethodPost, "https://chat.example/mcp", nil)
	crossOrigin.Header.Set("Origin", "https://evil.example")
	crossOriginResponse := httptest.NewRecorder()
	handler.ServeHTTP(crossOriginResponse, crossOrigin)
	if crossOriginResponse.Code != http.StatusForbidden {
		t.Fatalf("cross-origin status = %d, want %d", crossOriginResponse.Code, http.StatusForbidden)
	}
}

func TestMCPHandlerRejectsHumanBearerWithoutValidMCPGrant(t *testing.T) {
	_, nc := testutil.StartSharedNATS(t)
	chattoCore, err := core.NewChattoCore(context.Background(), nc, config.CoreConfig{
		SecretKey: "test-core-secret", Assets: config.AssetsConfig{SigningSecret: "test-signing-secret"},
	})
	if err != nil {
		t.Fatalf("NewChattoCore: %v", err)
	}
	startTestCore(t, chattoCore)
	ctx := context.Background()
	viewer, err := chattoCore.CreateUser(ctx, core.SystemActorID, "unscoped-viewer", "Unscoped Viewer", "password")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	credentials, err := chattoCore.CreateBearerSessionWithSource(ctx, viewer.GetId(), "test")
	if err != nil {
		t.Fatalf("CreateBearerSessionWithSource: %v", err)
	}
	verifier := tokenVerifier(chattoCore, "https://chat.example/mcp")
	if _, err := verifier(ctx, credentials.AccessToken, nil); err == nil {
		t.Fatal("unscoped first-party bearer was accepted")
	}
	generation, err := chattoCore.CurrentAuthGeneration(ctx, viewer.GetId())
	if err != nil {
		t.Fatalf("CurrentAuthGeneration: %v", err)
	}
	session := authctx.WithCredential(ctx, authctx.RuntimeCredential{Kind: authctx.RuntimeCredentialKindBearerToken, UserID: viewer.Id, Handle: credentials.AccessToken, AuthGeneration: generation})
	_, secret, err := chattoCore.CreatePersonalKey(session, viewer.Id, "automation", time.Time{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := verifier(ctx, secret, nil); err == nil {
		t.Fatal("personal key was accepted as an MCP grant")
	}
	for _, scopes := range [][]string{nil, {"unknown"}, {config.MCPRoomsReadScope, "unknown"}} {
		grant, err := chattoCore.CreateOAuthBearerSessionForClientGrant(ctx, viewer.GetId(), "https://agent.example/client.json", "https://chat.example/mcp", scopes, generation)
		if err != nil {
			t.Fatalf("CreateOAuthBearerSessionForClientGrant: %v", err)
		}
		if _, err := verifier(ctx, grant.AccessToken, nil); err == nil {
			t.Fatalf("resource-bound bearer with invalid scopes %v was accepted", scopes)
		}
	}
}

func TestMCPTokenVerifierAcceptsCurrentBotAPIKey(t *testing.T) {
	_, nc := testutil.StartSharedNATS(t)
	chattoCore, err := core.NewChattoCore(context.Background(), nc, config.CoreConfig{
		SecretKey: "test-core-secret", Assets: config.AssetsConfig{SigningSecret: "test-signing-secret"},
	})
	if err != nil {
		t.Fatalf("NewChattoCore: %v", err)
	}
	startTestCore(t, chattoCore)
	ctx := context.Background()
	owner, err := chattoCore.CreateUser(ctx, core.SystemActorID, "mcp-bot-owner", "MCP Bot Owner", "password")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	allowBotCreation(t, ctx, chattoCore, owner.GetId())
	bot, err := chattoCore.CreateBot(ctx, owner.GetId(), "mcp_bot", "MCP Bot")
	if err != nil {
		t.Fatalf("CreateBot: %v", err)
	}
	token, err := tokenVerifier(chattoCore, "https://chat.example/mcp")(ctx, bot.APIKey, nil)
	if err != nil {
		t.Fatalf("verify bot API key: %v", err)
	}
	if token.UserID != bot.User.GetId() || !slices.Equal(token.Scopes, config.MCPOAuthScopes()) {
		t.Fatalf("bot token info = %#v", token)
	}
}

// MCP tools must use the caller's credential. An internal context would give
// an owner the owner override without privileged mode.
func TestMCPHandlerAppliesOwnerPrivilegedModeGate(t *testing.T) {
	_, nc := testutil.StartSharedNATS(t)
	chattoCore, err := core.NewChattoCore(context.Background(), nc, config.CoreConfig{
		SecretKey: "test-core-secret",
		Assets:    config.AssetsConfig{SigningSecret: "test-signing-secret"},
	})
	if err != nil {
		t.Fatalf("NewChattoCore: %v", err)
	}
	startTestCore(t, chattoCore)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	owner, err := chattoCore.CreateUser(ctx, core.SystemActorID, "mcp-owner", "MCP Owner", "password")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if err := chattoCore.AssignOwnerRole(ctx, owner.GetId()); err != nil {
		t.Fatalf("AssignOwnerRole: %v", err)
	}
	group, err := chattoCore.RoomLayout().CreateRoomGroup(ctx, core.SystemActorID, "MCP Owner Rooms", "")
	if err != nil {
		t.Fatalf("CreateRoomGroup: %v", err)
	}
	open, err := chattoCore.CreateRoom(ctx, core.SystemActorID, core.KindChannel, group.GetId(), "owner-open", "")
	if err != nil {
		t.Fatalf("CreateRoom open: %v", err)
	}
	restricted, err := chattoCore.CreateRoom(ctx, core.SystemActorID, core.KindChannel, group.GetId(), "owner-restricted", "")
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	if err := chattoCore.DenyRoomPermission(ctx, core.SystemActorID, restricted.GetId(), core.RoleEveryone, core.PermRoomList); err != nil {
		t.Fatalf("DenyRoomPermission: %v", err)
	}
	generation, err := chattoCore.CurrentAuthGeneration(ctx, owner.GetId())
	if err != nil {
		t.Fatalf("CurrentAuthGeneration: %v", err)
	}
	const resource = "https://chat.example/mcp"
	credentials, err := chattoCore.CreateOAuthBearerSessionForClientGrant(ctx, owner.GetId(), "https://agent.example/client.json", resource, config.MCPOAuthScopes(), generation)
	if err != nil {
		t.Fatalf("CreateOAuthBearerSessionForClientGrant: %v", err)
	}
	handler, err := NewHandler(chattoCore, config.ChattoConfig{
		Webserver: config.WebserverConfig{URL: "https://chat.example"},
		MCP:       config.MCPConfig{Enabled: true},
	}, "test")
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()
	httpClient := server.Client()
	httpClient.Transport = canonicalHostTransport{base: httpClient.Transport, host: "chat.example"}
	session, err := mcp.NewClient(&mcp.Implementation{Name: "chatto-test", Version: "test"}, nil).Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint: server.URL + "/mcp", DisableStandaloneSSE: true,
		HTTPClient:   httpClient,
		OAuthHandler: staticOAuthHandler{token: credentials.AccessToken},
	}, nil)
	if err != nil {
		t.Fatalf("Connect MCP client: %v", err)
	}
	defer session.Close()

	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "list_rooms", Arguments: map[string]any{"limit": 100}})
	if err != nil {
		t.Fatalf("CallTool list_rooms: %v", err)
	}
	var output listRoomsOutput
	decodeStructuredContent(t, result.StructuredContent, &output)
	if !roomResultsContain(output.Rooms, open.GetId()) {
		t.Fatalf("list_rooms = %#v, want the open room", output.Rooms)
	}
	if roomResultsContain(output.Rooms, restricted.GetId()) {
		t.Fatal("owner MCP session listed a room that only the owner override allows")
	}
	// Resource-bound MCP tokens cannot activate privileged mode.
	if _, err := chattoCore.SetBearerPrivilegedMode(ctx, credentials.AccessToken, core.ActivateAllPrivilegedRoles); !errors.Is(err, core.ErrAuthTokenNotFound) {
		t.Fatalf("SetBearerPrivilegedMode error = %v, want ErrAuthTokenNotFound", err)
	}
}

func startTestCore(t *testing.T, chattoCore *core.ChattoCore) {
	t.Helper()
	testutil.StartService(t, "ChattoCore", chattoCore.Run, chattoCore.WaitForBoot)
}

func roomResultsContain(rooms []roomResult, roomID string) bool {
	for _, room := range rooms {
		if room.ID == roomID {
			return true
		}
	}
	return false
}

func mcpToolsContain(tools []*mcp.Tool, name string) bool {
	return mcpToolNamed(tools, name) != nil
}

func mcpToolNamed(tools []*mcp.Tool, name string) *mcp.Tool {
	for _, tool := range tools {
		if tool.Name == name {
			return tool
		}
	}
	return nil
}

func decodeStructuredContent(t *testing.T, content any, output any) {
	t.Helper()
	raw, err := json.Marshal(content)
	if err != nil {
		t.Fatalf("marshal structured content: %v", err)
	}
	if err := json.Unmarshal(raw, output); err != nil {
		t.Fatalf("decode structured content: %v", err)
	}
}

func rawMCPToolsContain(tools []struct {
	Name string `json:"name"`
}, name string) bool {
	for _, tool := range tools {
		if tool.Name == name {
			return true
		}
	}
	return false
}

func performRawMCPRequest(t *testing.T, handler http.Handler, token, method, name, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := newRawMCPRequest(token, method, name, body)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	if response.Code != http.StatusOK {
		t.Fatalf("%s status = %d, want 200: %s", method, response.Code, response.Body.String())
	}
	return response
}

func newRawMCPRequest(token, method, name, body string) *http.Request {
	req := httptest.NewRequest(http.MethodPost, "https://chat.example/mcp", bytes.NewBufferString(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("MCP-Protocol-Version", "2026-07-28")
	req.Header.Set("MCP-Method", method)
	if name != "" {
		req.Header.Set("MCP-Name", name)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	return req
}

func decodeMCPResponse(t *testing.T, response *httptest.ResponseRecorder, target any) {
	t.Helper()
	if err := json.Unmarshal(response.Body.Bytes(), target); err != nil {
		t.Fatalf("decode MCP response: %v: %s", err, response.Body.String())
	}
}

// allowBotCreation grants bot.create to one human account. Fresh servers grant
// it only to admin, so tests that create bots as ordinary members call this.
func allowBotCreation(t testing.TB, ctx context.Context, c *core.ChattoCore, userID string) {
	t.Helper()
	if err := c.GrantUserPermission(ctx, core.SystemActorID, userID, core.PermBotCreate); err != nil {
		t.Fatalf("grant bot.create: %v", err)
	}
}
