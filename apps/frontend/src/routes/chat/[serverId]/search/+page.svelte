<!--
@component

Server-local message search. Query text and hydrated results remain transient
in the active server store so browser Back can restore the current search.
-->
<script lang="ts">
  import { RoomFormat } from '@chatto/api-types/api/v1/rooms_pb';
  import RoomName from '$lib/components/chat/RoomName.svelte';
  import { conversationPath } from '$lib/navigation/conversationPath';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { serverUi } from '$lib/state/server/serverUi';
  import { listedRoom, roomNameById } from '$lib/render/roomName';
  import { goto } from '$app/navigation';
  import {
    Panel,
    Hint,
    PageTitle,
    PaneContent,
    PaneHeader,
    ScrollFader,
    SegmentedControl
  } from '$lib/ui';
  import SearchResult from '$lib/components/search/SearchResult.svelte';
  import SearchAvailability from '$lib/components/search/SearchAvailability.svelte';
  import type { MessageSearchResult } from '@chatto/client/api/messageSearch';
  import { RoomKind } from '@chatto/client/api/roomDirectory';
  import { MessageSearchOrder, MessageSearchState } from '$lib/state/server/messageSearch';
  import { getLocale } from '$lib/i18n/runtime';
  import { useDebouncedMessageSearch } from '$lib/hooks/useDebouncedMessageSearch.svelte';
  import SearchResults from '$lib/components/search/SearchResults.svelte';
  import { buildMessageLinkPath } from '$lib/chatLinks';
  import { formatDateTime, timeFormatSettingsFor } from '$lib/utils/formatTime';
  import { TextInput } from '$lib/ui/form';
  import { m } from '$lib/i18n/messages';

  const serverScope = useServerScope();

  const serverId = serverScope.serverId;
  const serverStore = serverScope.store;
  const store = $derived(serverUi(serverStore).messageSearch);
  const navigation = $derived(serverUi(serverStore).navigation);
  const timeFormatSettings = $derived(
    timeFormatSettingsFor(serverStore.currentUser.user?.settings)
  );
  const activeLocale = $derived(getLocale());
  const orderOptions = $derived([
    { value: MessageSearchOrder.RELEVANCE, label: m('search.order.relevance') },
    { value: MessageSearchOrder.NEWEST, label: m('search.order.newest') }
  ]);
  const search = useDebouncedMessageSearch({
    getStore: () => store,
    getInput: (query) => ({ query, order: store.order })
  });
  function submit(event: SubmitEvent): void {
    event.preventDefault();
    search.submitNow();
  }

  function scheduleSearch(event: Event): void {
    search.schedule((event.currentTarget as HTMLInputElement).value);
  }

  function setOrder(nextOrder: MessageSearchOrder): void {
    search.sync();
    store.order = nextOrder;
    if (store.query.trim()) search.submitNow();
  }

  function formatTimestamp(value: string): string {
    return value ? formatDateTime(value, timeFormatSettings, activeLocale) : '';
  }

  function navigateToResult(result: MessageSearchResult): void {
    void goto(buildMessageLinkPath(serverId, result.roomId, result.id, result.threadRootEventId));
  }
</script>

<PageTitle title={m('search.title')} />

<div class="pane-page">
  <PaneHeader title={m('search.title')} />

  <PaneContent fillHeight>
    <div class="flex min-h-0 flex-1 flex-col md:gap-6">
      <SearchAvailability
        state={store.availability.status.state}
        checking={store.availability.statusLoading && !store.availability.statusLoaded}
        error={store.availability.statusError}
        onRetry={() => void store.availability.refreshStatus()}
        checkingClass="flex min-h-64 items-center justify-center text-muted"
      >
        {#snippet frame(content)}
          <Panel>{@render content()}</Panel>
        {/snippet}
        <Panel title={m('search.query.label')} titleHiddenOnNarrow>
          <form class="flex flex-wrap items-stretch gap-2" onsubmit={submit}>
            <div class="min-w-0 basis-full md:min-w-64 md:flex-1">
              <TextInput
                label={m('search.query.label')}
                labelHidden
                bind:value={store.query}
                placeholder={m('search.query.placeholder')}
                leadingIcon="icon-[uil--search]"
                autocomplete="off"
                autofocus
                oninput={scheduleSearch}
              />
            </div>
            <SegmentedControl
              label={m('search.order.label')}
              options={orderOptions}
              value={store.order}
              onchange={setOrder}
            />
          </form>

          {#if store.availability.status.state === MessageSearchState.DEGRADED}
            <div class="mt-4">
              <Hint tone="warning">{m('search.degraded')}</Hint>
            </div>
          {/if}
        </Panel>

        <Panel title={m('search.results')} noPadding fillHeight>
          <ScrollFader top bottom keyboardFocusable={false} class="min-h-0 flex-1">
            <SearchResults {store}>
              {#snippet children(result)}
                <SearchResult
                  {result}
                  data-search-result-id={result.id}
                  viewerLogin={serverStore.currentUser.user?.login}
                  timestampSettings={timeFormatSettings}
                  timestampLocale={activeLocale}
                  onOpen={navigateToResult}
                >
                  {#snippet headerMeta()}
                    {@const roomFormat = serverScope.store.projection.rooms.get(result.roomId)?.room
                      ?.format}
                    {@const roomEntry = listedRoom(navigation, result.roomId)}
                    {@const roomName =
                      roomNameById(navigation, result.roomId, result.roomName) ||
                      m('search.scope.room')}
                    <a
                      class="min-w-0 truncate text-xs text-muted hover:text-text hover:underline"
                      href={conversationPath(serverId, result.roomId, { store: serverScope.store })}
                    >
                      {#if result.roomKind === RoomKind.DM}
                        {m('room.title.direct_message')}
                      {:else if roomFormat === RoomFormat.CALL || roomEntry?.isPrivate}
                        <RoomName
                          name={roomName}
                          format={roomFormat}
                          isPrivate={roomEntry?.isPrivate}
                          isConversation={roomEntry?.isConversation}
                          truncate
                        />
                      {:else}
                        <bdi>#{roomName}</bdi>
                      {/if}
                    </a>
                    {#if result.createdAt}
                      {@const timestamp = formatTimestamp(result.createdAt)}
                      <span class="text-xs text-muted" aria-hidden="true">·</span>
                      <a
                        class="min-w-0 truncate text-xs text-muted hover:text-text hover:underline"
                        title={timestamp}
                        href={buildMessageLinkPath(
                          serverId,
                          result.roomId,
                          result.id,
                          result.threadRootEventId
                        )}
                      >
                        <time datetime={result.createdAt}>{timestamp}</time>
                      </a>
                    {/if}
                  {/snippet}
                </SearchResult>
              {/snippet}
            </SearchResults>
          </ScrollFader>
        </Panel>
      </SearchAvailability>
    </div>
  </PaneContent>
</div>
