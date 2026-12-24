<script lang="ts">
  import { choice } from '$lib/emojiChoices';
  import { createCustomEmojiAPI } from '@chatto/client/api/customEmojis';
  import type { CustomEmoji } from '@chatto/api-types/api/v1/custom_emojis_pb';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { captureMutationCompletion } from '$lib/navigation/mutationCompletion';
  import { errorMessage } from '$lib/utils/errorMessage';
  import { m } from '$lib/i18n/messages';
  import { ConfirmDialog, PageTitle, PaneContent, PaneHeader, Hint, LoadingDots } from '$lib/ui';
  import { Button, TextInput } from '$lib/ui/form';
  import { useEmojiUpload } from '$lib/components/emojiUpload';
  import EmojiUploadDialog from '$lib/components/EmojiUploadDialog.svelte';
  import EmojiList from '$lib/components/EmojiList.svelte';
  const scope = useServerScope();
  const add = useEmojiUpload();
  const catalogue = scope.store.customEmojis;
  let query = $state('');
  let replace = $state.raw<CustomEmoji>();
  let remove = $state.raw<CustomEmoji>();
  let deleting = $state(false);
  let error = $state('');
  const rows = $derived(
    [...catalogue.byId.values()]
      .filter((row) => row.display?.name.toLowerCase().includes(query.trim().toLowerCase()))
      .sort((a, b) => (a.display?.name ?? '').localeCompare(b.display?.name ?? ''))
  );
  function creator(id: string) {
    const member = scope.store.projection.users.view(id);
    return member?.displayName || member?.login || id;
  }
  async function confirmDelete() {
    if (!remove || deleting) return;
    const current = captureMutationCompletion(scope);
    deleting = true;
    try {
      await scope.connection.getAPI(createCustomEmojiAPI).remove(remove.id);
      if (current()) remove = undefined;
    } catch (err) {
      if (current()) error = errorMessage(err);
    } finally {
      deleting = false;
    }
  }
</script>

<PageTitle title={m('admin.common.server_admin_page_title', { title: m('emoji.custom') })} />
<div class="pane-page">
  <PaneHeader title={m('emoji.custom')} subtitle={m('emoji.manage')} />
  <PaneContent>
    <div class="flex flex-col gap-4">
      <div class="list-toolbar">
        <TextInput
          id="emoji-search"
          label={m('emoji.search_placeholder')}
          labelHidden
          placeholder={m('emoji.search_placeholder')}
          bind:value={query}
          leadingIcon="iconify icon-[uil--search]"
        />
        {#if scope.store.permissions.canCreateEmojis && catalogue.status !== 'unsupported'}
          <Button size="sm" onclick={add}
            ><span class="iconify icon-[uil--plus]" aria-hidden="true"></span>{m(
              'emoji.add'
            )}</Button
          >
        {/if}
      </div>
      {#if catalogue.status === 'failed'}
        <Hint tone="danger">{errorMessage(catalogue.error)}</Hint><Button
          onclick={() => catalogue.retry()}>{m('common.retry')}</Button
        >
      {:else if catalogue.status === 'unsupported'}<Hint>{m('common.action_unavailable')}</Hint>
      {:else if catalogue.status !== 'complete'}<LoadingDots />
      {/if}
      {#if rows.length || catalogue.status === 'complete'}
        <EmojiList
          {rows}
          {creator}
          thumbnail={(row) => choice(row, scope.connection.connectBaseUrl)?.custom}
          onreplace={(row) => (replace = row)}
          ondelete={(row) => {
            remove = row;
            error = '';
          }}
        />
      {/if}
    </div>
  </PaneContent>
</div>
{#if replace}<EmojiUploadDialog {replace} onclose={() => (replace = undefined)} />{/if}
{#if remove}
  <ConfirmDialog
    title={m('common.delete')}
    actionLabel={m('common.delete')}
    actionIcon="iconify icon-[uil--trash-alt]"
    loading={deleting}
    onconfirm={confirmDelete}
    onclose={() => (remove = undefined)}
  >
    {m('emoji.remove', { name: remove.display?.name ?? '' })}
    {#if error}<Hint tone="danger">{error}</Hint>{/if}
  </ConfirmDialog>
{/if}
