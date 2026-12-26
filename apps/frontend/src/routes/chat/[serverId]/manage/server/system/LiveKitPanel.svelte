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

  import { statusIcon, healthLabels } from './healthPresentation';
  import { useSystem } from './systemContext';
  const system = useSystem();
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
      case 'unavailable':
        return {
          tone: 'muted' as const,
          label: m('admin.system.health.unavailable'),
          summary: m('admin.system.livekit_unavailable')
        };
      case 'error':
        return {
          tone: 'danger' as const,
          label: m('admin.system.livekit.state_error'),
          summary: m('admin.system.livekit.summary_error')
        };
    }
  }

  const described = $derived(describeState(status.connectionState));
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

<Panel title={m('admin.system.livekit.title')} icon="iconify icon-[uil--video]">
  <div class="flex flex-col gap-4" data-testid="livekit-panel">
    <div
      class={[
        'flex flex-wrap items-center gap-3 rounded-xl p-4',
        described.tone === 'success'
          ? 'bg-success/10'
          : described.tone === 'danger'
            ? 'bg-danger/10'
            : 'bg-muted/10'
      ]}
    >
      <span aria-hidden="true" class="iconify icon-[uil--video] text-2xl"></span>
      <Pill tone={described.tone}>{described.label}</Pill>
      <span class="min-w-40 flex-1 text-sm">{described.summary}</span>
    </div>
    {#if status.configured && system.readings.some((reading) => reading.livekit !== status.connectionState)}
      <div class="flex flex-wrap items-center gap-2 text-sm text-muted">
        {m('admin.system.recent_readings')}
        <div class="flex flex-wrap gap-1" dir="ltr">
          {#each system.readings as reading, i (i)}
            {@const state = describeState(reading.livekit)}
            <span
              role="img"
              aria-label={state.label}
              title={state.label}
              class={[
                'iconify text-lg',
                reading.livekit === 'ok'
                  ? 'icon-[uil--check-circle] text-success'
                  : reading.livekit === 'not_configured' || reading.livekit === 'unavailable'
                    ? 'icon-[uil--minus-circle] text-muted'
                    : 'icon-[uil--times-circle] text-danger'
              ]}
            ></span>
          {/each}
        </div>
      </div>
    {/if}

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

      <div class={['grid gap-3', status.lastRejectedWebhookAt && 'sm:grid-cols-2']}>
        <div class="surface-box p-4">
          <div class="flex items-center gap-2 text-sm text-muted">
            <span
              aria-hidden="true"
              class={[
                'iconify text-lg',
                status.lastWebhookAt ? 'icon-[uil--check-circle] text-success' : 'icon-[uil--clock]'
              ]}
            ></span>{m('admin.system.livekit.last_webhook')}
          </div>
          <div class="mt-2 font-medium">{formatTimestamp(status.lastWebhookAt)}</div>
        </div>
        {#if status.lastRejectedWebhookAt}<div class="surface-box p-4">
            <div class="flex items-center gap-2 text-sm text-muted">
              <span
                aria-hidden="true"
                class={[
                  'iconify text-lg',
                  webhooksRejected
                    ? 'icon-[uil--exclamation-triangle] text-warning'
                    : 'icon-[uil--clock]'
                ]}
              ></span>{m('admin.system.livekit.last_rejected_webhook')}
            </div>
            <div class={['mt-2 font-medium', webhooksRejected && 'text-warning']}>
              {formatTimestamp(status.lastRejectedWebhookAt)}
            </div>
          </div>{/if}
      </div>
      <details class="surface-box p-4" open={!status.lastWebhookAt || webhooksRejected}>
        <summary class="cursor-pointer font-medium text-action">{m('admin.system.details')}</summary
        >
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
        </DetailList>
      </details>

      <p class="text-sm text-muted">
        {m('admin.system.livekit.scope_help')}
        <a href={TURN_GUIDE_URL} target="_blank" rel="noopener noreferrer" class="link">
          {m('admin.system.livekit.turn_guide')}
        </a>
      </p>
    {/if}
  </div>
</Panel>
