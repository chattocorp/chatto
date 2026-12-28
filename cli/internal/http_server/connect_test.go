package http_server

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/chattocorp/chatto/cli/internal/readmodel"

	"connectrpc.com/connect"
	"connectrpc.com/grpcreflect"
	"github.com/chattocorp/chatto/cli/internal/authctx"
	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/connectapi"
	"github.com/chattocorp/chatto/cli/internal/core"
	adminv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/admin/v1"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/admin/v1/adminv1connect"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1/apiv1connect"
	authv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/auth/v1"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/auth/v1/authv1connect"
	discoveryv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/discovery/v1"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/discovery/v1/discoveryv1connect"
	operatorv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/operator/v1"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/operator/v1/operatorv1connect"
	"github.com/gin-gonic/gin"
	"golang.org/x/net/http2"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func setupConnectTestServer(t *testing.T, authConfig config.AuthConfig) (*HTTPServer, *httptest.Server) {
	return setupConnectTestServerWithConfig(t, config.ChattoConfig{Auth: authConfig})
}

func setupConnectTestServerWithConfig(t *testing.T, cfg config.ChattoConfig) (*HTTPServer, *httptest.Server) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	s := setupHTTPServerTestServer(t, cfg.Auth)
	s.config = cfg
	if err := s.setupConnectAPI(); err != nil {
		t.Fatal(err)
	}

	ts := httptest.NewServer(s.router)
	t.Cleanup(ts.Close)

	return s, ts
}

