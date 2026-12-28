<!-- @component A form scopes validation and field bindings without a native implicit submit. -->
<script lang="ts">
  import {
    visitGenUI,
    genUIFieldKey,
    genUIValues,
    validGenUISubmission,
    type GenUIForm
  } from '@chatto/client';
  import { tick, type Snippet } from 'svelte';
  import { Hint } from '$lib/ui';
  import { m } from '$lib/i18n/messages';
  import { provideForm, useView } from './context';

  let { form, gap, children }: { form: GenUIForm; gap: string; children: Snippet<[Snippet]> } =
    $props();
  const getView = useView();
  const current = $derived(getView().state);
  const prefix = $props.id();
  const noticeId = (id: string) => prefix + '-' + id;
  const submissions = $derived.by(() => {
    const buttons: { id: string; label: string }[] = [];
    visitGenUI(form, (node) => {
      if (node.type === 'button' && node.action.submit)
        buttons.push({ id: node.action.id, label: node.label });
    });
    return buttons;
  });
  let region: HTMLDivElement;
  let attempted = $state<string>();
  let oversized = $state<string>();

  provideForm({
    noticeId,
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
      const invalid = region.querySelector<HTMLElement>(
        '[aria-invalid="true"]:enabled, [role="radiogroup"][aria-invalid="true"] [role="radio"][tabindex="0"]:enabled'
      );
      if (invalid) invalid.focus();
      else oversized = revision;
    }
  });
</script>

<div bind:this={region} class={['flex max-w-full min-w-0 flex-col', gap]}>
  {#snippet notice()}
    {#each submissions as button (button.id)}
      <div id={noticeId(button.id)} dir="auto" class="wrap-anywhere">
        <Hint plain icon={null}
          >{m('room.genui.sends', {
            action: button.label,
            author: getView().author || m('common.unknown_user')
          })}</Hint
        >
      </div>
    {/each}
  {/snippet}
  {@render children(notice)}
  {#if oversized === current.view.id}
    <p role="alert" class="text-sm text-error">{m('room.genui.size')}</p>
  {/if}
</div>
