<!-- @component Form controls bound to the enclosing form's client draft. -->
<script lang="ts">
  import { genUIFieldError, type GenUIField } from '@chatto/client';
  import { ChoiceGroup } from '$lib/ui';
  import { Checkbox, Select, TextArea, TextInput } from '$lib/ui/form';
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
    return problem === 'required' || field.type === 'choice' || field.type === 'checkbox'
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
    required: field.required,
    disabled: getView().disabled || !!field.disabled,
    error
  });
  const options = $derived(
    field.type !== 'choice'
      ? []
      : field.required
        ? field.options
        : [{ value: '', label: m('room.genui.none') }, ...field.options]
  );
</script>

<div class="min-w-0 grow wrap-anywhere" data-form-id={form.id} data-field-name={field.name}>
  {#if field.type === 'checkbox'}
    <Checkbox
      {id}
      label={field.label}
      description={field.description}
      {error}
      required={field.required}
      disabled={attributes.disabled}
      bind:checked={() => read() === 'true', (checked) => write(checked ? 'true' : '')}
    />
  {:else if field.type === 'choice'}
    {#if field.appearance === 'select'}
      <Select
        {...attributes}
        {options}
        placeholder={field.required ? '—' : undefined}
        bind:value={read, write}
      />
    {:else}
      <div class="flex flex-col gap-1.5">
        <div class="font-medium text-text trim-label-start">
          <bdi>{field.label}</bdi>{#if field.required}<span
              class="iconify ms-1 icon-[uil--asterisk] align-middle text-[0.6em] text-muted"
              aria-hidden="true"
              title={m('ui.form.required')}
            ></span>{/if}
        </div>
        <ChoiceGroup
          label={field.label}
          {options}
          value={read()}
          onchange={write}
          dense
          disabled={attributes.disabled}
          required={field.required}
          {error}
          description={field.description}
        />
      </div>
    {/if}
  {:else if field.type === 'input'}
    <TextInput
      {...attributes}
      placeholder={field.placeholder}
      bind:value={read, write}
      autocomplete="off"
      leadingText={number}
    />
  {:else}
    <div class="flex items-start">
      {#if number}<label
          for={id}
          class="w-8 shrink-0 pt-2 text-center text-sm text-muted tabular-nums"
          aria-hidden="true">{number}</label
        >{/if}
      <div class="min-w-0 grow">
        <TextArea
          {...attributes}
          placeholder={field.placeholder}
          bind:value={read, write}
          rows={field.rows ?? 4}
        />
      </div>
    </div>
  {/if}
</div>
