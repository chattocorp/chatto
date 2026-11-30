# Subject and Event Inventory

This file lists the NATS subjects, event envelopes, aggregates, and durable
event types of the Chatto server.

Key files: [`cli/internal/evtstream/subjects.go`](../../cli/internal/evtstream/subjects.go),
[`cli/internal/notificationstream/stream.go`](../../cli/internal/notificationstream/stream.go),
[`cli/internal/core/event_publishing.go`](../../cli/internal/core/event_publishing.go),
[`cli/internal/core/jobs.go`](../../cli/internal/core/jobs.go),
[`cli/internal/search/contract.go`](../../cli/internal/search/contract.go),
[`proto/chatto/core/evt/v1/event.proto`](../../proto/chatto/core/evt/v1/event.proto),
[`proto/chatto/core/notification/v1/notification.proto`](../../proto/chatto/core/notification/v1/notification.proto), and
[`proto/chatto/core/pubsub/v1/event.proto`](../../proto/chatto/core/pubsub/v1/event.proto).

Related decisions: [ADR-033](../adr/ADR-033-event-sourced-state-with-projections.md),
[ADR-034](../adr/ADR-034-single-event-stream.md),
[ADR-053](../adr/ADR-053-versioned-nats-service-namespaces.md),
[ADR-084](../adr/ADR-084-separate-internal-protobufs-by-storage-contract.md),
[ADR-087](../adr/ADR-087-request-time-authorization-with-aggregate-occ.md),
[ADR-094](../adr/ADR-094-separate-durable-and-pubsub-event-envelopes.md),
[ADR-098](../adr/ADR-098-retained-operational-log.md),
[ADR-119](../adr/ADR-119-portable-history-interchange.md), and
[ADR-123](../adr/ADR-123-durable-background-jobs.md).

## Subject roots and envelopes

- `evt.>` in `EVT`: `chatto.core.evt.v1.Event`. Wrapper fields: `id`,
  `created_at`, `actor_id`, optional `import_context`, and the `event` oneof.
- `live.evt.>`: JetStream republish of each committed `EVT` fact. Server-side
  feed only.
- `live.sync.>`: `chatto.core.pubsub.v1.PubSubEvent` on NATS Core, not stored.
- `notifications.*` in `NOTIFICATIONS`: `chatto.core.notification.v1.NotificationEvent`.
- `jobs.{type}.{jobId}.{fact}` in `JOBS`: JSON job facts that `pkg/jobs` owns.
- `log.>` in `LOG`: `chatto.core.log.v1` entries.
- `svc.chatto.>` and `svc.chatto_ext.>`: request/reply services.

## EVT subject patterns

Subject shape: `evt.{aggregateType}.{aggregateId}.{eventType}`. Each aggregate
type has an `evt.{aggregateType}.>` filter.

- `room`: `{roomId}`.
- `asset`: `{assetId}`. Room scope is in `AssetCreatedEvent`, not in the subject.
- `group`: `{groupId}`.
- `layout`: singleton `default`.
- `config`: `server`, a user ID, or another configurable subject.
- `user`: `{userId}`.
- `rbac`: `server`, `dm`, or a room or group ID.
- `auth`: singleton `server`.
- `authorization`: singleton `server`; retired, historical replay only.
- `invitation`: `{invitationId}`.
- `oauth_client`: SHA-256 hex of the client ID.
- `setup`: singleton `server`.
- `import`: singleton `server` (string literal in `ImportAggregate`).
- `operator_operation`: operation UUID (string literal in
  [`operator_operations.go`](../../cli/internal/core/operator_operations.go)).

## Durable EVT event inventory

One line for each `evtv1.Event` oneof variant that has a subject token (151).
The token comes from `evtstream.EventTypeOf`. The variant
`ServerMemberDeletedEvent server_member_deleted = 320` has no token.
`AssetProjection` also reads beta-era `evt.room.{roomId}.asset_*` facts.

### `room`

