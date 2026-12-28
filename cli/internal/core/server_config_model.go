package core

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"google.golang.org/protobuf/proto"

	"github.com/chattocorp/chatto/cli/internal/evtstream"
	configv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/config/v1"
	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	"github.com/chattocorp/chatto/pkg/events"
)

// ErrConfigConflict is returned when a config update fails due to
// concurrent modification. The OCC scope is the EVT event publish;
// ErrConfigConflict surfaces when retries on the publish path exhaust
// without success. Callers can retry the whole UpdateServerConfigFunc
// call.
var ErrConfigConflict = errors.New("config was modified by another request")

const maxConfigUpdateRetries = 5

// =============================================================================
// Server Config
// =============================================================================

// GetServerConfig returns the raw server configuration values currently held
// by the projection, or nil when no server config fields have been set.
func (cm *ConfigModel) GetServerConfig() *configv1.ServerConfig {
	if cm == nil || cm.config.Projection() == nil {
		return nil
	}
	p := cm.config.Projection()
	p.RLock()
	defer p.RUnlock()
	if p.server.serverName == "" &&
		p.server.description == "" &&
		p.server.welcomeMessage == "" &&
		p.server.motd == "" &&
		p.server.blockedUsernames == nil && effectiveRegistrationAdmission(p.server.registrationAdmission) == evtv1.RegistrationAdmission_REGISTRATION_ADMISSION_OPEN {
		return nil
	}
	cfg := &configv1.ServerConfig{
		RegistrationAdmission: effectiveRegistrationAdmission(p.server.registrationAdmission),
		ServerName:            p.server.serverName,
		Description:           p.server.description,
		WelcomeMessage:        p.server.welcomeMessage,
		Motd:                  p.server.motd,
	}
	if p.server.blockedUsernames != nil {
		cfg.BlockedUsernames = *p.server.blockedUsernames
	}
	return cfg
}

// SetServerConfig stores the server configuration by publishing semantic config
// events and waiting for the projection to apply.
//
// Deprecated for runtime callers — they should use UpdateServerConfigFunc
// to compose against the current state. SetServerConfig is kept for
// tests and controlled repair paths that bypass the compose step.
func (cm *ConfigModel) SetServerConfig(ctx context.Context, actorID string, cfg *configv1.ServerConfig) error {
	return cm.publish(ctx, actorID, cfg)
}

// UpdateServerConfigFunc atomically updates the server config using
// optimistic concurrency control. The updateFn receives the current
// projection snapshot (or nil if no config has been written yet) and
// should return the updated config. On conflict, the whole compose step
// is retried against the newer projection snapshot, so field-level edits
// do not publish stale full-config replacements.
func (cm *ConfigModel) UpdateServerConfigFunc(
	ctx context.Context,
	actorID string,
	updateFn func(current *configv1.ServerConfig) (*configv1.ServerConfig, error),
) (*configv1.ServerConfig, error) {
	if cm == nil {
		return nil, fmt.Errorf("config model: event publisher/projector not configured")
	}

	for range maxConfigUpdateRetries {
		agg, filter, expectedSeq, err := cm.prepareSubject(ctx, ConfigSubjectServer)
		if err != nil {
			return nil, err
		}
		baseline := cm.effectiveConfigForUpdate()
		updated, err := updateFn(cloneServerConfig(baseline))
		if err != nil {
			return nil, err
		}
		if updated == nil {
			return nil, fmt.Errorf("update function returned nil config")
		}
		if err := validateServerConfig(updated); err != nil {
			return nil, err
		}

		err = cm.appendEventsAt(ctx, agg, filter, expectedSeq, serverConfigEvents(actorID, baseline, updated))
		if err == nil {
			return updated, nil
		}
		if !errors.Is(err, events.ErrConflict) {
			return nil, err
		}
	}
	return nil, ErrConfigConflict
}

// publish writes the server config by emitting semantic config events on the
// config aggregate and waiting for the projection to apply, giving the caller
// read-your-writes.
func (cm *ConfigModel) publish(ctx context.Context, actorID string, cfg *configv1.ServerConfig) error {
	if cm == nil {
		return fmt.Errorf("config model: event publisher/projector not configured")
	}
	if err := validateServerConfig(cfg); err != nil {
		return err
	}

	return cm.updateSubject(ctx, ConfigSubjectServer, func(_ evtstream.Aggregate, _ string, _ uint64) ([]*evtv1.Event, error) {
		return serverConfigEvents(actorID, cm.effectiveConfigForUpdate(), cfg), nil
	})
}

