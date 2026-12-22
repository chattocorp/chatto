<!-- @component Shared Save/Discard behavior for independent administrative settings panels. -->
<script lang="ts">
  import type { Snippet } from 'svelte';
  import { Button } from '$lib/ui/form';
  import { m } from '$lib/i18n/messages';

  let {
    changed,
    disabled = false,
    onSave,
    onDiscard,
    children
  }: {
    /** The panel has edits to discard. */
    changed: boolean;
    /** The edits cannot be saved, for example because they are not valid. */
    disabled?: boolean;
    /**
     * Returns true to reset the edits after the accepted response has updated the
     * panel's resource. Returns false to keep them: after a failure, or when the
     * panel itself clears only the submitted edits.
     */
    onSave: () => Promise<boolean>;
    onDiscard: () => void;
    children: Snippet<[boolean]>;
  } = $props();

  let saving = $state(false);

  /** Pending saves also prevent navigation away from the editor. */
  export function hasChanges(): boolean {
    return changed || saving;
  }

  async function save(event: SubmitEvent): Promise<void> {
    event.preventDefault();
    if (disabled || saving || !changed) return;
    saving = true;
    try {
      if (await onSave()) onDiscard();
    } finally {
      saving = false;
    }
  }
</script>

<form class="flex max-w-2xl flex-col gap-4" onsubmit={save}>
  {@render children(saving)}
  <div class="flex justify-end gap-2">
    <Button variant="secondary" disabled={saving || !changed} onclick={onDiscard}>
      {m('admin.rooms_admin.settings.discard_changes')}
    </Button>
    <Button type="submit" loading={saving} disabled={disabled || !changed}>
      {m('admin.permissions.save_changes')}
    </Button>
  </div>
</form>
