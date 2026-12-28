<!-- @component Confirm a moderation decision. -->
<script lang="ts">
  import { MessageReportAction as Action } from '@chatto/client/api/messageReports';
  import { decisionLabel } from '$lib/components/moderation/reportLabels';
  import { m } from '$lib/i18n/messages';
  import { FormDialog } from '$lib/ui';
  import { TextArea } from '$lib/ui/form';
  let {
    selected,
    busy,
    error,
    onsubmit,
    onclose
  }: {
    selected: { author: string; action: Action };
    busy: boolean;
    error: string | null;
    onsubmit: (reason: string) => Promise<void>;
    onclose: () => void;
  } = $props();
  let reason = $state('');
</script>

<FormDialog
  visible
  title={decisionLabel(selected.action)}
  size="sm"
  submitLabel={decisionLabel(selected.action)}
  submitTone={selected.action === Action.DISMISS ? 'action' : 'danger'}
  loading={busy}
  {error}
  onsubmit={() => onsubmit(reason.trim())}
  {onclose}
>
  <strong>{selected.author || m('common.deleted_user')}</strong>
  {#if selected.action === Action.DEACTIVATE_ACCOUNT}<p>
      {m('admin.members.deactivate_description')}
    </p>{/if}
  <TextArea
    id="decision-reason"
    label={m('room.moderation.note')}
    bind:value={reason}
    rows={3}
    maxlength={1000}
  />
</FormDialog>
