package core

import (
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	evtv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/evt/v1"
	projectionv1 "github.com/chattocorp/chatto/cli/internal/pb/chatto/core/projection/v1"
)

func newServerNameChangedEvent(name string) *evtv1.Event {
	return &evtv1.Event{
		Id: "test-event",
		Event: &evtv1.Event_ServerNameChanged{
			ServerNameChanged: &evtv1.ServerNameChangedEvent{Name: name},
		},
	}
}

func newNeighborCreatedProjectionEvent(eventID, neighborID, origin, testimonial string) *evtv1.Event {
	return &evtv1.Event{Id: eventID, Event: &evtv1.Event_ServerNeighborCreated{
		ServerNeighborCreated: &evtv1.ServerNeighborCreatedEvent{NeighborId: neighborID, Origin: origin, Testimonial: testimonial},
	}}
}

func newConfigProjectionUnderModel() (*ConfigProjection, *ConfigModel) {
	p := NewConfigProjection()
	return p, NewConfigModel(nil, detachedTestProjectionHandle(p))
}

func TestConfigProjection_PreservesExplicitBrowserTimezoneThroughSnapshot(t *testing.T) {
	p, model := newConfigProjectionUnderModel()
	require.NoError(t, p.Apply(&evtv1.Event{Event: &evtv1.Event_UserTimezoneCleared{
		UserTimezoneCleared: &evtv1.UserTimezoneClearedEvent{UserId: "viewer"},
	}}, 1))
	settings, ok := model.userSettings("viewer")
	require.True(t, ok)
	require.NotNil(t, settings.Timezone)
	require.Empty(t, settings.GetTimezone())
	payload, err := p.Snapshot()
	require.NoError(t, err)
	restored, restoredModel := newConfigProjectionUnderModel()
	require.NoError(t, restored.Restore(payload))
	settings, ok = restoredModel.userSettings("viewer")
	require.True(t, ok)
	require.NotNil(t, settings.Timezone)
	require.Empty(t, settings.GetTimezone())
}

func TestConfigProjection_FreshState(t *testing.T) {
	_, model := newConfigProjectionUnderModel()

	cfg := model.GetServerConfig()
	require.Nil(t, cfg)

	// Effective accessors fall back to defaults pre-config.
	require.Equal(t, "Chatto", model.GetEffectiveServerName())
	require.Equal(t, "", model.GetEffectiveWelcomeMessage())
	require.Equal(t, "", model.GetEffectiveMOTD())
	require.Equal(t, DefaultDescription, model.GetEffectiveDescription())
	require.Equal(t, DefaultBlockedUsernames, model.GetEffectiveBlockedUsernames())
}

func TestConfigProjection_AppliesIndependentServerFields(t *testing.T) {
	p, model := newConfigProjectionUnderModel()

	require.NoError(t, p.Apply(newServerNameChangedEvent("First Server"), 1))
	require.NoError(t, p.Apply(&evtv1.Event{Event: &evtv1.Event_ServerWelcomeMessageChanged{
		ServerWelcomeMessageChanged: &evtv1.ServerWelcomeMessageChangedEvent{WelcomeMessage: "Welcome!"},
	}}, 2))
	require.NoError(t, p.Apply(&evtv1.Event{Event: &evtv1.Event_ServerMotdChanged{
		ServerMotdChanged: &evtv1.ServerMotdChangedEvent{Motd: "MOTD-1"},
	}}, 3))

	cfg := model.GetServerConfig()
	require.NotNil(t, cfg)
	require.Equal(t, "First Server", cfg.ServerName)
	require.Equal(t, "First Server", model.GetEffectiveServerName())
	require.Equal(t, "Welcome!", model.GetEffectiveWelcomeMessage())
	require.Equal(t, "MOTD-1", model.GetEffectiveMOTD())

	require.NoError(t, p.Apply(newServerNameChangedEvent("Second Server"), 4))

	require.Equal(t, "Second Server", model.GetEffectiveServerName())
	require.Equal(t, "MOTD-1", model.GetEffectiveMOTD())
	require.Equal(t, "Welcome!", model.GetEffectiveWelcomeMessage())
}

