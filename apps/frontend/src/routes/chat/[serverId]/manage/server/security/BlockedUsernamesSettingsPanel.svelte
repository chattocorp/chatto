<!-- @component Blocked usernames of the server. Edits stay local until the form submits. -->
<script lang="ts">
  import { DraftField } from '$lib/components/settings/DraftField.svelte';
  import SettingsForm from '$lib/components/settings/SettingsForm.svelte';
  import { Hint, Panel } from '$lib/ui';
  import { TextArea } from '$lib/ui/form';
  import { m } from '$lib/i18n/messages';

  let {
    blockedUsernames,
    error,
    onSave
  }: {
    /** Saved list with one name or pattern on each line. */
    blockedUsernames: string;
    error: string | null;
    /** Returns true after the server accepts the list. */
    onSave: (blockedUsernames: string) => Promise<boolean>;
  } = $props();

  const draft = new DraftField(() => blockedUsernames);
  let form = $state<SettingsForm>();

  /** Reports unsaved edits to the page navigation guard. */
  export function hasChanges(): boolean {
    return form?.hasChanges() ?? draft.changed;
  }
</script>

<Panel
  topEdge="text"
  title={m('admin.security.blocked_usernames')}
  icon="iconify icon-[uil--shield-exclamation]"
>
  <SettingsForm
    bind:this={form}
    changed={draft.changed}
    onSave={() => onSave(draft.value)}
    onDiscard={() => draft.reset()}
  >
    {#snippet children(saving: boolean)}
      {#if error}
        <Hint tone="danger">{error}</Hint>
      {/if}
      <TextArea
        label={m('admin.security.blocked_usernames')}
        id="blocked-usernames"
        bind:value={draft.value}
        rows={6}
        disabled={saving}
        description={m('admin.security.blocked_usernames_description')}
      />
    {/snippet}
  </SettingsForm>
</Panel>
