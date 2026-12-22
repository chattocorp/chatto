<script lang="ts">
  import { NewPassword } from '$lib/auth/newPassword.svelte';
  import NewPasswordFields from '$lib/components/auth/NewPasswordFields.svelte';
  import { errorMessage } from '$lib/utils/errorMessage';
  import { Panel } from '$lib/ui';
  import { m } from '$lib/i18n/messages';
  import { getLocale } from '$lib/i18n/runtime';
  import { useServerScope } from '$lib/state/server/scope.svelte';
  import { DraftField } from '$lib/components/settings/DraftField.svelte';
  import SettingsForm from '$lib/components/settings/SettingsForm.svelte';
  import { Button, FormError, TextInput } from '$lib/ui/form';
  import { toast } from '$lib/ui/toast';
  import { formatDateTime, timeFormatSettingsFor } from '$lib/utils/formatTime';
  import type { AdminMember } from '$lib/api/adminUsers';
  import type { UpdateUserProfileInput, UserSummary } from '@chatto/client/api/users';
  import UserBioEditor from '$lib/components/users/UserBioEditor.svelte';
  import { profileSaveErrorMessage } from '$lib/components/users/profileSaveError';
  import { userPreferences } from '$lib/state/userPreferences.svelte';
  import {
    formatCooldownRemaining,
    getLoginChangeCooldownRemaining,
    MAX_BIO_LENGTH,
    validateAndNormalizeBio,
    validateAndNormalizeDisplayName,
    validateAndNormalizeLogin
  } from '$lib/validation';

  type Props = {
    member: AdminMember;
    isSelf: boolean;
    updateIdentity: (input: UpdateUserProfileInput) => Promise<UserSummary | null>;
    clearUsernameCooldown: () => Promise<boolean>;
    changePassword: (password: string) => Promise<AdminMember | null>;
  };

  let { member, isSelf, updateIdentity, clearUsernameCooldown, changePassword }: Props = $props();

  const serverScope = useServerScope();
  const userSettings = $derived(
    timeFormatSettingsFor(serverScope.store.currentUser.user?.settings)
  );
  const activeLocale = $derived(getLocale());
  // The parent keys this component by member. A pristine field follows a
  // concurrent change, so a save never sends back its stale value.
  const login = new DraftField(() => member.login);
  const displayName = new DraftField(() => member.displayName);
  const bio = new DraftField(() => member.bio ?? '');
  let identityForm = $state<SettingsForm>();
  let identityError = $state<string | null>(null);
  let clearingCooldown = $state(false);
  const newPassword = new NewPassword();
  let passwordError = $state<string | null>(null);
  let settingPassword = $state(false);

  const identityModified = $derived(login.changed || displayName.changed || bio.changed);
  const lastLoginChange = $derived(
    member?.lastLoginChange ? new Date(member.lastLoginChange) : null
  );
  const cooldownRemaining = $derived(getLoginChangeCooldownRemaining(lastLoginChange));
  const cooldownActive = $derived(cooldownRemaining > 0);
  const canSetMemberPassword = $derived(!!member && newPassword.ready && !settingPassword);

  /** Reports unsaved identity edits to the page navigation guard. */
  export function hasChanges(): boolean {
    return identityForm?.hasChanges() ?? identityModified;
  }

  async function saveIdentity(): Promise<boolean> {
    identityError = null;
    const input: UpdateUserProfileInput = {};

    if (displayName.changed) {
      const result = validateAndNormalizeDisplayName(displayName.value);
      if (!result.valid || result.normalized === undefined) {
        identityError = result.error ?? 'Invalid display name';
        return false;
      }
      input.displayName = result.normalized;
    }

    if (login.changed) {
      const result = validateAndNormalizeLogin(login.value);
      if (!result.valid || result.normalized === undefined) {
        identityError = result.error ?? 'Invalid username';
        return false;
      }
      input.login = result.normalized;
    }

    if (bio.changed) {
      const result = validateAndNormalizeBio(bio.value);
      if (!result.valid || result.normalized === undefined) {
        identityError = result.error ?? m('settings.profile.save_failed');
        return false;
      }
      input.bio = result.normalized;
    }

    try {
      if (!(await updateIdentity(input))) return false;
      toast.success(m('admin.members.identity_updated'));
      return true;
    } catch (error) {
      identityError = profileSaveErrorMessage(error, m('admin.members.update_failed'));
      return false;
    }
  }

  function discardIdentity(): void {
    login.reset();
    displayName.reset();
    bio.reset();
    identityError = null;
  }

  async function clearCooldown(): Promise<void> {
    if (!member || clearingCooldown) return;

    clearingCooldown = true;
    identityError = null;
    try {
      if (await clearUsernameCooldown()) {
        toast.success(m('admin.members.cooldown_cleared'));
      }
    } catch (error) {
      identityError = errorMessage(error, m('admin.members.cooldown_clear_failed'));
    } finally {
      clearingCooldown = false;
    }
  }

  async function setMemberPassword(event: SubmitEvent): Promise<void> {
    event.preventDefault();
    if (!member || !canSetMemberPassword) {
      passwordError = newPassword.error || m('common.validation.fix_errors');
      return;
    }

    settingPassword = true;
    passwordError = null;
    try {
      if (await changePassword(newPassword.value)) {
        newPassword.clear();
        toast.success(m('admin.members.password_set'));
      }
    } catch (error) {
      passwordError = errorMessage(error, m('admin.members.set_password_failed'));
    } finally {
      settingPassword = false;
    }
  }
