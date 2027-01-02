<!--
@component

Shows the LiveKit voice and video call setup: the result of the server's
LiveKit API check, setup warnings, and the values that the LiveKit
configuration must match. Webhook times come from the Chatto server that
handled the request.
-->
<script lang="ts">
  import type { AdminLiveKitStatus } from '$lib/api/adminDiagnostics';
  import { DetailItem, DetailList, Hint } from '$lib/ui';
  import { m } from '$lib/i18n/messages';
  import { getLocale } from '$lib/i18n/runtime';
  import { useServerScope } from '$lib/state/servers/scope.svelte';
  import { formatDateTime, timeFormatSettingsFor } from '$lib/utils/formatTime';
  import { liveKitWebhooksRejected } from './systemHealth';

  import { statusIcon, healthLabels } from './healthPresentation';
  let { status }: { status: AdminLiveKitStatus } = $props();

  /** TURN setup lives in LiveKit, so Chatto can only point to the guide. */
  const TURN_GUIDE_URL =
    'https://docs.chatto.run/guides/infrastructure/voice-calls/#turn-for-restrictive-networks';

  const serverScope = useServerScope();
  const userSettings = $derived(
    timeFormatSettingsFor(serverScope.store.currentUser.user?.settings)
  );

  const summaries = {
    ok: 'admin.system.livekit.summary_ok',
    not_configured: 'admin.system.livekit.summary_not_configured',
    unreachable: 'admin.system.livekit.summary_unreachable',
    unauthorized: 'admin.system.livekit.summary_unauthorized',
    unavailable: 'admin.system.livekit_unavailable',
    error: 'admin.system.livekit.summary_error'
  } as const;
  const webhooksRejected = $derived(liveKitWebhooksRejected(status));

  // The checks reflect the last response, not an end-to-end call test.
  const checks = $derived([
    {
      label: m('admin.system.livekit.url'),
      state:
        status.connectionState === 'unreachable'
          ? 'critical'
          : status.insecureUrl
            ? 'warning'
            : status.connectionState === 'ok' || status.connectionState === 'unauthorized'
              ? 'ok'
              : 'unknown'
    },
    {
      label: m('admin.system.livekit.api_key'),
      state:
        status.connectionState === 'ok'
          ? 'ok'
          : status.connectionState === 'unauthorized'
            ? 'critical'
            : 'unknown'
    },
    {
      label: m('admin.system.livekit.webhook_key'),
      state: webhooksRejected ? 'warning' : status.lastWebhookAt ? 'ok' : 'unknown'
    }
  ] as const);
  const checkLabels = $derived(healthLabels());
  function formatTimestamp(value: Date | null): string {
    return value
      ? formatDateTime(value, userSettings, getLocale())
      : m('admin.system.livekit.webhook_none');
  }
</script>

<div class="flex flex-col gap-4" data-testid="livekit-panel">
  <p class="text-sm">{m(summaries[status.connectionState])}</p>
  {#if status.connectionError}
    <div class="font-mono text-xs break-words text-danger">{status.connectionError}</div>
  {/if}

  {#if status.configured}
    <ul class="flex flex-wrap gap-3">
      {#each checks as check (check.label)}
        <li class="flex grow basis-40 items-center gap-2 text-sm">
          <span
            role="img"
            aria-label={checkLabels[check.state]}
            title={checkLabels[check.state]}
            class={['iconify shrink-0 text-xl', statusIcon[check.state]]}
          ></span>{check.label}
        </li>
      {/each}
    </ul>
    {#if status.insecureUrl}
      <Hint tone="warning">{m('admin.system.livekit.insecure_url')}</Hint>
    {/if}
    {#if webhooksRejected}
      <Hint tone="warning">{m('admin.system.livekit.webhooks_rejected')}</Hint>
    {:else if !status.lastWebhookAt}
      <Hint>{m('admin.system.livekit.no_webhooks')}</Hint>
    {/if}

    <DetailList layout="stacked">
      <DetailItem label={m('admin.system.livekit.url')} mono>
        <bdi dir="ltr">{status.url}</bdi>
      </DetailItem>
      <DetailItem label={m('admin.system.livekit.api_key')} mono>
        <bdi dir="ltr">{status.apiKey}</bdi>
      </DetailItem>
      <DetailItem label={m('admin.system.livekit.webhook_url')} mono>
        <bdi dir="ltr">{status.webhookUrl || '-'}</bdi>
      </DetailItem>
      <DetailItem label={m('admin.system.livekit.webhook_key')}>
        {status.separateWebhookKey
          ? m('admin.system.livekit.webhook_key_separate')
          : m('admin.system.livekit.webhook_key_same')}
      </DetailItem>
      <DetailItem label={m('admin.system.livekit.last_webhook')}
        >{formatTimestamp(status.lastWebhookAt)}</DetailItem
      >
      {#if status.lastRejectedWebhookAt}<DetailItem
          label={m('admin.system.livekit.last_rejected_webhook')}
          >{formatTimestamp(status.lastRejectedWebhookAt)}</DetailItem
        >{/if}
    </DetailList>

    <p class="text-sm text-muted">
      {m('admin.system.livekit.scope_help')}
      <a href={TURN_GUIDE_URL} target="_blank" rel="noopener noreferrer" class="link">
        {m('admin.system.livekit.turn_guide')}
      </a>
    </p>
  {/if}
</div>
