package connectapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"strings"

	"connectrpc.com/connect"
	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/core/neighborhood"
	"github.com/chattocorp/chatto/cli/internal/core/remoteimage"
	apiv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/api/v1"
	cachestatev1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/cache_state/v1"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	discoveryv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/discovery/v1"
	"google.golang.org/protobuf/proto"
)

const discoveryCacheControl = "public, no-cache"

type serverDiscoveryService struct {
	api *API
}

type serverProfileOptions struct {
	tolerateErrors bool
}

func (s *serverDiscoveryService) GetServer(ctx context.Context, _ *connect.Request[discoveryv1.GetServerRequest]) (*connect.Response[discoveryv1.GetServerResponse], error) {
	profile, err := s.api.serverProfile(ctx, serverProfileOptions{tolerateErrors: true})
	if err != nil {
		return nil, err
	}
	setupRequired := false
	if s.api.core != nil {
		setupRequired, err = s.api.core.SetupRequired(ctx)
		if err != nil {
			return nil, connectInternalError(err)
		}
	}
	// Discovery reports the local projection as a UI hint. Account creation
	// independently catches up and checks admission under OCC.
	admission := evtv1.RegistrationAdmission_REGISTRATION_ADMISSION_OPEN
	if s.api.core != nil {
		admission = s.api.core.ConfigModel().RegistrationAdmission()
	}
	directLoginEnabled := s.api.config.Auth.DirectLoginOrDefault()
	response := &discoveryv1.GetServerResponse{
		Profile:       profile,
		SetupRequired: setupRequired,
		Login: &apiv1.ServerLogin{
			DirectRegistrationEnabled: s.api.config.Auth.DirectRegistrationEnabled() && !setupRequired,
			DirectLoginEnabled:        &directLoginEnabled,
			Providers:                 apiAuthProviders(s.api.config.Auth.PublicProviders()),
			AuthorizeUrl:              "/oauth/authorize",
			AccountCreationPolicy:     apiAccountCreationPolicy(admission),
		},
	}
	if callInfo, ok := connect.CallInfoForHandlerContext(ctx); ok && callInfo.HTTPMethod() == http.MethodGet {
		etag, err := discoveryResponseETag(response)
		if err != nil {
			return nil, connectInternalError(fmt.Errorf("marshal discovery response for ETag: %w", err))
		}
		cacheHeaders := http.Header{
			"Cache-Control": []string{discoveryCacheControl},
			"Etag":          []string{etag},
		}
		if ifNoneMatch(callInfo.RequestHeader().Get("If-None-Match"), etag) {
			return nil, connect.NewNotModifiedError(cacheHeaders)
		}
		maps.Copy(callInfo.ResponseHeader(), cacheHeaders)
	}
	return connect.NewResponse(response), nil
}

