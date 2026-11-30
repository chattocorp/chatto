<!--
@component

Rows of the Profile View's Details card: the user's current local time and its
difference from the viewer's time zone, and the account creation date. Local
time needs a shared time zone; the date comes from the shared profile-details
read. Rows without data stay hidden. Render it inside a `SectionCard` without
an `icon`; the host decides whether the card has any rows.
-->
<script lang="ts">
  import { m } from '$lib/i18n/messages';
  import { getLocale } from '$lib/i18n/runtime';
  import Interval from '$lib/lifecycle/Interval.svelte';
  import {
    formatDate,
    formatHourDifference,
    formatMessageTime,
    timeFormatSettingsFor,
    timeZoneDifferenceMinutes,
    type ViewerTimeSettings
  } from '$lib/utils/formatTime';
  import { useProfileDetails } from './profileDetailsQuery.svelte';
  import { SectionCardRow } from '$lib/ui';

  let {
    userId,
    timezone,
    viewerSettings
  }: {
    userId: string;
    /** Live shared IANA time zone, or null when the user does not share one. */
    timezone: string | null;
    viewerSettings?: ViewerTimeSettings | null;
  } = $props();

  const details = useProfileDetails(() => userId);
  const timeSettings = $derived(timeFormatSettingsFor(viewerSettings));
  const locale = $derived(getLocale());
  // Re-render the local-time row once a minute while it is shown.
  let now = $state(Date.now());

  const localTime = $derived.by(() => {
    if (!timezone) return null;
    try {
      return formatMessageTime(new Date(now), { ...timeSettings, effectiveTimezone: timezone });
    } catch {
      return null;
    }
  });

  const offsetLabel = $derived.by(() => {
    if (!timezone) return null;
    const minutes = timeZoneDifferenceMinutes(timezone, timeSettings, new Date(now));
    if (minutes === null) return null;
    if (minutes === 0) return m('chat.profile.time_offset.same');
    const offset = formatHourDifference(minutes, locale);
    return minutes > 0
      ? m('chat.profile.time_offset.ahead', { offset })
      : m('chat.profile.time_offset.behind', { offset });
  });

  const memberSince = $derived.by(() => {
    const createdAt = details.data?.createdAt;
    return createdAt ? formatDate(createdAt, timeSettings, locale) : null;
  });
</script>

{#if localTime}
  <SectionCardRow icon="icon-[uil--clock-three]" data-testid="profile-local-time">
    <div>{m('chat.profile.local_time', { time: localTime })}</div>
    <div class="flex min-w-0 gap-1 text-muted">
      <span class="shrink-0" dir="ltr">{timezone}</span>
      {#if offsetLabel}
        <span aria-hidden="true">·</span>
        <span class="min-w-0 truncate">{offsetLabel}</span>
      {/if}
    </div>
  </SectionCardRow>
  <Interval milliseconds={60_000} ontick={() => (now = Date.now())} />
{/if}
{#if memberSince}
  <SectionCardRow icon="icon-[uil--calendar-alt]" data-testid="profile-member-since">
    {m('chat.profile.member_since', { date: memberSince })}
  </SectionCardRow>
{/if}
