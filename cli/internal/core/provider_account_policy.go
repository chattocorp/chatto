package core

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/rivo/uniseg"

	"github.com/chattocorp/chatto/cli/internal/config"
	"github.com/chattocorp/chatto/cli/internal/evtstream"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/cli/internal/readmodel"
)

// ErrUsernameManaged reports that a linked provider controls username editing.
var ErrUsernameManaged = errors.New("username is managed by a sign-in provider")

// ErrDisplayNameManaged reports that a linked provider controls display-name editing.
var ErrDisplayNameManaged = errors.New("display name is managed by a sign-in provider")

// ErrProviderUsernameUnavailable identifies a provider configuration or naming
// conflict that prevents managed account creation.
var ErrProviderUsernameUnavailable = errors.New("provider username cannot be assigned; contact the server operator")

// ErrExternalIdentityUnlinkDisabled reports an operator restriction on self-service.
var ErrExternalIdentityUnlinkDisabled = errors.New("disconnecting this sign-in provider is disabled")

// providerMatchesIdentity uses the issuer namespace. A legacy hash-only OIDC
// link cannot identify its provider, so OIDC restrictions apply conservatively
// until a verified sign-in completes its metadata.
func providerMatchesIdentity(provider config.AuthProviderConfig, identity ExternalIdentity) bool {
	if identity.Issuer == "" {
		if identity.ProviderType == config.AuthProviderTypeOpenIDConnect {
			return provider.Type == config.AuthProviderTypeOpenIDConnect
		}
		return identity.ProviderID == provider.ID
	}
	issuer := provider.ID
	if provider.Type == config.AuthProviderTypeOpenIDConnect {
		issuer = provider.IssuerURL
	}
	return issuer == identity.Issuer
}

// providerManaged reports whether a provider that a linked identity of userID
// matches has the policy that managed selects. It reads the current projection;
// callers wait for it or run inside the user OCC guard.
func (c *ChattoCore) providerManaged(userID string, managed func(config.AuthProviderConfig) bool) bool {
	for _, identity := range c.userModel.externalIdentities(userID) {
		for _, provider := range c.config.AuthProviders {
			if managed(provider) && providerMatchesIdentity(provider, identity) {
				return true
			}
		}
	}
	return false
}

func manageUsernames(provider config.AuthProviderConfig) bool { return provider.ManageUsernames }

func manageDisplayNames(provider config.AuthProviderConfig) bool { return provider.ManageDisplayNames }

func (c *ChattoCore) usernameManaged(userID string) bool {
	return c.providerManaged(userID, manageUsernames)
}

func (c *ChattoCore) displayNameManaged(userID string) bool {
	return c.providerManaged(userID, manageDisplayNames)
}

// UsernameManaged returns the effective local-edit restriction after catching
// up account links. Mutations must recheck it under the user OCC guard.
func (c *ChattoCore) UsernameManaged(ctx context.Context, userID string) (bool, error) {
	return c.providerManagedCurrent(ctx, userID, "username policy", manageUsernames)
}

// DisplayNameManaged returns the effective local display-name edit restriction
// after catching up account links. Mutations must recheck it under the user OCC
// guard. Operators can still change a managed display name.
func (c *ChattoCore) DisplayNameManaged(ctx context.Context, userID string) (bool, error) {
	return c.providerManagedCurrent(ctx, userID, "display name policy", manageDisplayNames)
}

func (c *ChattoCore) providerManagedCurrent(ctx context.Context, userID, purpose string, managed func(config.AuthProviderConfig) bool) (bool, error) {
	if err := c.userModel.waitForUsersCurrent(ctx, purpose, evtstream.UserSubjectFilter()); err != nil {
		return false, err
	}
	user, err := c.GetUser(ctx, userID)
	if err != nil {
		return false, err
	}
	// Bot profile edits remain independent of human sign-in policies.
	if user.GetIsBot() {
		return false, nil
	}
	// The read proved that userID is the ID of a projected user, so it can go
	// into a subject now.
	if err := c.userModel.waitForUserAuthSubjectsCurrent(ctx, purpose, userExternalIdentityAuthSubjects(userID)...); err != nil {
		return false, err
	}
	return c.providerManaged(userID, managed), nil
}

// IdentityUnlinkDisabled reports the configured self-service restriction. It
// does not check whether another usable sign-in method remains.
func (c *ChattoCore) IdentityUnlinkDisabled(identity ExternalIdentity) bool {
	for _, provider := range c.config.AuthProviders {
		if provider.AllowUnlinking != nil && !*provider.AllowUnlinking && providerMatchesIdentity(provider, identity) {
			return true
		}
	}
	return false
}

var repeatedLoginSeparators = regexp.MustCompile(`[._-]{2,}`)

// NormalizeProviderUsername trims surrounding whitespace and lowercases the
// name. It keeps only the first separator in each run and removes separators
// from both ends.
func NormalizeProviderUsername(username string) string {
	name := strings.ToLower(strings.TrimSpace(username))
	name = repeatedLoginSeparators.ReplaceAllStringFunc(name, func(run string) string {
		return run[:1]
	})
	return strings.Trim(name, LoginSeparators)
}

