<script lang="ts">
  import { Code, ConnectError } from '@connectrpc/connect';
  import type { ChatModal } from '$lib/modal';
  import { createMessageReportAPI } from '@chatto/client/api/messageReports';
  import { serverConnectionManager, serverRegistry } from '$lib/client';
  import { FormDialog } from '$lib/ui';
  import { Select, TextArea } from '$lib/ui/form';
  import { toast } from '$lib/ui/toast';
  import { m } from '$lib/i18n/messages';
  import { reportCategories } from '$lib/components/moderation/reportLabels';
  let {
    modal,
    onclose
  }: { modal: Extract<ChatModal, { type: 'reportMessage' }>; onclose: () => void } = $props();
  const days = $derived(
    serverRegistry.tryGetStore(modal.serverId)?.currentUser?.user?.deletionGraceDays ?? 0
  );
  let visible = $state(true);
  let category = $state('');
  let note = $state('');
  let loading = $state(false);
  let error = $state<string | null>(null);
  async function submit() {
    if (!category || loading) return;
    loading = true;
    try {
      await serverConnectionManager
        .getClient(modal.serverId)
        .getAPI(createMessageReportAPI)
        .report(modal.roomId, modal.eventId, modal.contentVersion, Number(category), note.trim());
      toast.success(m('room.moderation.sent'));
      onclose();
    } catch (err) {
      error =
        err instanceof ConnectError && err.code === Code.FailedPrecondition
          ? m('room.moderation.version_unavailable')
          : m('common.error.generic');
    } finally {
      loading = false;
    }
  }
</script>

<FormDialog
  bind:visible
  title={m('room.moderation.report')}
  submitLabel={m('room.moderation.report')}
  {onclose}
  {error}
  {loading}
  disabled={!category}
  onsubmit={submit}
  size="sm"
>
  <p>{m('room.moderation.share')}</p>
  {#if days > 0}<p>{m('room.moderation.retention', { days })}</p>{/if}
  <Select
    id="report-category"
    label={m('common.reason')}
    options={reportCategories()}
    value={category}
    placeholder={m('common.reason')}
    onValueChange={(v) => {
      category = v;
    }}
    disabled={loading}
  />
  <TextArea
    id="report-note"
    label={m('room.moderation.note')}
    bind:value={note}
    rows={3}
    maxlength={1000}
    disabled={loading}
  />
</FormDialog>
