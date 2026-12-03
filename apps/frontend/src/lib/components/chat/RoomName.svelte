<!--
@component

A channel room name with its room icon. The name wraps and
isolates user-authored text from the surrounding reading direction.
-->
<script lang="ts">
  import { m } from '$lib/i18n/messages';
  import { roomIcon } from '$lib/render/roomIcon';

  let {
    name,
    isUniversal = false,
    isPrivate = false
  }: { name: string; isUniversal?: boolean; isPrivate?: boolean } = $props();
  const icon = $derived(roomIcon({ isUniversal, isPrivate }));
  const iconLabel = $derived(
    isPrivate
      ? m('room.create.private_label')
      : isUniversal
        ? m('room.create.universal_label')
        : undefined
  );
</script>

<span class="inline-flex min-w-0 items-baseline gap-2">
  <span
    class={['shrink-0 text-muted', iconLabel && 'self-center', icon.className]}
    role={iconLabel ? 'img' : undefined}
    aria-label={iconLabel}
    aria-hidden={iconLabel ? undefined : true}>{icon.text}</span
  >
  <bdi class="min-w-0 break-words">{name}</bdi>
</span>
