package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// applyAuthProviderEnv owns the manually indexed provider environment format
// and its precedence over the deprecated single-provider OIDC variables. Keep
// this compatibility translation at the load boundary so the rest of the
// package only sees the canonical AuthConfig.Providers representation.
func applyAuthProviderEnv(cfg *ChattoConfig) error {
	providers, err := indexedEnv("CHATTO_AUTH_PROVIDERS_", "provider", applyAuthProviderEnvField)
	if err != nil {
		return err
	}
	legacyOIDCEnabled := strings.TrimSpace(os.Getenv("CHATTO_AUTH_OIDC_ENABLED"))

	if providers != nil {
		if legacyOIDCEnabled != "" {
			return fmt.Errorf("CHATTO_AUTH_PROVIDERS_* cannot be combined with legacy CHATTO_AUTH_OIDC_ENABLED")
		}
		cfg.Auth.Providers = providers
		return nil
	}

	if legacyOIDCEnabled == "" {
		return nil
	}
	enabled, err := strconv.ParseBool(legacyOIDCEnabled)
	if err != nil {
		return fmt.Errorf("CHATTO_AUTH_OIDC_ENABLED must be a boolean")
	}
	if !enabled {
		cfg.Auth.Providers = nil
		return nil
	}
	label := os.Getenv("CHATTO_AUTH_OIDC_LABEL")
	if label == "" {
		label = "Chatto Hub"
	}
	cfg.Auth.Providers = []AuthProviderConfig{{
		ID:           "oidc",
		Type:         AuthProviderTypeOpenIDConnect,
		Label:        label,
		IssuerURL:    os.Getenv("CHATTO_AUTH_OIDC_ISSUER_URL"),
		ClientID:     os.Getenv("CHATTO_AUTH_OIDC_CLIENT_ID"),
		ClientSecret: os.Getenv("CHATTO_AUTH_OIDC_CLIENT_SECRET"),
	}}
	return nil
}

func applyAuthProviderEnvField(provider *AuthProviderConfig, name, field, value string) (bool, error) {
	switch field {
	case "ID":
		provider.ID = value
	case "TYPE":
		provider.Type = value
	case "LABEL":
		provider.Label = value
	case "CLIENT_ID":
		provider.ClientID = value
	case "CLIENT_SECRET":
		provider.ClientSecret = value
	case "TOKEN_ENDPOINT_AUTH_METHOD":
		provider.TokenEndpointAuthMethod = value
	case "ISSUER_URL":
		provider.IssuerURL = value
	case "SCOPES":
		provider.Scopes = splitCommaSeparatedEnv(value)
	case "REQUEST_EMAIL":
		requestEmail, err := strconv.ParseBool(value)
		if err != nil {
			return true, fmt.Errorf("%s must be a boolean", name)
		}
		provider.RequestEmail = &requestEmail
	case "ALLOWED_GROUPS", "MATCH_EMAIL_DOMAINS":
		// An empty value, for example from an unset deployment template value,
		// would remove the restriction and allow every provider user.
		values := splitCommaSeparatedEnv(value)
		if len(values) == 0 {
			return true, fmt.Errorf("%s must list at least one value", name)
		}
		if field == "MATCH_EMAIL_DOMAINS" {
			provider.MatchEmailDomains = values
		} else {
			provider.AllowedGroups = values
		}
	case "GROUPS_CLAIM":
		provider.GroupsClaim = value
	case "USERNAME_CLAIM":
		provider.UsernameClaim = value
	case "MATCH_BY_VERIFIED_EMAIL", "MANAGE_USERNAMES", "UPDATE_USERNAMES", "MANAGE_DISPLAY_NAMES", "UPDATE_DISPLAY_NAMES", "ALLOW_UNLINKING":
		flag, err := strconv.ParseBool(value)
		if err != nil {
			return true, fmt.Errorf("%s must be a boolean", name)
		}
		switch field {
		case "MATCH_BY_VERIFIED_EMAIL":
			provider.MatchByVerifiedEmail = flag
		case "MANAGE_USERNAMES":
			provider.ManageUsernames = flag
		case "UPDATE_USERNAMES":
			provider.UpdateUsernames = flag
		case "MANAGE_DISPLAY_NAMES":
			provider.ManageDisplayNames = flag
		case "UPDATE_DISPLAY_NAMES":
			provider.UpdateDisplayNames = flag
		case "ALLOW_UNLINKING":
			provider.AllowUnlinking = &flag
		}
	case "GROUP_ROLES":
		provider.GroupRoles = value
	case "AUTO_PROVISION":
		autoProvision, err := strconv.ParseBool(value)
		if err != nil {
			return true, fmt.Errorf("%s must be a boolean", name)
		}
		provider.AutoProvision = &autoProvision
	default:
		return false, nil
	}
	return true, nil
}

func splitCommaSeparatedEnv(value string) []string {
	parts := strings.Split(value, ",")
	result := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			result = append(result, part)
		}
	}
	return result
}
