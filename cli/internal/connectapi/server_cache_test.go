package connectapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	"github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1/apiv1connect"
	discoveryv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/discovery/v1"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/descriptorpb"
)

func TestDiscoveryFeatureCatalog(t *testing.T) {
	service := &serverDiscoveryService{api: &API{version: "0.5.0"}}
	response, err := service.ListFeatures(context.Background(), connect.NewRequest(&discoveryv1.ListFeaturesRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	features := response.Msg.GetFeatures()
	// Keep the published prefix in display order. New releases can append entries.
	want := []string{
		"threadViews@0.5.0-beta.16",
		"independentSlowMode@0.5.0-beta.18",
		"backgroundJobs@0.6.0-beta.0",
		"shieldRoleSelection@0.6.0-beta.0",
		"shieldPermissionPreview@0.6.1",
		"incomingCallAlerts@0.6.1",
		"allSessionsSignOut@0.7.0-beta.0",
		"defaultRooms@0.7.0-beta.0",
		"roomFormats@0.7.0-beta.0",
		"privateRooms@0.7.0-beta.0",
		"privateRoomHistory@0.7.0-beta.0",
		"markServerRead@0.7.0-beta.0",
		"markThreadsRead@0.7.0-beta.0",
		"messageReports@0.7.0-beta.0",
		"pendingInvitees@0.7.0-beta.0",
		"customEmoji@0.7.0-beta.0",
		"roomGroupLayout@0.7.0-beta.0",
		"directUploads@0.7.0-beta.0",
		"botAccounts@0.5.0-alpha.1",
		"neighbors@0.5.0-alpha.3",
	}
	if len(features) < len(want) {
		t.Fatalf("got only %d features", len(features))
	}
	for i, entry := range want {
		if got := features[i].Id + "@" + features[i].IntroducedVersion; got != entry {
			t.Errorf("feature %d = %s, want %s", i, got, entry)
		}
	}
	seen := map[string]bool{}
	for _, feature := range features {
		if feature.Id == "" || feature.Name == "" || feature.Description == "" || feature.ProductId == "" || feature.ClientOnly == nil || seen[feature.Id] {
			t.Fatalf("incomplete or duplicate feature: %v", feature)
		}
		if feature.Maturity == discoveryv1.FeatureMaturity_FEATURE_MATURITY_UNSPECIFIED {
			t.Errorf("no maturity for %s", feature.Id)
		}
		seen[feature.Id] = true
	}
	for _, feature := range features {
		switch feature.Id {
		case "serverOverview", "formatting":
			if !feature.GetClientOnly() {
				t.Errorf("%s must be labelled as client-only", feature.Id)
			}
		case "desktop", "mobile", "pwa", "inlineTimestamps":
			if feature.GetClientOnly() {
				t.Errorf("%s needs dedicated server support", feature.Id)
			}
		}
		if feature.Id == "markServerRead" && feature.ProductId != "notifications" {
			t.Error("wrong product for markServerRead")
		}
		if feature.Id == "messageUIForms" && feature.ProductId != "messageUI" {
			t.Error("wrong product for messageUIForms")
		}
		if !seen[feature.ProductId] {
			t.Errorf("missing product %s", feature.ProductId)
		}
	}
	if !seen["messageSearch"] || !seen["desktop"] || seen["searchDuringRebuild"] {
		t.Fatal("incorrect published products")
	}
	if !seen["messageReports"] {
		t.Fatal("discovery omitted message reports")
	}
	if !seen["messageUIForms"] {
		t.Fatal("missing messageUIForms")
	}
	if !seen["messageUI"] {
		t.Fatal("discovery omitted message UI")
	}
	if !seen["customEmoji"] {
		t.Fatal("discovery omitted custom emoji")
	}
	if !seen["roomGroupLayout"] {
		t.Fatal("discovery omitted room group layout")
	}
	if !seen["directUploads"] {
		t.Fatal("discovery omitted direct uploads")
	}
	if !seen["shieldRoleSelection"] {
		t.Fatal("discovery omitted Shield Mode role selection")
	}
	before, err := discoveryResponseETag(response.Msg)
	if err != nil {
		t.Fatal(err)
	}
	features[0].Description = "Changed catalog text"
	after, err := discoveryResponseETag(response.Msg)
	if err != nil {
		t.Fatal(err)
	}
	if before == after {
		t.Fatal("catalog change must invalidate discovery caches")
	}
	next, err := service.ListFeatures(context.Background(), connect.NewRequest(&discoveryv1.ListFeaturesRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	if next.Msg.Features[0].Description == features[0].Description {
		t.Fatal("discovery responses must not share mutable catalog messages")
	}
}

func TestDiscoveryFeatureLocale(t *testing.T) {
	service := &serverDiscoveryService{api: &API{version: "0.5.0"}}
	english, err := service.ListFeatures(t.Context(), connect.NewRequest(&discoveryv1.ListFeaturesRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	englishETag, err := discoveryResponseETag(english.Msg)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ locale, name string }{
		{"", "Separate thread views"},
		{"en-GB", "Separate thread views"},
		{"de-DE", "Getrennte Thread-Ansichten"},
		{"de-AT", "Getrennte Thread-Ansichten"},
		{"DE-ch", "Getrennte Thread-Ansichten"},
		{"fr-CA", "Vues séparées des fils"},
		{"pt", "Vistas de tópicos separadas"},
		{"pt-BR", "Visualizações de tópicos separadas"},
		{"zh-HK", "獨立的討論串檢視"},
		{"zh-TW", "獨立的討論串檢視"},
		{"zh-CN", "独立的主题视图"},
		{"invalid_locale!", "Separate thread views"},
		{"fi-FI", "Separate thread views"},
	} {
		t.Run(test.locale, func(t *testing.T) {
			request := connect.NewRequest(&discoveryv1.ListFeaturesRequest{Locale: new(test.locale)})
			request.Header().Set("Accept-Language", "ja-JP")
			response, err := service.ListFeatures(t.Context(), request)
			if err != nil {
				t.Fatal(err)
			}
			if got := response.Msg.Features[0].Name; got != test.name {
				t.Fatalf("name = %q, want %q", got, test.name)
			}
			for i, feature := range response.Msg.Features {
				base := english.Msg.Features[i]
				if feature.Maturity != base.Maturity || feature.Id != base.Id || feature.IntroducedVersion != base.IntroducedVersion {
					t.Fatal("locale changed feature maturity, identity or version")
				}
			}
			etag, err := discoveryResponseETag(response.Msg)
			if err != nil {
				t.Fatal(err)
			}
			if test.name != english.Msg.Features[0].Name && etag == englishETag {
				t.Fatal("translated response reused the English ETag")
			}
		})
	}
}

func TestDiscoveryFeatureLocaleKeepsTraditionalChineseOverride(t *testing.T) {
	service := &serverDiscoveryService{}
	for _, test := range []struct{ locale, description string }{
		{"zh-Hant", "選擇如何接收私聊通話和聊天室通話的通知。"},
		{"zh-HK", "選擇如何接收私聊通話和聊天室通話的通知。"},
		{"zh-TW", "選擇如何接收私訊通話和聊天室通話的通知。"},
	} {
		t.Run(test.locale, func(t *testing.T) {
			response, err := service.ListFeatures(t.Context(), connect.NewRequest(&discoveryv1.ListFeaturesRequest{Locale: new(test.locale)}))
			if err != nil {
				t.Fatal(err)
			}
			for _, feature := range response.Msg.Features {
				if feature.Id == "incomingCallAlerts" {
					if feature.Name != "來電通知" || feature.Description != test.description {
						t.Fatalf("unexpected incoming call text: %q / %q", feature.Name, feature.Description)
					}
					return
				}
			}
			t.Fatal("feature catalog omitted incoming call alerts")
		})
	}
}

func TestListFeaturesVersionFilter(t *testing.T) {
	service := &serverDiscoveryService{api: &API{}}
	for _, test := range []struct {
		version string
		count   int
	}{
		{"0.5.0-alpha.0", 22},
		{"0.5.0-alpha.1", 21},
		{"0.5.0-alpha.3", 20},
		{"0.5.0-beta.15", 20},
		{"0.5.0-beta.16", 19},
		{"0.5.0-beta.17", 19},
		{"0.5.0-beta.18", 18},
		{"0.5.0-beta.18+custom.1", 18},
		{"0.5.0", 18},
		{"0.6.0-beta.0", 16},
		{"0.6.0", 16},
		{"0.6.1", 14},
		{"0.7.0-beta.0", 0},
		{"9.0.0", 0},
	} {
		t.Run(test.version, func(t *testing.T) {
			response, err := service.ListFeatures(t.Context(), connect.NewRequest(&discoveryv1.ListFeaturesRequest{
				Locale: new("de-DE"), IntroducedAfterVersion: new(test.version),
			}))
			if err != nil {
				t.Fatal(err)
			}
			for _, feature := range response.Msg.Features {
				if feature.IntroducedVersion == "" || feature.Maturity == discoveryv1.FeatureMaturity_FEATURE_MATURITY_UNSPECIFIED {
					t.Errorf("filtered feature %s lacks a version or maturity", feature.Id)
				}
			}
			if len(response.Msg.Features) != test.count {
				t.Fatalf("got %d features, want %d", len(response.Msg.Features), test.count)
			}
		})
	}
	for _, version := range []string{"", "dev", "0.5", "v0.5.0", "0.5.0-beta.01", "0.5.0 "} {
		_, err := service.ListFeatures(t.Context(), connect.NewRequest(&discoveryv1.ListFeaturesRequest{IntroducedAfterVersion: new(version)}))
		if connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("%q: expected INVALID_ARGUMENT, got %v", version, err)
		}
	}
}

func TestPublicRPCIdempotencyLevels(t *testing.T) {
	tests := []struct {
		name    string
		file    protoreflect.FileDescriptor
		service protoreflect.Name
		method  protoreflect.Name
		want    descriptorpb.MethodOptions_IdempotencyLevel
	}{
		{
			name:    "discovery GET is side-effect free",
			file:    discoveryv1.File_chatto_discovery_v1_server_proto,
			service: "ServerDiscoveryService",
			method:  "GetServer",
			want:    descriptorpb.MethodOptions_NO_SIDE_EFFECTS,
		},
		{
			name:    "feature catalog GET is side-effect free",
			file:    discoveryv1.File_chatto_discovery_v1_server_proto,
			service: "ServerDiscoveryService",
			method:  "ListFeatures",
			want:    descriptorpb.MethodOptions_NO_SIDE_EFFECTS,
		},
		{
			name:    "delete avatar is idempotent",
			file:    apiv1.File_chatto_api_v1_user_service_proto,
			service: "UserService",
			method:  "DeleteAvatar",
			want:    descriptorpb.MethodOptions_IDEMPOTENT,
		},
		{
			name:    "delete custom status is idempotent",
			file:    apiv1.File_chatto_api_v1_account_proto,
			service: "MyAccountService",
			method:  "DeleteCustomStatus",
			want:    descriptorpb.MethodOptions_IDEMPOTENT,
		},
		{
			name:    "update notification occurrence is idempotent",
			file:    apiv1.File_chatto_api_v1_notifications_proto,
			service: "NotificationService",
			method:  "MarkNotificationRead",
			want:    descriptorpb.MethodOptions_IDEMPOTENT,
		},
		{
			name:    "unsubscribe push is idempotent",
			file:    apiv1.File_chatto_api_v1_push_notifications_proto,
			service: "PushNotificationService",
			method:  "Unsubscribe",
			want:    descriptorpb.MethodOptions_IDEMPOTENT,
		},
		{
			name:    "authenticated server read remains unannotated",
			file:    apiv1.File_chatto_api_v1_server_state_proto,
			service: "ServerService",
			method:  "GetMotd",
			want:    descriptorpb.MethodOptions_IDEMPOTENCY_UNKNOWN,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			service := test.file.Services().ByName(test.service)
			if service == nil {
				t.Fatalf("service %q not found", test.service)
			}
			method := service.Methods().ByName(test.method)
			if method == nil {
				t.Fatalf("method %q not found", test.method)
			}
			options, ok := method.Options().(*descriptorpb.MethodOptions)
			if !ok {
				t.Fatalf("method options type = %T", method.Options())
			}
			if got := options.GetIdempotencyLevel(); got != test.want {
				t.Fatalf("idempotency level = %v, want %v", got, test.want)
			}
		})
	}
}

func TestOnlySideEffectFreeRPCsAcceptGET(t *testing.T) {
	serverPath, serverHandler := apiv1connect.NewServerServiceHandler(apiv1connect.UnimplementedServerServiceHandler{})
	pushPath, pushHandler := apiv1connect.NewPushNotificationServiceHandler(apiv1connect.UnimplementedPushNotificationServiceHandler{})
	tests := []struct {
		name      string
		path      string
		procedure string
		handler   http.Handler
	}{
		{name: "unannotated read", path: serverPath, procedure: apiv1connect.ServerServiceGetMotdProcedure, handler: serverHandler},
		{name: "idempotent mutation", path: pushPath, procedure: apiv1connect.PushNotificationServiceUnsubscribeProcedure, handler: pushHandler},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			mux := http.NewServeMux()
			mux.Handle(test.path, test.handler)
			req := httptest.NewRequest(http.MethodGet, test.procedure+"?connect=v1&encoding=json&message=%7B%7D", nil)
			resp := httptest.NewRecorder()
			mux.ServeHTTP(resp, req)
			if resp.Code != http.StatusMethodNotAllowed {
				t.Fatalf("status = %d, want %d", resp.Code, http.StatusMethodNotAllowed)
			}
		})
	}
}

func TestDiscoveryResponseETagChangesWithResponse(t *testing.T) {
	first, err := discoveryResponseETag(&discoveryv1.GetServerResponse{
		Profile: &apiv1.ServerPublicProfile{Name: "First"},
	})
	if err != nil {
		t.Fatalf("first ETag: %v", err)
	}
	second, err := discoveryResponseETag(&discoveryv1.GetServerResponse{
		Profile: &apiv1.ServerPublicProfile{Name: "Second"},
	})
	if err != nil {
		t.Fatalf("second ETag: %v", err)
	}
	if first == second {
		t.Fatalf("ETag did not change: %q", first)
	}
}

func TestIfNoneMatch(t *testing.T) {
	const etag = `"current"`
	tests := []struct {
		name   string
		header string
		want   bool
	}{
		{name: "empty", header: "", want: false},
		{name: "exact", header: etag, want: true},
		{name: "weak", header: `W/"current"`, want: true},
		{name: "lowercase weak", header: `w/"current"`, want: true},
		{name: "list", header: `"stale", W/"current"`, want: true},
		{name: "wildcard", header: "*", want: true},
		{name: "different", header: `"stale"`, want: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := ifNoneMatch(test.header, etag); got != test.want {
				t.Fatalf("ifNoneMatch(%q) = %v, want %v", test.header, got, test.want)
			}
		})
	}
}