func validateServerConfig(cfg *configv1.ServerConfig) error {
	if cfg == nil {
		return nil
	}
	if err := validateStringMaxLength("server name", cfg.GetServerName(), MaxServerNameLength); err != nil {
		return err
	}
	if err := validateStringMaxLength("server description", cfg.GetDescription(), MaxServerDescriptionLength); err != nil {
		return err
	}
	if err := validateStringMaxLength("server welcome message", cfg.GetWelcomeMessage(), MaxServerWelcomeMessageLength); err != nil {
		return err
	}
	if err := validateStringMaxLength("server MOTD", cfg.GetMotd(), MaxServerMOTDLength); err != nil {
		return err
	}
	if err := validateStringMaxLength("server blocked usernames", cfg.GetBlockedUsernames(), MaxServerBlockedUsernamesLength); err != nil {
		return err
	}
	for _, blocked := range parseBlockedUsernames(cfg.GetBlockedUsernames()) {
		if err := validateStringMaxLength("blocked username", blocked, MaxLoginLength); err != nil {
			return err
		}
	}
	return nil
}

func (cm *ConfigModel) effectiveConfigForUpdate() *configv1.ServerConfig {
	cfg := cm.GetServerConfig()
	if cfg == nil {
		cfg = &configv1.ServerConfig{}
	}
	cfg.BlockedUsernames = cm.GetEffectiveBlockedUsernames()
	return cfg
}

func cloneServerConfig(cfg *configv1.ServerConfig) *configv1.ServerConfig {
	if cfg == nil {
		return nil
	}
	return proto.Clone(cfg).(*configv1.ServerConfig)
}

func serverConfigEvents(actorID string, current, next *configv1.ServerConfig) []*evtv1.Event {
	if next == nil {
		next = &configv1.ServerConfig{}
	}
	var evs []*evtv1.Event
	if current.GetServerName() != next.GetServerName() {
		evs = append(evs, newEvent(actorID, &evtv1.Event{Event: &evtv1.Event_ServerNameChanged{
			ServerNameChanged: &evtv1.ServerNameChangedEvent{Name: next.GetServerName()},
		}}))
	}
	if current.GetDescription() != next.GetDescription() {
		evs = append(evs, newEvent(actorID, &evtv1.Event{Event: &evtv1.Event_ServerDescriptionChanged{
			ServerDescriptionChanged: &evtv1.ServerDescriptionChangedEvent{Description: next.GetDescription()},
		}}))
	}
	if current.GetWelcomeMessage() != next.GetWelcomeMessage() {
		evs = append(evs, newEvent(actorID, &evtv1.Event{Event: &evtv1.Event_ServerWelcomeMessageChanged{
			ServerWelcomeMessageChanged: &evtv1.ServerWelcomeMessageChangedEvent{WelcomeMessage: next.GetWelcomeMessage()},
		}}))
	}
	if current.GetMotd() != next.GetMotd() {
		evs = append(evs, newEvent(actorID, &evtv1.Event{Event: &evtv1.Event_ServerMotdChanged{
			ServerMotdChanged: &evtv1.ServerMotdChangedEvent{Motd: next.GetMotd()},
		}}))
	}
	if effectiveRegistrationAdmission(current.GetRegistrationAdmission()) != effectiveRegistrationAdmission(next.GetRegistrationAdmission()) {
		evs = append(evs, newEvent(actorID, &evtv1.Event{Event: &evtv1.Event_ServerRegistrationAdmissionChanged{
			ServerRegistrationAdmissionChanged: &evtv1.ServerRegistrationAdmissionChangedEvent{Admission: effectiveRegistrationAdmission(next.GetRegistrationAdmission())},
		}}))
	}
	if current.GetBlockedUsernames() != next.GetBlockedUsernames() {
		evs = append(evs, newEvent(actorID, &evtv1.Event{Event: &evtv1.Event_ServerBlockedUsernamesChanged{
			ServerBlockedUsernamesChanged: &evtv1.ServerBlockedUsernamesChangedEvent{BlockedUsernames: next.GetBlockedUsernames()},
		}}))
	}
	return evs
}

