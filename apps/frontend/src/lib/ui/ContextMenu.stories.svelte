<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';
  import { expect, userEvent } from 'storybook/test';
  import { motionPreference } from '$lib/dom/motionPreference';
  import { resolve } from '$app/paths';
  import ContextMenu from './ContextMenu.svelte';
  import MenuItem from './MenuItem.svelte';
  import MenuSection from './MenuSection.svelte';

  const { Story } = defineMeta({
    title: 'UI/Overlays/ContextMenu',
    component: ContextMenu,
    tags: ['autodocs'],
    parameters: {
      docs: {
        description: {
          component:
            'Responsive menu primitive: a top-layer floating menu on hover-capable devices and a bottom sheet on touch devices. Floating menus use a filled outer frame around solid content sections.'
        }
      }
    }
  });
</script>

<script lang="ts">
  let trigger = $state<HTMLButtonElement>();
  let sheetOpen = $state(false);
  let proseOpen = $state(true);
</script>

<Story
  name="Floating menu"
  asChild
  play={async ({ canvas }) => {
    await userEvent.click(canvas.getByRole('button', { name: 'Open menu' }));
    const menu = canvas.getByRole('menu', { name: 'Example actions' });
    const reducedMotion = motionPreference().matches;
    await expect(getComputedStyle(menu).animationName).toBe(
      reducedMotion ? 'none' : 'overlay-enter'
    );
    if (!reducedMotion) await expect(getComputedStyle(menu).animationDuration).toBe('0.1s');
    await expect(
      getComputedStyle(canvas.getByRole('menuitem', { name: 'Edit' })).transitionDuration
    ).toBe('0s');
    await userEvent.click(canvas.getByRole('menuitem', { name: 'Copy' }));
    await expect(canvas.queryByRole('menu', { name: 'Example actions' })).not.toBeInTheDocument();
    await expect(canvas.getByRole('button', { name: 'Open menu' })).toHaveFocus();
  }}
>
  <button type="button" class="btn-action" onclick={(event) => (trigger = event.currentTarget)}
    >Open menu</button
  >

  {#if trigger}
    <ContextMenu
      anchor={trigger}
      focusOrigin={trigger}
      presentation="floating"
      ariaLabel="Example actions"
      onclose={() => (trigger = undefined)}
    >
      <MenuSection>
        <MenuItem icon="icon-[uil--edit]" onclick={() => (trigger = undefined)}>Edit</MenuItem>
        <MenuItem icon="icon-[uil--copy]" onclick={() => (trigger = undefined)}>Copy</MenuItem>
        <MenuItem icon="icon-[uil--trash]" tone="danger" onclick={() => (trigger = undefined)}>
          Delete
        </MenuItem>
      </MenuSection>
    </ContextMenu>
  {/if}
</Story>

<Story name="Touch sheet" asChild>
  <button type="button" class="btn-action" onclick={() => (sheetOpen = true)}>Open sheet</button>

  {#if sheetOpen}
    <ContextMenu
      presentation="sheet"
      ariaLabel="Example touch actions"
      onclose={() => (sheetOpen = false)}
    >
      <MenuSection>
        <MenuItem icon="icon-[uil--edit]" onclick={() => (sheetOpen = false)}>Edit</MenuItem>
        <MenuItem icon="icon-[uil--copy]" onclick={() => (sheetOpen = false)}>Copy</MenuItem>
      </MenuSection>
      <MenuSection>
        <MenuItem icon="icon-[uil--trash]" tone="danger" onclick={() => (sheetOpen = false)}>
          Delete
        </MenuItem>
      </MenuSection>
    </ContextMenu>
  {/if}
</Story>

<Story name="Inside message prose" asChild>
  <div class="prose">
    <div>
      <p>Server links open the same menu styles as the sidebar.</p>
      <button class="btn-action" onclick={() => (proseOpen = true)}>Open server menu</button>
      {#if proseOpen}
        <ContextMenu
          position={{ x: 40, y: 120 }}
          presentation="floating"
          ariaLabel="Server actions"
          onclose={() => (proseOpen = false)}
        >
          <MenuSection>
            <MenuItem
              icon="icon-[uil--info-circle]"
              href={resolve('/chat/[serverId]/info', { serverId: '-' })}
              >Server information</MenuItem
            >
            <MenuItem icon="icon-[uil--link]">Copy server link</MenuItem>
            <MenuItem icon="icon-[uil--copy]">Copy server hostname</MenuItem>
            <MenuItem icon="icon-[uil--check-circle]" disabled>Mark as read</MenuItem>
          </MenuSection>
        </ContextMenu>
      {/if}
    </div>
  </div>
</Story>
