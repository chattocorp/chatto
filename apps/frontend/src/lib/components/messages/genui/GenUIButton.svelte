<!-- @component Only explicit submit buttons send fields. -->
<script lang="ts">
  import type { GenUIButton } from '@chatto/client';
  import { Button } from '$lib/ui/form';
  import { m } from '$lib/i18n/messages';
  import { hasForm, useForm, useView } from './context';
  let { button }: { button: GenUIButton } = $props();
  const getView = useView();
  const form = hasForm() ? useForm() : undefined;
  const variants = { primary: 'action', danger: 'danger', default: 'secondary' } as const;
  function activate() {
    if (button.action.submit) form?.submit(button.action.id);
    else getView().activate(button.action.id);
  }
</script>

<div
  class="max-w-full min-w-0 [&_button]:h-auto [&_button]:max-w-full [&_span]:min-w-0"
  data-action-id={button.action.id}
  data-owner-form={form?.id}
>
  <Button
    size="sm"
    variant={variants[button.variant ?? 'default']}
    disabled={getView().disabled || button.disabled}
    loading={getView().pending === button.action.id}
    onclick={activate}
  >
    <bdi class="min-w-0 wrap-anywhere whitespace-normal">{button.label}</bdi>
  </Button>
  {#if button.action.submit}
    <p class="mt-1 text-xs text-muted">{m('room.genui.sends')}</p>
  {/if}
</div>
