<script lang="ts">
  import Avatar from './Avatar.svelte';
  import { serverOrigin } from './config';
  let {
    name,
    login,
    avatar,
    roomId,
    rootId,
    startNew,
    signOut
  }: {
    name: string;
    login: string;
    avatar?: string | null;
    roomId?: string;
    rootId: string | null;
    startNew: () => void;
    signOut: () => void;
  } = $props();
  const href = $derived(
    serverOrigin +
      '/chat/-' +
      (roomId ? '/' + encodeURIComponent(roomId) : '') +
      (rootId ? '/' + encodeURIComponent(rootId) : '')
  );
  let menu: HTMLElement;
  let trigger: HTMLButtonElement;
  function position() {
    const rect = trigger.getBoundingClientRect();
    menu.style.insetInlineEnd = window.innerWidth - rect.right + 'px';
    menu.style.top = rect.bottom + 'px';
  }
</script>

<svelte:window onresize={position} />
<a
  class="ms-auto flex items-center gap-1.5 text-[0.9375rem]"
  {href}
  target="_blank"
  rel="external noopener noreferrer"
>
  Open in Chatto<span class="icon-[lucide--external-link]" aria-hidden="true"></span><span
    class="sr-only">opens in a new tab</span
  >
</a>
<button
  class="grid place-items-center ms-1.5 rounded-full"
  bind:this={trigger}
  popovertarget="account"
  aria-label={'Account: ' + name}
  onclick={position}
>
  <Avatar {name} src={avatar} />
</button>
<div
  id="account"
  popover="auto"
  bind:this={menu}
  class="fixed inset-auto w-[260px] max-w-[90vw] rounded-xl border border-rule bg-raised text-ink p-2 shadow-lg"
>
  <div class="px-2 py-1.5 wrap-anywhere">
    <p class="font-semibold" dir="auto">{name}</p>
    <p class="text-dim text-sm">@{login}</p>
  </div>
  {#if rootId}
    <button
      class="flex w-full rounded-lg items-center gap-2 px-2 hover:bg-panel"
      onclick={() => {
        menu.hidePopover();
        startNew();
      }}
    >
      <span aria-hidden="true" class="icon-[lucide--message-square-plus]"></span>New conversation
    </button>
  {/if}
  <button class="flex w-full rounded-lg items-center gap-2 px-2 hover:bg-panel" onclick={signOut}>
    <span aria-hidden="true" class="icon-[lucide--log-out]"></span>Sign out
  </button>
</div>
