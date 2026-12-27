<!--
@component

Shows the NATS connection of the Chatto replica that handled the diagnostics
request. With more than one replica, other replicas can connect to a
different NATS node.
-->
<script lang="ts">
  import type { AdminConnectionInfo } from '$lib/api/adminDiagnostics';
  import { formatGoDuration } from '$lib/components/admin';
  import { DetailItem, DetailList, Hint } from '$lib/ui';
  import { m } from '$lib/i18n/messages';

  let { connection }: { connection: AdminConnectionInfo } = $props();
</script>

<DetailList layout="stacked">
  <DetailItem label={m('admin.common.version')} mono>{connection.version || '-'}</DetailItem>
  <DetailItem label={m('admin.system.rtt')} mono>
    <span title={connection.rtt}>{connection.rtt ? formatGoDuration(connection.rtt) : '-'}</span>
  </DetailItem>
  <DetailItem label={m('admin.system.server_name')} mono class="sm:col-span-2"
    >{connection.serverName || '-'}</DetailItem
  ></DetailList
>
<Hint plain>{m('admin.system.broker_scope_help')}</Hint>