func TestConnectOperatorAPISeparation(t *testing.T) {
	t.Run("operator server serves only operator API", func(t *testing.T) {
		s, _ := setupConnectTestServerWithConfig(t, config.ChattoConfig{})
		ctx := context.Background()
		user, err := s.core.CreateUser(ctx, core.SystemActorID, "operator-connect", "Operator Connect", "password")
		if err != nil {
			t.Fatalf("CreateUser: %v", err)
		}

		operatorTS := newOperatorAPITestServer(t, s)
		operatorClient := operatorv1connect.NewOperatorUserServiceClient(operatorTS.Client(), operatorTS.URL+connectAPIPrefix)
		resp, err := operatorClient.GetUser(ctx, connect.NewRequest(&operatorv1.GetUserRequest{UserId: user.GetId()}))
		if err != nil {
			t.Fatalf("GetUser: %v", err)
		}
		if got := resp.Msg.GetMember().GetUser().GetLogin(); got != "operator-connect" {
			t.Fatalf("GetUser login = %q, want operator-connect", got)
		}
		roomClient := operatorv1connect.NewOperatorRoomServiceClient(operatorTS.Client(), operatorTS.URL+connectAPIPrefix)
		if _, err := roomClient.ListRooms(ctx, connect.NewRequest(&operatorv1.ListRoomsRequest{})); err != nil {
			t.Fatalf("OperatorRoomService on operator server: %v", err)
		}
		created, err := roomClient.CreateRoom(ctx, connect.NewRequest(&operatorv1.CreateRoomRequest{Name: "operator-connect-room"}))
		if err != nil {
			t.Fatalf("OperatorRoomService.CreateRoom on operator server: %v", err)
		}
		added, err := roomClient.AddMember(ctx, connect.NewRequest(&operatorv1.AddMemberRequest{RoomId: created.Msg.GetRoom().GetId(), UserId: user.GetId()}))
		if err != nil {
			t.Fatalf("OperatorRoomService.AddMember on operator server: %v", err)
		}
		if added.Msg.GetRoomId() != created.Msg.GetRoom().GetId() || added.Msg.GetMember().GetUser().GetId() != user.GetId() {
			t.Fatalf("OperatorRoomService.AddMember response = %+v", added.Msg)
		}
		for _, request := range []*operatorv1.AddMemberRequest{
			{UserId: user.GetId()},
			{RoomId: created.Msg.GetRoom().GetId()},
		} {
			if _, err := roomClient.AddMember(ctx, connect.NewRequest(request)); connect.CodeOf(err) != connect.CodeInvalidArgument {
				t.Fatalf("OperatorRoomService.AddMember empty ID error = %v, want invalid argument", err)
			}
		}
		assetClient := operatorv1connect.NewOperatorAssetServiceClient(operatorTS.Client(), operatorTS.URL+connectAPIPrefix)
		for _, request := range []*operatorv1.CreateUploadRequest{
			{AuthorId: user.GetId(), Filename: "empty.txt", Sha256: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"},
			{RoomId: created.Msg.GetRoom().GetId(), Filename: "empty.txt", Sha256: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"},
		} {
			if _, err := assetClient.CreateUpload(ctx, connect.NewRequest(request)); connect.CodeOf(err) != connect.CodeInvalidArgument {
				t.Fatalf("OperatorAssetService.CreateUpload empty ID error = %v, want invalid argument", err)
			}
		}
		assetUpload, err := assetClient.CreateUpload(ctx, connect.NewRequest(&operatorv1.CreateUploadRequest{
			RoomId: created.Msg.GetRoom().GetId(), AuthorId: user.GetId(), Filename: "empty.txt",
			Sha256: "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
		}))
		if err != nil {
			t.Fatalf("OperatorAssetService.CreateUpload: %v", err)
		}
		assetDone, err := assetClient.CompleteUpload(ctx, connect.NewRequest(&operatorv1.CompleteUploadRequest{UploadId: assetUpload.Msg.GetUpload().GetUploadId()}))
		if err != nil || assetDone.Msg.GetAssetId() == "" {
			t.Fatalf("OperatorAssetService.CompleteUpload = %+v, err = %v", assetDone, err)
		}
		messageClient := operatorv1connect.NewOperatorMessageServiceClient(operatorTS.Client(), operatorTS.URL+connectAPIPrefix)
		imported, err := messageClient.ImportMessage(ctx, connect.NewRequest(&operatorv1.ImportMessageRequest{
			RoomId: created.Msg.GetRoom().GetId(), AuthorId: user.GetId(), CreatedAt: timestamppb.New(time.Now()), Body: "historical",
		}))
		if err != nil || imported.Msg.GetMessageId() == "" {
			t.Fatalf("OperatorMessageService.ImportMessage = %+v, err = %v", imported, err)
		}

		adminClient := adminv1connect.NewAdminUserServiceClient(operatorTS.Client(), operatorTS.URL+connectAPIPrefix)
		if _, err := adminClient.ListMembers(ctx, connect.NewRequest(&adminv1.ListMembersRequest{})); connect.CodeOf(err) != connect.CodeUnimplemented {
			t.Fatalf("AdminUserService on operator server err = %v, want unimplemented", err)
		}
	})

	t.Run("public listener does not serve operator API", func(t *testing.T) {
		_, publicTS := setupConnectTestServerWithConfig(t, config.ChattoConfig{})
		operatorClient := operatorv1connect.NewOperatorUserServiceClient(publicTS.Client(), publicTS.URL+connectAPIPrefix)
		if _, err := operatorClient.ListUsers(context.Background(), connect.NewRequest(&operatorv1.ListUsersRequest{})); connect.CodeOf(err) != connect.CodeUnimplemented {
			t.Fatalf("OperatorUserService on public server err = %v, want unimplemented", err)
		}
		if _, err := operatorClient.ListUserExternalIdentities(context.Background(), connect.NewRequest(&operatorv1.ListUserExternalIdentitiesRequest{UserId: "user"})); connect.CodeOf(err) != connect.CodeUnimplemented {
			t.Fatalf("operator identity list on public server err = %v, want unimplemented", err)
		}
		if _, err := operatorClient.LinkUserExternalIdentity(context.Background(), connect.NewRequest(&operatorv1.LinkUserExternalIdentityRequest{UserId: "user", ProviderId: "provider", Subject: "subject"})); connect.CodeOf(err) != connect.CodeUnimplemented {
			t.Fatalf("operator identity link on public server err = %v, want unimplemented", err)
		}
		if _, err := operatorClient.UnlinkUserExternalIdentity(context.Background(), connect.NewRequest(&operatorv1.UnlinkUserExternalIdentityRequest{UserId: "user", SubjectHash: "hash"})); connect.CodeOf(err) != connect.CodeUnimplemented {
			t.Fatalf("operator identity unlink on public server err = %v, want unimplemented", err)
		}
		roomClient := operatorv1connect.NewOperatorRoomServiceClient(publicTS.Client(), publicTS.URL+connectAPIPrefix)
		if _, err := roomClient.ListRooms(context.Background(), connect.NewRequest(&operatorv1.ListRoomsRequest{})); connect.CodeOf(err) != connect.CodeUnimplemented {
			t.Fatalf("OperatorRoomService on public server err = %v, want unimplemented", err)
		}
		if _, err := roomClient.CreateRoom(context.Background(), connect.NewRequest(&operatorv1.CreateRoomRequest{Name: "public-operator-room"})); connect.CodeOf(err) != connect.CodeUnimplemented {
			t.Fatalf("OperatorRoomService.CreateRoom on public server err = %v, want unimplemented", err)
		}
		if _, err := roomClient.AddMember(context.Background(), connect.NewRequest(&operatorv1.AddMemberRequest{RoomId: "room", UserId: "user"})); connect.CodeOf(err) != connect.CodeUnimplemented {
			t.Fatalf("OperatorRoomService.AddMember on public server err = %v, want unimplemented", err)
		}
		assetClient := operatorv1connect.NewOperatorAssetServiceClient(publicTS.Client(), publicTS.URL+connectAPIPrefix)
		if _, err := assetClient.CreateUpload(context.Background(), connect.NewRequest(&operatorv1.CreateUploadRequest{})); connect.CodeOf(err) != connect.CodeUnimplemented {
			t.Fatalf("OperatorAssetService on public server err = %v, want unimplemented", err)
		}
		messageClient := operatorv1connect.NewOperatorMessageServiceClient(publicTS.Client(), publicTS.URL+connectAPIPrefix)
		if _, err := messageClient.ImportMessage(context.Background(), connect.NewRequest(&operatorv1.ImportMessageRequest{})); connect.CodeOf(err) != connect.CodeUnimplemented {
			t.Fatalf("OperatorMessageService on public server err = %v, want unimplemented", err)
		}
	})
}

func newOperatorAPITestServer(t *testing.T, s *HTTPServer) *httptest.Server {
	t.Helper()
	operatorServer := s.newOperatorAPIServer()
	operatorTS := httptest.NewServer(operatorServer.Handler)
	t.Cleanup(operatorTS.Close)
	return operatorTS
}

func TestPrepareOperatorAPISocket(t *testing.T) {
	t.Run("creates socket with fixed mode", func(t *testing.T) {
		socketPath := shortTestSocketPath(t)
		s := &HTTPServer{config: config.ChattoConfig{OperatorAPI: config.OperatorAPIConfig{
			Enabled:    true,
			SocketPath: socketPath,
		}}}
		listener, info, err := s.prepareOperatorAPISocket()
		if err != nil {
			t.Fatalf("prepareOperatorAPISocket(): %v", err)
		}
		t.Cleanup(func() {
			_ = listener.Close()
			s.cleanupOperatorAPISocket(info)
		})
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("socket mode = %04o, want 0600", info.Mode().Perm())
		}
	})

	t.Run("rejects existing socket with different mode", func(t *testing.T) {
		socketPath := shortTestSocketPath(t)
		listener, err := net.Listen("unix", socketPath)
		if err != nil {
			t.Fatalf("listen setup socket: %v", err)
		}
		t.Cleanup(func() {
			_ = listener.Close()
			_ = os.Remove(socketPath)
		})
		if err := os.Chmod(socketPath, 0o666); err != nil {
			t.Fatalf("chmod setup socket: %v", err)
		}
		s := &HTTPServer{config: config.ChattoConfig{OperatorAPI: config.OperatorAPIConfig{
			Enabled:    true,
			SocketPath: socketPath,
		}}}
		if _, _, err := s.prepareOperatorAPISocket(); err == nil || !strings.Contains(err.Error(), "has mode 0666, want 0600") {
			t.Fatalf("prepareOperatorAPISocket() error = %v, want mode mismatch", err)
		}
	})

	t.Run("rejects active socket", func(t *testing.T) {
		socketPath := shortTestSocketPath(t)
		listener, err := net.Listen("unix", socketPath)
		if err != nil {
			t.Fatalf("listen setup socket: %v", err)
		}
		t.Cleanup(func() {
			_ = listener.Close()
			_ = os.Remove(socketPath)
		})
		if err := os.Chmod(socketPath, 0o600); err != nil {
			t.Fatalf("chmod setup socket: %v", err)
		}
		s := &HTTPServer{config: config.ChattoConfig{OperatorAPI: config.OperatorAPIConfig{
			Enabled:    true,
			SocketPath: socketPath,
		}}}
		if _, _, err := s.prepareOperatorAPISocket(); err == nil || !strings.Contains(err.Error(), "already in use") {
			t.Fatalf("prepareOperatorAPISocket() error = %v, want already in use", err)
		}
	})

	t.Run("rejects parent directory accessible by group", func(t *testing.T) {
		parent := shortTestSocketParent(t)
		if err := os.Chmod(parent, 0o770); err != nil {
			t.Fatalf("chmod unsafe parent: %v", err)
		}
		socketPath := parent + "/operator.sock"
		s := &HTTPServer{config: config.ChattoConfig{OperatorAPI: config.OperatorAPIConfig{
			Enabled:    true,
			SocketPath: socketPath,
		}}}
		if _, _, err := s.prepareOperatorAPISocket(); err == nil || !strings.Contains(err.Error(), "must not be accessible by group or other users") {
			t.Fatalf("prepareOperatorAPISocket() error = %v, want unsafe parent mode", err)
		}
	})

	t.Run("rejects parent directory accessible by other users", func(t *testing.T) {
		parent := shortTestSocketParent(t)
		if err := os.Chmod(parent, 0o777); err != nil {
			t.Fatalf("chmod unsafe parent: %v", err)
		}
		socketPath := parent + "/operator.sock"
		s := &HTTPServer{config: config.ChattoConfig{OperatorAPI: config.OperatorAPIConfig{
			Enabled:    true,
			SocketPath: socketPath,
		}}}
		if _, _, err := s.prepareOperatorAPISocket(); err == nil || !strings.Contains(err.Error(), "must not be accessible by group or other users") {
			t.Fatalf("prepareOperatorAPISocket() error = %v, want unsafe parent mode", err)
		}
	})

	t.Run("rejects parent directory with setgid bit", func(t *testing.T) {
		parent := shortTestSocketParent(t)
		if err := os.Chmod(parent, os.FileMode(0o700)|os.ModeSetgid); err != nil {
			t.Fatalf("chmod setgid parent: %v", err)
		}
		info, err := os.Lstat(parent)
		if err != nil {
			t.Fatalf("stat setgid parent: %v", err)
		}
		if info.Mode()&os.ModeSetgid == 0 {
			t.Skip("filesystem did not preserve setgid bit on test directory")
		}
		socketPath := parent + "/operator.sock"
		s := &HTTPServer{config: config.ChattoConfig{OperatorAPI: config.OperatorAPIConfig{
			Enabled:    true,
			SocketPath: socketPath,
		}}}
		if _, _, err := s.prepareOperatorAPISocket(); err == nil || !strings.Contains(err.Error(), "unsafe mode bits") {
			t.Fatalf("prepareOperatorAPISocket() error = %v, want unsafe parent mode bits", err)
		}
	})
}

func shortTestSocketPath(t *testing.T) string {
	t.Helper()
	return shortTestSocketParent(t) + "/operator.sock"
}

func shortTestSocketParent(t *testing.T) string {
	t.Helper()
	parent := fmt.Sprintf("/tmp/chatto-test-%d", time.Now().UnixNano())
	if err := os.Mkdir(parent, 0o700); err != nil {
		t.Fatalf("mkdir test socket parent: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(parent) })
	return parent
}

func setupConnectHTTP2TestServer(t *testing.T, authConfig config.AuthConfig) (*HTTPServer, *httptest.Server) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	s := setupHTTPServerTestServer(t, authConfig)
	s.setupConnectAPI()

	ts := httptest.NewUnstartedServer(s.router)
	ts.EnableHTTP2 = true
	ts.StartTLS()
	t.Cleanup(ts.Close)

	return s, ts
}

func setupConnectH2CTestServer(t *testing.T, authConfig config.AuthConfig) (*HTTPServer, string) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	s := setupHTTPServerTestServer(t, authConfig)
	s.setupConnectAPI()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	srv := newAppHTTPServer(listener.Addr().String(), s.router)
	go func() {
		_ = srv.Serve(listener)
	}()
	t.Cleanup(func() {
		_ = srv.Shutdown(context.Background())
	})

	return s, "http://" + listener.Addr().String()
}

func newH2CClient() *http.Client {
	return &http.Client{Transport: &http2.Transport{
		AllowHTTP: true,
		DialTLSContext: func(ctx context.Context, network, addr string, _ *tls.Config) (net.Conn, error) {
			var dialer net.Dialer
			return dialer.DialContext(ctx, network, addr)
		},
	}}
}

func TestConnectServerDiscoveryServiceGetServer(t *testing.T) {
	t.Run("returns public server metadata", func(t *testing.T) {
		_, ts := setupConnectTestServer(t, config.AuthConfig{
			Providers: []config.AuthProviderConfig{
				{ID: "hub", Type: config.AuthProviderTypeOpenIDConnect, Label: "Chatto Hub", IssuerURL: "https://id.example"},
			},
		})

		client := discoveryv1connect.NewServerDiscoveryServiceClient(ts.Client(), ts.URL+connectAPIPrefix)
		resp, err := client.GetServer(context.Background(), connect.NewRequest(&discoveryv1.GetServerRequest{}))
		if err != nil {
			t.Fatalf("GetServer: %v", err)
		}

		msg := resp.Msg
		if msg.GetProfile().GetName() != "Chatto" {
			t.Fatalf("profile name = %q, want Chatto", msg.GetProfile().GetName())
		}
		if msg.GetProfile().GetVersion() != "1.2.3" {
			t.Fatalf("profile version = %q, want 1.2.3", msg.GetProfile().GetVersion())
		}
		if !msg.GetSetupRequired() || msg.GetLogin().GetDirectRegistrationEnabled() {
			t.Fatal("fresh server must offer setup before normal registration")
		}
		if msg.GetLogin().GetAccountCreationPolicy() != apiv1.AccountCreationPolicy_ACCOUNT_CREATION_POLICY_OPEN {
			t.Fatalf("AccountCreationPolicy = %v, want OPEN", msg.GetLogin().GetAccountCreationPolicy())
		}
		if msg.GetLogin().GetAuthorizeUrl() != "/oauth/authorize" {
			t.Fatalf("AuthorizeUrl = %q, want /oauth/authorize", msg.GetLogin().GetAuthorizeUrl())
		}
		if len(msg.GetLogin().GetProviders()) != 1 {
			t.Fatalf("providers len = %d, want 1", len(msg.GetLogin().GetProviders()))
		}
		provider := msg.GetLogin().GetProviders()[0]
		if provider.Id != "hub" || provider.Type != config.AuthProviderTypeOpenIDConnect || provider.Label != "Chatto Hub" || provider.LoginUrl != "/auth/providers/hub" {
			t.Fatalf("AuthProviders[0] = %+v", provider)
		}
		if provider.GetIssuerUrl() != "https://id.example" {
			t.Fatalf("AuthProviders[0].IssuerUrl = %q, want https://id.example", provider.GetIssuerUrl())
		}
	})

	t.Run("serves protobuf over HTTP", func(t *testing.T) {
		_, ts := setupConnectTestServer(t, config.AuthConfig{})

		body := strings.NewReader("")
		req, err := http.NewRequest(http.MethodPost, ts.URL+connectAPIPrefix+discoveryv1connect.ServerDiscoveryServiceGetServerProcedure, body)
		if err != nil {
			t.Fatalf("new request: %v", err)
		}
		req.Header.Set("Content-Type", "application/proto")

		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatalf("raw Connect request: %v", err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, want 200", resp.StatusCode)
		}
		if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/proto") {
			t.Fatalf("Content-Type = %q, want application/proto", ct)
		}
		data, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("read body: %v", err)
		}
		var msg discoveryv1.GetServerResponse
		if err := proto.Unmarshal(data, &msg); err != nil {
			t.Fatalf("unmarshal response: %v", err)
		}
		if msg.GetProfile().GetName() != "Chatto" {
			t.Fatalf("profile name = %q, want Chatto", msg.GetProfile().GetName())
		}
	})

	t.Run("serves JSON over HTTP", func(t *testing.T) {
		_, ts := setupConnectTestServer(t, config.AuthConfig{})

		body := strings.NewReader("{}")
		req, err := http.NewRequest(http.MethodPost, ts.URL+connectAPIPrefix+discoveryv1connect.ServerDiscoveryServiceGetServerProcedure, body)
		if err != nil {
			t.Fatalf("new request: %v", err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Connect-Protocol-Version", "1")

		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatalf("raw JSON Connect request: %v", err)
		}
		defer resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, want 200", resp.StatusCode)
		}
		if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
			t.Fatalf("Content-Type = %q, want application/json", ct)
		}
		data, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("read body: %v", err)
		}
		var msg discoveryv1.GetServerResponse
		if err := protojson.Unmarshal(data, &msg); err != nil {
			t.Fatalf("unmarshal response: %v", err)
		}
		if msg.GetProfile().GetName() != "Chatto" || msg.GetLogin().GetAuthorizeUrl() != "/oauth/authorize" {
			t.Fatalf("response = %+v, want Chatto metadata", &msg)
		}
	})

	t.Run("uses request origin for relative asset URLs", func(t *testing.T) {
		s, ts := setupConnectTestServer(t, config.AuthConfig{})

		ctx := testContext(t)
		asset, err := s.core.UploadServerBanner(ctx, bannerImageBytes(t))
		if err != nil {
			t.Fatalf("upload banner: %v", err)
		}
		if err := s.core.SetServerBanner(ctx, "test-admin", asset); err != nil {
			t.Fatalf("set banner: %v", err)
		}

		client := discoveryv1connect.NewServerDiscoveryServiceClient(ts.Client(), ts.URL+connectAPIPrefix)
		resp, err := client.GetServer(context.Background(), connect.NewRequest(&discoveryv1.GetServerRequest{}))
		if err != nil {
			t.Fatalf("GetServer: %v", err)
		}

		if !strings.HasPrefix(resp.Msg.GetProfile().GetBannerUrl(), ts.URL+"/") {
			t.Fatalf("profile BannerUrl = %q, want %s prefix", resp.Msg.GetProfile().GetBannerUrl(), ts.URL+"/")
		}
	})
}

