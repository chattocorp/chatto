<!--
@component

Renders a LiveKit video track in a thumbnail-sized `<video>` element.
It can optionally include a small avatar overlay in the top-left corner for
identification.

Attaches the track to its `<video>` once. A new track mounts a new `<video>`.
Other parent updates, such as a participant mute, do not detach the track.
Detaching clears the video and makes the tile flash.

The explicit width/height attributes tell LiveKit's `adaptiveStream` what
resolution to request for sidebar-width tiles.

**Props:**
- `track` - The LiveKit video Track to display
- `name` - Participant display name (shown as tooltip)
- `user` - User object for the avatar overlay (same shape as UserAvatar's `user` prop)
- `showIdentityOverlay` - Whether to show the avatar overlay
- `fit` - How the video track should fit the tile. Camera thumbnails default to `cover`; screen shares should use `contain` to avoid cropping shared content.
- `fill` - Whether the video should fill its parent's height instead of using thumbnail aspect-ratio sizing.
- `mirrored` - Flips the video horizontally in the tile. The avatar and picture-in-picture video keep their original orientation.
-->
<script lang="ts">
  import { formatAccountName } from '@chatto/client/timeline/accountName';
  import type { Attachment } from 'svelte/attachments';
  import type { Track } from 'livekit-client';
  import type { PresenceStatus } from '@chatto/api-types/api/v1/presence_pb';
  import UserAvatar from '$lib/components/UserAvatar.svelte';
  import { registerCallVideo, releaseCallVideo } from '$lib/state/callPictureInPicture';

  let {
    track,
    name,
    user,
    showIdentityOverlay = true,
    fit = 'cover',
    fill = false,
    mirrored = false,
    videoAttachment
  }: {
    track: Track;
    name: string;
    user: {
      id: string;
      login: string;
      displayName: string;
      isBot?: boolean;
      deleted?: boolean;
      avatarUrl: string | null;
      presenceStatus: PresenceStatus;
    };
    showIdentityOverlay?: boolean;
    fit?: 'cover' | 'contain';
    fill?: boolean;
    /** Flip the video horizontally in the tile. Defaults to false. */
    mirrored?: boolean;
    /** Observe this track's exact video element without depending on parent mount order. */
    videoAttachment?: Attachment<HTMLVideoElement>;
  } = $props();

  /**
   * The track itself, apart from the parent object that supplied it. A derived
   * notifies its readers only when its value changes, so a parent update that
   * keeps the track, such as a participant mute, does not detach the video.
   */
  const videoTrack = $derived(track);

  /** Give each track its own element so a replacement cannot overwrite retained PiP media. */
  function attachVideo(element: HTMLVideoElement) {
    const attachedTrack = videoTrack;
    registerCallVideo(attachedTrack, element);
    attachedTrack.attach(element);
    return () => releaseCallVideo(attachedTrack, element);
  }
</script>

<div
  class={[
    'relative block w-full overflow-hidden rounded-md',
    fit === 'contain' ? 'bg-black' : 'bg-surface-emphasized',
    fill ? 'h-full min-h-0' : 'aspect-video'
  ]}
>
  {#key videoTrack}
    <video
      {@attach attachVideo}
      {@attach videoAttachment}
      width="640"
      height="360"
      class={[
        'h-full w-full',
        fit === 'contain' ? 'object-contain' : 'object-cover',
        mirrored && '-scale-x-100'
      ]}
      title={formatAccountName(name, user)}
      autoplay
      playsinline
      muted
    ></video>
  {/key}
  {#if showIdentityOverlay}
    <div class="absolute start-2 top-2 h-6 w-6 rounded-full ring-[1.5px] ring-surface">
      <UserAvatar {user} size="xs" />
    </div>
  {/if}
</div>
