<script lang="ts">
  import { page } from '$app/state';
  import { resolve } from '$app/paths';
  import { onMount } from 'svelte';
  import {
    deliverOAuthPopupResponse,
    oauthPopupResponseFromURL
  } from '@chatto/client/auth/oauthPopup';
  import { m } from '$lib/i18n/messages';
  import { EmptyState, LoadingPage, PageTitle } from '$lib/ui';
  import { Button } from '$lib/ui/form';

  let status = $state<'loading' | 'complete' | 'error'>('loading');
  let errorMessage = $state('');

  // Each registered callback carries a mode. A callback without one has no
  // waiting client, so this page never exchanges a code itself.
  onMount(() => {
    const popupResponse =
      page.url.searchParams.get('mode') === 'popup'
        ? oauthPopupResponseFromURL(new URL(page.url.href))
        : null;
    if (!popupResponse) {
      status = 'error';
      errorMessage = m('auth.callback.no_code');
      return;
    }
    if (!deliverOAuthPopupResponse(popupResponse)) {
      status = 'error';
      errorMessage = m('auth.callback.missing_flow');
      return;
    }
    // Give delivery a task boundary. A detached tab may refuse to close.
    window.setTimeout(() => {
      window.close();
      status = 'complete';
    }, 100);
  });
</script>

<PageTitle title={m('auth.callback.connecting_title')} />

<div class="flex min-h-0 flex-1 flex-col p-8">
  {#if status === 'loading'}
    <LoadingPage message={m('auth.callback.completing')} />
  {:else if status === 'complete'}
    <EmptyState icon="icon-[uil--check-circle]" title={m('auth.callback.complete_title')}>
      <p class="max-w-md">{m('auth.callback.complete_close')}</p>
    </EmptyState>
  {:else}
    <EmptyState icon="icon-[uil--exclamation-triangle]" title={m('auth.callback.failed_title')}>
      <div class="flex max-w-md flex-col items-center gap-4">
        <p>{errorMessage}</p>
        <Button href={resolve('/')} variant="secondary">{m('common.retry')}</Button>
      </div>
    </EmptyState>
  {/if}
</div>