- `evt.room.{roomId}.room_created`: `RoomCreatedEvent`
- `evt.room.{roomId}.room_updated`: `RoomUpdatedEvent`
- `evt.room.{roomId}.room_deleted`: `RoomDeletedEvent`
- `evt.room.{roomId}.room_archived`: `RoomArchivedEvent`
- `evt.room.{roomId}.room_unarchived`: `RoomUnarchivedEvent`
- `evt.room.{roomId}.room_universal_changed`: `RoomUniversalChangedEvent`
- `evt.room.{roomId}.room_slow_mode_changed`: `RoomSlowModeChangedEvent`
- `evt.room.{roomId}.room_threading_mode_changed`: `RoomThreadingModeChangedEvent`
- `evt.room.{roomId}.room_notice_changed`: `RoomNoticeChangedEvent`
- `evt.room.{roomId}.room_invitation_created`: `RoomInvitationCreatedEvent`
- `evt.room.{roomId}.room_invitation_accepted`: `RoomInvitationAcceptedEvent`
- `evt.room.{roomId}.room_invitation_declined`: `RoomInvitationDeclinedEvent`
- `evt.room.{roomId}.room_membership_events_visibility_changed`: `RoomMembershipEventsVisibilityChangedEvent`
- `evt.room.{roomId}.user_joined`: `UserJoinedRoomEvent`
- `evt.room.{roomId}.user_left`: `UserLeftRoomEvent`
- `evt.room.{roomId}.call_joined`: `CallParticipantJoinedEvent`
- `evt.room.{roomId}.call_left`: `CallParticipantLeftEvent`
- `evt.room.{roomId}.call_started`: `CallStartedEvent`
- `evt.room.{roomId}.call_ended`: `CallEndedEvent`
- `evt.room.{roomId}.message_posted`: `MessagePostedEvent`
- `evt.room.{roomId}.message_edited`: `MessageEditedEvent`
- `evt.room.{roomId}.message_retracted`: `MessageRetractedEvent`
- `evt.room.{roomId}.message_body`: `MessageBodyEvent` (private; never delivered to clients)
- `evt.room.{roomId}.message_pinned`: `MessagePinnedEvent`
- `evt.room.{roomId}.message_unpinned`: `MessageUnpinnedEvent`
- `evt.room.{roomId}.thread_created`: `ThreadCreatedEvent`
- `evt.room.{roomId}.thread_followed`: `ThreadFollowedEvent`
- `evt.room.{roomId}.thread_unfollowed`: `ThreadUnfollowedEvent`
- `evt.room.{roomId}.room_member_banned`: `RoomMemberBannedEvent`
- `evt.room.{roomId}.room_member_unbanned`: `RoomMemberUnbannedEvent`
- `evt.room.{roomId}.room_member_added`: `RoomMemberAddedEvent`
- `evt.room.{roomId}.room_member_removed`: `RoomMemberRemovedEvent`
- `evt.room.{roomId}.reaction_added`: `ReactionAddedEvent`
- `evt.room.{roomId}.reaction_removed`: `ReactionRemovedEvent`

### `asset`

- `evt.asset.{assetId}.asset_created`: `AssetCreatedEvent`
- `evt.asset.{assetId}.asset_processing_started`: `AssetProcessingStartedEvent`
- `evt.asset.{assetId}.asset_processing_succeeded`: `AssetProcessingSucceededEvent`
- `evt.asset.{assetId}.asset_processing_failed`: `AssetProcessingFailedEvent`
- `evt.asset.{assetId}.asset_deleted`: `AssetDeletedEvent`
- `evt.asset.{assetId}.asset_attached`: `AssetAttachedEvent`

### `group`

- `evt.group.{groupId}.group_created`: `RoomGroupCreatedEvent`
- `evt.group.{groupId}.group_updated`: `RoomGroupUpdatedEvent`
- `evt.group.{groupId}.group_deleted`: `RoomGroupDeletedEvent`
- `evt.group.{groupId}.room_added`: `RoomAddedToGroupEvent`
- `evt.group.{groupId}.room_removed`: `RoomRemovedFromGroupEvent`
- `evt.group.{groupId}.rooms_reordered`: `RoomsInGroupReorderedEvent`
- `evt.group.{groupId}.sidebar_link_added`: `SidebarLinkAddedToGroupEvent`
- `evt.group.{groupId}.sidebar_link_updated`: `SidebarLinkUpdatedEvent`
- `evt.group.{groupId}.sidebar_link_removed`: `SidebarLinkRemovedFromGroupEvent`
- `evt.group.{groupId}.sidebar_entries_reordered`: `SidebarGroupEntriesReorderedEvent`

### `layout`

- `evt.layout.default.groups_reordered`: `RoomGroupsReorderedEvent`

### `config`

