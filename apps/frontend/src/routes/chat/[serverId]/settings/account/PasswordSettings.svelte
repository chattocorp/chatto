<script lang="ts">
  import { NewPassword } from '$lib/auth/newPassword.svelte';
  import NewPasswordFields from '$lib/components/auth/NewPasswordFields.svelte';
  import { errorMessage } from '$lib/utils/errorMessage';
  import { passwordChangeUnavailableMessage } from '$lib/actionAvailability';
  import {
    PasswordChangeAvailability,
    passwordChangeAvailabilityWithFallback
  } from '@chatto/client/api/actionAvailability';
  import { Code, ConnectError } from '@connectrpc/connect';
  import type { AccountAPI } from '@chatto/client/api/account';
  import type { CurrentUserState } from '@chatto/client/auth/currentUser';
  import { Hint, Panel } from '$lib/ui';
  import { m } from '$lib/i18n/messages';
  import { Button, FormError, TextInput } from '$lib/ui/form';
  import { toast } from '$lib/ui/toast';

  let {
    currentUser,
    directLoginEnabled,
    getAccountAPI,
    onPasswordChanged,
    onPasswordSet
  }: {
    currentUser: CurrentUserState;
    /** Server policy also controls password self-service. */
    directLoginEnabled: boolean;
    getAccountAPI: () => AccountAPI;
    /** Refresh the key list after revoking keys with a password change. */
    onPasswordChanged?: () => Promise<void>;
    /** Refresh identity actions after adding a new sign-in method. */
    onPasswordSet?: () => Promise<void>;
  } = $props();

  let currentPassword = $state('');
  const newPassword = new NewPassword();
  let passwordError = $state('');
  let passwordSubmitting = $state(false);

  const hasPassword = $derived(currentUser.user?.hasPassword ?? false);
  const passwordAvailability = $derived(
    passwordChangeAvailabilityWithFallback(
      currentUser.user?.actions?.changePassword,
      directLoginEnabled
    )
  );
  const currentPasswordError = $derived(
    hasPassword && newPassword.value && !currentPassword
      ? m('settings.account.password.current_required')
      : undefined
  );
  const canChangePassword = $derived(
    passwordAvailability === PasswordChangeAvailability.ALLOWED &&
      newPassword.ready &&
      (!hasPassword || currentPassword !== '') &&
      !currentPasswordError &&
      !passwordSubmitting
  );

  async function handleChangePassword(e: Event) {
    e.preventDefault();
    if (passwordAvailability !== PasswordChangeAvailability.ALLOWED) return;
    if (!canChangePassword) {
      passwordError =
        newPassword.valueError ||
        currentPasswordError ||
        newPassword.confirmationError ||
        m('common.validation.fix_errors');
      return;
    }

    const wasChangingPassword = hasPassword;
    passwordSubmitting = true;
    passwordError = '';
    try {
      await getAccountAPI().changePassword({
        password: newPassword.value,
        currentPassword: wasChangingPassword ? currentPassword : undefined
      });
      currentPassword = '';
      newPassword.clear();
      if (!wasChangingPassword) {
        await currentUser.load();
        await onPasswordSet?.();
      } else {
        await onPasswordChanged?.();
      }
      toast.success(
        wasChangingPassword
          ? m('settings.account.password.changed')
          : m('settings.account.password.saved')
      );
    } catch (err) {
      if (
        err instanceof ConnectError &&
        (err.code === Code.FailedPrecondition || err.code === Code.PermissionDenied)
      ) {
        await currentUser.load();
      }
      if (err instanceof ConnectError && err.code === Code.FailedPrecondition) {
        passwordError = wasChangingPassword
          ? m('settings.account.password.already_set')
          : m('settings.account.password.fresh_auth_required');
      } else {
        passwordError = errorMessage(err, m('settings.account.password.save_failed'));
      }
    } finally {
      passwordSubmitting = false;
    }
  }
</script>

<Panel title={m('settings.account.password.title')} icon="iconify icon-[uil--key-skeleton]">
  <form class="flex max-w-md flex-col gap-4" onsubmit={handleChangePassword}>
    {#if passwordAvailability !== PasswordChangeAvailability.ALLOWED}
      <Hint>{passwordChangeUnavailableMessage(passwordAvailability)}</Hint>
    {:else}
      <p class="text-sm text-muted">
        {hasPassword
          ? m('settings.account.password.change_description')
          : m('settings.account.password.add_description')}
        {#if hasPassword && onPasswordChanged}
          {m('settings.account.keys.sign_out')}
        {/if}
      </p>
    {/if}
    {#if hasPassword}
      <TextInput
        id="current-password"
        label={m('settings.account.password.current_label')}
        type="password"
        bind:value={currentPassword}
        disabled={passwordAvailability !== PasswordChangeAvailability.ALLOWED || passwordSubmitting}
        autocomplete="current-password"
        error={currentPasswordError}
      />
    {/if}
    <NewPasswordFields
      id="add-password"
      {newPassword}
      disabled={passwordAvailability !== PasswordChangeAvailability.ALLOWED || passwordSubmitting}
    />
    {#if passwordError}
      <FormError error={passwordError} />
    {/if}
    <div class="flex justify-end">
      <Button
        type="submit"
        loading={passwordSubmitting}
        loadingText={m('settings.account.password.saving')}
        disabled={!canChangePassword}
      >
        <span aria-hidden="true" class="iconify icon-[mdi--key-plus]"></span>
        {hasPassword
          ? m('settings.account.password.change_button')
          : m('settings.account.password.add_button')}
      </Button>
    </div>
  </form>
</Panel>
