<!-- @component Replace one {name} placeholder with a name in its own reading direction. -->
<script lang="ts">
  let { text, name }: { text: string; name: string } = $props();
  const [before, after] = $derived(text.split('{name}'));
</script>

{before}<bdi>{name}</bdi>{after}
