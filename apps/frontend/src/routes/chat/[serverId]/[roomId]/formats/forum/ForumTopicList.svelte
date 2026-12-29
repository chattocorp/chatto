<!--
@component
The topic list of a Forum room: the default forum screen. It shows dense
topic rows, a sort switch, and the "New topic" action. Realtime changes do
not move rows under the reader: a pill offers to show them, and the list
shows them at once while its top is visible. See FDR-070.
-->
<script lang="ts">
  import { Button } from '$lib/ui/form';
  import type { Snippet } from 'svelte';
  import { onMount } from 'svelte';
  import type { Attachment } from 'svelte/attachments';
  import type { ClassValue } from 'svelte/elements';
  import { fade } from 'svelte/transition';
  import { ThreadOrder } from '@chatto/client/api/threads';
  import { m } from '$lib/i18n/messages';
  import { getLocale } from '$lib/i18n/runtime';
  import { useLoadMoreWhenVisible } from '$lib/hooks/useLoadMoreWhenVisible.svelte';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { userPreferences } from '$lib/state/userPreferences.svelte';
  import { forumTopicOrderSlot, type ForumTopicOrder } from '$lib/storage/forumTopicOrder';
  import { EmptyState, LoadingDots, LoadRetry, ScrollFader, SegmentedControl } from '$lib/ui';
  import { errorMessage } from '$lib/utils/errorMessage';
  import { timeFormatSettingsFor } from '$lib/utils/formatTime';
  import ForumRoomRead from './ForumRoomRead.svelte';
  import ForumTopicRow from './ForumTopicRow.svelte';

  let {
    roomId,
    canPost,
    selectedTopicId,
    header,
    onNewTopic,
    inert = false,
    class: className
  }: {
    roomId: string;
    /** The viewer may start topics: normal root posting rights. */
    canPost: boolean;
    /** The topic that the thread pane shows. Its row shows as current. */
    selectedTopicId?: string;
    /** Room header from the shell. */
    header: Snippet;
    onNewTopic: () => void;
    /** An open topic or the mobile room sidebar covers the list. */
    inert?: boolean;
    class?: ClassValue;
  } = $props();

  const scope = useServerScope();
  const stores = scope.store;
  const topics = $derived(stores.rooms.roomThreads(roomId));
  const timeSettings = $derived(timeFormatSettingsFor(stores.currentUser.user?.settings));
  const locale = $derived(getLocale());

  let order = $state<ForumTopicOrder>(forumTopicOrderSlot.get());
  const orderOptions = $derived([
    { value: 'activity' as const, label: m('room.forum.sort_activity') },
    { value: 'created' as const, label: m('room.forum.sort_created') }
  ]);

  const threadOrder = (value: ForumTopicOrder) =>
    value === 'created' ? ThreadOrder.CREATED : ThreadOrder.ACTIVITY;

  function setOrder(value: ForumTopicOrder): void {
    order = value;
    forumTopicOrderSlot.set(value);
    topics.setOrder(threadOrder(value));
  }

  // Load the list in the selected order while it shows. The parent mounts one
  // list for each room.
  onMount(() => {
    topics.setOrder(threadOrder(order));
    return topics.retain();
  });

  let atTop = $state(true);
  let scrollEl = $state<HTMLDivElement>();
  /**
   * Track whether the top of the list is in view, and tell the list's store.
   * At the top, a change cannot move rows away from the reader, so the store
   * shows it at once.
   */
  const observeTop: Attachment<HTMLElement> = (node) => {
    const observer = new IntersectionObserver(
      ([entry]) => {
        atTop = entry.isIntersecting;
        topics.setTopVisible(entry.isIntersecting);
      },
      { root: node.closest('[data-forum-topic-scroll]') }
    );
    observer.observe(node);
    return () => {
      observer.disconnect();
      topics.setTopVisible(false);
    };
  };

  function showPending(): void {
    void topics.applyPending();
    scrollEl?.scrollTo({ top: 0, behavior: userPreferences.reducedMotion ? 'auto' : 'smooth' });
  }

  const newestTopicId = $derived.by(() => {
    let newest: { id: string; createdAt: string } | null = null;
    for (const topic of topics.items) {
      if (!newest || topic.createdAt > newest.createdAt) newest = topic;
    }
    return newest?.id ?? null;
  });

  const loadMoreWhenVisible = useLoadMoreWhenVisible({
    getCursor: () => (topics.hasMore ? topics.items.length : null),
    loadMore: () => topics.loadMore(),
    hasError: () => topics.loadMoreError !== null
  });
