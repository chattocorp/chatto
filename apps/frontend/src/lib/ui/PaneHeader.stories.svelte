<script module lang="ts">
  import AccountName from '$lib/components/users/AccountName.svelte';
  import { defineMeta } from '@storybook/addon-svelte-csf';
  import PaneHeader from './PaneHeader.svelte';
  import IconButton from './IconButton.svelte';

  const componentDescription = `
    Use PaneHeader for the top bar of a pane, detail view, or narrow workflow. It owns title,
    subtitle, back affordances, and action alignment so headers stay consistent across chat,
    settings, and admin surfaces.
    Back buttons and actions use 44 px touch targets, including on wide and hybrid devices.
  `.trim();

  const { Story } = defineMeta({
    title: 'UI/PaneHeader',
    component: PaneHeader,
    tags: ['autodocs'],
    parameters: {
      docs: {
        description: { component: componentDescription }
      }
    }
  });
</script>

<Story name="Account title" asChild>
  <PaneHeader title="Assistant (BOT)">
    {#snippet titleContent()}<AccountName name="Assistant" identity={{ isBot: true }} />{/snippet}
  </PaneHeader>
</Story>

<Story name="Plain" asChild>
  <div class="w-[480px] rounded-md border border-border">
    <PaneHeader title="Members" subtitle="View and manage server members" />
  </div>
</Story>

<Story name="With back link (route-based)" asChild>
  <div class="w-[480px] rounded-md border border-border">
    <PaneHeader title="Permissions" subtitle="@moderator" backHref="#" backLabel="Back to role" />
  </div>
</Story>

<Story name="With back button (callback-based)" asChild>
  <div class="w-[480px] rounded-md border border-border">
    <PaneHeader title="Thread in #pico-8" onBack={() => {}} backLabel="Back to room">
      {#snippet actions()}
        <IconButton size="header" icon="icon-[uil--bell]" label="Unfollow thread" />
        <IconButton size="header" icon="icon-[uil--times]" label="Close thread" />
      {/snippet}
    </PaneHeader>
  </div>
</Story>

<Story name="With actions" asChild>
  <div class="w-[480px] rounded-md border border-border">
    <PaneHeader title="#general" subtitle="Public · 142 members">
      {#snippet actions()}
        <IconButton size="header" icon="icon-[uil--bell]" label="Notifications" />
        <IconButton size="header" icon="icon-[uil--sign-out-alt]" label="Leave room" />
        <IconButton size="header" icon="icon-[uil--cog]" label="Room settings" />
      {/snippet}
    </PaneHeader>
  </div>
</Story>

<Story name="Software keyboard open" asChild>
  <div data-keyboard-open class="max-w-full rounded-md border border-border">
    <PaneHeader title="#general" hideOnKeyboard />
    <p class="p-4">Below the mobile breakpoint, chat content takes the room header's space.</p>
    <PaneHeader title="Thread" onBack={() => {}} backLabel="Back to room" />
  </div>
</Story>

<Story name="Responsive actions" asChild>
  <div class="w-[390px] max-w-full resize-x overflow-auto rounded-md border border-border">
    <PaneHeader title="#general-discussion" collapseActions>
      {#snippet actions()}
        <IconButton size="header" icon="icon-[uil--users-alt]" label="Hide members" tone="active" />
        <IconButton size="header" icon="icon-[uil--search]" label="Search" />
        <IconButton size="header" icon="icon-[uil--phone]" label="Call" />
        <IconButton size="header" icon="icon-[uil--sign-out-alt]" label="Leave room" />
      {/snippet}
      {#snippet collapsedActions()}
        <IconButton size="header" icon="icon-[uil--phone]" label="Call" />
      {/snippet}
    </PaneHeader>
  </div>
</Story>