// serverFeatureCatalog describes product features implemented by this server
// build. Return fresh messages for each response. These entries do not depend
// on viewer permissions or server settings and never restrict connections.
func serverFeatureCatalog(locale string) []*discoveryv1.ServerFeature {
	features := []*discoveryv1.ServerFeature{
		{
			Id:                "threadViews",
			Name:              "Separate thread views",
			Description:       "View followed threads separately from threads you started.",
			IntroducedVersion: "0.5.0-beta.16",
		},
		{
			Id:                "independentSlowMode",
			Name:              "Independent slow mode",
			Description:       "Use separate cooldowns for channel messages and thread replies.",
			IntroducedVersion: "0.5.0-beta.18",
		},
		{
			Id:                "backgroundJobs",
			Name:              "Background jobs",
			Description:       "Inspect background jobs and retry failed jobs in server settings.",
			IntroducedVersion: "0.6.0-beta.0",
		},
		{
			Id:                "shieldRoleSelection",
			Name:              "Shield Mode role selection",
			Description:       "Choose which protected roles to activate for 15 minutes.",
			IntroducedVersion: "0.6.0-beta.0",
		},
		{
			Id:                "shieldPermissionPreview",
			Name:              "Shield Mode in Settings",
			Description:       "See which Settings pages you can open by activating protected roles.",
			IntroducedVersion: "0.6.1",
		},
		{
			Id:                "incomingCallAlerts",
			Name:              "Incoming call alerts",
			Description:       "Choose how direct calls and room calls notify you.",
			IntroducedVersion: "0.6.1",
		},
		{
			Id:                "allSessionsSignOut",
			Name:              "Sign out of all devices",
			Description:       "End all sessions and app authorizations for your account on this server.",
			IntroducedVersion: "0.7.0-beta.0",
		},
		{
			Id:                "roomFormats",
			Name:              "Room formats",
			Description:       "Organize channel rooms around chat or calls.",
			IntroducedVersion: "0.7.0-beta.0",
		},
		{
			Id:                "privateRooms",
			Name:              "Private rooms",
			Description:       "Create rooms that require an invitation or a manager add.",
			IntroducedVersion: "0.7.0-beta.0",
		},
		{
			Id:                "privateRoomHistory",
			Name:              "Private room history",
			Description:       "Choose whether new private-room members can read earlier conversations.",
			IntroducedVersion: "0.7.0-beta.0",
		},
	}
	for _, feature := range features {
		if text, ok := featureTranslation(locale, feature.Id); ok {
			feature.Name = text.Name
			feature.Description = text.Description
		}
	}
	return features
}

func (s *serverDiscoveryService) ListNeighbors(ctx context.Context, _ *connect.Request[discoveryv1.ListNeighborsRequest]) (*connect.Response[discoveryv1.ListNeighborsResponse], error) {
	neighbors := s.api.core.ConfigModel().ListNeighbors()
	origins := make([]string, 0, len(neighbors))
	for _, neighbor := range neighbors {
		origins = append(origins, neighbor.Origin)
	}
	response := &discoveryv1.ListNeighborsResponse{Origins: origins}
	if callInfo, ok := connect.CallInfoForHandlerContext(ctx); ok && callInfo.HTTPMethod() == http.MethodGet {
		etag, err := discoveryResponseETag(response)
		if err != nil {
			return nil, connectInternalError(fmt.Errorf("marshal Neighbor discovery response for ETag: %w", err))
		}
		cacheHeaders := http.Header{"Cache-Control": []string{discoveryCacheControl}, "Etag": []string{etag}}
		if ifNoneMatch(callInfo.RequestHeader().Get("If-None-Match"), etag) {
			return nil, connect.NewNotModifiedError(cacheHeaders)
		}
		maps.Copy(callInfo.ResponseHeader(), cacheHeaders)
	}
	return connect.NewResponse(response), nil
}

// neighborhoodImageURL returns the signed remote image path of one
// Neighborhood profile image, or nil when there is no usable image. Records
// from older versions can hold a relative source URL, so the URL resolves
// against the origin of the record.
func (s *serverDiscoveryService) neighborhoodImageURL(origin string, image *cachestatev1.NeighborhoodImage, preset remoteimage.Preset) *string {
	if image.GetSourceUrl() == "" {
		return nil
	}
	sourceURL, ok := neighborhood.ResolveImageURL(origin, image.GetSourceUrl())
	if !ok {
		return nil
	}
	return new(s.api.core.RemoteImagePath(preset, sourceURL))
}

