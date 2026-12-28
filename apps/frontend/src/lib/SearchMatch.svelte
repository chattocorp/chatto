<!-- @component Render the original text with isolated, non-overlapping search matches. -->
<script lang="ts">
  import type { Range } from './roomSearch';
  let { text, ranges }: { text: string; ranges: Range[] } = $props();
</script>

{#each ranges as range, i (range.start)}{text.slice(ranges[i - 1]?.end ?? 0, range.start)}<mark
    class="search-match">{text.slice(range.start, range.end)}</mark
  >{/each}{text.slice(ranges.at(-1)?.end ?? 0)}
