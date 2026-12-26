<script lang="ts">
  import { onMount, onDestroy, tick, untrack } from 'svelte';
  import { MessageSendExpiredError } from '@chatto/client';
  import { StaleResponseError } from '@chatto/client/api/connect';
  import { createMessageAPI } from '@chatto/client/api/messages';
  import { botName, roomName, serverName } from './config';
  import { messageBody, newRows } from './reports';
  import type { ReportRoom } from './session';
  import Star from './Star.svelte';
  import Message from './Message.svelte';
  import Avatar from './Avatar.svelte';

  let {
    room,
    name,
    rootId,
    pendingText = $bindable(),
    uncertain = $bindable(),
    gone,
    select,
    draft = $bindable()
  }: {
    room: ReportRoom;
    name: string;
    rootId: string | null;
    pendingText: string;
    uncertain: boolean;
    gone: boolean;
    select: (id: string) => void;
    draft: string;
  } = $props();

  const connection = $derived(room.server.connection);
  const thread = $derived(rootId ? room.server.rooms.thread(room.roomId, rootId) : null);
  const rows = $derived(thread?.events.filter((row) => row.event.kind === 'messagePosted') ?? []);
  const connected = $derived(connection.isConnected);
  const body = $derived(messageBody(room.bot.login, draft));
  const tooLong = $derived(new TextEncoder().encode(body).length > 10000);
  const ready = $derived(connected && (!thread || thread.isCurrent));

  let content: HTMLElement;
  let field: HTMLTextAreaElement;
  let headline = $state<HTMLHeadingElement>();
  let disconnected = $state(false);
  let status = $state('');
  let actor = $state<string>();
  const botWorking = $derived(actor === room.bot.id);
  const working = $derived.by(() => {
    if (!actor) return '';
    if (botWorking) return botName + ' is working';
    const user = room.server.projection.users.get(actor)?.user;
    return (user?.displayName || user?.login || 'Someone') + ' is typing';
  });
  let more = $state(false);
  let log = $state<string[]>([]);
  const lifetime = new AbortController();

  type Pending = {
    operation: ReturnType<ReturnType<typeof createMessageAPI>['prepareMessage']>;
    text: string;
    root: string | null;
  };
  let pending = $state.raw<Pending>();
  let failed = $state(false);
  let retryable = $state(true);
  let slow = $state(false);

  onMount(() => {
    // The scroll region must be keyboard accessible even without links.
    content.tabIndex = 0;
    resize();
    focusComposer();
  });
  onDestroy(() => lifetime.abort());

  function focusComposer() {
    if (matchMedia('(pointer:coarse)').matches) (headline ?? content).focus();
    else field.focus();
  }

  $effect(() => {
    if (connected) {
      if (disconnected) status = 'Connected again';
      disconnected = false;
      return;
    }
    const timer = setTimeout(() => (disconnected = true), 2000);
    return () => clearTimeout(timer);
  });

  // Transient typing belongs to exactly one room and thread.
  $effect(() => {
    const id = rootId;
    const { server, roomId, viewerId } = room;
    if (!id) return;
    let timer: ReturnType<typeof setTimeout>;
    function reset() {
      clearTimeout(timer);
      actor = undefined;
    }
    const unsubscribe = server.onUpdate(({ event }) => {
      if (!event?.actorId || event.actorId === viewerId) return;
      const payload = event.event;
      if (payload.case !== 'userTyping' && payload.case !== 'messagePosted') return;
      if (payload.value.roomId !== roomId || payload.value.threadRootEventId !== id) return;
      if (payload.case === 'messagePosted') {
        if (event.actorId === actor) reset();
        return;
      }
      actor = event.actorId;
      if (nearEnd())
        void tick().then(() => {
          if (content) bottom();
        });
      clearTimeout(timer);
      timer = setTimeout(reset, 6000);
    });
    return () => {
      unsubscribe();
      reset();
    };
  });

  function bottom() {
    content.scrollTop = content.scrollHeight;
    more = false;
  }
  function nearEnd() {
    return content.scrollHeight - content.clientHeight - content.scrollTop <= 80;
  }
  async function scroll() {
    if (nearEnd()) more = false;
    const current = thread;
    if (
      !current ||
      content.scrollTop > 0 ||
      current.hasReachedStart ||
      current.isLoadingMore ||
      !current.isCurrent
    )
      return;
    const height = content.scrollHeight;
    await current.loadMore();
    await tick();
    if (current === thread && content && !content.scrollTop)
      content.scrollTop = content.scrollHeight - height;
  }

  // Track only the tail, so loading history never announces old messages.
  let fresh = $state.raw<string[]>([]);
  let tail: string | undefined;
  let catchingUp = false;
  $effect.pre(() => {
    const messages = rows;
    const current = ready;
    untrack(() => {
      if (!rootId) {
        tail = undefined;
        log = [];
        more = false;
        return;
      }
      if (!current) catchingUp = true;
      const { initial, added, mine, other } = newRows(messages, tail, room.viewerId);
      if (added.length && !catchingUp) fresh = added.map((row) => row.id);
      if (other.length) {
        log = catchingUp
          ? [`${other.length} new messages`]
          : other.map((row) => {
              const text = row.event.kind === 'messagePosted' ? row.event.body : '';
              return `${row.actor?.displayName || row.actor?.login || 'Someone'}: ${text || ''}`.slice(
                0,
                200
              );
            });
      }
      if (current) catchingUp = false;
      if (initial || mine || nearEnd()) {
        void tick().then(() => {
          if (content) bottom();
        });
      } else if (added.length) more = true;
      tail = messages.at(-1)?.id;
    });
  });

  function resize() {
    field.style.height = 'auto';
    field.style.height = field.scrollHeight + 2 + 'px';
  }
  function submit() {
    if (pending || !ready || !draft.trim() || tooLong) return;
    const operation = connection.getAPI(createMessageAPI).prepareMessage({
      roomId: room.roomId,
      body,
      ...(rootId ? { threadRootEventId: rootId } : { createThread: true })
    });
    pendingText = draft;
    uncertain = false;
    pending = { operation, text: draft.trim(), root: rootId };
    draft = '';
    field.focus();
    void tick().then(() => {
      if (field) {
        resize();
        bottom();
      }
    });
    void send(pending);
  }
  async function send(item: Pending) {
    failed = false;
    slow = false;
    status = '';
    const timer = setTimeout(() => (slow = true), 500);
    try {
      // Retry the same UUID. The server checks its original result atomically.
      const { event } = await item.operation.send({
        signal: AbortSignal.any([lifetime.signal, AbortSignal.timeout(30000)])
      });
      if (!event) throw new Error();
      if (lifetime.signal.aborted || rootId !== item.root) return;
      if (!item.root) select(event.id);
      pending = undefined;
      pendingText = '';
      status = 'Message sent';
    } catch (error) {
      retryable = !(
        error instanceof MessageSendExpiredError || error instanceof StaleResponseError
      );
      if (lifetime.signal.aborted) return;
      const follow = nearEnd();
      failed = true;
      if (follow) {
        await tick();
        if (!lifetime.signal.aborted) bottom();
      }
    } finally {
      clearTimeout(timer);
    }
  }
  async function remove() {
    if (!draft && pending) {
      draft = pendingText;
      uncertain = true;
    }
    pending = undefined;
    pendingText = '';
    failed = false;
    await tick();
    resize();
    field.focus();
  }
