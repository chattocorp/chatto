<script lang="ts">
  // The small parts that report a state: labels, badges, progress, and notices.
  import Hint from '$chatto/ui/Hint.svelte';
  import LoadingDots from '$chatto/ui/LoadingDots.svelte';
  import NotificationBadge from '$chatto/ui/NotificationBadge.svelte';
  import Pill from '$chatto/ui/Pill.svelte';
  import ProgressBar from '$chatto/ui/ProgressBar.svelte';
  import UnreadDot from '$chatto/ui/UnreadDot.svelte';

  let progress = $state(35);

  $effect(() => {
    const timer = setInterval(() => (progress = progress >= 100 ? 0 : progress + 5), 400);
    return () => clearInterval(timer);
  });
</script>

<div class="grid gap-x-8 gap-y-6 md:grid-cols-2">
  <div class="flex flex-col gap-6">
    <div class="flex flex-wrap items-center gap-2">
      <Pill>System</Pill>
      <Pill tone="success">Verified</Pill>
      <Pill tone="action">Waiting</Pill>
      <Pill tone="danger">Failed</Pill>
    </div>

    <div class="flex items-center gap-5 text-text">
      <span class="flex items-center gap-2">Mentions <NotificationBadge count={3} /></span>
      <span class="flex items-center gap-2"
        >Activity <NotificationBadge count={128} color="ambient" /></span
      >
      <span class="flex items-center gap-2">Unread <UnreadDot /></span>
    </div>

    <ProgressBar value={progress} label="Upload progress" />
    <LoadingDots />
  </div>

  <div class="flex flex-col gap-3">
    <Hint>Only members of this room can read its messages.</Hint>
    <Hint tone="success" icon="icon-[uil--check-circle]">The backup is complete.</Hint>
    <Hint tone="warning" icon="icon-[uil--exclamation-triangle]">This room has no moderator.</Hint>
    <Hint tone="danger">The server could not send the invitation.</Hint>
    <Hint plain>A plain hint is a short note below a form or an action.</Hint>
  </div>
</div>
