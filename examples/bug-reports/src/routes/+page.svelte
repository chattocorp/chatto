<script lang="ts">
  import { SvelteMap } from 'svelte/reactivity';
  import '../app.css';
  import { onMount, onDestroy, tick } from 'svelte';
  import Star from '$lib/Star.svelte';
  import SignIn from '$lib/SignIn.svelte';
  import Conversations from '$lib/Conversations.svelte';
  import Account from '$lib/Account.svelte';
  import Conversation from '$lib/Conversation.svelte';
  import { botName } from '$lib/config';
  import { openRoom, resume, type ReportRoom } from '$lib/session';
  import type { Login } from '$lib/signIn';
  import { remember, ReportError, unavailable } from '$lib/reports';

  import { deviceSession, type DeviceSession } from '$lib/device';

  let restoring = $state(true);
  let revokeFailed = $state(false);
  let session = $state.raw<DeviceSession>();
  let room = $state.raw<ReportRoom>();
  let busy = $state(false);
  const drafts = new SvelteMap<string | null, string>();
  let rootId = $state<string | null>(null);
  let gone = $state(false);
  let expired = $state(false);
  let signedOut = $state(false);
  let failure = $state('');
  let errorPanel = $state<HTMLDivElement>();
  let draft = $state('');
  let previousDraft: { key: string; rootId: string | null; text: string } | undefined;

  let request: AbortController;
  let release: (() => void)[] = [];
  const viewer = $derived(session?.server.viewerUser ?? session?.user);
  const name = $derived(viewer?.displayName || viewer?.login || 'Account');

  onMount(() => {
    accept();
    restoring = false;
  });

  function accept(login?: Login) {
    const current = deviceSession(login);
    if (typeof current === 'string') {
      expired = current === 'expired';
      return;
    }
    revokeFailed = false;
    session = current;
    expired = false;
    signedOut = false;
    const expiredSession = () => {
      // The registry can replace a store when a session is revoked.
      queueMicrotask(() => {
        if (session === current) leave(true);
      });
    };
    release = [
      current.server.onSessionEnded(expiredSession),
      current.server.onDispose(expiredSession),
      current.server.onRoomAccessLost((loss) => {
        if (loss.roomId === room?.roomId) fail(unavailable);
      }),
      current.server.onReset((reset) => {
        if (room && !reset.retainView) fail('We couldn’t open your conversation.');
      })
    ];
    void open();
  }

  async function open() {
    if (!session) return;
    failure = '';
    request?.abort();
    request = new AbortController();
    const { signal } = request;
    try {
      const destination = await openRoom(session.server, signal);
      signal.throwIfAborted();
      room = destination;

      const result = await resume(destination, signal);
      signal.throwIfAborted();

      gone = result.gone;
      select(result.rootId);
      if (previousDraft?.key === room.key && previousDraft.rootId === rootId)
        draft = previousDraft.text;
      previousDraft = undefined;
      ready = true;
    } catch (error) {
      if (!signal.aborted)
        fail(error instanceof ReportError ? error.message : 'We couldn’t open your conversation.');
    }
  }

  let ready = $state(false);
  let conversation = $state(0);
  function clear() {
    request?.abort();
    ready = false;
    room = undefined;
    draft = '';
    drafts.clear();
    busy = false;
    rootId = null;
    gone = false;
  }

  function fail(message: string) {
    clear();
    failure = message;
    void tick().then(() => errorPanel?.focus());
  }

  function select(id: string | null) {
    if (!room) return;
    if (busy && id && !rootId) drafts.delete(null);
    remember(room.key, id);
    rootId = id;
    if (id) gone = false;
  }

  function switchTo(id: string | null) {
    if (busy || (id && id === rootId)) return;
    if (draft) drafts.set(rootId, draft);
    else drafts.delete(rootId);
    select(id);
    gone = false;
    draft = drafts.get(id) ?? '';
    conversation++;
  }

  function leave(sessionExpired = false) {
    for (const unsubscribe of release) unsubscribe();
    release = [];
    previousDraft = sessionExpired && room ? { key: room.key, rootId, text: draft } : undefined;

    clear();
    void session?.signOut(!sessionExpired).then((ok) => {
      if (!session) revokeFailed = !ok;
    });
    session = undefined;
    failure = '';
    expired = sessionExpired;
    signedOut = !sessionExpired;
  }

  onDestroy(() => {
    request?.abort();
    for (const unsubscribe of release) unsubscribe();
    session?.close();
  });
</script>

<svelte:head><title>Talk to {botName}</title></svelte:head>
<div
  class={[
    'mx-auto flex max-w-[720px] flex-col px-4 wide:px-6 wrap-anywhere',
    session ? 'h-dvh' : 'min-h-dvh'
  ]}
>
  <header class="flex h-[68px] shrink-0 items-center gap-2.5">
    <span class="size-7 shrink-0"><Star /></span>
    <h1 class={['font-semibold', session && 'max-wide:sr-only']}>Talk to {botName}</h1>
    {#if session}
      {#if room && ready}<Conversations {room} {rootId} {busy} {switchTo} />{/if}
      <Account
        {name}
        login={viewer?.login || ''}
        avatar={viewer?.avatarUrl}
        roomId={room?.roomId}
        {rootId}
        signOut={() => leave()}
      />
    {/if}
  </header>
  {#if restoring}
    <p role="status" class="mt-auto">Opening your conversation</p>
  {:else if !session}
    {#if revokeFailed}<p role="alert" class="notice">
        Signed out on this device. We couldn’t confirm sign-out on Chatto.
      </p>{/if}
    <SignIn {accept} {expired} {signedOut} />
  {:else if failure}
    <div role="alert" tabindex="-1" bind:this={errorPanel} class="notice mt-auto">
      <span class="text-danger"
        ><span class="icon-[lucide--circle-alert]" aria-hidden="true"></span> {failure}</span
      >
      <button class="action" onclick={open}
        ><span class="icon-[lucide--rotate-cw]" aria-hidden="true"></span>Try again</button
      >
    </div>
  {:else if room && ready}
    {#key conversation}<Conversation
        {room}
        {name}
        {rootId}
        {gone}
        bind:busy
        {select}
        bind:draft
      />{/key}
  {:else}
    <div class="dock mt-auto flex gap-2 items-center" role="status">
      <span class="icon-[lucide--loader-circle] motion-safe:animate-spin" aria-hidden="true"
      ></span>Opening your conversation
    </div>
  {/if}
</div>
