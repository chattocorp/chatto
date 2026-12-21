<script lang="ts">
  import { onDestroy } from 'svelte';
  import { listReports, type ReportRoom } from './session';
  import type { Report } from './reports';
  import Star from './Star.svelte';

  let {
    room,
    rootId,
    busy,
    switchTo
  }: {
    room: ReportRoom;
    rootId: string | null;
    busy: boolean;
    switchTo: (id: string | null) => void;
  } = $props();
  let dialog: HTMLDialogElement;
  let create: HTMLButtonElement;
  let request: AbortController;
  let reports = $state.raw<Report[]>([]);
  let next = $state<number | null>(0);
  let loading = $state(false);
  let failed = $state(false);

  function activity(value: string) {
    const today = new Date();
    const date = new Date(value);
    const yesterday = new Date(today.getFullYear(), today.getMonth(), today.getDate() - 1);
    if (date.toDateString() === today.toDateString())
      return date.toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit' });
    if (date.toDateString() === yesterday.toDateString()) return 'Yesterday';
    return date.toLocaleDateString('en-GB', {
      day: 'numeric',
      month: 'short',
      year: date.getFullYear() === today.getFullYear() ? undefined : 'numeric'
    });
  }

  async function load() {
    if (next === null) return;
    loading = true;
    failed = false;
    const { signal } = request;
    try {
      const page = await listReports(room, signal, next);
      if (signal.aborted) return;
      // Activity can move a row across page boundaries while the panel is open.
      const seen = new Set(reports.map((item) => item.id));
      reports = [...reports, ...page.items.filter((item) => !seen.has(item.id))];
      next = page.next;
    } catch {
      if (!signal.aborted) failed = true;
    } finally {
      if (!signal.aborted) loading = false;
    }
  }

  function show() {
    request = new AbortController();
    reports = [];
    next = 0;
    dialog.showModal();
    create.focus();
    void load();
  }
  function choose(id: string | null) {
    dialog.close();
    switchTo(id);
  }
  onDestroy(() => request?.abort());
</script>

<button
  class="ms-auto flex items-center gap-1.5 text-[0.9375rem] font-semibold"
  aria-haspopup="dialog"
  onclick={show}
>
  <span class="icon-[lucide--messages-square]" aria-hidden="true"></span>Conversations
</button>
<dialog
  bind:this={dialog}
  class="history bg-bg text-ink wide:bg-raised"
  aria-labelledby="history-title"
  onclose={() => {
    if (dialog.open) return;
    request.abort();
    reports = [];
  }}
  closedby="any"
>
  <div class="flex items-center justify-between mb-3">
    <h2 class="font-bold italic text-[1.875rem] tracking-[-0.03em] leading-none" id="history-title">
      Conversations
    </h2>
    <button
      class="grid place-items-center rounded-full hover:bg-panel"
      aria-label="Close"
      onclick={() => dialog.close()}
      ><span class="icon-[lucide--x]" aria-hidden="true"></span></button
    >
  </div>
  <button
    class="primary shrink-0 w-full"
    bind:this={create}
    disabled={busy}
    onclick={() => choose(null)}
    ><span class="icon-[lucide--message-square-plus]" aria-hidden="true"></span>New conversation</button
  >
  <div class="mt-3 min-h-0 overflow-y-auto p-1 -mx-1">
    <ul class="grid gap-1">
      {#each reports as item (item.id)}
        <li>
          <button
            class="w-full text-start px-3 py-[11px] rounded-[14px] hover:bg-panel aria-current:bg-panel"
            aria-current={item.id === rootId ? 'true' : undefined}
            onclick={() => choose(item.id)}
            disabled={busy}
          >
            <span class="font-medium line-clamp-2" dir="auto"
              >{item.title || 'Untitled conversation'}</span
            >
            <span class="flex gap-2 items-center text-[0.8125rem] text-dim mt-1">
              {#if item.id === rootId}<span
                  class="rounded-full bg-lime px-2 font-semibold text-on-lime">Current</span
                >{/if}
              <time datetime={item.date}>{activity(item.date)}</time>
            </span>
          </button>
        </li>
      {/each}
    </ul>
    {#if loading}<p class="flex items-center gap-2 p-2" role="status">
        <span class="size-7 progress-star text-pink"><Star /></span>Loading your conversations
      </p>
    {:else if failed}
      <p class="text-danger" role="alert">We couldn’t load your conversations.</p>
      <button class="action" onclick={load}>Try again</button>
    {:else if !reports.length}<p class="text-dim p-2">
        No conversations yet. Your first message starts one.
      </p>
    {:else if next !== null}<button class="action px-3" onclick={load}>Load more</button>{/if}
  </div>
</dialog>

<style>
  .history {
    position: fixed;
    inset: 68px 0 0;
    margin: 0;
    width: 100%;
    height: calc(100dvh - 68px);
    max-width: none;
    max-height: none;
    padding: 16px 16px calc(16px + env(safe-area-inset-bottom));
  }
  .history[open] {
    display: flex;
    flex-direction: column;
  }
  .history::backdrop {
    background: transparent;
  }
  @media (min-width: 600px) {
    .history {
      inset: auto;
      top: 62px;
      inset-inline-end: max(24px, calc(50vw - 336px));
      width: 420px;
      height: auto;
      max-height: 70dvh;
      border: 1px solid var(--rule);
      border-radius: 22px;
      padding: 14px;
      box-shadow: 0 12px 48px #0002;
    }
  }
</style>
