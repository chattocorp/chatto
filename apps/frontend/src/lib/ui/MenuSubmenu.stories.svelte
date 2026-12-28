<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';
  import { expect, userEvent } from 'storybook/test';
  import ContextMenu from './ContextMenu.svelte';
  import MenuSection from './MenuSection.svelte';
  import MenuItem from './MenuItem.svelte';
  import MenuSubmenu from './MenuSubmenu.svelte';

  const { Story } = defineMeta({
    title: 'UI/Overlays/MenuSubmenu',
    component: MenuSubmenu,
    tags: ['autodocs']
  });
</script>

<script lang="ts">
  let open = $state(false);

  function close() {
    open = false;
  }
</script>

{#snippet actions(presentation: 'auto' | 'sheet')}
  <button type="button" class="menu-entry" onclick={() => (open = true)}>Open room actions</button>
  {#if open}
    <ContextMenu
      {presentation}
      position={{ x: 24, y: 48 }}
      ariaLabel="Room actions"
      onclose={close}
    >
      <MenuSection>
        <MenuItem icon="icon-[uil--check-circle]" onclick={close}>Mark as read</MenuItem>
        <MenuSubmenu label="Change notifications" icon="icon-[uil--bell]">
          <MenuSection>
            <MenuItem icon="icon-[uil--layer-group]" onclick={close}>Use default</MenuItem>
            <MenuItem icon="icon-[uil--bell-slash]" onclick={close}>Off</MenuItem>
          </MenuSection>
        </MenuSubmenu>
        <MenuItem icon="icon-[uil--link]" onclick={close}>Copy room link</MenuItem>
      </MenuSection>
    </ContextMenu>
  {/if}
{/snippet}

<Story name="Room actions" asChild>
  {@render actions('auto')}
</Story>

<Story
  name="Touch sheet"
  asChild
  play={async ({ canvas }) => {
    await userEvent.click(canvas.getByRole('button', { name: 'Open room actions' }));
    const sheet = canvas.getByRole('dialog');
    const trigger = canvas.getByRole('menuitem', { name: 'Change notifications' });
    await userEvent.click(trigger);
    await expect(trigger).not.toBeVisible();
    await expect(sheet).toContainElement(canvas.getByRole('menuitem', { name: 'Off' }));
    await userEvent.click(canvas.getByRole('menuitem', { name: 'Back' }));
    await expect(trigger).toHaveFocus();
    await expect(canvas.getByRole('dialog')).toBe(sheet);
    await userEvent.click(canvas.getByRole('menuitem', { name: 'Copy room link' }));
  }}
>
  {@render actions('sheet')}
</Story>
