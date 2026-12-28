<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';
  import { NewPassword } from '$lib/auth/newPassword.svelte';
  import NewPasswordFields from './NewPasswordFields.svelte';

  const { Story } = defineMeta({
    title: 'Features/Accounts/NewPasswordFields',
    component: NewPasswordFields
  });

  const empty = new NewPassword();
  const invalid = new NewPassword();
  invalid.value = 'short';
  invalid.confirmation = 'other';
</script>

<Story name="Empty" asChild>
  <div class="flex max-w-sm flex-col gap-4 p-4">
    <NewPasswordFields id="empty" newPassword={empty} />
  </div>
</Story>
<Story name="Errors" asChild>
  <div class="flex max-w-sm flex-col gap-4 p-4">
    <NewPasswordFields id="invalid" newPassword={invalid} />
  </div>
</Story>
