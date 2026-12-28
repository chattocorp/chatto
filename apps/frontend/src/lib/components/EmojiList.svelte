<!-- @component The server returns each action's availability for this viewer. -->
<script lang="ts">
  import {
    CustomEmojiReplaceImageAvailability,
    CustomEmojiSelectionAvailability,
    CustomEmojiDeleteAvailability,
    type CustomEmoji
  } from '@chatto/api-types/api/v1/custom_emojis_pb';
  import { isReservedEmojiName } from '@chatto/client/messaging/emojiShortcodes';
  import type { EmojiResult } from '$lib/emoji';
  import { m } from '$lib/i18n/messages';
  import { Panel, IconButton, MenuItem, MenuSection, ContextMenu } from '$lib/ui';
  import EmojiChoiceImage from './EmojiChoiceImage.svelte';
  let {
    rows,
    creator,
    thumbnail,
    onreplace,
    ondelete
  }: {
    rows: CustomEmoji[];
    creator: (id: string) => string;
    thumbnail: (row: CustomEmoji) => EmojiResult['custom'];
    onreplace: (row: CustomEmoji) => void;
    ondelete: (row: CustomEmoji) => void;
  } = $props();
  let menu = $state<{ id: string; anchor: DOMRect; trigger: HTMLElement }>();
  function close() {
    menu?.trigger.focus();
    menu = undefined;
  }
</script>

<Panel title={m('emoji.custom')} count={rows.length} layout="flush">
  <ul class="divide-y divide-border">
    {#each rows as row (row.id)}
      {@const image = thumbnail(row)}
      {@const name = row.display?.name ?? ''}
      {@const replace =
        row.replaceImageAvailability === CustomEmojiReplaceImageAvailability.ALLOWED}
      {@const remove = row.deleteAvailability === CustomEmojiDeleteAvailability.ALLOWED}
      <li class="flex items-center gap-3 px-4 py-2">
        <div class="flex size-11 shrink-0 items-center justify-center text-2xl">
          {#if image}<EmojiChoiceImage custom={image} {name} management />{/if}
        </div>
        <div class="grid min-w-0 flex-1 items-center gap-1 sm:grid-cols-2 sm:gap-4">
          <div class="min-w-0">
            <bdi class="block truncate font-medium" title={name}>:{name}:</bdi>
            {#if row.selectionAvailability === CustomEmojiSelectionAvailability.BUILTIN_CONFLICT || isReservedEmojiName(name)}<div
                class="text-sm text-danger"
              >
                {m('emoji.taken')}
              </div>{/if}
          </div>
          <bdi class="truncate text-sm text-muted"
            >{row.creatorId ? creator(row.creatorId) : m('common.deleted_user')}</bdi
          >
        </div>
        {#if replace || remove}
          <IconButton
            icon="icon-[uil--ellipsis-v]"
            menuExpanded={menu?.id === row.id}
            label={m('chat.profile.actions') + ' · ' + name}
            onclick={(event) => {
              const trigger = event.currentTarget as HTMLElement;
              menu = { id: row.id, trigger, anchor: trigger.getBoundingClientRect() };
            }}
          />
          {#if menu?.id === row.id}
            <ContextMenu
              scrollDismissal="all"
              anchor={menu.anchor}
              ariaLabel={name}
              onclose={close}
            >
              <MenuSection>
                {#if replace}<MenuItem
                    onclick={() => {
                      close();
                      onreplace(row);
                    }}>{m('emoji.replace')}</MenuItem
                  >{/if}
                {#if remove}<MenuItem
                    tone="danger"
                    onclick={() => {
                      close();
                      ondelete(row);
                    }}>{m('common.delete')}</MenuItem
                  >{/if}
              </MenuSection>
            </ContextMenu>
          {/if}
        {/if}
      </li>
    {:else}<li class="p-6 text-center text-muted">{m('emoji.no_results')}</li>
    {/each}
  </ul>
</Panel>
