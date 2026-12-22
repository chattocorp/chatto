<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';
  import { resolve } from '$app/paths';
  import DestinationCard from './DestinationCard.svelte';
  import SettingsCardArtwork from './SettingsCardArtwork.svelte';

  const { Story } = defineMeta({
    title: 'Features/Settings/SettingsCardArtwork',
    tags: ['autodocs'],
    component: SettingsCardArtwork
  });
</script>

<Story name="Updates" asChild>
  <a
    href={resolve('/chat/preferences/desktop')}
    class="group hover-lift-group block w-56 max-w-full cursor-pointer rounded-lg focus-visible:outline-2 focus-visible:outline-offset-4 focus-visible:outline-action"
  >
    <div class="flex hover-lift flex-col inset-frame">
      <div class="overflow-hidden inset-content">
        <SettingsCardArtwork href="/chat/preferences/desktop" icon="iconify icon-[uil--desktop]" />
      </div>
      <div class="flex flex-col gap-2 p-3">
        <span class="font-bold text-text-top">Updates</span>
        <p class="min-h-[3lh] text-sm text-muted">Updates for this installation</p>
      </div>
    </div>
  </a>
</Story>

<Story name="Experiments" asChild>
  <a
    href={resolve('/chat/preferences/experiments')}
    class="group hover-lift-group block w-56 max-w-full cursor-pointer rounded-lg focus-visible:outline-2 focus-visible:outline-offset-4 focus-visible:outline-action"
  >
    <div class="flex hover-lift flex-col inset-frame">
      <div class="overflow-hidden inset-content">
        <SettingsCardArtwork
          href="/chat/preferences/experiments"
          icon="iconify icon-[uil--flask-potion]"
        />
      </div>
      <div class="flex flex-col gap-2 p-3">
        <span class="font-bold text-text-top">Experiments</span>
        <p class="min-h-[3lh] text-sm text-muted">Experimental Features</p>
      </div>
    </div>
  </a>
</Story>

<Story name="Destinations" asChild>
  <div class="grid max-w-3xl grid-cols-1 gap-5 sm:grid-cols-3">
    <DestinationCard
      href="/chat/preferences/shortcuts"
      icon="iconify icon-[uil--keyboard]"
      label="Keyboard shortcuts"
      description="Choose keys for common actions"
    />
    <DestinationCard
      href="/chat/-/manage/server/roles"
      icon="iconify icon-[uil--shield]"
      label="Roles"
      description="Manage roles and their members."
    />
    <DestinationCard
      href="/chat/-/manage/server/jobs"
      icon="iconify icon-[uil--process]"
      label="Jobs"
      description="Inspect background jobs."
    />
  </div>
</Story>
