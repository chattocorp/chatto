<!--
@component

Shows a user's profile card. On desktop, renders as a floating popover anchored to the trigger
element. On mobile (touch devices), renders as a bottom sheet. This dual behavior comes from
ContextMenu, which handles both modes automatically.

The optional profile callback is supplied only by room surfaces. Other uses
keep the compact menu. The viewer's own human profile also links to its server's
profile settings.

**Props:**
- `user` - The user to display (must include id, login, displayName, presenceStatus)
- `anchorRect` - Bounding rect of the trigger element (used for desktop positioning)
- `position` - Viewport point used by right-click and long-press triggers
- `presentation` - Optional floating/sheet presentation selected by the trigger
The card shows the shared profile header (avatar, display name, login with
presence, custom status, and visible roles), then one menu section of
commands.

- `canSendMessage` - Whether to show the "Open conversation" command
- `onSendMessage` - Callback when "Open conversation" is clicked
- `canBanFromRoom` - Whether to show the room removal action
- `banningFromRoom` - Whether the room removal action is currently running
- `onBanFromRoom` - Callback when "Remove from room" is clicked
- `onOpenProfile` - Optional callback that opens the full room-sidebar profile
- `extraActions` - Optional host actions, rendered before profile actions
- `onClose` - Callback to close the popover/sheet
-->
<script lang="ts">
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

  let {
    user,
    anchorRect,
    position,
    presentation = 'auto',
    canSendMessage = false,
    canBanFromRoom = false,
    banningFromRoom = false,
    audioSource = 'voiceVolume',
    extraActions,
    header,
    onSendMessage,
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
    };
    anchorRect?: { top: number; bottom: number; left: number } | null;
    position?: { x: number; y: number };
    presentation?: 'auto' | 'floating' | 'sheet';
    canSendMessage?: boolean;
    canBanFromRoom?: boolean;
    banningFromRoom?: boolean;
    /** Defaults to microphone controls; screen-share cards select streamVolume. */
    audioSource?: ParticipantVolumeControl;
    /** Host-owned actions rendered before profile actions, within this menu's context. */
    extraActions?: Snippet;
    /** Optional host content before the profile and its actions. */
    header?: Snippet;
    onSendMessage?: () => void;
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
  const customStatus = $derived(user.deleted ? null : getLiveCustomStatus(user.id, null));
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
  {@render header?.()}
  <div class="overflow-hidden inset-content" data-testid="user-menu-profile">
    <ProfileHeader {user} name={displayName} {login} {presence} {customStatus} />
  </div>

  {@render extraActions?.()}

  <!-- One section for every command; the destructive one comes last. -->
  <MenuSection>
    <UserCommands
      {user}
      {canSendMessage}
      {canBanFromRoom}
      {banningFromRoom}
      {onSendMessage}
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
</ContextMenu>