func TestConnectServerDiscoveryServiceGetServerGET(t *testing.T) {
	s := setupHTTPServerTestServer(t, config.AuthConfig{})
	s.router.Use(s.corsMiddleware())
	s.setupConnectAPI()
	ts := httptest.NewServer(s.router)
	t.Cleanup(ts.Close)
	procedureURL := ts.URL + connectAPIPrefix + discoveryv1connect.ServerDiscoveryServiceGetServerProcedure

	for _, endpoint := range []string{
		procedureURL + "?connect=v1&encoding=json&message=%7B%7D",
		procedureURL + "?connect=v1&encoding=json",
		procedureURL + "?connect=v1&encoding=json&base64=1",
		ts.URL + serverDiscoveryWellKnownPath,
	} {
		t.Run(endpoint, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodGet, endpoint, nil)
			if err != nil {
				t.Fatalf("new GET request: %v", err)
			}
			req.Header.Set("Origin", "https://client.example.com")
			resp, err := ts.Client().Do(req)
			if err != nil {
				t.Fatalf("GET discovery: %v", err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status = %d, want 200", resp.StatusCode)
			}
			if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "*" {
				t.Fatalf("Access-Control-Allow-Origin = %q, want *", got)
			}
			if got := resp.Header.Get("Cache-Control"); got != "public, no-cache" {
				t.Fatalf("Cache-Control = %q, want %q", got, "public, no-cache")
			}
			etag := resp.Header.Get("ETag")
			if len(etag) != 66 || !strings.HasPrefix(etag, `"`) || !strings.HasSuffix(etag, `"`) {
				t.Fatalf("ETag = %q, want quoted SHA-256", etag)
			}
			data, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatalf("read JSON response: %v", err)
			}
			var msg discoveryv1.GetServerResponse
			if err := protojson.Unmarshal(data, &msg); err != nil {
				t.Fatalf("unmarshal JSON response: %v", err)
			}
			if msg.GetProfile().GetName() != "Chatto" {
				t.Fatalf("profile name = %q, want Chatto", msg.GetProfile().GetName())
			}

			conditionalReq, err := http.NewRequest(http.MethodGet, endpoint, nil)
			if err != nil {
				t.Fatalf("new conditional GET request: %v", err)
			}
			conditionalReq.Header.Set("Origin", "https://client.example.com")
			conditionalReq.Header.Set("If-None-Match", `"stale", W/`+etag)
			conditionalResp, err := ts.Client().Do(conditionalReq)
			if err != nil {
				t.Fatalf("conditional GET discovery: %v", err)
			}
			defer conditionalResp.Body.Close()
			if conditionalResp.StatusCode != http.StatusNotModified {
				t.Fatalf("conditional status = %d, want 304", conditionalResp.StatusCode)
			}
			if got := conditionalResp.Header.Get("ETag"); got != etag {
				t.Fatalf("conditional ETag = %q, want %q", got, etag)
			}
			if got := conditionalResp.Header.Values("ETag"); len(got) != 1 {
				t.Fatalf("conditional ETag values = %q, want one value", got)
			}
			if got := conditionalResp.Header.Get("Cache-Control"); got != "public, no-cache" {
				t.Fatalf("conditional Cache-Control = %q, want %q", got, "public, no-cache")
			}
			conditionalBody, err := io.ReadAll(conditionalResp.Body)
			if err != nil {
				t.Fatalf("read conditional response: %v", err)
			}
			if len(conditionalBody) != 0 {
				t.Fatalf("conditional body = %q, want empty", conditionalBody)
			}
		})
	}

	for _, query := range []string{"base64=1&connect=v1&encoding=proto&message=", "base64=1&connect=v1&encoding=proto"} {
		t.Run(query, func(t *testing.T) {
			resp, err := ts.Client().Get(procedureURL + "?" + query)
			if err != nil {
				t.Fatalf("GET protobuf discovery: %v", err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status = %d, want 200", resp.StatusCode)
			}
			if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/proto") {
				t.Fatalf("Content-Type = %q, want application/proto", ct)
			}
			data, err := io.ReadAll(resp.Body)
			if err != nil {
				t.Fatalf("read protobuf response: %v", err)
			}
			var msg discoveryv1.GetServerResponse
			if err := proto.Unmarshal(data, &msg); err != nil {
				t.Fatalf("unmarshal protobuf response: %v", err)
			}
			if msg.GetProfile().GetName() != "Chatto" {
				t.Fatalf("profile name = %q, want Chatto", msg.GetProfile().GetName())
			}
		})
	}

	for _, query := range []string{
		"connect=v1&encoding=json&message=",
		"connect=v1&encoding=json&message=broken",
		"connect=v1&encoding=json&compression=gzip",
	} {
		t.Run("rejects "+query, func(t *testing.T) {
			resp, err := ts.Client().Get(procedureURL + "?" + query)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", resp.StatusCode)
			}
		})
	}

	t.Run("POST remains uncached", func(t *testing.T) {
		client := discoveryv1connect.NewServerDiscoveryServiceClient(ts.Client(), ts.URL+connectAPIPrefix)
		resp, err := client.GetServer(context.Background(), connect.NewRequest(&discoveryv1.GetServerRequest{}))
		if err != nil {
			t.Fatalf("POST discovery: %v", err)
		}
		if got := resp.Header().Get("ETag"); got != "" {
			t.Fatalf("POST ETag = %q, want empty", got)
		}
		if got := resp.Header().Get("Cache-Control"); got != "" {
			t.Fatalf("POST Cache-Control = %q, want empty", got)
		}
	})

	t.Run("omitted message does not bypass authentication", func(t *testing.T) {
		resp, err := ts.Client().Get(ts.URL + connectAPIPrefix + apiv1connect.MyAccountServiceListVerifiedEmailsProcedure + "?connect=v1&encoding=json")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401", resp.StatusCode)
		}
	})
}

