<script lang="ts">
  import { serverOrigin } from './config';
  let {
    name,
    src,
    own = false,
    header = false
  }: { name: string; src?: string | null; own?: boolean; header?: boolean } = $props();
  let failed = $state('');
  // Do not leak the reader's IP to profile-controlled third-party hosts.
  const url = $derived.by(() => {
    if (!src || !URL.canParse(src, serverOrigin)) return;
    const image = new URL(src, serverOrigin);
    if (image.origin === serverOrigin && image.href !== failed) return image.href;
  });
</script>

<span
  aria-hidden="true"
  class={[
    'grid size-9 shrink-0 place-items-center overflow-hidden rounded-full font-semibold text-sm',
    header ? 'bg-on-wash text-wash' : own ? 'bg-lime text-on-lime' : 'bg-[#ffd23f] text-[#2b2000]'
  ]}
>
  {#if url}<img
      src={url}
      alt=""
      width="36"
      height="36"
      referrerpolicy="no-referrer"
      onerror={() => (failed = url ?? '')}
    />
  {:else}{Array.from(name)[0]?.toUpperCase()}{/if}
</span>
