<!--
@component

Shows the NATS connection of the Chatto replica that handled the diagnostics
request. With more than one replica, other replicas can connect to a
different NATS node.
-->
<script lang="ts">
  import type { AdminConnectionInfo } from '$lib/api/adminDiagnostics';
  import { formatBytes, formatGoDuration } from '$lib/components/admin';
  import { DetailItem, DetailList, HelpTooltip, Panel } from '$lib/ui';
  import { m } from '$lib/i18n/messages';

  let { connection }: { connection: AdminConnectionInfo } = $props();
</script>

<Panel title={m('admin.system.broker')} icon="iconify icon-[uil--server]">
  <div class="flex flex-col gap-5">
    <div class="flex items-center justify-between gap-3">
      <div class="flex items-center gap-2 text-lg font-semibold">
        <span
          aria-hidden="true"
          class={['h-2.5 w-2.5 rounded-full', connection.connected ? 'bg-success' : 'bg-danger']}
        ></span>
        {connection.connected ? m('admin.system.connected') : m('admin.system.disconnected')}
      </div>
      <HelpTooltip label={m('admin.system.broker_scope_label')}>
        {m('admin.system.broker_scope_help')}
      </HelpTooltip>
    </div>

    <DetailList layout="stacked">
      <DetailItem label={m('admin.common.version')} mono>{connection.version || '-'}</DetailItem>
      <DetailItem label={m('admin.system.server_name')} mono>
        <span class="block truncate" title={connection.serverName}
          >{connection.serverName || '-'}</span
        >
      </DetailItem>
      <DetailItem label={m('admin.system.rtt')} mono>
        <span title={connection.rtt}>{connection.rtt ? formatGoDuration(connection.rtt) : '-'}</span
        >
      </DetailItem>
      <DetailItem label={m('admin.system.max_payload')} mono>
        {formatBytes(connection.maxPayload)}
      </DetailItem>
      <DetailItem label={m('admin.system.server_id')} mono class="sm:col-span-2">
        <span class="block truncate" title={connection.serverId}>{connection.serverId || '-'}</span>
      </DetailItem>
    </DetailList>
  </div>
</Panel>