func TestEmptyConnectGETMessagePreservesMethodSafety(t *testing.T) {
	_, handler := apiv1connect.NewServerServiceHandler(apiv1connect.UnimplementedServerServiceHandler{})
	request := httptest.NewRequest(http.MethodGet, apiv1connect.ServerServiceGetMotdProcedure+"?connect=v1&encoding=json", nil)
	response := httptest.NewRecorder()
	withEmptyConnectGETMessage(handler).ServeHTTP(response, request)
	if response.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", response.Code)
	}
}

func TestConnectReflection(t *testing.T) {
	_, ts := setupConnectHTTP2TestServer(t, config.AuthConfig{})

	client := grpcreflect.NewClient(ts.Client(), ts.URL+connectAPIPrefix)
	stream := client.NewStream(context.Background())
	t.Cleanup(func() {
		_, _ = stream.Close()
	})

	names, err := stream.ListServices()
	if err != nil {
		t.Fatalf("ListServices: %v", err)
	}
	nameSet := make(map[protoreflect.FullName]bool, len(names))
	for _, name := range names {
		nameSet[name] = true
	}
	// Reflection lists every Chatto service that the public listener mounts.
	mounted := 0
	for _, handler := range connectapi.New(nil, config.ChattoConfig{}, "test").Handlers() {
		want := protoreflect.FullName(strings.Trim(handler.ServicePath, "/"))
		if !strings.HasPrefix(string(want), "chatto.") {
			continue
		}
		mounted++
		if !nameSet[want] {
			t.Fatalf("reflection services = %v, missing %s", names, want)
		}
	}
	if mounted == 0 {
		t.Fatal("no mounted Chatto services found")
	}

	files, err := stream.FileContainingSymbol(protoreflect.FullName(discoveryv1connect.ServerDiscoveryServiceName))
	if err != nil {
		t.Fatalf("FileContainingSymbol(%s): %v", discoveryv1connect.ServerDiscoveryServiceName, err)
	}
	if !descriptorFilesContain(files, "chatto/discovery/v1/server.proto") {
		t.Fatalf("descriptors for %s did not include chatto/discovery/v1/server.proto", discoveryv1connect.ServerDiscoveryServiceName)
	}

	if _, err := stream.FileContainingSymbol("chatto.core.v1.Event"); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("FileContainingSymbol(chatto.core.v1.Event) err = %v, want not found", err)
	}
}