func (s *serverDiscoveryService) ListNeighborhoodServers(ctx context.Context, _ *connect.Request[discoveryv1.ListNeighborhoodServersRequest]) (*connect.Response[discoveryv1.ListNeighborhoodServersResponse], error) {
	directory, err := s.api.core.NeighborhoodDirectory(ctx)
	if err != nil {
		return nil, connectInternalError(err)
	}
	response := &discoveryv1.ListNeighborhoodServersResponse{
		Servers:     make([]*discoveryv1.NeighborhoodServer, 0, len(directory.GetServers())),
		RefreshedAt: directory.GetRefreshedAt(),
	}
	// Image URLs are server-relative remote image paths, so they always name
	// the origin that the client called, also one that the server does not
	// configure. A client accepts a cached image only from the server that it
	// called.
	for _, record := range directory.GetServers() {
		profile := &apiv1.ServerPublicProfile{Name: record.GetName(), Version: record.GetVersion()}
		if description := record.GetDescription(); description != "" {
			profile.Description = new(description)
		}
		profile.LogoUrl = s.neighborhoodImageURL(record.GetOrigin(), record.GetLogo(), remoteimage.PresetAvatar)
		profile.BannerUrl = s.neighborhoodImageURL(record.GetOrigin(), record.GetBanner(), remoteimage.PresetBanner)
		response.Servers = append(response.Servers, &discoveryv1.NeighborhoodServer{
			Origin:               record.GetOrigin(),
			Profile:              profile,
			DirectNeighbor:       record.GetDirectNeighbor(),
			RecommendedByOrigins: record.GetRecommendedByOrigins(),
		})
	}
	if callInfo, ok := connect.CallInfoForHandlerContext(ctx); ok && callInfo.HTTPMethod() == http.MethodGet {
		etag, err := discoveryResponseETag(response)
		if err != nil {
			return nil, connectInternalError(fmt.Errorf("marshal Neighborhood discovery response for ETag: %w", err))
		}
		cacheHeaders := http.Header{"Cache-Control": []string{discoveryCacheControl}, "Etag": []string{etag}}
		if ifNoneMatch(callInfo.RequestHeader().Get("If-None-Match"), etag) {
			return nil, connect.NewNotModifiedError(cacheHeaders)
		}
		maps.Copy(callInfo.ResponseHeader(), cacheHeaders)
	}
	return connect.NewResponse(response), nil
}

func apiAccountCreationPolicy(policy evtv1.RegistrationAdmission) apiv1.AccountCreationPolicy {
	switch policy {
	case evtv1.RegistrationAdmission_REGISTRATION_ADMISSION_UNSPECIFIED, evtv1.RegistrationAdmission_REGISTRATION_ADMISSION_OPEN:
		return apiv1.AccountCreationPolicy_ACCOUNT_CREATION_POLICY_OPEN
	case evtv1.RegistrationAdmission_REGISTRATION_ADMISSION_INVITE_ONLY:
		return apiv1.AccountCreationPolicy_ACCOUNT_CREATION_POLICY_INVITE_ONLY
	default:
		return apiv1.AccountCreationPolicy_ACCOUNT_CREATION_POLICY_UNSPECIFIED
	}
}

func discoveryResponseETag(response proto.Message) (string, error) {
	data, err := (proto.MarshalOptions{Deterministic: true}).Marshal(response)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return `"` + hex.EncodeToString(sum[:]) + `"`, nil
}

// ifNoneMatch applies the weak comparison required for If-None-Match. It
// accepts wildcard and comma-separated validators emitted by HTTP caches.
func ifNoneMatch(headerValue, etag string) bool {
	for candidate := range strings.SplitSeq(headerValue, ",") {
		candidate = strings.TrimSpace(candidate)
		if candidate == "*" || candidate == etag {
			return true
		}
		if len(candidate) >= 2 && strings.EqualFold(candidate[:2], "W/") && strings.TrimSpace(candidate[2:]) == etag {
			return true
		}
	}
	return false
}

func (a *API) effectiveServerName() string {
	if a.core != nil && a.core.ConfigModel() != nil {
		return a.core.ConfigModel().GetEffectiveServerName()
	}
	return "Chatto"
}

