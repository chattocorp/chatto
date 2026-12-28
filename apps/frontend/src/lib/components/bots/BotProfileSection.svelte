<!--
@component

Edits a bot's public profile: display name, username, and bio. The parent owns
the save operation, updates `bot` with the result, and must key this component
by bot. Only changed fields are sent. A failed save keeps the draft. A username
change starts the bot's 30-day username cooldown unless the viewer can bypass
it, so the form asks for confirmation first and locks the username field while
the cooldown runs.
-->
<script lang="ts">
  import type { UpdateUserProfileInput, UserSummary } from '@chatto/client/api/users';
  import SettingsForm from '$lib/components/settings/SettingsForm.svelte';
  import UserBioEditor from '$lib/components/users/UserBioEditor.svelte';
  import { ProfileDraft } from '$lib/components/users/profileDraft.svelte';
  import { profileSaveErrorMessage } from '$lib/components/users/profileSaveError';
  import UsernameChangeDialog from '$lib/components/users/UsernameChangeDialog.svelte';
  import { m } from '$lib/i18n/messages';
  import { userPreferences } from '$lib/state/userPreferences.svelte';
  import { Panel } from '$lib/ui';
  import { FormError, TextInput } from '$lib/ui/form';
  import { toast } from '$lib/ui/toast';
  import {
    formatCooldownRemaining,
    getLoginChangeCooldownRemaining,
    MAX_BIO_LENGTH,
    startsLoginCooldown
  } from '$lib/validation';

  let {
    bot,
    canBypassLoginCooldown,
    onsave
  }: {
    bot: { login: string; displayName: string; bio: string | null; lastLoginChange: Date | null };
    /** True when the viewer has user.manage-accounts and ignores the cooldown. */
    canBypassLoginCooldown: boolean;
    /** Saves the changed fields and updates `bot`. Resolves to null when the result is stale. */
    onsave: (input: UpdateUserProfileInput) => Promise<UserSummary | null>;
  } = $props();

  const draft = new ProfileDraft(() => bot);
  let form = $state<SettingsForm>();
  let error = $state<string | null>(null);
  let renameDialog = $state<UsernameChangeDialog>();

  const cooldownRemaining = $derived(getLoginChangeCooldownRemaining(bot.lastLoginChange));
  const canChangeLogin = $derived(canBypassLoginCooldown || cooldownRemaining === 0);

  /** Reports unsaved edits to the page navigation guard. */
  export function hasChanges(): boolean {
    return form?.hasChanges() ?? draft.changed;
  }

  async function save(): Promise<boolean> {
    error = null;
    const { input, error: invalid } = draft.validate();
    if (!input) {
      error = invalid;
      return false;
    }
    if (startsCooldown(input)) {
      if (!canChangeLogin) {
        error = m('settings.bots.username_cooldown_notice', {
          remaining: formatCooldownRemaining(cooldownRemaining)
        });
        return false;
      }
      if (!(await renameDialog?.confirm(input.login!))) return false;
    }

    try {
      if (!(await onsave(input))) return false;
      toast.success(m('settings.bots.profile_saved'));
      return true;
    } catch (saveError) {
      error = profileSaveErrorMessage(saveError, m('settings.bots.profile_save_failed'));
      return false;
    }
  }

  function discard(): void {
    draft.reset();
    error = null;
  }

  /** True when saving `input` starts the bot's username cooldown for this viewer. */
  function startsCooldown(input: UpdateUserProfileInput): boolean {
    return (
      input.login !== undefined &&
      !canBypassLoginCooldown &&
      startsLoginCooldown(draft.login.original, input.login)
    );
  }
</script>

<Panel
  topEdge="text"
  title={m('settings.bots.profile_title')}
  subtitle={m('settings.bots.profile_description')}
  icon="iconify icon-[uil--user]"
>
  <SettingsForm bind:this={form} changed={draft.changed} onSave={save} onDiscard={discard}>
    {#snippet children(saving: boolean)}
      <TextInput
        id="bot-profile-display-name"
        label={m('settings.bots.display_name')}
        bind:value={draft.displayName.value}
        disabled={saving}
        testid="bot-profile-display-name"
        oninput={() => (error = null)}
      />
      <TextInput
        id="bot-profile-login"
        label={m('settings.bots.username')}
        bind:value={draft.login.value}
        disabled={saving || !canChangeLogin}
        testid="bot-profile-login"
        oninput={() => (error = null)}
      />
      {#if !canChangeLogin}
        <p class="text-sm text-muted" data-testid="bot-profile-login-cooldown">
          {m('settings.bots.username_cooldown_notice', {
            remaining: formatCooldownRemaining(cooldownRemaining)
          })}
        </p>
      {/if}
      <UserBioEditor
        bind:value={draft.bio.value}
        editorKind={userPreferences.composerEditor}
        maxlength={MAX_BIO_LENGTH}
        placeholder={m('settings.bots.bio_placeholder')}
        description={m('settings.bots.bio_description', { max: MAX_BIO_LENGTH })}
        disabled={saving}
        oninput={() => (error = null)}
      />
      {#if error}
        <FormError {error} />
      {/if}
    {/snippet}
  </SettingsForm>
</Panel>

<UsernameChangeDialog
  bind:this={renameDialog}
  title={m('settings.bots.username_confirm_title')}
  prompt={(login) => m('settings.bots.username_confirm_prompt', { login })}
  cooldownNotice={m('settings.bots.username_confirm_cooldown')}
/>