func TestConnectReflectionSupportsPlaintextHTTP2(t *testing.T) {
	_, baseURL := setupConnectH2CTestServer(t, config.AuthConfig{})

	client := grpcreflect.NewClient(newH2CClient(), baseURL+connectAPIPrefix)
	stream := client.NewStream(context.Background())
	t.Cleanup(func() {
		_, _ = stream.Close()
	})

	names, err := stream.ListServices()
	if err != nil {
		t.Fatalf("ListServices over h2c: %v", err)
	}
	if len(names) == 0 {
		t.Fatal("ListServices over h2c returned no services")
	}
}

func TestAppHTTPServerDoesNotBufferH2CUpgradeRequestBodies(t *testing.T) {
	_, baseURL := setupConnectH2CTestServer(t, config.AuthConfig{})
	parsedURL, err := url.Parse(baseURL)
	if err != nil {
		t.Fatalf("Parse(%q): %v", baseURL, err)
	}

	conn, err := net.Dial("tcp", parsedURL.Host)
	if err != nil {
		t.Fatalf("Dial(%s): %v", parsedURL.Host, err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatalf("SetDeadline: %v", err)
	}

	_, err = fmt.Fprintf(conn, "POST /missing-h2c-upgrade-target HTTP/1.1\r\n"+
		"Host: %s\r\n"+
		"Connection: Upgrade, HTTP2-Settings\r\n"+
		"Upgrade: h2c\r\n"+
		"HTTP2-Settings: AAMAAABkAAQAAP__\r\n"+
		"Content-Length: 1073741824\r\n"+
		"Content-Type: application/json\r\n"+
		"\r\n", parsedURL.Host)
	if err != nil {
		t.Fatalf("write upgrade request: %v", err)
	}

	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatalf("ReadResponse: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusSwitchingProtocols {
		t.Fatalf("status = %d, want HTTP response without h2c upgrade", resp.StatusCode)
	}
}

func descriptorFilesContain(files []*descriptorpb.FileDescriptorProto, name string) bool {
	for _, file := range files {
		if file.GetName() == name {
			return true
		}
	}
	return false
}

func TestConnectServerServiceProfileAndRuntimeConfigRequireAuth(t *testing.T) {
	_, ts := setupConnectTestServer(t, config.AuthConfig{})

	client := apiv1connect.NewServerServiceClient(ts.Client(), ts.URL+connectAPIPrefix)
	_, err := client.GetMotd(context.Background(), connect.NewRequest(&apiv1.GetMotdRequest{}))
	if connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("GetMotd code = %v, want unauthenticated", connect.CodeOf(err))
	}
	_, err = client.GetRuntimeConfig(context.Background(), connect.NewRequest(&apiv1.GetRuntimeConfigRequest{}))
	if connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("GetRuntimeConfig code = %v, want unauthenticated", connect.CodeOf(err))
	}
}

func TestConnectPushSubscriptionCapabilityCleanupIsPublic(t *testing.T) {
	s, ts := setupConnectTestServer(t, config.AuthConfig{})
	ctx := context.Background()
	user, err := s.core.CreateUser(ctx, core.SystemActorID, "push-cleanup", "Push Cleanup", "password")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	const (
		endpoint = "https://push.example.test/capability-cleanup"
		auth     = "capability-auth"
		token    = "0123456789abcdef0123456789abcdef"
	)
	if _, err := s.core.SavePushSubscriptionWithCleanupToken(ctx, user.GetId(), endpoint, "p256dh-key", auth, "test-agent", token); err != nil {
		t.Fatalf("SavePushSubscriptionWithCleanupToken: %v", err)
	}

	cleanupClient := authv1connect.NewPushSubscriptionCleanupServiceClient(ts.Client(), ts.URL+connectAPIPrefix, connect.WithProtoJSON())
	cleanup, err := cleanupClient.DeleteSubscription(ctx, connect.NewRequest(&authv1.DeleteSubscriptionRequest{
		Endpoint:     endpoint,
		Auth:         auth,
		CleanupToken: token,
	}))
	if err != nil {
		t.Fatalf("unauthenticated DeleteSubscription: %v", err)
	}
	if data, err := protojson.Marshal(cleanup.Msg); err != nil || string(data) != "{}" {
		t.Fatalf("DeleteSubscription JSON = %s, err = %v; want {}", data, err)
	}
	if owned, err := s.core.PushSubscriptionOwnedByUser(ctx, user.GetId(), endpoint); err != nil || owned {
		t.Fatalf("subscription ownership after cleanup = %t, err = %v", owned, err)
	}

	pushClient := apiv1connect.NewPushNotificationServiceClient(ts.Client(), ts.URL+connectAPIPrefix)
	_, err = pushClient.Subscribe(ctx, connect.NewRequest(&apiv1.SubscribeRequest{}))
	if connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("unauthenticated Subscribe code = %v, want unauthenticated", connect.CodeOf(err))
	}
}