func (a *API) serverProfile(ctx context.Context, options serverProfileOptions) (*apiv1.ServerPublicProfile, error) {
	profile := &apiv1.ServerPublicProfile{Name: a.effectiveServerName(), Version: a.version}

	if a.core != nil && a.core.ConfigModel() != nil {
		cm := a.core.ConfigModel()
		if welcome := cm.GetEffectiveWelcomeMessage(); welcome != "" {
			profile.WelcomeMessage = new(welcome)
		}
		if cfg := cm.GetServerConfig(); cfg != nil && cfg.GetDescription() != "" {
			profile.Description = new(cfg.GetDescription())
		}
	}

	if a.core != nil {
		bw, bh := 1200, 630
		if u, err := a.core.GetServerBannerURL(ctx, &bw, &bh, "cover"); err != nil {
			if !options.tolerateErrors {
				return nil, err
			}
		} else if u != "" {
			profile.BannerUrl = new(a.absolutizeServerURL(ctx, u))
		}
		lw, lh := 256, 256
		if u, err := a.core.GetServerLogoURL(ctx, &lw, &lh, "cover"); err != nil {
			if !options.tolerateErrors {
				return nil, err
			}
		} else if u != "" {
			profile.LogoUrl = new(a.absolutizeServerURL(ctx, u))
		}
	}

	return profile, nil
}

func apiAuthProviders(providers []config.AuthProviderConfig) []*apiv1.ProviderMetadata {
	result := make([]*apiv1.ProviderMetadata, 0, len(providers))
	for _, provider := range providers {
		result = append(result, apiProviderMetadata(provider))
	}
	return result
}

func apiProviderMetadata(provider config.AuthProviderConfig) *apiv1.ProviderMetadata {
	autoProvision := provider.AutoProvisionOrDefault()
	metadata := &apiv1.ProviderMetadata{
		Id:            provider.ID,
		Type:          provider.Type,
		Label:         provider.LabelOrDefault(),
		LoginUrl:      "/auth/providers/" + url.PathEscape(provider.ID),
		AutoProvision: &autoProvision,
	}
	if provider.Type == config.AuthProviderTypeOpenIDConnect {
		metadata.IssuerUrl = &provider.IssuerURL
	}
	return metadata
}

// absolutizeMediaURL converts a server-relative attachment, HLS, or
// link-preview URL to an absolute URL like absolutizeServerURL. Without
// webserver.url, it keeps the server-relative path, as these URLs were before
// core stopped adding an origin. The direct request scheme can be wrong behind
// a TLS-terminating proxy, and media players reject mixed content.
func (a *API) absolutizeMediaURL(ctx context.Context, mediaURL string) string {
	if a.config.Webserver.URL == "" {
		return mediaURL
	}
	return a.absolutizeServerURL(ctx, mediaURL)
}

// absolutizeServerURL converts a server-relative path to an absolute URL. It
// prefers the request base URL, so a client that uses a configured hostname
// alias receives URLs on that alias. Without a request base URL, it uses
// webserver.url. Avatars and server branding use it, so they are absolute even
// without webserver.url; clients and neighbor servers use them as is.
func (a *API) absolutizeServerURL(ctx context.Context, value string) string {
	if value == "" || strings.HasPrefix(value, "http://") || strings.HasPrefix(value, "https://") {
		return value
	}
	if requestBaseURL := requestBaseURLFromContext(ctx); requestBaseURL != "" {
		return requestBaseURL + value
	}
	return a.canonicalServerURL(value)
}

// canonicalServerURL converts a server-relative path to an absolute URL on the
// webserver.url origin and ignores the request origin. Use it for URLs that
// other users receive, such as call participant metadata, so one client's
// hostname alias does not leak to them. Without webserver.url, it returns the
// value unchanged.
func (a *API) canonicalServerURL(value string) string {
	if value == "" || strings.HasPrefix(value, "http://") || strings.HasPrefix(value, "https://") {
		return value
	}
	if a.config.Webserver.URL != "" {
		base, err := url.Parse(a.config.Webserver.URL)
		if err == nil && base.Scheme != "" && base.Host != "" {
			return base.Scheme + "://" + base.Host + value
		}
	}
	return value
}