</script>

<div
  class={['flex min-h-0 min-w-0 flex-1 flex-col', className]}
  data-testid="forum-topic-list"
  data-navigation-content
  inert={inert || undefined}
>
  {@render header()}

  <div class="flex flex-wrap items-center justify-between gap-2 px-4 py-2">
    <SegmentedControl
      label={m('room.forum.sort_label')}
      options={orderOptions}
      value={order}
      onchange={setOrder}
    />
    {#if canPost}
      <Button size="sm" onclick={onNewTopic}>
        <span class="iconify icon-[uil--plus]" aria-hidden="true"></span>
        {m('room.forum.new_topic')}
      </Button>
    {/if}
  </div>

  <div class="relative flex min-h-0 flex-1 flex-col">
    {#if topics.pendingCount > 0 && !atTop}
      <button
        type="button"
        transition:fade={{ duration: userPreferences.reducedMotion ? 0 : 150 }}
        onclick={showPending}
        data-testid="forum-updated-topics"
        class="absolute top-2 left-1/2 z-40 -translate-x-1/2 cursor-pointer menu whitespace-nowrap"
      >
        <span class="flex items-center gap-2 menu-section px-3 py-1">
          <span aria-hidden="true" class="iconify icon-[uil--arrow-up]"></span>
          {m('room.forum.updated_topics_count', { count: topics.pendingCount })}
        </span>
      </button>
    {/if}

    <ScrollFader
      top
      bottom
      bind:scrollEl
      keyboardFocusable={false}
      class="min-h-0 flex-1"
      scrollClass="@container"
      data-forum-topic-scroll
    >
      <div class="flex min-h-full flex-col">
        <div class="h-px shrink-0" aria-hidden="true" {@attach observeTop}></div>
        {#if topics.isInitialLoading && topics.items.length === 0}
          <LoadingDots class="py-6" />
        {:else if topics.error !== null && topics.items.length === 0}
          <LoadRetry
            class="flex-1"
            message={errorMessage(topics.error, m('room.forum.load_failed'))}
            onretry={() => void topics.retry()}
          />
        {:else if topics.items.length === 0}
          <EmptyState icon="icon-[uil--comments-alt]" title={m('room.forum.empty_title')}>
            <p>{canPost ? m('room.forum.empty_body') : m('room.forum.empty_body_read_only')}</p>
            {#if canPost}
              <div class="mt-4 flex justify-center">
                <Button size="sm" onclick={onNewTopic}>
                  <span class="iconify icon-[uil--plus]" aria-hidden="true"></span>
                  {m('room.forum.new_topic')}
                </Button>
              </div>
            {/if}
          </EmptyState>
        {:else}
          <ul class="selectable-list px-2 pb-3" aria-label={m('room.forum.topics_label')}>
            {#each topics.items as topic (topic.id)}
              <li>
                <ForumTopicRow
                  serverId={scope.serverId}
                  {roomId}
                  store={stores}
                  {topic}
                  selected={topic.id === selectedTopicId}
                  {timeSettings}
                  {locale}
                />
              </li>
            {/each}
          </ul>
          {#if topics.hasMore || topics.loadMoreError !== null}
            <div class="flex min-h-14 justify-center p-4" {@attach loadMoreWhenVisible}>
              {#if topics.loadMoreError !== null}
                <LoadRetry
                  autoRetry={false}
                  message={errorMessage(topics.loadMoreError, m('room.forum.load_failed'))}
                  onretry={() => void topics.loadMore()}
                />
              {:else if topics.isLoadingMore}
                <LoadingDots />
              {/if}
            </div>
          {/if}
        {/if}
      </div>
    </ScrollFader>
  </div>
</div>

{#if atTop && !topics.isInitialLoading && stores.currentUser.user}
  <ForumRoomRead {roomId} {newestTopicId} />
{/if}
