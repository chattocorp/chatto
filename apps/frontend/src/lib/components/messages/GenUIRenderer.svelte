<!-- Render validated v1 nodes as native controls. All producer text stays literal. -->
<script lang="ts">
  import {
    genUIFieldKey,
    genUIFieldError,
    type GenUIForm,
    type GenUIField,
    type GenUIComponent,
    type GenUIDocument
  } from '@chatto/client';
  import { m } from '$lib/i18n/messages';
  import { Button, TextInput, TextArea } from '$lib/ui/form';
  import { Divider } from '$lib/ui';

  let {
    document: content,
    disabled = false,
    pending,
    edits,
    attempted,
    edit,
    activate
  }: {
    document: GenUIDocument;
    disabled?: boolean;
    pending?: string;
    edits?: ReadonlyMap<string, string>;
    attempted?: string;
    edit: (form: GenUIForm, field: GenUIField, value: string) => void;
    activate: (actionId: string) => void;
  } = $props();

  function childKey(child: GenUIComponent, index: number) {
    if (child.type === 'button') return 'button/' + child.action.id;
    if (child.type === 'form') return 'form/' + child.id;
    if (child.type === 'input' || child.type === 'textarea') return child.type + '/' + child.name;
    return index;
  }

  const prefix = $props.id();
  function fieldProps(form: GenUIForm, field: GenUIField) {
    const key = genUIFieldKey(form, field);
    const value = edits?.get(key) ?? field.value ?? '';
    const problem = field.disabled ? undefined : genUIFieldError(field, value);
    const local = problem && (attempted === form.id || problem === 'long');
    const min = field.minLength ?? 0;
    const max = field.maxLength ?? (field.type === 'input' ? 1024 : 8000);
    return {
      id: prefix + '-' + key,
      label: field.label,
      description: field.description,
      placeholder: field.placeholder,
      required: field.required,
      disabled: disabled || !!pending || !!field.disabled,
      value,
      error: local
        ? problem === 'required'
          ? m('ui.form.required')
          : m('room.genui.length', { min, max })
        : field.error,
      oninput: (event: Event) =>
        edit(form, field, (event.currentTarget as HTMLInputElement | HTMLTextAreaElement).value)
    };
  }
  const gaps = { none: 'gap-0', small: 'gap-1', medium: 'gap-2', large: 'gap-4' };
</script>

{#snippet node(item: GenUIComponent, form?: GenUIForm)}
  {#if item.type === 'stack' || item.type === 'row' || item.type === 'form'}
    <div
      class={[
        'flex max-w-full min-w-0',
        gaps[item.gap ?? 'medium'],
        item.type === 'row' ? 'flex-wrap items-center' : 'flex-col'
      ]}
    >
      {#each item.children as child, index (childKey(child, index))}
        {@render node(child, item.type === 'form' ? item : form)}
      {/each}
    </div>
  {:else if form && (item.type === 'input' || item.type === 'textarea')}
    <div class="min-w-0 grow wrap-anywhere" data-form-id={form.id}>
      {#if item.type === 'input'}
        <TextInput {...fieldProps(form, item)} autocomplete="off" />
      {:else}
        <TextArea {...fieldProps(form, item)} rows={item.rows ?? 4} />
      {/if}
    </div>
  {:else if item.type === 'text'}
    <div
      dir="auto"
      class={[
        'min-w-0 wrap-anywhere whitespace-pre-wrap',
        item.variant === 'heading' && 'font-semibold',
        item.variant === 'muted' && 'text-sm text-muted',
        item.variant === 'code' && 'font-mono text-sm'
      ]}
    >
      {item.text}
    </div>
  {:else if item.type === 'button'}
    <div
      class="max-w-full min-w-0 [&_button]:h-auto [&_button]:max-w-full [&_span]:min-w-0"
      data-action-id={item.action.id}
      data-owner-form={form?.id}
    >
      <Button
        size="sm"
        variant={item.variant === 'primary'
          ? 'action'
          : item.variant === 'danger'
            ? 'danger'
            : 'secondary'}
        disabled={disabled || !!pending || item.disabled}
        loading={pending === item.action.id}
        onclick={() => activate(item.action.id)}
      >
        <bdi class="min-w-0 wrap-anywhere whitespace-normal">{item.label}</bdi>
      </Button>
      {#if item.action.submit}
        <p class="mt-1 text-xs text-muted">{m('room.genui.sends')}</p>
      {/if}
    </div>
  {:else if item.type === 'divider'}
    <div class="w-full [&>div]:my-1 [&>div]:bg-message-border"><Divider /></div>
  {:else if item.type === 'meter'}
    <div
      class="min-w-0 grow basis-auto space-y-1 text-sm"
      role="meter"
      aria-label={item.label}
      aria-valuemin="0"
      aria-valuenow={item.value}
      aria-valuemax={item.max}
    >
      <div class="flex flex-wrap justify-between gap-x-3 wrap-anywhere">
        <bdi>{item.label}</bdi>
        <bdi class="text-muted tabular-nums">{item.value}</bdi>
      </div>
      <div class="h-2 overflow-hidden rounded-full bg-message-surface">
        <div
          class="h-full rounded-full bg-(--color-button-action)"
          style:width={100 * (item.value / item.max) + '%'}
        ></div>
      </div>
    </div>
  {/if}
{/snippet}

{@render node(content.root)}
