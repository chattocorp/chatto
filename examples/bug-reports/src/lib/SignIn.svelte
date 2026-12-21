<script lang="ts">
  import { onMount, onDestroy, tick } from 'svelte';
  import Star from './Star.svelte';
  import { botName, serverName, roomName } from './config';
  import { signIn, SignInError, type Login } from './signIn';

  let {
    accept,
    expired,
    signedOut
  }: { accept: (login: Login) => void; expired: boolean; signedOut: boolean } = $props();

  let handle = $state('');
  let field = $state<HTMLInputElement>();
  let headline: HTMLHeadingElement;
  let submit = $state<HTMLButtonElement>();
  let show = $state<HTMLButtonElement>();
  let another = $state(false);
  const returning = $derived(expired && !another);
  const steps = [
    'Approve on your account’s site',
    'Confirm your Chatto profile',
    'Allow this page'
  ];
  let attempt = $state.raw<ReturnType<typeof signIn>>();
  let invalid = $state(false);
  let error = $state('');
  onMount(() => {
    const frame = requestAnimationFrame(() => {
      if (expired || signedOut) headline.focus();
      else if (matchMedia('(min-width:600px) and (pointer:fine)').matches) field?.focus();
    });
    return () => cancelAnimationFrame(frame);
  });
  onDestroy(() => attempt?.cancel());

  async function start(event: SubmitEvent) {
    event.preventDefault();
    if (attempt) return;
    const hint = returning ? undefined : handle.trim().replace(/^@/, '');
    if (hint !== undefined && !hint.includes('.')) {
      invalid = true;
      error = hint
        ? 'Enter the full handle, for example yourname.bsky.social.'
        : 'Enter your handle.';
      field?.focus();
      return;
    }
    error = '';
    invalid = false;
    try {
      attempt = signIn(hint);
      void tick().then(() => show?.focus());
      accept(await attempt.result);
    } catch (reason) {
      error =
        reason instanceof SignInError
          ? reason.message
          : 'We couldn’t complete the sign-in. Try again.';
      attempt = undefined;
      await tick();
      if (error === 'Sign-in was cancelled.' && field) field.focus();
      else submit?.focus();
    }
  }
</script>

<main class="on-wash mt-auto pb-2">
  <div class="hero">
    <div class={['hero-star', attempt && 'waiting']}><Star /></div>
    <h2 tabindex="-1" bind:this={headline} class="headline">
      {returning ? 'Welcome back.' : 'Found a bug?'}<br /><em
        >{returning ? 'Sign in again.' : 'Tell the bot.'}</em
      >
    </h2>
  </div>
  {#if returning}
    <p class="lead">Your session ended. Sign in and your conversation opens again.</p>
  {:else}
    <p class="lead">
      {botName} is an AI assistant and answers here. People from the Chatto team can read along and reply
      too.
    </p>
    <ul
      class="mt-4 wide:mt-6 grid wide:grid-cols-3 gap-[9px] wide:gap-6 text-[0.9375rem] leading-[1.42] text-on-wash-soft [&>li]:flex [&>li]:gap-2.5 [&_span]:text-on-wash"
    >
      <li>
        <span class="icon-[lucide--server]" aria-hidden="true"></span>Your first sign-in creates a
        Chatto account on {serverName} and suggests your public Bluesky name and picture.
      </li>
      <li>
        <span class="icon-[lucide--eye]" aria-hidden="true"></span>Your conversation is a thread in
        #{roomName}. Everyone in that room can read it.
      </li>
      <li>
        <span class="icon-[lucide--sparkles]" aria-hidden="true"></span>An AI provider processes
        what you write to {botName}.
      </li>
    </ul>
  {/if}
  <details class="text-sm leading-normal text-on-wash-soft">
    <summary class="w-fit list-none py-3 text-on-wash font-semibold underline underline-offset-3"
      >Which services receive data</summary
    >
    <ul class="grid list-disc gap-2 ps-5">
      <li>{serverName} receives your account details, your messages and your IP address.</li>
      <li>
        To sign you in, {serverName} contacts your handle’s domain, the directory that lists your account
        (plc.directory or your own web host) and the server that hosts your account. You approve the sign-in
        on that server, so it also sees your IP address.
      </li>
      <li>The AI provider behind {botName} receives the messages that {botName} answers.</li>
      <li>
        This page stores your sign-in and the ID of your current conversation on this device.
        Signing out removes them. This tab also keeps scroll and navigation data.
      </li>
    </ul>
  </details>
</main>
<form class="dock" onsubmit={start} novalidate>
  {#if attempt}
    <p
      role="status"
      class="mx-2 mt-1 mb-2 text-sm leading-normal font-semibold text-on-dock-strong"
    >
      Finish in the window that opened
    </p>
  {:else if !returning}
    <label
      for="handle"
      class="block mx-2 mt-1 mb-2 text-sm leading-normal font-semibold text-on-dock-strong"
      >Your Bluesky or other Atmosphere handle</label
    >
  {/if}
  <div class="flex flex-col wide:flex-row gap-2">
    {#if !returning}
      <div class="field flex items-center gap-2 wide:flex-1 text-dim">
        <span class="icon-[lucide--at-sign]" aria-hidden="true"></span>
        <input
          bind:this={field}
          bind:value={handle}
          id="handle"
          class="w-full min-w-0 self-stretch focus-visible:outline-none read-only:text-dim"
          aria-label="Your Bluesky or other Atmosphere handle"
          aria-invalid={invalid}
          aria-describedby="hint"
          placeholder="yourname.bsky.social"
          autocomplete="username"
          autocapitalize="none"
          autocorrect="off"
          spellcheck="false"
          inputmode="url"
          readonly={!!attempt}
          oninput={() => {
            invalid = false;
            error = '';
          }}
        />
      </div>
    {/if}
    {#if attempt}
      <div class={['flex gap-2', returning && 'flex-1']}>
        <button class="primary flex-1" type="button" bind:this={show} onclick={attempt.focus}
          >Show window</button
        >
        <button class="secondary" type="button" onclick={attempt.cancel}>Cancel</button>
      </div>
    {:else}
      <button bind:this={submit} class={['primary', returning && 'w-full']}
        >{returning ? 'Sign in again' : 'Sign in'}<span
          aria-hidden="true"
          class="icon-[lucide--arrow-right] rtl:rotate-180"
        ></span></button
      >
    {/if}
  </div>
  <div class="helper" id="hint">
    {#if error}<p role="alert" class="text-dock-danger mb-2">
        <span class="icon-[lucide--circle-alert]" aria-hidden="true"></span>
        {error}
      </p>{/if}
    {#if returning}
      A window opens. It asks only for what is still needed.
      {#if !attempt}<button
          type="button"
          class="action block!"
          onclick={async () => {
            another = true;
            error = '';
            await tick();
            field?.focus();
          }}>Use another handle</button
        >{/if}
    {:else}
      <p>
        {attempt
          ? 'It may ask you to do these, in this order:'
          : 'First time? The window asks for three things:'}
      </p>
      <ol
        class="mt-2 flex flex-col gap-1.5 wide:flex-row wide:flex-wrap wide:gap-x-[18px] text-on-dock-strong"
      >
        {#each steps as step, i (step)}<li class="step">
            <span aria-hidden="true">{i + 1}</span>{step}
          </li>{/each}
      </ol>
    {/if}
  </div>
</form>
