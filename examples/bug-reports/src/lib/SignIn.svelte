<script lang="ts">
  import { onMount, onDestroy, tick } from 'svelte';
  import { botName, serverName, roomName } from './config';
  import { signIn, SignInError, type Login } from './signIn';
  import { returningVisitor } from './reports';

  let {
    accept,
    expired,
    signedOut
  }: { accept: (login: Login) => void; expired: boolean; signedOut: boolean } = $props();
  let returning = $state(returningVisitor());
  let handle = $state('');
  let field = $state<HTMLInputElement>();
  let headline: HTMLHeadingElement;
  let submit: HTMLButtonElement;
  let attempt = $state.raw<ReturnType<typeof signIn>>();
  let invalid = $state(false);
  let error = $state('');
  onMount(() => {
    if (signedOut) returning = false;
    if (expired) returning = true;
    const frame = requestAnimationFrame(() => {
      if (expired || signedOut) headline.focus();
      else if (matchMedia('(min-width:600px) and (pointer:fine)').matches)
        (returning ? submit : field)?.focus();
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
      accept(await attempt.result);
    } catch (reason) {
      error =
        reason instanceof SignInError
          ? reason.message
          : 'We couldn’t complete the sign-in. Try again.';
      attempt = undefined;
      await tick();
      submit?.focus();
    }
  }
</script>

<main class="mt-auto pb-[18px] wide:pb-[22px]">
  <h2 tabindex="-1" bind:this={headline} class="headline">
    {returning ? 'Welcome back' : 'Found a bug in Chatto? Tell the bot.'}
  </h2>
  {#if returning}
    <p class="lead">Sign in again to continue your conversation with {botName}.</p>
  {:else}
    <p class="lead">
      {botName} is an AI assistant and answers here. People from the Chatto team can read along and reply
      too.
    </p>
    <ul
      class="mt-[22px] grid gap-2.5 text-[0.9375rem] text-soft [&>li]:flex [&>li]:gap-2.5 [&_span]:mt-0.5 [&_span]:text-accent"
    >
      <li>
        <span class="icon-[lucide--server]" aria-hidden="true"></span>Signing in creates a Chatto
        account for you on {serverName}, or uses the one you have.
      </li>
      <li>
        <span class="icon-[lucide--eye]" aria-hidden="true"></span>Your conversation is a thread in
        #{roomName}. Everyone in that room can read it.
      </li>
      <li>
        <span class="icon-[lucide--sparkles]" aria-hidden="true"></span>An AI provider processes
        what you write to {botName}.
      </li>
      <li>
        <span class="icon-[lucide--at-sign]" aria-hidden="true"></span>Your public Bluesky name and
        picture are suggested for your account.
      </li>
    </ul>
  {/if}
  <details class="mt-2 text-sm leading-normal text-soft">
    <summary class="w-fit py-3 text-accent hover:underline">Which services receive data</summary>
    <ul class="grid list-disc gap-2 ps-5">
      <li>{serverName} receives your account details, your messages and your IP address.</li>
      <li>
        To sign you in, {serverName} contacts your handle’s domain, the directory that lists your account
        (plc.directory or your own web host) and the server that hosts your account. You approve the sign-in
        on that server, so it also sees your IP address.
      </li>
      <li>The AI provider behind {botName} receives the messages that {botName} answers.</li>
      <li>
        This page saves your thread ID on this device. It keeps your session in memory and your
        scroll position in this tab.
      </li>
    </ul>
  </details>
</main>
<form class="dock" onsubmit={start} novalidate>
  <div class="flex flex-col wide:flex-row gap-2">
    {#if !returning}
      <label class="field flex items-center gap-2 wide:flex-1 text-dim">
        <span class="sr-only">Your handle</span>
        <span aria-hidden="true" class="icon-[lucide--at-sign]"></span>
        <input
          bind:this={field}
          bind:value={handle}
          class="w-full min-w-0 self-stretch focus-visible:outline-none"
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
      </label>
    {/if}
    <button bind:this={submit} class={['primary', returning && 'w-full']} disabled={!!attempt}>
      {#if attempt}<span
          class="icon-[lucide--loader-circle] motion-safe:animate-spin"
          aria-hidden="true"
        ></span>Waiting
      {:else}{returning ? 'Continue' : 'Sign in'}<span
          aria-hidden="true"
          class="icon-[lucide--arrow-right] rtl:rotate-180"
        ></span>{/if}
    </button>
  </div>
  <div class="helper" id="hint">
    {#if attempt}
      <span role="status">Finish signing in in the window that opened.</span>
      <button type="button" class="action mx-2" onclick={attempt.focus}>Show window</button>
      <button type="button" class="action" onclick={attempt.cancel}>Cancel</button>
    {:else}
      {#if error || expired}
        <p role="alert" class="text-danger">
          <span aria-hidden="true" class="icon-[lucide--circle-alert]"></span>
          {error || 'Your session ended. Sign in again to continue.'}
        </p>
      {:else if !returning}
        Use your Bluesky or other Atmosphere handle.
      {/if}
      {#if returning}
        <button
          type="button"
          class="action"
          onclick={async () => {
            returning = false;
            error = '';
            await tick();
            field?.focus();
          }}>Use another handle</button
        >
      {/if}
    {/if}
  </div>
</form>
