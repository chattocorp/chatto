<!-- @component Dispatch validated nodes. Layouts preserve control identity across replacements. -->
<script lang="ts">
  import type { GenUIComponent, GenUIStack, GenUIRow, GenUIForm } from '@chatto/client';
  import { Divider } from '$lib/ui';
  import Form from './GenUIForm.svelte';
  import Field from './GenUIField.svelte';
  import Action from './GenUIButton.svelte';
  import Meter from './GenUIMeter.svelte';
  import { provideView, type ViewContext } from './context';

  let view: ViewContext = $props();
  provideView(() => view);

  function childKey(child: GenUIComponent, index: number) {
    if (child.type === 'button') return 'button/' + child.action.id;
    if (child.type === 'form') return 'form/' + child.id;
    if (child.type === 'input' || child.type === 'textarea') return child.type + '/' + child.name;
    return index;
  }

  const gaps = { none: 'gap-0', small: 'gap-1', medium: 'gap-2', large: 'gap-4' };
</script>

{#snippet children(item: GenUIStack | GenUIRow | GenUIForm)}
  {#each item.children as child, index (childKey(child, index))}
    {@render node(child)}
  {/each}
{/snippet}

{#snippet node(item: GenUIComponent)}
  {#if item.type === 'form'}
    {#key item.id}
      <Form form={item} gap={gaps[item.gap ?? 'medium']}>{@render children(item)}</Form>
    {/key}
  {:else if item.type === 'stack' || item.type === 'row'}
    <div
      class={[
        'flex max-w-full min-w-0',
        gaps[item.gap ?? 'medium'],
        item.type === 'row' ? 'flex-wrap items-center' : 'flex-col'
      ]}
    >
      {@render children(item)}
    </div>
  {:else if item.type === 'input' || item.type === 'textarea'}
    <Field field={item} />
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
    <Action button={item} />
  {:else if item.type === 'divider'}
    <div class="w-full [&>div]:my-1 [&>div]:bg-message-border"><Divider /></div>
  {:else if item.type === 'meter'}
    <Meter {item} />
  {/if}
{/snippet}

{@render node(view.state.view.document.root)}
