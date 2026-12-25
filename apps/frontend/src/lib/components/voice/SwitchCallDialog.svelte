<!-- @component Confirms that the user leaves the current call to join another one. -->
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
  title={m('voice.switch_call')}
  actionLabel={m('voice.switch_call')}
  tone="warning"
  {onconfirm}
  {onclose}
>
  {m('voice.switch_call_confirm')}
</ConfirmDialog>
