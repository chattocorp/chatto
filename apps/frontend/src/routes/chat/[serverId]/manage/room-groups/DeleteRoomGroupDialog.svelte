<!-- @component Confirms the deletion of a room group. The owner sends the request. -->
<script lang="ts">
  import { m } from '$lib/i18n/messages';
  import { ConfirmDialog } from '$lib/ui';

  let {
    name,
    loading,
    onconfirm,
    onclose
  }: {
    /** Name of the group. */
    name: string;
    loading: boolean;
    onconfirm: () => void;
    onclose: () => void;
  } = $props();
</script>

<ConfirmDialog
  title={m('room.management.delete_group')}
  actionLabel={m('room.management.delete_group')}
  actionIcon="iconify icon-[uil--trash-alt]"
  {loading}
  {onconfirm}
  {onclose}
>
  {m('room.management.delete_group_prompt', { name })}
</ConfirmDialog>