// ProviderUsernameManaged returns the current creation policy for a provider.
func (c *ChattoCore) ProviderUsernameManaged(providerID string) bool {
	for _, provider := range c.config.AuthProviders {
		if provider.ID == providerID {
			return provider.ManageUsernames
		}
	}
	return false
}

// ProviderDisplayNameManaged returns the current creation policy for a provider.
func (c *ChattoCore) ProviderDisplayNameManaged(providerID string) bool {
	for _, provider := range c.config.AuthProviders {
		if provider.ID == providerID {
			return provider.ManageDisplayNames
		}
	}
	return false
}

// ProviderDisplayName returns the first candidate that is a valid display name
// after normalization. A candidate longer than MaxDisplayNameLength is cut at
// a grapheme-cluster boundary, so that a long provider name stays usable.
// It removes a trailing address in angle brackets or parentheses and skips
// candidates that still contain an address. Check before truncation to avoid
// publishing a partial address.
// It returns "" when no candidate is valid. Callers pass the provider's display
// name before its username or handle.
func ProviderDisplayName(candidates ...string) string {
	for _, candidate := range candidates {
		candidate = providerEmailSuffix.ReplaceAllString(NormalizeDisplayName(candidate), "")
		if providerEmail.MatchString(candidate) {
			continue
		}
		name := truncateGraphemes(NormalizeDisplayName(candidate), MaxDisplayNameLength)
		name = NormalizeDisplayName(name)
		if name != "" && ValidateDisplayName(name) == nil {
			return name
		}
	}
	return ""
}

// Require text on both sides of @ to preserve "@alice" and "Alice @ Work".
// Include private provider domains without a dot.
const providerEmailPattern = `[^\s\p{Z}<>@()]+@[^\s\p{Z}<>@()]+`

var (
	providerEmail       = regexp.MustCompile(providerEmailPattern)
	providerEmailSuffix = regexp.MustCompile(`(<` + providerEmailPattern + `>|\(` + providerEmailPattern + `\))$`)
)

// truncateGraphemes returns the longest prefix of s that has at most limit
// code points and ends at a grapheme-cluster boundary.
func truncateGraphemes(s string, limit int) string {
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	end, runes := 0, 0
	state := -1
	rest := s
	for len(rest) > 0 {
		var cluster string
		cluster, rest, _, state = uniseg.FirstGraphemeClusterInString(rest, state)
		runes += utf8.RuneCountInString(cluster)
		if runes > limit {
			break
		}
		end += len(cluster)
	}
	return s[:end]
}

// SyncProviderDisplayName applies a verified provider display name at sign-in
// when manage_display_names and update_display_names are enabled. An empty or
// invalid name leaves the current name unchanged. Callers must authenticate
// the provider subject (issuer and subject) and select the name with
// ProviderDisplayName.
func (c *ChattoCore) SyncProviderDisplayName(ctx context.Context, userID, providerID, issuer, subject, name string) error {
	enabled := false
	for _, provider := range c.config.AuthProviders {
		if provider.ID == providerID {
			enabled = provider.ManageDisplayNames && provider.UpdateDisplayNames
		}
	}
	subjectHash := ExternalIdentityHash(issuer, subject)
	name = ProviderDisplayName(name)
	if !enabled || name == "" {
		return nil
	}
	if _, err := c.ExternalIdentitiesForUser(ctx, userID); err != nil {
		return err
	}
	user, err := c.GetUser(ctx, userID)
	if err != nil {
		return err
	}
	if user.GetDisplayName() == name {
		return nil
	}
	event := newEvent(SystemActorID, &evtv1.Event{Event: &evtv1.Event_UserDisplayNameChanged{
		UserDisplayNameChanged: &evtv1.UserDisplayNameChangedEvent{UserId: userID},
	}})
	encrypted, err := c.encryptUserPIIString(ctx, event.GetId(), userID, evtstream.EventUserDisplayNameChanged, "display_name", name)
	if err != nil {
		return fmt.Errorf("encrypt display name: %w", err)
	}
	event.GetUserDisplayNameChanged().EncryptedDisplayName = encrypted
	// Recheck the exact authenticated identity under the user guard, so a
	// concurrent unlink cannot let it write the name. Another linked identity
	// of the same provider does not count.
	_, err = c.appendUserEvent(ctx, userID, event, "", func() error {
		found := false
		for _, identity := range c.userModel.externalIdentities(userID) {
			found = found || identity.SubjectHash == subjectHash
		}
		if !found {
			return ErrExternalIdentityNotFound
		}
		current, err := c.GetUser(ctx, userID)
		if err != nil {
			return fmt.Errorf("user not found: %w", err)
		}
		if current.GetDisplayName() == name {
			return errDisplayNameUnchanged
		}
		return nil
	})
	if errors.Is(err, errDisplayNameUnchanged) {
		return nil
	}
	return err
}

// errDisplayNameUnchanged stops a provider sync whose name is already current.
var errDisplayNameUnchanged = errors.New("display name unchanged")

const maxProviderUsernameCandidates = 1000