- `evt.config.{subject}.server_name_changed`: `ServerNameChangedEvent`
- `evt.config.{subject}.server_description_changed`: `ServerDescriptionChangedEvent`
- `evt.config.{subject}.server_welcome_message_changed`: `ServerWelcomeMessageChangedEvent`
- `evt.config.{subject}.server_motd_changed`: `ServerMotdChangedEvent`
- `evt.config.{subject}.server_blocked_usernames_changed`: `ServerBlockedUsernamesChangedEvent`
- `evt.config.{subject}.server_logo_set`: `ServerLogoSetEvent`
- `evt.config.{subject}.server_logo_cleared`: `ServerLogoClearedEvent`
- `evt.config.{subject}.server_banner_set`: `ServerBannerSetEvent`
- `evt.config.{subject}.server_banner_cleared`: `ServerBannerClearedEvent`
- `evt.config.{subject}.user_timezone_changed`: `UserTimezoneChangedEvent`
- `evt.config.{subject}.user_timezone_cleared`: `UserTimezoneClearedEvent`
- `evt.config.{subject}.user_time_format_changed`: `UserTimeFormatChangedEvent`
- `evt.config.{subject}.user_time_format_cleared`: `UserTimeFormatClearedEvent`
- `evt.config.{subject}.user_server_notification_level_set`: `UserServerNotificationLevelSetEvent` (historical decode only)
- `evt.config.{subject}.user_server_notification_level_cleared`: `UserServerNotificationLevelClearedEvent` (historical decode only)
- `evt.config.{subject}.user_room_notification_level_set`: `UserRoomNotificationLevelSetEvent` (historical decode only)
- `evt.config.{subject}.user_room_notification_level_cleared`: `UserRoomNotificationLevelClearedEvent` (historical decode only)
- `evt.config.{subject}.user_notification_policy_changed`: `UserNotificationPolicyChangedEvent`
- `evt.config.{subject}.user_room_group_notification_policy_changed`: `UserRoomGroupNotificationPolicyChangedEvent`
- `evt.config.{subject}.user_timezone_sharing_changed`: `UserTimezoneSharingChangedEvent`
- `evt.config.server.server_neighbor_created`: `ServerNeighborCreatedEvent` (the legacy testimonial field is ignored)
- `evt.config.server.server_neighbor_origin_changed`: `ServerNeighborOriginChangedEvent`
- `evt.config.server.server_neighbor_deleted`: `ServerNeighborDeletedEvent`
- `evt.config.server.server_neighbor_testimonial_changed`: `ServerNeighborTestimonialChangedEvent` (replay only; advances the Neighbor revision)
- `evt.config.server.server_registration_admission_changed`: `ServerRegistrationAdmissionChangedEvent`

### `user`