func TestConnectAPIRejectsOversizedRequestMessages(t *testing.T) {
	s, ts := setupConnectTestServer(t, config.AuthConfig{})
	ctx := context.Background()
	user, err := s.core.CreateUser(ctx, core.SystemActorID, "connect-oversized", "Connect Oversized", "password")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	token, err := s.core.CreateAuthToken(ctx, user.Id)
	if err != nil {
		t.Fatalf("CreateAuthToken: %v", err)
	}

	client := apiv1connect.NewRoomServiceClient(ts.Client(), ts.URL+connectAPIPrefix)
	req := connect.NewRequest(&apiv1.GetRoomEventsRequest{
		RoomId: strings.Repeat("a", connectapi.MaxRequestMessageBytes+1),
	})
	req.Header().Set("Authorization", "Bearer "+token)
	_, err = client.GetRoomEvents(ctx, req)
	if connect.CodeOf(err) != connect.CodeResourceExhausted {
		t.Fatalf("GetRoomEvents oversized err = %v, want resource exhausted", err)
	}
}

func TestConnectAPIValidatesRequiredRequestFields(t *testing.T) {
	s, ts := setupConnectTestServer(t, config.AuthConfig{})
	ctx := context.Background()
	user, err := s.core.CreateUser(ctx, core.SystemActorID, "connect-validation", "Connect Validation", "password")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	token, err := s.core.CreateAuthToken(ctx, user.Id)
	if err != nil {
		t.Fatalf("CreateAuthToken: %v", err)
	}

	authorize := func(req interface{ Header() http.Header }) {
		req.Header().Set("Authorization", "Bearer "+token)
	}
	requireInvalidArgument := func(t *testing.T, err error) {
		t.Helper()
		if connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Fatalf("err = %v, want invalid argument", err)
		}
	}

	t.Run("message room id", func(t *testing.T) {
		client := apiv1connect.NewMessageServiceClient(ts.Client(), ts.URL+connectAPIPrefix)
		req := connect.NewRequest(&apiv1.CreateMessageRequest{Body: "hello"})
		authorize(req)
		_, err := client.CreateMessage(ctx, req)
		requireInvalidArgument(t, err)
	})

	t.Run("read state room id", func(t *testing.T) {
		client := apiv1connect.NewRoomServiceClient(ts.Client(), ts.URL+connectAPIPrefix)
		req := connect.NewRequest(&apiv1.MarkRoomAsReadRequest{})
		authorize(req)
		_, err := client.MarkRoomAsRead(ctx, req)
		requireInvalidArgument(t, err)
	})

	t.Run("read state thread root id", func(t *testing.T) {
		client := apiv1connect.NewThreadServiceClient(ts.Client(), ts.URL+connectAPIPrefix)
		req := connect.NewRequest(&apiv1.MarkThreadAsReadRequest{RoomId: "room"})
		authorize(req)
		_, err := client.MarkThreadAsRead(ctx, req)
		requireInvalidArgument(t, err)
	})

	t.Run("reaction room id", func(t *testing.T) {
		client := apiv1connect.NewMessageServiceClient(ts.Client(), ts.URL+connectAPIPrefix)
		req := connect.NewRequest(&apiv1.AddReactionRequest{
			MessageEventId: "event",
			Emoji:          "thumbsup",
		})
		authorize(req)
		_, err := client.AddReaction(ctx, req)
		requireInvalidArgument(t, err)
	})

	t.Run("reaction message event id", func(t *testing.T) {
		client := apiv1connect.NewMessageServiceClient(ts.Client(), ts.URL+connectAPIPrefix)
		req := connect.NewRequest(&apiv1.AddReactionRequest{
			RoomId: "room",
			Emoji:  "thumbsup",
		})
		authorize(req)
		_, err := client.AddReaction(ctx, req)
		requireInvalidArgument(t, err)
	})

	t.Run("reaction emoji", func(t *testing.T) {
		client := apiv1connect.NewMessageServiceClient(ts.Client(), ts.URL+connectAPIPrefix)
		req := connect.NewRequest(&apiv1.RemoveReactionRequest{
			RoomId:         "room",
			MessageEventId: "event",
		})
		authorize(req)
		_, err := client.RemoveReaction(ctx, req)
		requireInvalidArgument(t, err)
	})

	t.Run("timeline room id", func(t *testing.T) {
		client := apiv1connect.NewRoomServiceClient(ts.Client(), ts.URL+connectAPIPrefix)
		req := connect.NewRequest(&apiv1.GetRoomEventsRequest{})
		authorize(req)
		_, err := client.GetRoomEvents(ctx, req)
		requireInvalidArgument(t, err)
	})

	t.Run("timeline event id", func(t *testing.T) {
		client := apiv1connect.NewRoomServiceClient(ts.Client(), ts.URL+connectAPIPrefix)
		req := connect.NewRequest(&apiv1.GetRoomEventsAroundRequest{RoomId: "room"})
		authorize(req)
		_, err := client.GetRoomEventsAround(ctx, req)
		requireInvalidArgument(t, err)
	})

	t.Run("thread timeline root id", func(t *testing.T) {
		client := apiv1connect.NewThreadServiceClient(ts.Client(), ts.URL+connectAPIPrefix)
		req := connect.NewRequest(&apiv1.GetThreadEventsRequest{RoomId: "room"})
		authorize(req)
		_, err := client.GetThreadEvents(ctx, req)
		requireInvalidArgument(t, err)
	})

	t.Run("thread timeline event id", func(t *testing.T) {
		client := apiv1connect.NewThreadServiceClient(ts.Client(), ts.URL+connectAPIPrefix)
		req := connect.NewRequest(&apiv1.GetThreadEventsAroundRequest{
			RoomId:            "room",
			ThreadRootEventId: "root",
		})
		authorize(req)
		_, err := client.GetThreadEventsAround(ctx, req)
		requireInvalidArgument(t, err)
	})

	t.Run("thread follow room id", func(t *testing.T) {
		client := apiv1connect.NewThreadServiceClient(ts.Client(), ts.URL+connectAPIPrefix)
		req := connect.NewRequest(&apiv1.FollowThreadRequest{ThreadRootEventId: "root"})
		authorize(req)
		_, err := client.FollowThread(ctx, req)
		requireInvalidArgument(t, err)
	})

	t.Run("thread unfollow root id", func(t *testing.T) {
		client := apiv1connect.NewThreadServiceClient(ts.Client(), ts.URL+connectAPIPrefix)
		req := connect.NewRequest(&apiv1.UnfollowThreadRequest{RoomId: "room"})
		authorize(req)
		_, err := client.UnfollowThread(ctx, req)
		requireInvalidArgument(t, err)
	})
}

func TestConnectAPIAuthenticatesBeforeValidation(t *testing.T) {
	_, ts := setupConnectTestServer(t, config.AuthConfig{})

	client := apiv1connect.NewMessageServiceClient(ts.Client(), ts.URL+connectAPIPrefix)
	_, err := client.CreateMessage(context.Background(), connect.NewRequest(&apiv1.CreateMessageRequest{}))
	if connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("CreateMessage err = %v, want unauthenticated", err)
	}
}

