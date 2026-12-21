<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';
  import IconButton from './IconButton.svelte';

  const componentDescription = `
    Use IconButton for quiet icon-only actions in rows, dialogs, text fields, and pane headers.
    The required label is the accessible name and the hover hint. Use the active tone to mark the
    panel that a button currently shows. For on/off settings, change the icon and label instead of
    adding a background. Header targets are 44 px square when touch input is available and 40 px
    square on mouse-only devices.
  `.trim();

  const { Story } = defineMeta({
    title: 'UI/IconButton',
    component: IconButton,
    tags: ['autodocs'],
    parameters: {
      docs: {
        description: { component: componentDescription }
      }
    }
  });
</script>

<Story name="Sizes" asChild>
  <div class="flex items-center gap-3">
    <IconButton size="sm" icon="icon-[uil--times]" label="Small, for text fields" />
    <IconButton icon="icon-[uil--times]" label="Medium, for rows and dialogs" />
    <IconButton size="header" icon="icon-[uil--times]" label="Header, for pane toolbars" />
    <IconButton size="sm" label="Choose emoji">🌿</IconButton>
  </div>
</Story>

<Story name="Tones" asChild>
  <div class="flex items-center gap-3">
    <IconButton size="header" icon="icon-[uil--bell]" label="Default" />
    <IconButton
      size="header"
      icon="icon-[uil--users-alt]"
      label="Active (panel shown)"
      tone="active"
    />
    <IconButton size="header" icon="icon-[uil--trash]" label="Danger" tone="danger" />
    <IconButton size="header" icon="icon-[uil--cog]" label="Disabled" disabled />
  </div>
</Story>

<Story name="As link" asChild>
  <div class="flex items-center gap-3">
    <IconButton size="header" icon="icon-[uil--cog]" label="Settings" href="#" />
    <IconButton size="header" icon="icon-[uil--question-circle]" label="Help" href="#" />
  </div>
</Story>

<Story name="Common pane-header actions" asChild>
  <div class="flex items-center gap-3 rounded-md border border-border bg-surface p-3">
    <IconButton size="header" icon="icon-[uil--bell]" label="Unfollow thread" />
    <IconButton size="header" icon="icon-[uil--sign-out-alt]" label="Leave room" />
    <IconButton size="header" icon="icon-[uil--cog]" label="Settings" />
    <IconButton size="header" icon="icon-[uil--times]" label="Close" />
  </div>
</Story>

<Story name="Call pane actions" asChild>
  <div class="flex items-center gap-3 rounded-md border border-border bg-surface p-3">
    <IconButton size="header" icon="icon-[mdi--arrow-expand-left]" label="Maximize call" />
    <IconButton size="header" icon="icon-[mdi--arrow-collapse-right]" label="Minimize call" />
    <IconButton size="header" icon="icon-[mdi--monitor-share]" label="Fullscreen call" />
    <IconButton size="header" icon="icon-[mdi--fullscreen-exit]" label="Exit fullscreen call" />
    <IconButton size="header" icon="icon-[uil--times]" label="Close" iconSize="lg" />
  </div>
</Story>
