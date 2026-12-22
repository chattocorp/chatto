<!--
@component

A channel room name with its room icon. The name wraps and
isolates user-authored text from the surrounding reading direction.
-->
<script lang="ts">
  import SearchMatch from '$lib/SearchMatch.svelte';
  import type { Range } from '$lib/roomSearch';
  import { m } from '$lib/i18n/messages';
  import { roomIcon, type RoomIconInput } from '$lib/render/roomIcon';

  let {
    name,
    format,
    isUniversal,
    isPrivate,
    isConversation,
    ranges,
    truncate = false
  }: RoomIconInput & {
    name: string;
    ranges?: Range[];
    /** Keep one line when the name shares a compact row. */
    truncate?: boolean;
  } = $props();
  const icon = $derived(roomIcon({ format, isUniversal, isPrivate, isConversation }));
  const iconLabel = $derived(
    icon.labelKey === 'room.directory.universal'
      ? m('room.create.universal_label')
      : icon.labelKey
        ? m(icon.labelKey)
        : undefined
  );
</script>

<span class="inline-flex items-baseline gap-2 max-inline-full min-inline-0">
  <span
    class={['shrink-0 text-muted', iconLabel && 'self-center', icon.className]}
    role={iconLabel ? 'img' : undefined}
    aria-label={iconLabel}
    aria-hidden={iconLabel ? undefined : true}>{icon.text}</span
  >
  <bdi class={['min-inline-0', truncate ? 'truncate' : 'break-words']}
    >{#if ranges}<SearchMatch text={name} {ranges} />{:else}{name}{/if}</bdi
  >
</span>