func TestAuthenticateConnectRequest(t *testing.T) {

	t.Run("rejects inconsistent authentication", func(t *testing.T) {
		user := &readmodel.User{Id: "human"}
		for _, c := range []authctx.RuntimeCredential{
			{Kind: authctx.RuntimeCredentialKindBearerToken, UserID: user.Id},
			{Kind: "unknown", UserID: user.Id, Handle: "other"},
			{Kind: authctx.RuntimeCredentialKindCookieSession, UserID: "other", Handle: "cookie"},
			{Kind: authctx.RuntimeCredentialKindBotAPIKey, UserID: user.Id, Handle: user.Id},
		} {
			_, err := authenticateConnectRequest(authctx.WithAuthenticatedUser(t.Context(), user, c), nil)
			if connect.CodeOf(err) != connect.CodeUnauthenticated {
				t.Fatal("expected unauthenticated")
			}
		}
	})

	t.Run("reports credential validation failures as unavailable", func(t *testing.T) {
		ctx := context.WithValue(context.Background(), authenticationValidationErrorKey{}, errors.New("storage unavailable"))
		_, err := authenticateConnectRequest(ctx, nil)
		if connect.CodeOf(err) != connect.CodeUnavailable {
			t.Fatalf("authenticateConnectRequest err = %v, want unavailable", err)
		}
	})

	t.Run("rejects missing injected user", func(t *testing.T) {
		_, err := authenticateConnectRequest(context.Background(), nil)
		if connect.CodeOf(err) != connect.CodeUnauthenticated {
			t.Fatalf("authenticateConnectRequest err = %v, want unauthenticated", err)
		}
	})

	t.Run("returns narrow Connect caller", func(t *testing.T) {
		info, err := authenticateConnectRequest(authctx.WithAuthenticatedUser(context.Background(), &readmodel.User{
			Id:          "user-123",
			Login:       "should-not-leak",
			DisplayName: "Should Not Leak",
		}, authctx.RuntimeCredential{Kind: authctx.RuntimeCredentialKindCookieSession, UserID: "user-123", Handle: "test-session"}), nil)
		if err != nil {
			t.Fatalf("authenticateConnectRequest: %v", err)
		}
		caller, ok := info.(connectapi.Caller)
		if !ok {
			t.Fatalf("auth info type = %T, want connectapi.Caller", info)
		}
		if caller != (connectapi.Caller{Kind: authctx.PrincipalHuman, UserID: "user-123"}) {
			t.Fatalf("caller = %+v, want user id only", caller)
		}
	})
}

func TestBearerPresentedCredentialPreservesStorageFailure(t *testing.T) {
	s, _ := setupConnectTestServer(t, config.AuthConfig{})
	ctx := context.Background()
	user, err := s.core.CreateUser(ctx, core.SystemActorID, "auth-storage-failure", "Auth Storage Failure", "password")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	token, err := s.core.CreateAuthToken(ctx, user.Id)
	if err != nil {
		t.Fatalf("CreateAuthToken: %v", err)
	}

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	_, ok, err := s.bearerPresentedCredential(canceled, token)
	if ok {
		t.Fatal("bearerPresentedCredential authenticated with canceled storage context")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("bearerPresentedCredential err = %v, want context canceled", err)
	}
}

func TestBearerPresentedCredentialAuthenticatesBotAPIKeys(t *testing.T) {
	s, _ := setupConnectTestServer(t, config.AuthConfig{})
	ctx := context.Background()
	owner, err := s.core.CreateUser(ctx, core.SystemActorID, "bot-http-owner", "Bot HTTP Owner", "password")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	allowBotCreation(t, ctx, s.core, owner.GetId())
	bot, err := s.core.CreateBot(ctx, owner.GetId(), "http_bot", "HTTP Bot")
	if err != nil {
		t.Fatalf("CreateBot: %v", err)
	}

	credential, ok, err := s.bearerPresentedCredential(ctx, bot.APIKey)
	if err != nil || !ok {
		t.Fatalf("bearerPresentedCredential = %+v, %v, %v", credential, ok, err)
	}
	if credential.user.GetId() != bot.User.GetId() || credential.auth.Kind != authctx.RuntimeCredentialKindBotAPIKey {
		t.Fatalf("bot credential = %+v", credential)
	}
	if credential.auth.Handle != bot.User.GetId() {
		t.Fatalf("expected non-secret bot credential handle, got %q", credential.auth.Handle)
	}

	issued, err := s.core.CreateBotAPIKey(ctx, owner.GetId(), bot.User.GetId(), "Replacement")
	if err != nil {
		t.Fatalf("CreateBotAPIKey: %v", err)
	}
	if _, err := s.core.RevokeBotAPIKey(ctx, owner.GetId(), bot.User.GetId(), bot.APIKeys[0].ID); err != nil {
		t.Fatalf("RevokeBotAPIKey: %v", err)
	}
	if _, ok, err := s.bearerPresentedCredential(ctx, bot.APIKey); err != nil || ok {
		t.Fatalf("revoked bot key authenticated: ok=%v err=%v", ok, err)
	}
	if _, ok, err := s.bearerPresentedCredential(ctx, issued.Credential); err != nil || !ok {
		t.Fatalf("replacement bot key did not authenticate: ok=%v err=%v", ok, err)
	}
}

func TestConnectBotAPIKeyAuthenticatesPublicAPIRequests(t *testing.T) {
	s, ts := setupConnectTestServer(t, config.AuthConfig{})
	ctx := context.Background()
	owner, err := s.core.CreateUser(ctx, core.SystemActorID, "bot-api-owner", "Bot API Owner", "password")
	if err != nil {
		t.Fatalf("CreateUser owner: %v", err)
	}
	ownerToken, err := s.core.CreateAuthToken(ctx, owner.GetId())
	if err != nil {
		t.Fatalf("CreateAuthToken owner: %v", err)
	}

	botClient := apiv1connect.NewBotServiceClient(ts.Client(), ts.URL+connectAPIPrefix)
	createReq := connect.NewRequest(&apiv1.CreateBotRequest{
		Login:       "api_request_bot",
		DisplayName: "API Request Bot",
	})
	createReq.Header().Set("Authorization", "Bearer "+ownerToken)
	allowBotCreation(t, ctx, s.core, owner.GetId())
	created, err := botClient.CreateBot(ctx, createReq)
	if err != nil {
		t.Fatalf("CreateBot over Connect: %v", err)
	}
	bot := created.Msg.GetBot().GetUser()
	apiKey := created.Msg.GetApiKey()
	if bot.GetId() == "" || bot.GetBot() == nil || apiKey == "" {
		t.Fatal("missing bot identity or initial key")
	}

	viewerClient := apiv1connect.NewViewerServiceClient(ts.Client(), ts.URL+connectAPIPrefix)
	getViewer := func(key string) (*connect.Response[apiv1.GetViewerResponse], error) {
		req := connect.NewRequest(&apiv1.GetViewerRequest{})
		req.Header().Set("Authorization", "Bearer "+key)
		return viewerClient.GetViewer(ctx, req)
	}
	viewer, err := getViewer(apiKey)
	if err != nil {
		t.Fatalf("GetViewer with bot API key: %v", err)
	}
	if got := viewer.Msg.GetUser().GetProfile(); got.GetId() != bot.GetId() || got.GetBot() == nil {
		t.Fatalf("bot API viewer profile = %+v, want bot %q", got, bot.GetId())
	}

	listReq := connect.NewRequest(&apiv1.ListBotsRequest{})
	listReq.Header().Set("Authorization", "Bearer "+apiKey)
	listed, err := botClient.ListBots(ctx, listReq)
	if err != nil || len(listed.Msg.GetBots()) != 0 {
		t.Fatalf("ungranted bot ListBots: err=%v, want empty list", err)
	}
	if err := s.core.GrantUserPermission(ctx, core.SystemActorID, owner.GetId(), core.PermBotManage); err != nil {
		t.Fatal(err)
	}
	if err := s.core.SetUserPermissionState(ctx, owner.GetId(), bot.GetId(), core.PermissionTargetScope{Kind: core.MatrixScopeServer}, core.PermBotManage, core.PermissionStateAllow); err != nil {
		t.Fatal(err)
	}
	listed, err = botClient.ListBots(ctx, listReq)
	if err != nil || len(listed.Msg.GetBots()) != 1 {
		t.Fatalf("granted bot ListBots: err=%v, want one bot", err)
	}

	keys := apiv1connect.NewApiKeyServiceClient(ts.Client(), ts.URL+connectAPIPrefix)
	createKeyReq := connect.NewRequest(&apiv1.CreateApiKeyRequest{Owner: &apiv1.CreateApiKeyRequest_BotUserId{BotUserId: bot.GetId()}, Name: "Replacement"})
	createKeyReq.Header().Set("Authorization", "Bearer "+ownerToken)
	replacement, err := keys.CreateApiKey(ctx, createKeyReq)
	if err != nil {
		t.Fatalf("CreateApiKey over Connect: %v", err)
	}
	revokeReq := connect.NewRequest(&apiv1.RevokeApiKeyRequest{
		Owner: &apiv1.RevokeApiKeyRequest_BotUserId{BotUserId: bot.GetId()}, KeyId: created.Msg.GetApiKeyMetadata().GetId(),
	})
	revokeReq.Header().Set("Authorization", "Bearer "+ownerToken)
	if _, err := keys.RevokeApiKey(ctx, revokeReq); err != nil {
		t.Fatalf("RevokeApiKey over Connect: %v", err)
	}
	if _, err := getViewer(apiKey); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("GetViewer with revoked bot API key code = %v, want unauthenticated", connect.CodeOf(err))
	}
	if _, err := getViewer(replacement.Msg.GetSecret()); err != nil {
		t.Fatalf("GetViewer with replacement bot API key: %v", err)
	}
}

