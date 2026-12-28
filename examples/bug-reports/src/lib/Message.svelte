<script lang="ts">
  import Star from './Star.svelte';
  import Avatar from './Avatar.svelte';
  import { splitLinks, ownText } from './reports';
  import type { TimelineEventView } from '@chatto/client/timeline/timelineEvents';
  import type { ReportRoom } from './session';

  let {
    fresh,
    row,
    previous,
    room
  }: { fresh: boolean; row: TimelineEventView; previous?: TimelineEventView; room: ReportRoom } =
    $props();
  const day = (date: Date) => date.toLocaleDateString();
  function label(date: Date) {
    const today = new Date();
    if (day(date) === day(today)) return 'Today';
    const yesterday = new Date(today.getFullYear(), today.getMonth(), today.getDate() - 1);
    return day(date) === day(yesterday) ? 'Yesterday' : day(date);
  }
  const time = $derived(new Date(row.createdAt));
  const before = $derived(previous && new Date(previous.createdAt));
  const heading = $derived(!before || day(time) !== day(before));
  const grouped = $derived(
    !heading &&
      before &&
      row.actorId &&
      previous?.actorId === row.actorId &&
      time.getTime() - before.getTime() < 300000
  );
  const own = $derived(row.actorId === room.viewerId);
  const bot = $derived(row.actorId === room.bot.id);
  const person = $derived(row.actor ?? (own ? room.server.viewerUser : bot ? room.bot : undefined));
  const name = $derived(person?.displayName || person?.login || 'Unknown');
  const message = $derived(row.event.kind === 'messagePosted' ? row.event : null);
  const body = $derived(message?.body ?? '');
</script>

<li class={['message', fresh && 'new-message', grouped ? 'mt-1' : 'mt-[18px] wide:mt-5']}>
  {#if heading}<h3
      class="mb-5 mx-auto w-fit rounded-full -rotate-2 bg-lime text-on-lime font-semibold text-center px-3 py-[3px] text-[0.8125rem]"
    >
      {label(time)}
    </h3>{/if}
  <div class="grid grid-cols-[36px_minmax(0,1fr)] gap-3">
    {#if !grouped}
      {#if bot}<span class="size-[42px] -m-[3px] text-pink"><Star /></span>
      {:else}<Avatar {name} src={person?.avatarUrl} {own} />{/if}
    {/if}
    <div
      class={[
        'col-start-2',
        bot &&
          'rounded-[22px] rounded-ss-[4px] bg-bot pt-2.5 px-3.5 pb-3 wide:pt-3 wide:px-[18px] wide:pb-3.5'
      ]}
    >
      <div
        class={[
          'flex flex-wrap items-baseline gap-x-2',
          grouped && !message?.updatedAt && 'sr-only'
        ]}
      >
        <strong
          class={[
            bot ? 'font-bold text-[1.1875rem] leading-[1.3] italic text-pink' : 'font-semibold',
            grouped && 'sr-only'
          ]}
          dir="auto">{name}</strong
        >
        {#if bot && !grouped}<span
            class="text-xs font-bold rounded-full px-[7px] py-[3px] bg-pink text-on-pink -rotate-4"
            >Bot</span
          >{/if}
        <time class="text-[0.8125rem] text-dim" datetime={row.createdAt}
          >{time.toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit' })}</time
        >
        {#if message?.updatedAt}<span class="text-[0.8125rem] text-dim">Edited</span>{/if}
      </div>
      {#if message?.deletedAt}
        <p class="text-dim">Message deleted</p>
      {:else}
        <p dir="auto" class="whitespace-pre-wrap wrap-anywhere max-w-[60ch]">
          {#each splitLinks(own ? ownText(room.bot.login, body) : body) as part, index (index)}{#if part.href}<a
                href={part.href}
                target="_blank"
                rel="external noopener noreferrer"
                >{part.text}<span class="sr-only"> opens in a new tab</span></a
              >{:else}{part.text}{/if}{/each}
        </p>
        {#if message?.attachments.length}<p class="text-dim">
            Sent a file. Open in Chatto to see it.
          </p>{/if}
      {/if}
    </div>
  </div>
</li>