func TestConfigProjection_AppliesSemanticConfigEvents(t *testing.T) {
	p, model := newConfigProjectionUnderModel()

	require.NoError(t, p.Apply(&evtv1.Event{Event: &evtv1.Event_ServerNameChanged{
		ServerNameChanged: &evtv1.ServerNameChangedEvent{Name: "Semantic Server"},
	}}, 1))
	require.NoError(t, p.Apply(&evtv1.Event{Event: &evtv1.Event_ServerMotdChanged{
		ServerMotdChanged: &evtv1.ServerMotdChangedEvent{Motd: "semantic motd"},
	}}, 2))

	cfg := model.GetServerConfig()
	require.Equal(t, "Semantic Server", cfg.ServerName)
	require.Equal(t, "semantic motd", cfg.Motd)
	require.Equal(t, "Semantic Server", model.GetEffectiveServerName())
	require.Equal(t, "semantic motd", model.GetEffectiveMOTD())

	require.NoError(t, p.Apply(&evtv1.Event{Event: &evtv1.Event_ServerNameChanged{
		ServerNameChanged: &evtv1.ServerNameChangedEvent{Name: ""},
	}}, 3))
	cfg = model.GetServerConfig()
	require.Equal(t, "", cfg.ServerName)
	require.Equal(t, "Chatto", model.GetEffectiveServerName())
	require.Equal(t, "semantic motd", model.GetEffectiveMOTD())
}

func TestConfigModel_GetServerConfigReturnsClone(t *testing.T) {
	p, model := newConfigProjectionUnderModel()
	require.NoError(t, p.Apply(newServerNameChangedEvent("Original"), 1))

	cfg := model.GetServerConfig()
	require.Equal(t, "Original", cfg.ServerName)

	// Mutate the returned proto — projection's internal copy must not
	// be affected.
	cfg.ServerName = "Mutated"

	cfg2 := model.GetServerConfig()
	require.Equal(t, "Original", cfg2.ServerName)
}

func TestConfigProjection_UnknownEventTypesIgnored(t *testing.T) {
	p, model := newConfigProjectionUnderModel()

	// An unrelated event variant under the same subject namespace
	// must not affect the projection (forward-compatibility).
	other := &evtv1.Event{
		Id: "unrelated",
		Event: &evtv1.Event_UserJoinedRoom{
			UserJoinedRoom: &evtv1.UserJoinedRoomEvent{RoomId: "R1"},
		},
	}
	require.NoError(t, p.Apply(other, 1))

	require.Nil(t, model.GetServerConfig())
}

func TestConfigProjection_TimezoneSharingDefaultsPrivateForHistoricalPreferences(t *testing.T) {
	p, model := newConfigProjectionUnderModel()
	timezone := "Europe/Berlin"

	require.NoError(t, p.Apply(&evtv1.Event{Event: &evtv1.Event_UserServerPreferencesChanged{
		UserServerPreferencesChanged: &evtv1.UserServerPreferencesChangedEvent{
			UserId:      "user-1",
			Preferences: &evtv1.ServerUserPreferences{Timezone: &timezone},
		},
	}}, 1))

	preferences, ok := model.userSettings("user-1")
	require.True(t, ok)
	require.Equal(t, timezone, preferences.GetTimezone())
	require.False(t, preferences.GetShareTimezone())

	require.NoError(t, p.Apply(&evtv1.Event{Event: &evtv1.Event_UserTimezoneSharingChanged{
		UserTimezoneSharingChanged: &evtv1.UserTimezoneSharingChangedEvent{
			UserId:        "user-1",
			ShareTimezone: true,
		},
	}}, 2))

	preferences, ok = model.userSettings("user-1")
	require.True(t, ok)
	require.True(t, preferences.GetShareTimezone())
}

