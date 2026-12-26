package connectapi

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"strings"

	"connectrpc.com/connect"
	"github.com/Masterminds/semver"
	"github.com/chattocorp/chatto/cli/internal/i18n"
	discoveryv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/discovery/v1"
	"golang.org/x/text/language"
)

// ListFeatures keeps the growing catalog out of bootstrap discovery. Filters
// affect only the response; they never change connection or permission policy.
func (s *serverDiscoveryService) ListFeatures(ctx context.Context, req *connect.Request[discoveryv1.ListFeaturesRequest]) (*connect.Response[discoveryv1.ListFeaturesResponse], error) {
	var after *semver.Version
	if req.Msg.IntroducedAfterVersion != nil {
		value := req.Msg.GetIntroducedAfterVersion()
		parsed, err := parseFeatureRelease(value)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("introduced_after_version must be a full Semantic Version"))
		}
		after = parsed
	}
	response := &discoveryv1.ListFeaturesResponse{}
	for _, feature := range serverFeatureCatalog(req.Msg.GetLocale()) {
		if after != nil {
			introduced, err := semver.NewVersion(feature.IntroducedVersion)
			if err != nil {
				return nil, connectInternalError(fmt.Errorf("invalid feature release: %w", err))
			}
			if !introduced.GreaterThan(after) {
				continue
			}
		}
		response.Features = append(response.Features, feature)
	}
	if callInfo, ok := connect.CallInfoForHandlerContext(ctx); ok && callInfo.HTTPMethod() == http.MethodGet {
		etag, err := discoveryResponseETag(response)
		if err != nil {
			return nil, connectInternalError(err)
		}
		headers := http.Header{"Cache-Control": []string{discoveryCacheControl}, "Etag": []string{etag}}
		if ifNoneMatch(callInfo.RequestHeader().Get("If-None-Match"), etag) {
			return nil, connect.NewNotModifiedError(headers)
		}
		maps.Copy(callInfo.ResponseHeader(), headers)
	}
	return connect.NewResponse(response), nil
}

// The pinned semver parser accepts abbreviated releases and numeric prerelease
// identifiers with leading zeroes. The public filter requires strict SemVer.
func parseFeatureRelease(value string) (*semver.Version, error) {
	parsed, err := semver.NewVersion(value)
	if err != nil {
		return nil, err
	}
	if parsed.String() != value {
		return nil, errors.New("non-canonical version")
	}
	for part := range strings.SplitSeq(parsed.Prerelease(), ".") {
		if len(part) > 1 && part[0] == '0' && strings.Trim(part, "0123456789") == "" {
			return nil, errors.New("numeric prerelease identifier has a leading zero")
		}
	}
	return parsed, nil
}

// serverFeatureCatalog returns fresh messages for the advisory features in
// display order. Each ID selects a name and description in the shared catalog.
func serverFeatureCatalog(locale string) []*discoveryv1.ServerFeature {
	features := []*discoveryv1.ServerFeature{
		{Id: "threadViews", IntroducedVersion: "0.5.0-beta.16"},
		{Id: "independentSlowMode", IntroducedVersion: "0.5.0-beta.18"},
		{Id: "backgroundJobs", IntroducedVersion: "0.6.0-beta.0"},
		{Id: "shieldRoleSelection", IntroducedVersion: "0.6.0-beta.0"},
		{Id: "shieldPermissionPreview", IntroducedVersion: "0.6.1"},
		{Id: "incomingCallAlerts", IntroducedVersion: "0.6.1"},
		{Id: "allSessionsSignOut", IntroducedVersion: "0.7.0-beta.0"},
		{Id: "defaultRooms", IntroducedVersion: "0.7.0-beta.0"},
		{Id: "roomFormats", IntroducedVersion: "0.7.0-beta.0"},
		{Id: "privateRooms", IntroducedVersion: "0.7.0-beta.0"},
		{Id: "privateRoomHistory", IntroducedVersion: "0.7.0-beta.0"},
		{Id: "markServerRead", IntroducedVersion: "0.7.0-beta.0"},
		{Id: "markThreadsRead", IntroducedVersion: "0.7.0-beta.0"},
		{Id: "messageReports", IntroducedVersion: "0.7.0-beta.0"},
		{Id: "pendingInvitees", IntroducedVersion: "0.7.0-beta.0"},
		{Id: "customEmoji", IntroducedVersion: "0.7.0-beta.0"},
		{Id: "messageUI", IntroducedVersion: "0.7.0-beta.0"},
		{Id: "messageUIForms", IntroducedVersion: "0.7.0-beta.0"},
		{Id: "roomGroupLayout", IntroducedVersion: "0.7.0-beta.0"},
		{Id: "directUploads", IntroducedVersion: "0.7.0-beta.0"},
	}
	catalog := i18n.Default()
	locales := featureCatalogLocales(locale)
	for _, feature := range features {
		key := "features." + feature.Id
		for _, candidate := range locales {
			name, hasName := catalog.LookupText(candidate, key+".name")
			description, hasDescription := catalog.LookupText(candidate, key+".description")
			if hasName && hasDescription {
				feature.Name = name
				feature.Description = description
				break
			}
		}
	}
	return features
}

// featureLocaleAliases map the original ListFeatures locales to their shared
// catalogs. zh-Hant has a sparse override and uses zh-TW for other features.
var featureLocaleAliases = map[string]string{
	"cs":      "cs-CZ",
	"de":      "de-DE",
	"es":      "es-ES",
	"et":      "et-EE",
	"fr":      "fr-FR",
	"he":      "he-IL",
	"it":      "it-IT",
	"ja":      "ja-JP",
	"lv":      "lv-LV",
	"nb":      "nb-NO",
	"nl":      "nl-NL",
	"pl":      "pl-PL",
	"pt":      "pt-PT",
	"ru":      "ru-RU",
	"sv":      "sv-SE",
	"tr":      "tr-TR",
	"uk":      "uk-UA",
	"zh":      "zh-CN",
	"zh-Hant": "zh-TW",
}

// featureCatalogLocales follows the ListFeatures request tag and its parents.
// Invalid tags and missing feature text fall back to British English.
func featureCatalogLocales(locale string) []string {
	tag, err := language.Parse(locale)
	if err != nil {
		return []string{i18n.BaseLocale}
	}
	var locales []string
	for tag != language.Und {
		candidate := tag.String()
		if candidate == i18n.BaseLocale {
			break
		}
		locales = append(locales, candidate)
		if alias := featureLocaleAliases[candidate]; alias != "" {
			locales = append(locales, alias)
		}
		tag = tag.Parent()
	}
	return append(locales, i18n.BaseLocale)
}
