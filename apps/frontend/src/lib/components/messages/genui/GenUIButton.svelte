<!-- @component Only explicit submit buttons send fields. -->
<script lang="ts">
  import type { GenUIButton } from '@chatto/client';
  import { Button } from '$lib/ui/form';
  import { hasForm, useForm, useView } from './context';
  let { button }: { button: GenUIButton } = $props();
  const getView = useView();
  const form = hasForm() ? useForm() : undefined;
  const variants = {
    primary: 'action',
    danger: 'danger',
    default: 'secondary',
    quiet: 'ghost'
  } as const;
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
    describedBy={button.action.submit ? form?.noticeId(button.action.id) : undefined}
    variant={variants[button.variant ?? 'default']}
    disabled={getView().disabled || button.disabled}
    loading={getView().pending === button.action.id}
    onclick={activate}
  >
    {#if button.icon === 'plus'}<span aria-hidden="true" class="iconify icon-[uil--plus] text-base"
      ></span>{/if}
    <bdi class="min-w-0 wrap-anywhere whitespace-normal">{button.label}</bdi>
  </Button>
</div>