func TestConfigProjection_GroupNotificationPolicyAccountCleanupAndEstimate(t *testing.T) {
	p := NewConfigProjection()
	require.NoError(t, p.Apply(&evtv1.Event{Event: &evtv1.Event_UserRoomGroupNotificationPolicyChanged{
		UserRoomGroupNotificationPolicyChanged: &evtv1.UserRoomGroupNotificationPolicyChangedEvent{
			UserId:      "user-1",
			RoomGroupId: "group-1",
			Overrides: &evtv1.NotificationDeliveryModes{
				DirectMessages: evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_PUSH_NOTIFICATION.Enum(),
			},
		},
	}}, 1))

	values, bytes, metrics := p.adminProjectionEstimate()
	require.Positive(t, values)
	require.Positive(t, bytes)
	policyMetric := projectionMetricByName(metrics, "notification_policy_values")
	require.NotNil(t, policyMetric)
	require.EqualValues(t, 1, policyMetric.Value)
	require.Positive(t, policyMetric.Bytes)
	require.Contains(t, p.users["user-1"].roomGroupModesByGroup, "group-1")

	require.NoError(t, p.Apply(&evtv1.Event{Event: &evtv1.Event_UserAccountDeleted{
		UserAccountDeleted: &evtv1.UserAccountDeletedEvent{UserId: "user-1"},
	}}, 2))

	require.NotContains(t, p.users, "user-1")
	values, _, metrics = p.adminProjectionEstimate()
	require.Zero(t, values)
	policyMetric = projectionMetricByName(metrics, "notification_policy_values")
	require.NotNil(t, policyMetric)
	require.Zero(t, policyMetric.Value)
	require.Zero(t, policyMetric.Bytes)
}

// Settings use another OCC position than account deletion, so they can commit
// after it. They must not bring the settings of the deleted account back.
func TestConfigProjection_IgnoresSettingsAfterAccountDeletion(t *testing.T) {
	const userID = "user-1"
	modes := &evtv1.NotificationDeliveryModes{DirectMessages: evtv1.NotificationDeliveryMode_NOTIFICATION_DELIVERY_MODE_PUSH_NOTIFICATION.Enum()}
	late := []*evtv1.Event{
		{Event: &evtv1.Event_UserTimezoneChanged{UserTimezoneChanged: &evtv1.UserTimezoneChangedEvent{UserId: userID, Timezone: "Europe/Berlin"}}},
		{Event: &evtv1.Event_UserTimezoneCleared{UserTimezoneCleared: &evtv1.UserTimezoneClearedEvent{UserId: userID}}},
		{Event: &evtv1.Event_UserTimezoneSharingChanged{UserTimezoneSharingChanged: &evtv1.UserTimezoneSharingChangedEvent{UserId: userID, ShareTimezone: true}}},
		{Event: &evtv1.Event_UserTimeFormatChanged{UserTimeFormatChanged: &evtv1.UserTimeFormatChangedEvent{UserId: userID, TimeFormat: evtv1.TimeFormat_TIME_FORMAT_24H}}},
		{Event: &evtv1.Event_UserTimeFormatCleared{UserTimeFormatCleared: &evtv1.UserTimeFormatClearedEvent{UserId: userID}}},
		{Event: &evtv1.Event_UserNotificationPolicyChanged{UserNotificationPolicyChanged: &evtv1.UserNotificationPolicyChangedEvent{UserId: userID, Overrides: modes}}},
		{Event: &evtv1.Event_UserNotificationPolicyChanged{UserNotificationPolicyChanged: &evtv1.UserNotificationPolicyChangedEvent{UserId: userID, RoomId: new("room-1"), Overrides: modes}}},
		{Event: &evtv1.Event_UserRoomGroupNotificationPolicyChanged{UserRoomGroupNotificationPolicyChanged: &evtv1.UserRoomGroupNotificationPolicyChangedEvent{UserId: userID, RoomGroupId: "group-1", Overrides: modes}}},
		{Event: &evtv1.Event_UserServerPreferencesChanged{UserServerPreferencesChanged: &evtv1.UserServerPreferencesChangedEvent{UserId: userID, Preferences: &evtv1.ServerUserPreferences{Timezone: new("Europe/Berlin")}}}},
	}
	live := NewConfigProjection()
	require.NoError(t, live.Apply(late[0], 1))
	require.Contains(t, live.users, userID)
	require.NoError(t, live.Apply(&evtv1.Event{Event: &evtv1.Event_UserAccountDeleted{UserAccountDeleted: &evtv1.UserAccountDeletedEvent{UserId: userID}}}, 2))
	before, err := live.Snapshot()
	require.NoError(t, err)
	restored := NewConfigProjection()
	require.NoError(t, restored.Restore(before))

	for name, p := range map[string]*ConfigProjection{"live": live, "restored": restored} {
		for i, event := range late {
			require.NoError(t, p.Apply(event, uint64(i+3)))
			require.Empty(t, p.users, "%s after %T", name, event.GetEvent())
		}
		after, err := p.Snapshot()
		require.NoError(t, err)
		require.Equal(t, before, after, name)
	}
}