func TestConnectRequestBaseURLTrustModel(t *testing.T) {
	t.Run("uses configured public URL before request headers", func(t *testing.T) {
		s := &HTTPServer{config: config.ChattoConfig{
			Webserver: config.WebserverConfig{URL: "https://configured.example.com/chatto"},
		}}
		req := httptest.NewRequest(http.MethodGet, "http://request.example.com/api/connect", nil)
		req.Header.Set("X-Forwarded-Proto", "https")

		if got, want := s.requestBaseURL(req), "https://configured.example.com"; got != want {
			t.Fatalf("requestBaseURL = %q, want %q", got, want)
		}
	})

	t.Run("uses the configured origin that matches the request host", func(t *testing.T) {
		s := &HTTPServer{config: config.ChattoConfig{
			Webserver: config.WebserverConfig{
				URL:            "https://configured.example.com",
				AllowedOrigins: []string{"https://alias.example.com", "*"},
			},
		}}
		// A TLS-terminating proxy forwards plain HTTP; the configured scheme applies.
		req := httptest.NewRequest(http.MethodGet, "http://alias.example.com/api/connect", nil)

		if got, want := s.requestBaseURL(req), "https://alias.example.com"; got != want {
			t.Fatalf("requestBaseURL = %q, want %q", got, want)
		}
	})

	t.Run("ignores a request host that no exact origin configures", func(t *testing.T) {
		s := &HTTPServer{config: config.ChattoConfig{
			Webserver: config.WebserverConfig{
				URL:            "https://configured.example.com",
				AllowedOrigins: []string{"*"},
			},
		}}
		req := httptest.NewRequest(http.MethodGet, "https://spoofed.example.com/api/connect", nil)

		if got, want := s.requestBaseURL(req), "https://configured.example.com"; got != want {
			t.Fatalf("requestBaseURL = %q, want %q", got, want)
		}
	})

	t.Run("canonicalizes configured default port", func(t *testing.T) {
		s := &HTTPServer{config: config.ChattoConfig{
			Webserver: config.WebserverConfig{URL: "https://configured.example.com:443/path"},
		}}
		req := httptest.NewRequest(http.MethodGet, "http://request.example.com/api/connect", nil)

		if got, want := s.requestBaseURL(req), "https://configured.example.com"; got != want {
			t.Fatalf("requestBaseURL = %q, want %q", got, want)
		}
	})

	t.Run("matches browser serialization for configured origins", func(t *testing.T) {
		tests := map[string]string{
			"https://configured.example.com:0443": "https://configured.example.com",
			"https://[2001:0db8::1]:443":          "https://[2001:db8::1]",
			"https://münchen.example":             "https://xn--mnchen-3ya.example",
		}
		for configured, want := range tests {
			s := &HTTPServer{config: config.ChattoConfig{
				Webserver: config.WebserverConfig{URL: configured},
			}}
			req := httptest.NewRequest(http.MethodGet, "http://request.example.com/api/connect", nil)
			if got := s.requestBaseURL(req); got != want {
				t.Errorf("requestBaseURL for %q = %q, want %q", configured, got, want)
			}
		}
	})

	t.Run("uses direct TLS state when no public URL is configured", func(t *testing.T) {
		s := &HTTPServer{}
		req := httptest.NewRequest(http.MethodGet, "https://direct.example.com/api/connect", nil)

		if got, want := s.requestBaseURL(req), "https://direct.example.com"; got != want {
			t.Fatalf("requestBaseURL = %q, want %q", got, want)
		}
	})

	t.Run("ignores untrusted forwarded proto when no public URL is configured", func(t *testing.T) {
		s := &HTTPServer{}
		req := httptest.NewRequest(http.MethodGet, "http://direct.example.com/api/connect", nil)
		req.Header.Set("X-Forwarded-Proto", "https")

		if got, want := s.requestBaseURL(req), "http://direct.example.com"; got != want {
			t.Fatalf("requestBaseURL = %q, want %q", got, want)
		}
	})
}

// A valid credential whose user cannot be loaded must not look revoked: the
// client would otherwise discard a working session.
func TestConnectAPIReportsCredentialUserLookupFailureAsUnavailable(t *testing.T) {
	s, ts := setupConnectTestServer(t, config.AuthConfig{})
	ctx := context.Background()
	user, err := s.core.CreateUser(ctx, core.SystemActorID, "connect-user-lookup", "Connect User Lookup", "password")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	token, err := s.core.CreateAuthToken(ctx, user.Id)
	if err != nil {
		t.Fatalf("CreateAuthToken: %v", err)
	}
	client := apiv1connect.NewViewerServiceClient(ts.Client(), ts.URL+connectAPIPrefix)
	getViewer := func() error {
		req := connect.NewRequest(&apiv1.GetViewerRequest{})
		req.Header().Set("Authorization", "Bearer "+token)
		_, err := client.GetViewer(ctx, req)
		return err
	}

	s.credentialUserLookup = func(context.Context, string) (*readmodel.User, error) {
		return nil, errors.New("key store unavailable")
	}
	if err := getViewer(); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("GetViewer with failed user lookup err = %v, want unavailable", err)
	}

	s.credentialUserLookup = nil
	if err := getViewer(); err != nil {
		t.Fatalf("GetViewer after recovery: %v", err)
	}
}