- `evt.user.{userId}.account_created`: `UserAccountCreatedEvent`
- `evt.user.{userId}.login_changed`: `UserLoginChangedEvent`
- `evt.user.{userId}.display_name_changed`: `UserDisplayNameChangedEvent`
- `evt.user.{userId}.avatar_set`: `UserAvatarSetEvent`
- `evt.user.{userId}.avatar_cleared`: `UserAvatarClearedEvent`
- `evt.user.{userId}.verified_email_added`: `UserVerifiedEmailAddedEvent`
- `evt.user.{userId}.sessions_revoked`: `UserSessionsRevokedEvent` (private auth-generation fact)
- `evt.user.{userId}.password_hash_changed`: `UserPasswordHashChangedEvent`
- `evt.user.{userId}.oidc_subject_linked`: `UserOIDCSubjectLinkedEvent` (legacy replay only)
- `evt.user.{userId}.server_preferences_changed`: `UserServerPreferencesChangedEvent`
- `evt.user.{userId}.login_cooldown_cleared`: `UserLoginCooldownClearedEvent`
- `evt.user.{userId}.account_deleted`: `UserAccountDeletedEvent`
- `evt.user.{userId}.login_cooldown_started`: `UserLoginCooldownStartedEvent`
- `evt.user.{userId}.user_key_shredded`: `UserKeyShreddedEvent`
- `evt.user.{userId}.dek_generated`: `UserDEKGeneratedEvent`
- `evt.user.{userId}.external_identity_linked`: `UserExternalIdentityLinkedEvent`
- `evt.user.{userId}.custom_status_set`: `UserCustomStatusSetEvent`
- `evt.user.{userId}.custom_status_cleared`: `UserCustomStatusClearedEvent`
- `evt.user.{userId}.external_identity_unlinked`: `UserExternalIdentityUnlinkedEvent`
- `evt.user.{userId}.user_key_shredding_requested`: `UserKeyShreddingRequestedEvent`
- `evt.user.{userId}.bot_api_key_created`: `BotApiKeyCreatedEvent` (historical events without ID or name project as the `legacy` key)
- `evt.user.{userId}.bot_api_key_rotated`: `BotApiKeyRotatedEvent` (compatibility only; current commands do not write replace-all rotations)
- `evt.user.{userId}.bot_owner_reassigned`: `BotOwnerReassignedEvent`
- `evt.user.{userId}.bio_changed`: `UserBioChangedEvent`
- `evt.user.{userId}.bot_incoming_webhook_rotated`: `BotIncomingWebhookRotatedEvent` (read only; current servers do not write it)
- `evt.user.{userId}.bot_incoming_webhook_disabled`: `BotIncomingWebhookRevokedEvent` (legacy token for the revoke fact)
- `evt.user.{userId}.bot_incoming_webhook_enabled`: `BotIncomingWebhookCreatedEvent` (legacy token for the create fact)
- `evt.user.{userId}.bot_api_key_added`: `BotApiKeyAddedEvent`
- `evt.user.{userId}.bot_api_key_revoked`: `BotApiKeyRevokedEvent`
- `evt.user.{userId}.primary_email_changed`: `UserPrimaryEmailChangedEvent`
- `evt.user.{userId}.account_deactivation_changed`: `UserAccountDeactivationChangedEvent`
- `evt.user.{userId}.email_verification_code_issued`: `EmailVerificationCodeIssuedEvent`
- `evt.user.{userId}.password_reset_link_issued`: `PasswordResetLinkIssuedEvent`
- `evt.user.{userId}.account_deletion_confirmation_issued`: `AccountDeletionConfirmationIssuedEvent`
- `evt.user.{userId}.password_reset_completed`: `PasswordResetCompletedEvent`
- `evt.user.{userId}.login_succeeded`: `LoginSucceededEvent`
- `evt.user.{userId}.logout_succeeded`: `LogoutSucceededEvent`
- `evt.user.{userId}.auth_code_issued`: `AuthCodeIssuedEvent`
- `evt.user.{userId}.auth_code_exchange_succeeded`: `AuthCodeExchangeSucceededEvent`
- `evt.user.{userId}.auth_code_exchange_failed`: `AuthCodeExchangeFailedEvent`
- `evt.user.{userId}.bearer_token_issued`: `BearerTokenIssuedEvent`
- `evt.user.{userId}.bearer_token_revoked`: `BearerTokenRevokedEvent`
- `evt.user.{userId}.oauth_consent_granted`: `OAuthConsentGrantedEvent`
- `evt.user.{userId}.oauth_consent_denied`: `OAuthConsentDeniedEvent`
- `evt.user.{userId}.oauth_scoped_consent_granted`: `OAuthScopedConsentGrantedEvent`
- `evt.user.{userId}.oauth_scoped_consent_denied`: `OAuthScopedConsentDeniedEvent`
- `evt.user.{userId}.privileged_mode_activated`: `PrivilegedModeActivatedEvent`
- `evt.user.{userId}.privileged_mode_deactivated`: `PrivilegedModeDeactivatedEvent`
- `evt.user.{botId}.bot_outbound_webhook_configured`: `BotOutboundWebhookConfiguredEvent`
- `evt.user.{botId}.bot_outbound_webhook_updated`: `BotOutboundWebhookUpdatedEvent`
- `evt.user.{botId}.bot_outbound_webhook_revoked`: `BotOutboundWebhookRevokedEvent`

### `rbac`

