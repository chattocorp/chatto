<!--
@component

The new password field and its confirmation, with their errors. The caller owns
the form, the `NewPassword` state and the submit button.
-->
<script lang="ts">
  import type { NewPassword } from '$lib/auth/newPassword.svelte';
  import { m } from '$lib/i18n/messages';
  import { TextInput } from '$lib/ui/form';

  let {
    id,
    newPassword,
    label = m('common.new_password'),
    disabled = false,
    required = false
  }: {
    /** The id of the password field. The confirmation field adds `-confirm`. */
    id: string;
    newPassword: NewPassword;
    label?: string;
    disabled?: boolean;
    required?: boolean;
  } = $props();
</script>

<TextInput
  {id}
  {label}
  type="password"
  bind:value={newPassword.value}
  placeholder={m('common.password_bytes_placeholder')}
  {disabled}
  {required}
  autocomplete="new-password"
  error={newPassword.valueError}
/>
<TextInput
  id="{id}-confirm"
  label={m('common.confirm_password')}
  type="password"
  bind:value={newPassword.confirmation}
  placeholder={m('common.password_confirm_placeholder')}
  {disabled}
  {required}
  autocomplete="new-password"
  error={newPassword.confirmationError}
/>