// =============================================================================
// Effective accessors — all read from the projection.
// =============================================================================

// GetEffectiveWelcomeMessage returns the welcome message from the
// projection. Empty string if not configured.
func (cm *ConfigModel) GetEffectiveWelcomeMessage() string {
	if cm == nil || cm.config.Projection() == nil {
		return ""
	}
	cm.config.Projection().RLock()
	defer cm.config.Projection().RUnlock()
	return cm.config.Projection().server.welcomeMessage
}

// GetEffectiveServerName returns the server name from the projection,
// falling back to "Chatto" if unset.
func (cm *ConfigModel) GetEffectiveServerName() string {
	if cm == nil || cm.config.Projection() == nil {
		return "Chatto"
	}
	cm.config.Projection().RLock()
	defer cm.config.Projection().RUnlock()
	if cm.config.Projection().server.serverName != "" {
		return cm.config.Projection().server.serverName
	}
	return "Chatto"
}

// GetEffectiveMOTD returns the Message of the Day from the projection.
// Empty string if not configured.
func (cm *ConfigModel) GetEffectiveMOTD() string {
	if cm == nil || cm.config.Projection() == nil {
		return ""
	}
	cm.config.Projection().RLock()
	defer cm.config.Projection().RUnlock()
	return cm.config.Projection().server.motd
}

// DefaultDescription is the fallback server description used when no
// admin-configured description is set. Surfaced via OG meta tags and the
// ServerDiscoveryService.GetServer discovery endpoint.
const DefaultDescription = "Come join our community!"

// GetEffectiveDescription returns the server description from the
// projection, falling back to DefaultDescription if unset.
func (cm *ConfigModel) GetEffectiveDescription() string {
	if cm == nil || cm.config.Projection() == nil {
		return DefaultDescription
	}
	cm.config.Projection().RLock()
	defer cm.config.Projection().RUnlock()
	if cm.config.Projection().server.description != "" {
		return cm.config.Projection().server.description
	}
	return DefaultDescription
}

// =============================================================================
// Blocked Usernames
// =============================================================================

// DefaultBlockedUsernames is the default list of blocked usernames for
// new servers (used when no config has been written yet).
const DefaultBlockedUsernames = "root\nadmin\nsuperuser\nop\noperator\nsupport\npostmaster\nhostmaster\nwebmaster\nabuse\nsecurity\nnoreply"

// GetEffectiveBlockedUsernames returns the blocked usernames string
// from the projection. Returns DefaultBlockedUsernames if no config has
// ever been written; returns "" if the operator explicitly cleared it.
func (cm *ConfigModel) GetEffectiveBlockedUsernames() string {
	if cm == nil || cm.config.Projection() == nil {
		return DefaultBlockedUsernames
	}
	cm.config.Projection().RLock()
	defer cm.config.Projection().RUnlock()
	if cm.config.Projection().server.blockedUsernames == nil {
		return DefaultBlockedUsernames
	}
	return *cm.config.Projection().server.blockedUsernames
}

// GetBlockedUsernamesList returns the blocked usernames as a slice of
// lowercase strings.
func (cm *ConfigModel) GetBlockedUsernamesList() []string {
	return parseBlockedUsernames(cm.GetEffectiveBlockedUsernames())
}

// IsUsernameBlocked checks if a username is in the blocked list
// (case-insensitive).
func (cm *ConfigModel) IsUsernameBlocked(login string) bool {
	blockedList := cm.GetBlockedUsernamesList()
	loginLower := strings.ToLower(login)
	return slices.Contains(blockedList, loginLower)
}

// parseBlockedUsernames parses a newline-separated string into a slice
// of lowercase strings. Empty lines are ignored.
func parseBlockedUsernames(raw string) []string {
	if raw == "" {
		return nil
	}
	lines := strings.Split(raw, "\n")
	result := make([]string, 0, len(lines))
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			result = append(result, strings.ToLower(trimmed))
		}
	}
	return result
}
