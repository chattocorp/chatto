<script lang="ts">
  import { Drafts } from '$lib/drafts';
  import '../app.css';
  import { onMount, onDestroy, tick } from 'svelte';
  import Star from '$lib/Star.svelte';
  import SignIn from '$lib/SignIn.svelte';
  import Conversations from '$lib/Conversations.svelte';
  import Account from '$lib/Account.svelte';
  import Conversation from '$lib/Conversation.svelte';
  import { botName, serverName } from '$lib/config';
  import { openRoom, resume, type ReportRoom } from '$lib/session';
  import type { Login } from '$lib/signIn';
  import { remember, ReportError, unavailable } from '$lib/reports';
  import { deviceSession, type DeviceSession } from '$lib/device';

  let restoring = $state(true);
  let moving = $state(false);
  let entering = $state(false);
  let transitionTimer: ReturnType<typeof setTimeout>;
  function curtain(signingIn: boolean) {
    clearTimeout(transitionTimer);
    moving = true;
    entering = signingIn;
    transitionTimer = setTimeout(() => {
      moving = false;
      entering = false;
    }, 500);
  }
  let revokeFailed = $state(false);
  let session = $state.raw<DeviceSession>();
  let room = $state.raw<ReportRoom>();
  let pendingText = $state('');
  const busy = $derived(!!pendingText);
  const drafts = new Drafts();
  let rootId = $state<string | null>(null);
  let gone = $state(false);
  let expired = $state(false);
  let signedOut = $state(false);
  let failure = $state('');
  let errorPanel = $state<HTMLDivElement>();
  let draft = $state('');
  let uncertain = $state(false);

  let request: AbortController;
  let release: (() => void)[] = [];
  const viewer = $derived(session?.server.viewerUser ?? session?.user);
  const name = $derived(viewer?.displayName || viewer?.login || 'Account');

  let storageBlocked = $state(false);
  onMount(() => {
    try {
      accept();
    } finally {
      restoring = false;
    }
  });

  function accept(login?: Login) {
    failure = '';
    let current: ReturnType<typeof deviceSession>;
    try {
      current = deviceSession(login);
    } catch {
      fail('We couldn’t open your session.');
      return;
    }
    if (typeof current === 'string') {
      storageBlocked = current === 'storageBlocked';
      expired = current === 'expired';
      return;
    }
    if (login) curtain(true);
    revokeFailed = false;
    session = current;
    expired = false;
    signedOut = false;
    const expiredSession = () => {
      // The registry can replace a store when a session is revoked.
      queueMicrotask(() => {
        if (session === current) leave('expired');
      });
    };
    release = [
      current.server.onSessionEnded(expiredSession),
      current.server.onDispose(expiredSession),
      current.server.onRoomAccessLost((loss) => {
        if (loss.roomId === room?.roomId) fail(unavailable);
      }),
      current.server.onReset((reset) => {
        if (room && !reset.retainView) {
          clear();
          // Let the transport finish processing the reset. Respect a scheduled
          // reconnect, but recover a closed stream still marked connected.
          queueMicrotask(() => {
            if (session !== current) return;
            const { connection, realtimeSync } = current.server;
            if (realtimeSync.phase === 'empty' && connection.isConnected)
              connection.forceReconnect('report conversation reset');
            void open();
          });
        }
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
      restoreDraft(drafts.resume(room.key, result.rootId));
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
    if (ready) drafts.save(rootId, draft, pendingText, uncertain);
    ready = false;
    room = undefined;
    draft = '';
    uncertain = false;
    pendingText = '';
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
    remember(room.key, id);
    rootId = id;
    if (id) gone = false;
  }

  function restoreDraft(id: string | null) {
    select(id);
    const saved = drafts.take(id);
    draft = saved.text;
    uncertain = saved.uncertain;
  }

  function switchTo(id: string | null) {
    if (busy || (id && id === rootId)) return;
    drafts.save(rootId, draft, pendingText, uncertain);
    restoreDraft(id);
    gone = false;
    conversation++;
  }

  function leave(reason: 'signOut' | 'expired' | 'expiredElsewhere' = 'signOut') {
    const sessionExpired = reason !== 'signOut';
    for (const unsubscribe of release) unsubscribe();
    release = [];
    clear();
    if (!sessionExpired) drafts.clear();
    if (reason === 'expiredElsewhere') session?.close();
    else
      void session?.signOut(!sessionExpired).then((ok) => {
        if (!session) revokeFailed = !ok;
      });
    session = undefined;
    failure = '';
    curtain(false);
    expired = sessionExpired;
    signedOut = !sessionExpired;
  }

  onDestroy(() => {
    clearTimeout(transitionTimer);
    request?.abort();
    for (const unsubscribe of release) unsubscribe();
    session?.close();
  });
</script>

<svelte:window onstorage={(event) => session?.onStorage(event, leave)} />
<svelte:head><title>Talk to {botName}</title></svelte:head>
<div
  aria-hidden="true"
  class={['wash', (session || restoring) && 'band', moving && 'moving']}
></div>
<div
  class={[
    'mx-auto flex max-w-[720px] flex-col px-4 wide:px-6 wrap-anywhere',
    session ? 'h-dvh' : 'min-h-dvh',
    entering && 'entering'
  ]}
>
  <header class="on-wash flex h-[68px] shrink-0 items-center gap-2.5">
    <span class="size-7 shrink-0"><Star /></span>
    <h1 class={['font-semibold', session && 'max-wide:sr-only']}>Talk to {botName}</h1>
    {#if session}
      <div class="ms-auto flex items-center gap-4 wide:gap-[18px]">
        {#if room && ready}<Conversations {room} {rootId} {busy} {switchTo} />{/if}
        <Account
          {name}
          login={viewer?.login || ''}
          avatar={viewer?.avatarUrl}
          roomId={room?.roomId}
          {rootId}
          signOut={() => leave()}
        />
      </div>
    {/if}
  </header>
  {#if restoring}
    <p role="status" class="mt-auto">Opening your conversation</p>
  {:else if storageBlocked}
    <p class="notice mt-auto" role="alert">
      This page needs browser storage. Allow site data, then reload the page.
    </p>
  {:else if failure}
    <div role="alert" tabindex="-1" bind:this={errorPanel} class="notice mt-auto">
      <span class="text-danger"
        ><span class="icon-[lucide--circle-alert]" aria-hidden="true"></span> {failure}</span
      >
      <button class="action" onclick={() => (session ? open() : accept())}
        ><span class="icon-[lucide--rotate-cw]" aria-hidden="true"></span>Try again</button
      >
    </div>
  {:else if !session}
    {#if revokeFailed}<p role="alert" class="notice">
        Signed out on this device. We couldn’t confirm sign-out on Chatto.
      </p>{/if}
    <SignIn {accept} {expired} {signedOut} />
  {:else if room && ready}
    {#key conversation}<Conversation
        {room}
        {name}
        {rootId}
        {gone}
        bind:pendingText
        bind:uncertain
        {select}
        bind:draft
      />{/key}
  {:else if session.server.connection.realtimeConnectionFailed}
    <div class="notice mt-auto" role="alert">
      <span class="icon-[lucide--wifi-off]" aria-hidden="true"></span>We can’t reach {serverName}.
      <button
        class="action"
        onclick={() => {
          session?.server.connection.retry();
          void open();
        }}>Try again</button
      >
    </div>
  {:else}
    <div
      class={['mt-auto flex gap-3 items-center', entering ? 'dock' : 'mb-6 text-soft']}
      role="status"
    >
      <span class={['progress-star', entering ? 'size-7 text-lime' : 'size-16 text-pink']}
        ><Star /></span
      >Opening your conversation
    </div>
  {/if}
</div>
