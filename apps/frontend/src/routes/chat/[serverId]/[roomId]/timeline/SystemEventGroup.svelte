<script lang="ts">
  import type { OpenMessageUser } from '../messages/messageUserInteractions.svelte';
  import { useRoomWording } from '$lib/render/roomWording';
  import AccountName from '$lib/components/users/AccountName.svelte';
  import SystemEventRow from './SystemEventRow.svelte';
  import SystemEventUserTrigger from './SystemEventUserTrigger.svelte';
  import type { TimelineEventView } from '@chatto/client/timeline/timelineEvents';
  import type { UserAvatarUserView } from '@chatto/client/timeline/users';
  import type { SystemGroupKind } from './virtualItems';
  import UserAvatar from '$lib/components/UserAvatar.svelte';
  import { getLiveDisplayName } from '$lib/state/userProfiles.svelte';
  import { m } from '$lib/i18n/messages';

  let {
    events,
    kind,
    expanded,
    onExpandedChange,
    onOpenUser
  }: {
    events: TimelineEventView[];
    kind: SystemGroupKind;
    expanded: boolean;
    onExpandedChange: (expanded: boolean) => void;
    /** Opens the user context menu for an actor; names stay static when unset. */
    onOpenUser?: OpenMessageUser;
  } = $props();

  const wording = useRoomWording();

  type Actor = {
    id: string;
    name: string;
    user: UserAvatarUserView;
  };

  function displayName(user: UserAvatarUserView): string {
    return getLiveDisplayName(user.id, user.displayName || user.login);
  }

  function eventSubject(event: TimelineEventView): Actor | null {
    const actor = event.actor ?? null;
    if (actor && !actor.deleted) {
      return { id: actor.id, name: displayName(actor), user: actor };
    }

    return null;
  }

  // Deleted actors add no useful membership context. Filter them before
  // deduplicating so names, avatars, counts, and truncation stay consistent.
  const actors = $derived.by<Actor[]>(() => {
    const result: Actor[] = [];
    for (const event of events) {
      const subject = eventSubject(event);
      if (!subject) continue;
      if (result.some((a) => a.id === subject.id)) continue;
      result.push(subject);
    }
    return result;
  });

  const MAX_AVATARS = 3;
  const NAMES_BEFORE_TRUNCATION = 3;
  const visibleAvatars = $derived(actors.slice(0, MAX_AVATARS));
  const isTruncatable = $derived(actors.length > NAMES_BEFORE_TRUNCATION + 1);

  // A fifth member or a prepend can move a focused name behind “others”.
  let focusedActor = $state<string | null>(null);
  const revealedForFocus = $derived(
    isTruncatable &&
      !expanded &&
      actors.slice(NAMES_BEFORE_TRUNCATION).some((actor) => actor.id === focusedActor)
  );
  const collapsed = $derived(isTruncatable && !expanded && !revealedForFocus);

  function leaveName(event: FocusEvent) {
    // Switching windows can blur a name that still has document focus.
    if (event.target === document.activeElement) return;
    // Keep the revealed group open before Tab or a click reaches the next target.
    if (revealedForFocus) onExpandedChange(true);
    focusedActor = null;
  }

  const headActors = $derived(actors.slice(0, NAMES_BEFORE_TRUNCATION));
  const extraCount = $derived(Math.max(actors.length - NAMES_BEFORE_TRUNCATION, 0));
  const action = $derived(wording.membership(kind, actors.length));
</script>

{#snippet actorName(actor: Actor)}
  <SystemEventUserTrigger
    user={actor.user}
    onfocus={() => (focusedActor = actor.id)}
    onblur={leaveName}
    {onOpenUser}
    class="max-w-full hover:text-text hover:underline"
  >
    <AccountName name={actor.name} identity={actor.user} />
  </SystemEventUserTrigger>
{/snippet}

{#snippet actorNames(items: Actor[])}
  {#each items as actor, index (actor.id)}
    {#if index > 0}
      {#if index === items.length - 1}
        {items.length > 2 ? ', ' : ' '}{m('room.system_events.and')}
      {:else}
        ,
      {/if}
    {/if}
    {@render actorName(actor)}
  {/each}
{/snippet}

{#if actors.length > 0}
  <SystemEventRow eventId={events[0].id} testid="system-event-group">
    <!-- The stacked avatars overlap, so they stay static: separate targets would
         be too small for pointer use (WCAG 2.5.8). The names open the user
         context menu. -->
    {#snippet leading()}
      <div class="flex -space-x-1.5">
        {#each visibleAvatars as actor (actor.id)}
          <UserAvatar user={actor.user} size="xs" />
        {/each}
      </div>
    {/snippet}

    {@render actorNames(collapsed ? headActors : actors)}{#if collapsed}, {m(
        'room.system_events.and'
      )}
      <button
        type="button"
        class="cursor-pointer underline decoration-dotted underline-offset-2 hover:text-text"
        onclick={() => onExpandedChange(true)}
        >{extraCount} {m('room.system_events.other_people_count', { count: extraCount })}</button
      >{/if}
    {action}
    {#if isTruncatable && !collapsed}
      <button
        type="button"
        class="ms-1 cursor-pointer underline decoration-dotted underline-offset-2 hover:text-text"
        onclick={() => onExpandedChange(false)}
      >
        {m('room.system_events.show_less')}
      </button>
    {/if}
  </SystemEventRow>
{/if}
