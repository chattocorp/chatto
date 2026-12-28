<!-- @component A labelled list of alternatives. Mixed requirements retain visible labels. -->
<script lang="ts">
  import type { GenUIFieldGroup } from '@chatto/client';
  import { getReactiveLocale } from '$lib/i18n/state.svelte';
  import { m } from '$lib/i18n/messages';
  import Field from './GenUIField.svelte';
  import Action from './GenUIButton.svelte';

  let { group }: { group: GenUIFieldGroup } = $props();
  const numbers = $derived(new Intl.NumberFormat(getReactiveLocale()));
  const required = $derived(
    group.children.every((child) => child.type === 'button' || child.required)
  );
  const numbered = $derived(
    required || group.children.every((child) => child.type === 'button' || !child.required)
  );
</script>

<fieldset class="min-w-0">
  <legend class="mb-1.5 max-w-full font-medium wrap-anywhere text-text trim-label-start">
    <bdi>{group.label}</bdi>{#if required}<span
        class="iconify ms-1 icon-[uil--asterisk] align-middle text-[0.6em] text-muted"
        aria-hidden="true"
        title={m('ui.form.required')}
      ></span>{/if}
  </legend>
  <div class="flex min-w-0 flex-col gap-2">
    {#each group.children as child, i (child.type === 'button' ? 'button/' + child.action.id : child.type + '/' + child.name)}
      {#if child.type === 'button'}
        <Action button={child} />
      {:else}
        <Field field={child} number={numbered ? numbers.format(i + 1) : undefined} />
      {/if}
    {/each}
  </div>
</fieldset>
