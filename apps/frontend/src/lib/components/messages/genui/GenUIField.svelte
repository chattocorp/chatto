<!-- @component Plain text controls bound to the enclosing form's client draft. -->
<script lang="ts">
  import { genUIFieldError, type GenUIField } from '@chatto/client';
  import { TextArea, TextInput } from '$lib/ui/form';
  import { m } from '$lib/i18n/messages';
  import { useForm, useView } from './context';

  let { field, number }: { field: GenUIField; number?: string } = $props();
  const form = useForm();
  const getView = useView();
  const id = $props.id();
  const read = () => form.get(field);
  const write = (value: string) => form.set(field, value);
  const error = $derived.by(() => {
    const problem = field.disabled ? undefined : genUIFieldError(field, read());
    if (!problem || (!form.attempted && problem !== 'long')) return field.error;
    return problem === 'required'
      ? m('ui.form.required')
      : m('room.genui.length', {
          min: field.minLength ?? 0,
          max: field.maxLength ?? (field.type === 'input' ? 1024 : 8000)
        });
  });
  const attributes = $derived({
    id,
    label: field.label,
    labelHidden: !!number,
    description: field.description,
    placeholder: field.placeholder,
    required: field.required,
    disabled: getView().disabled || !!field.disabled,
    error
  });
</script>

<div class="min-w-0 grow wrap-anywhere" data-form-id={form.id} data-field-name={field.name}>
  {#snippet ordinal()}
    <span
      aria-hidden="true"
      class="pointer-events-none inline-block w-8 text-center text-sm text-muted tabular-nums"
      >{number}</span
    >
  {/snippet}
  {#if field.type === 'input'}
    <TextInput
      {...attributes}
      bind:value={read, write}
      autocomplete="off"
      leading={number ? ordinal : undefined}
    />
  {:else}
    <div class="flex items-start">
      {#if number}<div class="pt-2">{@render ordinal()}</div>{/if}
      <div class="min-w-0 grow">
        <TextArea {...attributes} bind:value={read, write} rows={field.rows ?? 4} />
      </div>
    </div>
  {/if}
</div>