- `evt.rbac.{server|scopeId}.role_created`: `RbacRoleCreatedEvent`
- `evt.rbac.{server|scopeId}.role_display_name_changed`: `RbacRoleDisplayNameChangedEvent`
- `evt.rbac.{server|scopeId}.role_description_changed`: `RbacRoleDescriptionChangedEvent`
- `evt.rbac.{server|scopeId}.role_deleted`: `RbacRoleDeletedEvent`
- `evt.rbac.{server|scopeId}.roles_reordered`: `RbacRolesReorderedEvent`
- `evt.rbac.{server|scopeId}.role_assigned`: `RbacRoleAssignedEvent`
- `evt.rbac.{server|scopeId}.role_revoked`: `RbacRoleRevokedEvent`
- `evt.rbac.{server|dm|scopeId}.permission_granted`: `RbacPermissionGrantedEvent`
- `evt.rbac.{server|dm|scopeId}.permission_denied`: `RbacPermissionDeniedEvent`
- `evt.rbac.{server|dm|scopeId}.permission_cleared`: `RbacPermissionClearedEvent`
- `evt.rbac.{server|scopeId}.role_pingable_changed`: `RbacRolePingableChangedEvent`
- `evt.rbac.{server|scopeId}.role_protection_changed`: `RbacRoleProtectionChangedEvent`

### `auth`

- `evt.auth.server.registration_verification_code_issued`: `RegistrationVerificationCodeIssuedEvent`
- `evt.auth.server.login_failed`: `LoginFailedEvent`

### `authorization`

- `evt.authorization.server.fence_advanced`: `AuthorizationFenceAdvancedEvent` (historical replay only)

### `invitation`

- `evt.invitation.{invitationId}.created`: `InvitationCreatedEvent`
- `evt.invitation.{invitationId}.redeemed`: `InvitationRedeemedEvent`
- `evt.invitation.{invitationId}.revoked`: `InvitationRevokedEvent`

### `oauth_client`

- `evt.oauth_client.{sha256(clientId)}.authorization_recorded`: `OAuthClientAuthorizationRecordedEvent`
- `evt.oauth_client.{sha256(clientId)}.policy_changed`: `OAuthClientPolicyChangedEvent`

### `setup`

- `evt.setup.server.server_setup_offered`: `ServerSetupOfferedEvent`
- `evt.setup.server.server_initialized`: `ServerInitializedEvent`

### `import`

- `evt.import.server.import_progressed`: `ImportProgressedEvent` (decode only; no new writes)

### `operator_operation`

- `evt.operator_operation.{uuid}.operator_operation_completed`: `OperatorOperationCompletedEvent`

## Notification subjects

`NOTIFICATIONS` stores these four fixed subjects (`notificationstream.Subjects`):

- `notifications.signalled`
- `notifications.read`
- `notifications.removed`
- `notifications.alert_resolved`

## Pubsub subjects

Publishers derive these subjects in
[`event_publishing.go`](../../cli/internal/core/event_publishing.go).
`MyEventsModel` parses them.

- `live.sync.user.{userId}.notification_v2`
- `live.sync.user.{userId}.notification_unread`
- `live.sync.user.{userId}.thread_viewer_state`
- `live.sync.user.{userId}.room_read`
- `live.sync.user.{userId}.session_terminated`
- `live.sync.user.{userId}.presence_preference`
- `live.sync.room.{kind}.{roomId}.user_typing`

## NATS service subjects

Queue group `svc.chatto_ext.search.v1`. Payloads are `chatto.search.v1`
protobufs.

- `svc.chatto_ext.search.v1.query`: `QueryRequest` / `QueryResponse`.
- `svc.chatto_ext.search.v1.status`: `GetStatusRequest` / `GetStatusResponse`.
- `svc.chatto_ext.search.v1.status.startup`: same messages; Chatto asks it only
  when no ready provider answers `status`.

## LOG subjects

- `log.bot_webhook.{botId}.{webhookId}.delivery_failed.{deliveryId}`: terminal
  webhook delivery failure
  ([`operational_log.go`](../../cli/internal/core/operational_log.go)).

## Background job facts

Subject: `jobs.{type}.{jobId}.{fact}` in `JOBS`.

- Facts: `queued`, `started`, `attempt_failed`, `succeeded`, `failed`,
  `retried`, `deleted` ([`pkg/jobs/queue.go`](../../pkg/jobs/queue.go)).
- Job types (`jobTypes` in [`jobs.go`](../../cli/internal/core/jobs.go)):
  `email`, `webhook`, `media`, `notification_alert`, `neighborhood_refresh`,
  `asset_cleanup`, `branding_cleanup`, `message_body_erasure`,
  `call_key_cleanup`, `push_subscription_cleanup`,
  `runtime_credential_cleanup`, `user_key_shredding`.
- The `webhook` job payload is `chatto.core.job.v1.WebhookJob`.
