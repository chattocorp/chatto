<!--
@component

Shows a user's Profile Card: the shared profile header (ProfileHeader), then
one menu section of commands (UserCommands), then audio controls when the user
is in the active call. On desktop it renders as a floating popover anchored to
the trigger element; on touch devices, as a bottom sheet. ContextMenu handles
both modes.

**Props:**
- `user` - The user to display (must include id, login, displayName, presenceStatus)
- `anchorRect` - Bounding rect of the trigger element (used for desktop positioning)
- `position` - Viewport point used by right-click and long-press triggers
- `presentation` - Optional floating/sheet presentation selected by the trigger
- `canSendMessage` - Whether to show the "Open conversation" command
- `onSendMessage` - Callback when "Open conversation" is clicked
- `onRemoveFromConversation` - Optional participant action to remove a peer
- `canBanFromRoom` - Whether to offer moderated removal
- `isConversation` - Whether the moderation action is for a conversation
- `onBanFromRoom` - Opens the moderation dialog
- `onOpenProfile` - Optional callback that opens the room sidebar's Profile View
  (shows "View profile"); only room surfaces supply it
- `audioSource` - Which call volume the audio controls adjust
- `header` - Optional host content before the profile
- `extraActions` - Optional host actions, rendered before the profile commands
- `onClose` - Callback to close the popover/sheet
-->
<script lang="ts">
  import RoomMenuActions from './RoomMenuActions.svelte';
  import type { RoomsListItem } from '$lib/state/server/navigation';
  import ProfileHeader from '$lib/components/users/ProfileHeader.svelte';
  import UserCommands from './UserCommands.svelte';
  import { serverUi } from '$lib/state/server/serverUi';
  import { PresenceStatus } from '@chatto/api-types/api/v1/presence_pb';

  import ParticipantAudioControls from '$lib/components/voice/ParticipantAudioControls.svelte';
  import type { ParticipantVolumeControl } from '$lib/state/server/callPreferences.svelte';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { ContextMenu, MenuSection } from '$lib/ui';
  import {
    getLiveDisplayName,
    getLiveLogin,
    getLiveCustomStatus
  } from '$lib/state/userProfiles.svelte';
  import { m } from '$lib/i18n/messages';
  import type { Snippet } from 'svelte';
  import type { CustomUserStatus } from '@chatto/client/api/userSummary';

  let {
    user,
    anchorRect,
    position,
    presentation = 'auto',
    canSendMessage = false,
    canBanFromRoom = false,
    isConversation = false,
    audioSource = 'voiceVolume',
    extraActions,
    notificationRoom,
    header,
    onSendMessage,
    onRemoveFromConversation,
    onBanFromRoom,
    onOpenProfile,
    onClose
  }: {
    user: {
      id: string;
      login: string;
      displayName: string;
      isBot?: boolean;
      /** Public human owner of an active bot. */
      bot?: { ownerUserId: string };
      deleted?: boolean;
      avatarUrl?: string | null;
      presenceStatus: PresenceStatus;
      /** The status the host knows; live profile updates take precedence. */
      customStatus?: CustomUserStatus | null;
    };
    anchorRect?: { top: number; bottom: number; left: number } | null;
    position?: { x: number; y: number };
    presentation?: 'auto' | 'floating' | 'sheet';
    canSendMessage?: boolean;
    canBanFromRoom?: boolean;
    isConversation?: boolean;
    /** Defaults to microphone controls; screen-share cards select streamVolume. */
    audioSource?: ParticipantVolumeControl;
    /** Host-owned actions rendered before profile actions, within this menu's context. */
    extraActions?: Snippet;
    /** Only the sidebar menu opened from this DM offers room settings. */
    notificationRoom?: RoomsListItem;
    /** Optional host content before the profile and its actions. */
    header?: Snippet;
    onSendMessage?: () => void;
    onRemoveFromConversation?: () => void;
    onBanFromRoom?: () => void;
    onOpenProfile?: (userId: string) => void;
    onClose?: () => void;
  } = $props();

  const serverScope = useServerScope();
  const voiceCall = $derived(serverUi(serverScope.store).voiceCall);
  // Only the active call's remote participants have listener-local volume controls.
  const audioParticipant = $derived(
    voiceCall?.connected
      ? voiceCall.participants?.find(
          (participant) => participant.identity === user.id && !participant.isLocal
        )
      : undefined
  );
  const displayName = $derived(getLiveDisplayName(user.id, user.displayName || user.login));
  const login = $derived(getLiveLogin(user.id, user.login));
  const presence = $derived(serverScope.store.presence.get(user.id) ?? user.presenceStatus);
  const customStatus = $derived(
    user.deleted ? null : getLiveCustomStatus(user.id, user.customStatus ?? null)
  );
</script>

<ContextMenu
  {position}
  anchor={anchorRect}
  {presentation}
  role="dialog"
  ariaLabel={m('chat.user_menu.profile')}
  class="w-72"
  onclose={() => onClose?.()}
>
  <RoomMenuActions room={notificationRoom} onClose={() => onClose?.()}>
    {#snippet children(notifications)}
      {@render header?.()}
      <div class="overflow-hidden inset-content" data-testid="user-menu-profile">
        <ProfileHeader {user} name={displayName} {login} {presence} {customStatus} />
      </div>

      {@render extraActions?.()}

      <!-- Keep destructive commands at the end of the section. -->
      <MenuSection>
        {@render notifications?.()}
        <UserCommands
          {user}
          {canSendMessage}
          {canBanFromRoom}
          {isConversation}
          {onSendMessage}
          {onRemoveFromConversation}
          {onBanFromRoom}
          {onOpenProfile}
          {onClose}
        />
      </MenuSection>

      {#if audioParticipant}
        <ParticipantAudioControls
          source={audioSource}
          settings={voiceCall.getParticipantAudio(audioParticipant.identity)}
          boostAvailable={voiceCall.audioBoostAvailable}
          onVolumeChange={(source, value) => voiceCall.setParticipantVolume(user.id, source, value)}
        />
      {/if}
    {/snippet}
  </RoomMenuActions>
</ContextMenu>