func TestConfigSnapshotRejectsInvalidDeletedUsers(t *testing.T) {
	for name, snapshot := range map[string]*projectionv1.ConfigProjectionSnapshot{
		"empty":         {DeletedUserIds: []string{""}},
		"repeated":      {DeletedUserIds: []string{"user-1", "user-1"}},
		"with settings": {DeletedUserIds: []string{"user-1"}, Users: []*projectionv1.UserConfigSnapshot{{UserId: "user-1"}}},
	} {
		t.Run(name, func(t *testing.T) {
			data, err := proto.Marshal(snapshot)
			require.NoError(t, err)
			p := NewConfigProjection()
			require.Error(t, p.Restore(data))
			require.Empty(t, p.users)
			require.Empty(t, p.deletedUsers)
		})
	}
}

func TestConfigProjection_BrandingDoesNotCreateServerConfig(t *testing.T) {
	p, model := newConfigProjectionUnderModel()

	logo := &evtv1.AssetRecord{
		Id:          "logo-asset",
		Filename:    "logo.webp",
		ContentType: "image/webp",
		Storage:     &evtv1.AssetRecord_Nats{Nats: &evtv1.NATSAsset{Key: "logo-asset"}},
	}
	require.NoError(t, p.Apply(&evtv1.Event{Event: &evtv1.Event_ServerLogoSet{
		ServerLogoSet: &evtv1.ServerLogoSetEvent{Asset: logo},
	}}, 1))
	require.NoError(t, p.Apply(&evtv1.Event{Event: &evtv1.Event_ServerBannerCleared{
		ServerBannerCleared: &evtv1.ServerBannerClearedEvent{},
	}}, 2))

	cfg := model.GetServerConfig()
	require.Nil(t, cfg)
	require.Equal(t, DefaultBlockedUsernames, model.GetEffectiveBlockedUsernames())
}

func TestConfigProjection_BlockedUsernames(t *testing.T) {
	p, model := newConfigProjectionUnderModel()

	// Before any config: defaults apply.
	require.True(t, model.IsUsernameBlocked("admin"))
	require.False(t, model.IsUsernameBlocked("alice"))

	// Operator sets a custom list.
	require.NoError(t, p.Apply(&evtv1.Event{Event: &evtv1.Event_ServerBlockedUsernamesChanged{
		ServerBlockedUsernamesChanged: &evtv1.ServerBlockedUsernamesChangedEvent{BlockedUsernames: "foo\nBAR\nbaz"},
	}}, 1))

	require.True(t, model.IsUsernameBlocked("foo"))
	require.True(t, model.IsUsernameBlocked("bar"))
	require.True(t, model.IsUsernameBlocked("BAR"))
	require.False(t, model.IsUsernameBlocked("admin"))

	// Operator explicitly clears the list. Once there is a blocked-username
	// event, an empty string is meaningful and should not fall back to defaults.
	require.NoError(t, p.Apply(&evtv1.Event{Event: &evtv1.Event_ServerBlockedUsernamesChanged{
		ServerBlockedUsernamesChanged: &evtv1.ServerBlockedUsernamesChangedEvent{BlockedUsernames: ""},
	}}, 2))

	require.False(t, model.IsUsernameBlocked("foo"))
	require.False(t, model.IsUsernameBlocked("admin"))
	require.Equal(t, "", model.GetEffectiveBlockedUsernames())
}
