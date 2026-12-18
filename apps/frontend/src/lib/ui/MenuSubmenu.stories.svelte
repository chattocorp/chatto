<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';
  import ContextMenu from './ContextMenu.svelte';
  import MenuSection from './MenuSection.svelte';
  import MenuItem from './MenuItem.svelte';
  import MenuSubmenu from './MenuSubmenu.svelte';

  const { Story } = defineMeta({
    title: 'UI/MenuSubmenu',
    component: MenuSubmenu,
    tags: ['autodocs']
  });
</script>

<script lang="ts">
  let open = $state(false);
  let inline = $state(false);
  let restore = $state(false);

  function close() {
    open = inline = restore = false;
  }
</script>

{#snippet choices()}
  <MenuSection>
    {#if inline}
      <MenuItem
        icon="icon-[uil--arrow-left]"
        mirrorIconInRtl
        onclick={() => {
          restore = true;
          inline = false;
        }}>Back</MenuItem
      >
    {/if}
    <MenuItem icon="icon-[uil--layer-group]" onclick={close}>Use default</MenuItem>
    <MenuItem icon="icon-[uil--bell-slash]" onclick={close}>Off</MenuItem>
  </MenuSection>
{/snippet}

<Story name="Room actions" asChild>
  <button type="button" class="menu-entry" onclick={() => (open = true)}>Open room actions</button>
  {#if open}
    <ContextMenu position={{ x: 24, y: 48 }} ariaLabel="Room actions" onclose={close}>
      {#if inline}
        {@render choices()}
      {:else}
        <MenuSection>
          <MenuItem icon="icon-[uil--check-circle]" onclick={close}>Mark as read</MenuItem>
          <MenuSubmenu
            label="Change notifications"
            icon="icon-[uil--bell]"
            openInline={() => (inline = true)}
            restoreFocus={restore}
          >
            {@render choices()}
          </MenuSubmenu>
          <MenuItem icon="icon-[uil--link]" onclick={close}>Copy room link</MenuItem>
        </MenuSection>
      {/if}
    </ContextMenu>
  {/if}
</Story>