// loginCandidate leaves room for the numeric collision suffix. It returns an
// empty string when the suffix leaves no room for a leading letter or digit.
func (c *ChattoCore) loginCandidate(base string, number int) string {
	return c.loginCandidateWithTrim(base, number, LoginSeparators)
}

func (c *ChattoCore) loginCandidateWithTrim(base string, number int, trim string) string {
	if number == 1 {
		return base
	}
	suffix := fmt.Sprintf("-%d", number)
	room := c.LoginLengthLimit() - len(suffix)
	if room < 1 {
		return ""
	}
	return strings.TrimRight(base[:min(len(base), room)], trim) + suffix
}

func (c *ChattoCore) validateProviderUsername(base string) error {
	if err := ValidateLogin(base, c.LoginLengthLimit()); err != nil {
		return err
	}
	if c.configModel.IsUsernameBlocked(base) || c.loginConflictsWithMentionHandle(base) {
		return ErrUsernameBlocked
	}
	return nil
}

// SuggestProviderUsername is a preview, not a reservation. Creation rechecks
// uniqueness atomically and can select the next suffix if the preview was taken.
func (c *ChattoCore) SuggestProviderUsername(base string) (string, error) {
	base = NormalizeProviderUsername(base)
	if err := c.validateProviderUsername(base); err != nil {
		return "", err
	}
	for number := 1; number <= maxProviderUsernameCandidates; number++ {
		candidate := c.loginCandidate(base, number)
		if candidate == "" {
			break
		}
		if c.IsLoginAvailable(candidate) {
			return candidate, nil
		}
	}
	return "", ErrLoginAlreadyTaken
}

// SyncProviderUsername applies a verified provider username at sign-in when
// enabled by configuration. Existing collision suffixes stay stable. Callers
// must authenticate the provider subject before calling this method.
func (c *ChattoCore) SyncProviderUsername(ctx context.Context, userID, providerID, base string) error {
	enabled := false
	var source config.AuthProviderConfig
	for _, provider := range c.config.AuthProviders {
		if provider.ID == providerID {
			enabled = provider.ManageUsernames && provider.UpdateUsernames
			source = provider
		}
	}
	if !enabled {
		return nil
	}
	if _, err := c.ExternalIdentitiesForUser(ctx, userID); err != nil {
		return err
	}
	check := func() error {
		for _, identity := range c.userModel.externalIdentities(userID) {
			if providerMatchesIdentity(source, identity) {
				return nil
			}
		}
		return ErrExternalIdentityNotFound
	}
	if err := check(); err != nil {
		return err
	}
	legacyBase := strings.ToLower(strings.TrimSpace(base))
	base = NormalizeProviderUsername(base)
	if err := c.validateProviderUsername(base); err != nil {
		return err
	}
	user, err := c.GetUser(ctx, userID)
	if err != nil {
		return err
	}
	for number := 1; number <= maxProviderUsernameCandidates; number++ {
		// Older servers trimmed only periods from a truncated base before adding a suffix.
		if user.Login == c.loginCandidate(base, number) ||
			user.Login == c.loginCandidateWithTrim(legacyBase, number, ".") {
			return nil
		}
	}
	for number := 1; number <= maxProviderUsernameCandidates; number++ {
		candidate := c.loginCandidate(base, number)
		if candidate == "" {
			break
		}
		_, err = c.applyLoginChangeChecked(ctx, SystemActorID, userID, candidate, false, check)
		if errors.Is(err, ErrLoginAlreadyTaken) || (number > 1 && errors.Is(err, ErrUsernameBlocked)) {
			continue
		}
		return err
	}
	return ErrLoginAlreadyTaken
}

func (c *ChattoCore) createProviderUser(ctx context.Context, login, displayName string, flow *PendingExternalIdentityFlow) (*readmodel.User, error) {
	managed := c.ProviderUsernameManaged(flow.ProviderID)
	// A managed display name ignores client input. Without a valid provider
	// name, the account falls back to its username, as for an empty choice.
	displayNameManaged := c.ProviderDisplayNameManaged(flow.ProviderID)
	providerName := ProviderDisplayName(flow.ProviderDisplayName)
	base := NormalizeProviderUsername(flow.ProviderUsername)
	if managed {
		if err := c.validateProviderUsername(base); err != nil {
			return nil, ErrProviderUsernameUnavailable
		}
	}
	for number := 1; number <= maxProviderUsernameCandidates; number++ {
		if managed {
			login = c.loginCandidate(base, number)
			if login == "" {
				break
			}
		}
		name := displayName
		if displayNameManaged {
			name = providerName
		}
		if name == "" {
			name = LoginDisplayName(login)
		}
		user, err := c.createUserWithOptions(ctx, SystemActorID, login, name, "", userCreationOptions{
			verifiedEmail: flow.VerifiedEmail, external: flow, invitationID: flow.InvitationID,
			selfService: true,
		})
		if managed && (errors.Is(err, ErrLoginAlreadyTaken) || (number > 1 && errors.Is(err, ErrUsernameBlocked))) {
			continue
		}
		return user, err
	}
	return nil, ErrLoginAlreadyTaken
}
