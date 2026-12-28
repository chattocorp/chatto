<!-- @component Confirms the deletion of a failed background job. -->
<script lang="ts">
  import { m } from '$lib/i18n/messages';
  import { ConfirmDialog } from '$lib/ui';

  let {
    onconfirm,
    onclose
  }: {
    onconfirm: () => void;
    onclose: () => void;
  } = $props();
</script>

<ConfirmDialog
  title={m('admin.jobs.delete_title')}
  actionLabel={m('admin.jobs.delete_title')}
  actionIcon="iconify icon-[uil--trash-alt]"
  {onconfirm}
  {onclose}
>
  {m('admin.jobs.delete_message')}
</ConfirmDialog>
