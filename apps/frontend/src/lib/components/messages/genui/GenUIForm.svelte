<!-- @component A form scopes validation and field bindings without a native implicit submit. -->
<script lang="ts">
  import { genUIFieldKey, genUIValues, validGenUISubmission, type GenUIForm } from '@chatto/client';
  import { tick, type Snippet } from 'svelte';
  import { m } from '$lib/i18n/messages';
  import { provideForm, useView } from './context';

  let { form, gap, children }: { form: GenUIForm; gap: string; children: Snippet } = $props();
  const getView = useView();
  const current = $derived(getView().state);
  let region: HTMLDivElement;
  let attempted = $state<string>();
  let oversized = $state<string>();

  provideForm({
    get id() {
      return form.id;
    },
    get attempted() {
      return attempted === current.view.id;
    },
    get(field) {
      return current.edits?.get(genUIFieldKey(form, field)) ?? field.value ?? '';
    },
    set(field, value) {
      oversized = undefined;
      getView().edit(form, field, value);
    },
    async submit(id) {
      const values = genUIValues(form, current.edits);
      if (validGenUISubmission(form, values)) {
        getView().activate(id, values);
        return;
      }
      const revision = current.view.id;
      attempted = revision;
      await tick();
      if (!region?.isConnected || current.view.id !== revision) return;
      const invalid = region.querySelector<HTMLElement>('[aria-invalid="true"]:enabled');
      if (invalid) invalid.focus();
      else oversized = revision;
    }
  });
</script>

<div bind:this={region} class={['flex max-w-full min-w-0 flex-col', gap]}>
  {@render children()}
  {#if oversized === current.view.id}
    <p role="alert" class="text-sm text-error">{m('room.genui.size')}</p>
  {/if}
</div>
