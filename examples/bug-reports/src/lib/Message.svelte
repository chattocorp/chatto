<script lang="ts">
  import Avatar from './Avatar.svelte';
  import { splitLinks, ownText } from './reports';
  import type { TimelineEventView } from '@chatto/client/timeline/timelineEvents';
  import type { ReportRoom } from './session';

  let {
    row,
    previous,
    room
  }: { row: TimelineEventView; previous?: TimelineEventView; room: ReportRoom } = $props();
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

<li class={['message', grouped ? 'mt-1' : 'mt-[18px] wide:mt-[22px]']}>
  {#if heading}<h3 class="mb-4 text-center text-[0.8125rem] text-dim">{label(time)}</h3>{/if}
  <div class="grid grid-cols-[36px_minmax(0,1fr)] gap-3">
    {#if !grouped}<Avatar {name} src={person?.avatarUrl} {bot} />{/if}
    <div class="col-start-2 max-w-[60ch]">
      <div
        class={[
          'flex flex-wrap items-baseline gap-x-2',
          grouped && !message?.updatedAt && 'sr-only'
        ]}
      >
        <strong class={['font-semibold', grouped && 'sr-only']} dir="auto">{name}</strong>
        {#if bot && !grouped}<span class="text-xs font-semibold text-dim">Bot</span>{/if}
        <time class="text-[0.8125rem] text-dim" datetime={row.createdAt}
          >{time.toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit' })}</time
        >
        {#if message?.updatedAt}<span class="text-[0.8125rem] text-dim">Edited</span>{/if}
      </div>
      {#if message?.deletedAt}
        <p class="text-dim">Message deleted</p>
      {:else}
        <p dir="auto" class="whitespace-pre-wrap wrap-anywhere">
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
