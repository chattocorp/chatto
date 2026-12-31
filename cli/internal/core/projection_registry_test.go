package core

import (
	"regexp"
	"testing"

	"github.com/chattocorp/chatto/cli/internal/notificationstream"
	"github.com/chattocorp/chatto/cli/internal/projectionsnapshot"
	"github.com/chattocorp/chatto/pkg/events"
)

var registryKeyPattern = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

func registeredProjector(t *testing.T, core *ChattoCore, key string) *events.Projector {
	t.Helper()
	for _, registration := range core.projections {
		if registration.key == key {
			return registration.projector
		}
	}
	t.Fatalf("projection %q is not registered", key)
	return nil
}

func TestProjectionRegistryDrivesAdminStates(t *testing.T) {
	core, _ := setupTestCore(t)

	if len(core.projections) != 8 {
		t.Fatalf("registered projections = %d, want 8", len(core.projections))
	}

	registryNames := make(map[string]struct{}, len(core.projections))
	registryKeys := make(map[string]string, len(core.projections))
	for _, projection := range core.projections {
		if projection.key == "" {
			t.Fatal("registered projection has empty key")
		}
		if !registryKeyPattern.MatchString(projection.key) {
			t.Fatalf("registered projection %q has invalid key %q", projection.name, projection.key)
		}
		if projection.name == "" {
			t.Fatal("registered projection has empty name")
		}
		if projection.projector == nil {
			t.Fatalf("projection %q has nil projector", projection.name)
		}
		if projection.estimator == nil || projection.estimator.estimate == nil {
			t.Fatalf("projection %q has nil estimate", projection.name)
		}
		if projection.streamName == "" || projection.identityResolver == nil {
			t.Fatalf("projection %q has incomplete event-log binding", projection.name)
		}
		if projection.key == projectionsnapshot.ProjectionNotificationsKey && projection.streamName != notificationstream.StreamName {
			t.Fatalf("Notifications projection stream = %q, want %q", projection.streamName, notificationstream.StreamName)
		}
		if projection.key != projectionsnapshot.ProjectionNotificationsKey && projection.streamName != "EVT" {
			t.Fatalf("projection %q stream = %q, want EVT", projection.name, projection.streamName)
		}
		if _, exists := registryNames[projection.name]; exists {
			t.Fatalf("duplicate projection registration name %q", projection.name)
		}
		if existingName, exists := registryKeys[projection.key]; exists {
			t.Fatalf("duplicate projection registration key %q for %q and %q", projection.key, existingName, projection.name)
		}
		registryNames[projection.name] = struct{}{}
		registryKeys[projection.key] = projection.name
	}

	if got, ok := registryKeys[projectionsnapshot.ProjectionServerContentViewKey]; !ok || got != "Server Content View" {
		t.Fatalf("server content view registration = %q, %v; want Server Content View, true", got, ok)
	}
	if registryKeys["moderation"] != "Moderation" {
		t.Fatal("missing moderation projection")
	}
	if _, exists := registryKeys[projectionsnapshot.ProjectionRoomInvitationsKey]; exists {
		t.Fatal("room invitations must not have an independent projector")
	}
	if !core.contentView.OwnsProjection(core.roomInvitations.projection.Projection()) {
		t.Fatal("room invitations must belong to the server content view")
	}
	if _, ok := registryKeys[projectionsnapshot.ProjectionNotificationDecisionsKey]; ok || !core.contentView.OwnsProjection(core.notificationMaterializer.decisions.Projection()) || core.notificationMaterializer.decisions.Projector() != core.contentView.projector {
		t.Fatal("notification sources must share the content projector")
	}
	if _, ok := registryNames["Notifications"]; !ok {
		t.Fatal("Notifications projection is not registered")
	}
	if _, ok := registryNames["User Auth"]; !ok {
		t.Fatal("User Auth projection is not registered")
	}
	if _, ok := registryNames["Invitations"]; !ok {
		t.Fatal("Invitations projection is not registered")
	}
	if _, ok := registryNames["OAuth Clients"]; !ok {
		t.Fatal("OAuth Clients projection is not registered")
	}

	if _, ok := registryNames["Bot Webhooks"]; !ok {
		t.Fatal("Bot Webhooks projection is not registered")
	}

	states, err := core.ProjectionAdminStates(testContext(t))
	if err != nil {
		t.Fatalf("ProjectionAdminStates: %v", err)
	}
	if len(states) != len(core.projections) {
		t.Fatalf("admin states = %d, registered projections = %d", len(states), len(core.projections))
	}
	for _, state := range states {
		if state.Key == "" {
			t.Fatalf("admin state %q has empty key", state.Name)
		}
		if !registryKeyPattern.MatchString(state.Key) {
			t.Fatalf("admin state %q has invalid key %q", state.Name, state.Key)
		}
		if gotName, ok := registryKeys[state.Key]; !ok || gotName != state.Name {
			t.Fatalf("admin state key/name %q/%q not found in projection registry", state.Key, state.Name)
		}
		if _, ok := registryNames[state.Name]; !ok {
			t.Fatalf("admin state %q not found in projection registry", state.Name)
		}
		delete(registryNames, state.Name)
	}
	if len(registryNames) != 0 {
		t.Fatalf("registered projections missing admin states: %v", registryNames)
	}
}

func TestProjectionRegistryDefinesIndependentConsumers(t *testing.T) {
	core, _ := setupTestCore(t)

	seen := make(map[*events.Projector]string, len(core.projections))
	for _, registration := range core.projections {
		if previous, duplicate := seen[registration.projector]; duplicate {
			t.Fatalf("%s and %s share one projector", previous, registration.name)
		}
		seen[registration.projector] = registration.name
		if replaySubjects := registration.projector.ReplaySubjects(); len(replaySubjects) == 0 {
			t.Fatalf("%s projection has no physical replay filter", registration.name)
		}
	}
}

func TestProjectionRegistryDefinesSnapshotEligibility(t *testing.T) {
	core, _ := setupTestCore(t)

	wantEligible := map[string]struct{}{
		projectionsnapshot.ProjectionServerContentViewKey: {},
		projectionsnapshot.ProjectionNotificationsKey:     {},
	}

	for _, registration := range core.projections {
		_, want := wantEligible[registration.key]
		got := registration.snapshotPolicy == sharedSnapshots
		if got != want {
			t.Errorf(
				"projection %q snapshot eligibility = %t, want %t",
				registration.key,
				got,
				want,
			)
		}
		delete(wantEligible, registration.key)
	}
	if len(wantEligible) != 0 {
		t.Fatalf("snapshot-eligible projections are not registered: %v", wantEligible)
	}
}