</script>

<main
  class="relative flex flex-col flex-1 min-h-0 overflow-y-auto pb-[18px] wide:pb-5"
  role="region"
  aria-label="Conversation"
  bind:this={content}
  onscroll={scroll}
>
  <div class="mt-auto">
    {#if !rootId && !pending}
      <div class="first-star"><Star /></div>
      <h2
        class="text-[clamp(2.75rem,15.5vw,5rem)] font-bold leading-[0.94] tracking-[-0.04em]"
        bind:this={headline}
        tabindex="-1"
      >
        What went <em class="text-pink">wrong?</em>
      </h2>
      {#if gone}<p class="mt-3">
          Your earlier conversation is no longer available. You can start a new one.
        </p>{/if}
      <p class="lead text-soft">
        Say what you did, what you expected and what happened instead. {botName} asks if it needs more.
      </p>
      <p class="lead">
        <span class="sr-only">For example: </span><em
          class="box-decoration-clone rounded bg-lime text-on-lime px-1"
          >“Voice messages stop after ten seconds when I lock my phone. I use the iOS app.”</em
        >
      </p>
      <p class="mt-4 text-sm text-dim">Signed in as <bdi>{name}</bdi></p>
    {/if}
    <ol>
      {#each rows as row, i (row.id)}
        <Message fresh={fresh.includes(row.id)} {row} previous={rows[i - 1]} {room} />
      {/each}
      {#if pending}
        <li
          class="new-message message mt-[18px] wide:mt-5 grid grid-cols-[36px_minmax(0,1fr)] gap-3"
        >
          <Avatar own {name} src={room.server.viewerUser?.avatarUrl} />
          <div class="max-w-[60ch]">
            <strong dir="auto" class="font-semibold">{name}</strong>
            {#if !failed && slow}<span class="ms-2 text-[0.8125rem] text-dim">Sending</span>{/if}
            <p class="whitespace-pre-wrap" dir="auto">{pending.text}</p>
            {#if failed}
              {@const item = pending}
              <div class="flex flex-wrap items-center gap-x-3 text-sm">
                <span role="alert" class="text-danger"
                  ><span class="icon-[lucide--circle-alert]" aria-hidden="true"></span> We couldn’t confirm
                  that this was sent.</span
                >
                <p>Check in Chatto before sending again.</p>
                {#if retryable}<button class="action" disabled={!ready} onclick={() => send(item)}
                    ><span class="icon-[lucide--rotate-cw]" aria-hidden="true"></span>Try again</button
                  >
                {/if}
                <button class="action" onclick={remove}>Remove</button>
              </div>
            {/if}
          </div>
        </li>
      {/if}
    </ol>
    {#if thread?.loadError}
      <div class="notice mt-3" role="alert">
        <span class="text-danger"
          ><span class="icon-[lucide--circle-alert]" aria-hidden="true"></span> We couldn’t load the messages.</span
        >
        <button class="action" onclick={() => thread?.jumpToLatest()}
          ><span class="icon-[lucide--rotate-cw]" aria-hidden="true"></span>Try again</button
        >
      </div>
    {:else if thread?.isInitialLoading}
      <div class="mt-4 flex gap-3 items-center text-pink">
        <span class="size-[42px] progress-star"><Star /></span>Loading messages
      </div>
    {:else if botWorking}
      <div class="mt-5 grid grid-cols-[36px_minmax(0,1fr)] items-center gap-3 text-pink">
        <span class="size-[42px] -ms-[3px] working-star"><Star /></span>
        <span class="text-[1.1875rem] font-semibold italic leading-[1.3]">{working}</span>
      </div>
    {:else if working}
      <p class="mt-3 ms-12 text-sm text-dim">{working}</p>
    {/if}
  </div>
</main>
<div class="sr-only" role="log">
  {#each log as line, i (i + line)}<p>{line}</p>{/each}
</div>
<div class="sr-only" role="status">
  {disconnected
    ? 'Connection lost. Reconnecting.'
    : thread?.isInitialLoading
      ? 'Loading messages'
      : working || status}
</div>
{#if disconnected}
  <div class="notice">
    <span aria-hidden="true" class="icon-[lucide--wifi-off]"></span>
    {#if connection.realtimeConnectionFailed}
      We can’t reach {serverName}.
      <button class="action" onclick={() => connection.retry()}
        ><span class="icon-[lucide--rotate-cw]" aria-hidden="true"></span>Try again</button
      >
    {:else}Connection lost. Reconnecting.{/if}
  </div>
{/if}
{#if more}
  <div class="relative">
    <button
      class="absolute bottom-3 start-1/2 -translate-x-1/2 flex whitespace-nowrap items-center gap-2 rounded-full font-bold bg-lime text-on-lime px-4 shadow-sm"
      onclick={() => {
        bottom();
        content.focus({ preventScroll: true });
      }}
    >
      <span class="icon-[lucide--arrow-down]" aria-hidden="true"></span>New messages
    </button>
  </div>
{/if}
<form
  class="dock"
  onsubmit={(e) => {
    e.preventDefault();
    submit();
  }}
>
  <div class="flex gap-2 items-end">
    <textarea
      bind:this={field}
      bind:value={draft}
      class="field flex-1 resize-none py-[13px] leading-6 max-h-[calc(9rem+28px)]"
      rows="1"
      dir="auto"
      aria-label="Write a message"
      aria-describedby="visibility"
      placeholder="Write a message"
      oninput={(event) => {
        if (!event.currentTarget.value) uncertain = false;
        resize();
      }}
      onkeydown={(e) => {
        if (
          e.key === 'Enter' &&
          !e.shiftKey &&
          !e.isComposing &&
          !matchMedia('(pointer:coarse)').matches
        ) {
          e.preventDefault();
          submit();
        }
      }}
    ></textarea>
    <button
      class="primary px-0! w-[52px]"
      aria-label="Send"
      disabled={!ready || !!pending || !draft.trim() || tooLong}
    >
      <span class="icon-[lucide--arrow-up]" aria-hidden="true"></span>
    </button>
  </div>
  <div id="visibility" class="helper">
    {#if uncertain && draft}<p role="alert" class="text-dock-danger">
        We couldn’t confirm that this was sent. Check in Chatto before sending again.
      </p>{/if}
    {#if tooLong}<p role="alert" class="text-dock-danger">
        This message is too long. Shorten it or send it in parts.
      </p>{/if}
    Everyone in #{roomName} can read this.
  </div>
</form>
