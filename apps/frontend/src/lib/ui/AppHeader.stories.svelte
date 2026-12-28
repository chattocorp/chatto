<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';
  import AppHeader from './AppHeader.svelte';
  import PaneHeader from './PaneHeader.svelte';
  import { DesktopUpdates } from '$lib/desktop/updates.svelte';
  import VoiceCallPanelStoryHarness from '$lib/components/voice/VoiceCallPanelStoryHarness.svelte';

  const { Story } = defineMeta({
    title: 'UI/Layout/AppHeader',
    component: AppHeader,
    tags: ['autodocs']
  });
</script>

<script lang="ts">
  // Isolated preview state never starts a native updater or changes other stories.
  const updates = new DesktopUpdates();
  updates.loading = false;
  updates.status = {
    revision: 1,
    version: '0.5.0-beta.27',
    status: 'ready',
    busy: false,
    progress: null,
    availableVersion: '0.5.0-beta.28',
    automatic: true,
    channel: 'beta'
  };
</script>

<Story name="Update ready" asChild>
  <div class="max-w-4xl bg-background">
    <AppHeader {updates} />
  </div>
</Story>

<Story name="Active call" asChild>
  <div class="flex h-96 max-w-4xl flex-col bg-background">
    <VoiceCallPanelStoryHarness withAppHeader scenario="voice" />
  </div>
</Story>

<Story name="Active call, muted" asChild>
  <div class="flex h-96 max-w-4xl flex-col bg-background">
    <VoiceCallPanelStoryHarness withAppHeader scenario="voice" initiallyMuted />
  </div>
</Story>

<Story name="Active call while speaking" asChild>
  <div class="flex h-96 max-w-4xl flex-col bg-background">
    <VoiceCallPanelStoryHarness withAppHeader scenario="voice" animateVoice />
  </div>
</Story>

<Story name="Active call with camera and screen share" asChild>
  <div class="flex h-96 max-w-4xl flex-col bg-background">
    <VoiceCallPanelStoryHarness withAppHeader scenario="screen" />
  </div>
</Story>

<Story name="Active call with a poor connection" asChild>
  <div class="flex h-96 max-w-4xl flex-col bg-background">
    <VoiceCallPanelStoryHarness withAppHeader scenario="voice" localConnectionQuality="poor" />
  </div>
</Story>

<Story name="Active call in a narrow header" asChild>
  <div class="flex h-96 w-80 flex-col bg-background">
    <VoiceCallPanelStoryHarness withAppHeader scenario="voice" />
  </div>
</Story>

<Story name="Unauthenticated shell" asChild>
  <div class="max-w-4xl rounded-lg bg-background p-2 ring-1 ring-border">
    <AppHeader />
  </div>
</Story>

<Story name="Narrow shell with input-aware height" asChild>
  <div class="w-80 max-w-full bg-background">
    <AppHeader />
  </div>
</Story>

<Story name="With pane header" asChild>
  <div class="max-w-4xl bg-background">
    <AppHeader />
    <PaneHeader title="Preferences" />
  </div>
</Story>

<Story name="Native window controls" asChild>
  <div
    class="relative max-w-4xl overflow-hidden rounded-xl bg-surface"
    style="--app-header-titlebar-x: 80px; --app-header-titlebar-width: calc(100vw - 80px)"
  >
    <div
      class="pointer-events-none absolute top-0 left-4 flex h-[var(--app-header-height)] items-center gap-2"
      aria-hidden="true"
    >
      <span class="size-3 rounded-full bg-red-400"></span>
      <span class="size-3 rounded-full bg-yellow-400"></span>
      <span class="size-3 rounded-full bg-green-400"></span>
    </div>
    <AppHeader />
  </div>
</Story>
