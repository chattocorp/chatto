<!-- @component Dispatch validated nodes. Layouts preserve control identity across replacements. -->
<script lang="ts">
  import type { GenUIComponent, GenUIStack, GenUIRow, GenUISection } from '@chatto/client';
  import { isGenUIField } from '@chatto/client';
  import { Divider, Pill } from '$lib/ui';
  import Form from './GenUIForm.svelte';
  import FieldGroup from './GenUIFieldGroup.svelte';
  import Field from './GenUIField.svelte';
  import Action from './GenUIButton.svelte';
  import Meter from './GenUIMeter.svelte';
  import { provideView, type ViewContext } from './context';

  let view: ViewContext = $props();
  provideView(() => view);

  function childKey(child: GenUIComponent, index: number) {
    if (child.type === 'button') return 'button/' + child.action.id;
    if (child.type === 'form') return 'form/' + child.id;
    if (isGenUIField(child)) return child.type + '/' + child.name;
    return index;
  }

  const gaps = { none: 'gap-0', small: 'gap-1', medium: 'gap-2', large: 'gap-4' };
</script>

{#snippet children(item: GenUIStack | GenUIRow | GenUISection)}
  {#each item.children as child, index (childKey(child, index))}
    {@render node(child)}
  {/each}
{/snippet}

{#snippet node(item: GenUIComponent)}
  {#if item.type === 'form'}
    {#key item.id}
      <Form form={item} gap={gaps[item.gap ?? 'large']}>
        {#snippet children(notice)}
          {#each item.children as child, index (childKey(child, index))}
            {#if child.type === 'actions' && index === item.children.length - 1}
              {@render notice()}
            {/if}
            {@render node(child)}
          {/each}
          {#if item.children.at(-1)?.type !== 'actions'}{@render notice()}{/if}
        {/snippet}
      </Form>
    {/key}
  {:else if item.type === 'section'}
    <div
      role="group"
      aria-label={item.title}
      class={['flex min-w-0 flex-col wrap-anywhere', gaps[item.gap ?? 'large']]}
    >
      <div>
        <div dir="auto" class="text-lg font-semibold text-text-top trim-label-start">
          {item.title}
        </div>
        {#if item.description}<div dir="auto" class="text-sm text-muted">
            {item.description}
          </div>{/if}
      </div>
      {@render children(item)}
    </div>
  {:else if item.type === 'fieldGroup'}
    <FieldGroup group={item} />
  {:else if item.type === 'actions'}
    <div class="flex min-w-0 flex-wrap items-center justify-end gap-2">
      {#each item.children as button (button.action.id)}<Action {button} />{/each}
    </div>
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
  {:else if isGenUIField(item)}
    <Field field={item} />
  {:else if item.type === 'text'}
    <div
      dir="auto"
      class={[
        'min-w-0 wrap-anywhere whitespace-pre-wrap',
        item.variant === 'heading' && 'text-lg font-semibold text-text-top trim-label-start',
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
  {:else if item.type === 'badge'}
    <div class="max-w-full min-w-0 wrap-anywhere">
      <Pill
        tone={item.tone === 'info'
          ? 'action'
          : item.tone === 'warning'
            ? 'neutral'
            : (item.tone ?? 'neutral')}
      >
        {#if item.tone === 'warning'}<span
            aria-hidden="true"
            class="iconify me-1 icon-[uil--exclamation-triangle] align-middle text-warning"
          ></span>{/if}<bdi>{item.label}</bdi></Pill
      >
    </div>
  {:else if item.type === 'keyValueList'}
    <dl
      class="grid min-w-0 grow grid-cols-[fit-content(40%)_minmax(0,1fr)] gap-x-4 gap-y-1.5 text-sm wrap-anywhere"
    >
      {#each item.items as pair, i (i)}
        <dt class="text-muted"><bdi>{pair.label}</bdi></dt>
        <dd class="font-medium whitespace-pre-wrap"><bdi>{pair.value}</bdi></dd>
      {/each}
    </dl>
  {:else if item.type === 'meter' || item.type === 'progress'}
    <Meter {item} />
  {/if}
{/snippet}

{@render node(view.state.view.document.root)}
