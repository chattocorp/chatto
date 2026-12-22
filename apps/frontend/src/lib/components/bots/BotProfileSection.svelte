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
  import { DraftField } from '$lib/components/settings/DraftField.svelte';
  import SettingsForm from '$lib/components/settings/SettingsForm.svelte';
  import UserBioEditor from '$lib/components/users/UserBioEditor.svelte';
  import { profileSaveErrorMessage } from '$lib/components/users/profileSaveError';
  import { m } from '$lib/i18n/messages';
  import { userPreferences } from '$lib/state/userPreferences.svelte';
  import { Panel, ConfirmDialog } from '$lib/ui';
  import { FormError, TextInput } from '$lib/ui/form';
  import { toast } from '$lib/ui/toast';
  import {
    formatCooldownRemaining,
    getLoginChangeCooldownRemaining,
    MAX_BIO_LENGTH,
    startsLoginCooldown,
    validateAndNormalizeBio,
    validateAndNormalizeDisplayName,
    validateAndNormalizeLogin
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

  // A pristine field follows a concurrent change, so a save never sends back
  // its stale value.
  const displayName = new DraftField(() => bot.displayName);
  const login = new DraftField(() => bot.login);
  const bio = new DraftField(() => bot.bio ?? '');
  let form = $state<SettingsForm>();
  let error = $state<string | null>(null);
  /** The username change that waits for confirmation. `answer` continues the save. */
  let pendingRename = $state<{ login: string; answer: (confirmed: boolean) => void } | null>(null);

  const changed = $derived(displayName.changed || login.changed || bio.changed);
  const cooldownRemaining = $derived(getLoginChangeCooldownRemaining(bot.lastLoginChange));
  const canChangeLogin = $derived(canBypassLoginCooldown || cooldownRemaining === 0);

  /** Reports unsaved edits to the page navigation guard. */
  export function hasChanges(): boolean {
    return form?.hasChanges() ?? changed;
  }

  async function save(): Promise<boolean> {
    error = null;
    const input: UpdateUserProfileInput = {};

    if (displayName.changed) {
      const result = validateAndNormalizeDisplayName(displayName.value);
      if (!result.valid || result.normalized === undefined) {
        error = result.error ?? m('settings.profile.display_name.invalid');
        return false;
      }
      input.displayName = result.normalized;
    }
    if (login.changed) {
      const result = validateAndNormalizeLogin(login.value);
      if (!result.valid || result.normalized === undefined) {
        error = result.error ?? m('settings.profile.username.invalid');
        return false;
      }
      if (!canChangeLogin && startsLoginCooldown(login.original, result.normalized)) {
        error = m('settings.bots.username_cooldown_notice', {
          remaining: formatCooldownRemaining(cooldownRemaining)
        });
        return false;
      }
      input.login = result.normalized;
    }
    if (bio.changed) {
      const result = validateAndNormalizeBio(bio.value);
      if (!result.valid || result.normalized === undefined) {
        error = result.error ?? m('settings.bots.profile_save_failed');
        return false;
      }
      input.bio = result.normalized;
    }

    if (startsCooldown(input) && !(await confirmRename(input.login!))) return false;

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
    displayName.reset();
    login.reset();
    bio.reset();
    error = null;
  }

  /** True when saving `input` starts the bot's username cooldown for this viewer. */
  function startsCooldown(input: UpdateUserProfileInput): boolean {
    return (
      input.login !== undefined &&
      !canBypassLoginCooldown &&
      startsLoginCooldown(login.original, input.login)
    );
  }

  function confirmRename(newLogin: string): Promise<boolean> {
    return new Promise((resolve) => {
      pendingRename = {
        login: newLogin,
        answer: (confirmed) => {
          pendingRename = null;
          resolve(confirmed);
        }
      };
    });
  }
</script>

<Panel
  title={m('settings.bots.profile_title')}
  subtitle={m('settings.bots.profile_description')}
  icon="iconify icon-[uil--user]"
>
  <SettingsForm bind:this={form} {changed} onSave={save} onDiscard={discard}>
    {#snippet children(saving: boolean)}
      <TextInput
        id="bot-profile-display-name"
        label={m('settings.bots.display_name')}
        bind:value={displayName.value}
        disabled={saving}
        testid="bot-profile-display-name"
        oninput={() => (error = null)}
      />
      <TextInput
        id="bot-profile-login"
        label={m('settings.bots.username')}
        bind:value={login.value}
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
        bind:value={bio.value}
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

<ConfirmDialog
  visible={pendingRename !== null}
  title={m('settings.bots.username_confirm_title')}
  tone="info"
  actionLabel={m('settings.profile.username.confirm_button')}
  actionIcon="iconify icon-[uil--check]"
  onconfirm={() => pendingRename?.answer(true)}
  onclose={() => pendingRename?.answer(false)}
>
  <p>{m('settings.bots.username_confirm_prompt', { login: pendingRename?.login ?? '' })}</p>
  <p class="mt-3">{m('settings.bots.username_confirm_cooldown')}</p>
</ConfirmDialog>