</script>

{#if member}
  <Panel title={m('admin.members.identity')} icon="iconify icon-[uil--edit]">
    <SettingsForm
      bind:this={identityForm}
      changed={identityModified}
      onSave={saveIdentity}
      onDiscard={discardIdentity}
    >
      {#snippet children(saving: boolean)}
        <TextInput
          id="member-login"
          testid="admin-identity-login"
          label={m('common.username')}
          bind:value={login.value}
          disabled={saving}
          description={m('admin.members.admin_rename_description')}
        />
        <TextInput
          id="member-display-name"
          testid="admin-identity-display-name"
          label={m('settings.profile.display_name.label')}
          bind:value={displayName.value}
          disabled={saving}
        />
        <UserBioEditor
          bind:value={bio.value}
          editorKind={userPreferences.composerEditor}
          maxlength={MAX_BIO_LENGTH}
          placeholder={m('admin.members.bio_placeholder')}
          description={m('admin.members.bio_description', { max: MAX_BIO_LENGTH })}
          disabled={saving}
        />
        <div class="flex items-center gap-3 surface-box p-3">
          <div class="flex-1 text-sm text-muted">
            {#if cooldownActive}
              {m('admin.members.cooldown_active', {
                remaining: formatCooldownRemaining(cooldownRemaining)
              })}
            {:else if lastLoginChange}
              {m('admin.members.last_self_rename', {
                time: formatDateTime(lastLoginChange, userSettings, activeLocale)
              })}
            {:else}
              {m('admin.members.never_renamed')}
            {/if}
          </div>
          <Button
            type="button"
            variant="ghost"
            onclick={clearCooldown}
            disabled={!cooldownActive}
            loading={clearingCooldown}
            loadingText={m('admin.members.clearing')}
          >
            {m('admin.members.reset_cooldown')}
          </Button>
        </div>
        {#if identityError}
          <FormError error={identityError} />
        {/if}
      {/snippet}
    </SettingsForm>

    {#if !isSelf}
      <form
        class="mt-6 flex max-w-2xl flex-col gap-4 border-t border-border pt-6"
        onsubmit={setMemberPassword}
      >
        <div>
          <h4 class="text-sm font-semibold">{m('admin.members.set_password')}</h4>
          <p class="mt-1 text-sm text-muted">
            {m('admin.members.set_password_description')}
          </p>
        </div>
        <NewPasswordFields id="admin-member-password" {newPassword} disabled={settingPassword} />
        {#if passwordError}
          <FormError error={passwordError} />
        {/if}
        <div class="flex justify-end">
          <Button
            type="submit"
            loading={settingPassword}
            loadingText={m('admin.members.setting_password')}
            disabled={!canSetMemberPassword}
          >
            <span class="iconify icon-[mdi--key-change]" aria-hidden="true"></span>
            {m('admin.members.set_password')}
          </Button>
        </div>
      </form>
    {/if}
  </Panel>
{/if}
