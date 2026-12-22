<!--
@component

Shows the LiveKit voice and video call setup: the result of the server's
LiveKit API check, setup warnings, and the values that the LiveKit
configuration must match. Webhook times come from the Chatto server that
handled the request.
-->
<script lang="ts">
  import type { AdminLiveKitStatus } from '$lib/api/adminDiagnostics';
  import { DetailItem, DetailList, Hint, Panel, Pill } from '$lib/ui';
  import { m } from '$lib/i18n/messages';
  import { getLocale } from '$lib/i18n/runtime';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { formatDateTime, timeFormatSettingsFor } from '$lib/utils/formatTime';
  import { liveKitWebhooksRejected } from './systemHealth';

  let { status }: { status: AdminLiveKitStatus } = $props();

  /** TURN setup lives in LiveKit, so Chatto can only point to the guide. */
  const TURN_GUIDE_URL =
    'https://docs.chatto.run/guides/infrastructure/voice-calls/#turn-for-restrictive-networks';

  const serverScope = useServerScope();
  const userSettings = $derived(
    timeFormatSettingsFor(serverScope.store.currentUser.user?.settings)
  );

  /** Returns the pill tone, label, and summary for a LiveKit check result. */
  function describeState(state: AdminLiveKitStatus['connectionState']) {
    switch (state) {
      case 'ok':
        return {
          tone: 'success' as const,
          label: m('admin.system.livekit.state_ok'),
          summary: m('admin.system.livekit.summary_ok')
        };
      case 'not_configured':
        return {
          tone: 'muted' as const,
          label: m('admin.system.livekit.state_not_configured'),
          summary: m('admin.system.livekit.summary_not_configured')
        };
      case 'unreachable':
        return {
          tone: 'danger' as const,
          label: m('admin.system.livekit.state_unreachable'),
          summary: m('admin.system.livekit.summary_unreachable')
        };
      case 'unauthorized':
        return {
          tone: 'danger' as const,
          label: m('admin.system.livekit.state_unauthorized'),
          summary: m('admin.system.livekit.summary_unauthorized')
        };
      case 'error':
      case 'unavailable':
        return {
          tone: 'danger' as const,
          label: m('admin.system.livekit.state_error'),
          summary: m('admin.system.livekit.summary_error')
        };
    }
  }

  const described = $derived(describeState(status.connectionState));
  const webhooksRejected = $derived(liveKitWebhooksRejected(status));

  function formatTimestamp(value: Date | null): string {
    return value
      ? formatDateTime(value, userSettings, getLocale())
      : m('admin.system.livekit.webhook_none');
  }
</script>

<Panel title={m('admin.system.livekit.title')} icon="iconify icon-[uil--video]">
  <div class="flex flex-col gap-4" data-testid="livekit-panel">
    <div class="flex flex-wrap items-start justify-between gap-3">
      <div class="min-w-0">
        <div class="text-sm text-muted">{m('admin.common.status')}</div>
        <div class="mt-1"><Pill tone={described.tone}>{described.label}</Pill></div>
      </div>
      <div class="max-w-2xl text-sm text-muted">{described.summary}</div>
    </div>

    {#if status.connectionError}
      <div class="font-mono text-xs break-words text-danger">{status.connectionError}</div>
    {/if}

    {#if status.configured}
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
        <DetailItem label={m('admin.system.livekit.last_webhook')}>
          {formatTimestamp(status.lastWebhookAt)}
        </DetailItem>
        <DetailItem label={m('admin.system.livekit.last_rejected_webhook')}>
          <span class={[webhooksRejected && 'text-warning']}
            >{formatTimestamp(status.lastRejectedWebhookAt)}</span
          >
        </DetailItem>
      </DetailList>

      <p class="text-sm text-muted">
        {m('admin.system.livekit.scope_help')}
        <a href={TURN_GUIDE_URL} target="_blank" rel="noopener noreferrer" class="link">
          {m('admin.system.livekit.turn_guide')}
        </a>
      </p>
    {/if}
  </div>
</Panel>
