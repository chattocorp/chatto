<script lang="ts">
  // A toy event log for the top of the overview: facts that go into the log
  // one after the other. It is an illustration. The subjects have the layout
  // that ADR-034 gives, but the IDs and the sequence numbers are invented.
  const SUBJECTS = [
    ['evt.room.R8rLgz', 'message_posted'],
    ['evt.room.R8rLgz', 'reaction_added'],
    ['evt.user.U3kQw1', 'profile_updated'],
    ['evt.room.Rm4Tza', 'member_joined'],
    ['evt.room.R8rLgz', 'message_edited'],
    ['evt.room.Rm4Tza', 'message_posted'],
    ['evt.room.R8rLgz', 'thread_reply_posted']
  ];
  const VISIBLE = 6;
  const FIRST_SEQUENCE = 48_151;

  const fact = (n: number) => {
    const [subject, event] = SUBJECTS[n % SUBJECTS.length];
    return { sequence: FIRST_SEQUENCE + n, subject, event };
  };

  let count = $state(VISIBLE);
  const facts = $derived(Array.from({ length: VISIBLE }, (_, i) => fact(count - VISIBLE + i)));

  $effect(() => {
    if (window.matchMedia('(prefers-reduced-motion: reduce)').matches) return;
    const timer = setInterval(() => count++, 1500);
    return () => clearInterval(timer);
  });
</script>

<figure class="m-0 rotate-[1.5deg]">
  <div
    class="bg-terminal text-on-terminal overflow-hidden rounded-2xl shadow-2xl"
    aria-hidden="true"
  >
    <p class="m-0 flex items-center gap-2 px-5 pt-4 font-mono text-[12px] opacity-60">
      <span class="bg-pink size-2 animate-pulse rounded-full"></span>EVT · append only
    </p>
    <ol class="m-0 list-none px-5 pt-3 pb-5 font-mono text-[13px] leading-[2]">
      {#each facts as item, i (item.sequence)}
        <li class="flex gap-3 whitespace-nowrap {i === VISIBLE - 1 ? 'animate-pop' : ''}">
          <span class="opacity-40">{item.sequence}</span>
          <span class="truncate">
            <span class="opacity-60">{item.subject}.</span><span
              class={i === VISIBLE - 1 ? 'text-lime' : ''}>{item.event}</span
            >
          </span>
        </li>
      {/each}
    </ol>
  </div>
  <figcaption class="text-dim mt-4 text-right text-[13px]">
    An illustration. <a href="/records/ADR-034" class="text-soft hover:text-accent">ADR-034</a> gives
    the real subject layout.
  </figcaption>
</figure>
