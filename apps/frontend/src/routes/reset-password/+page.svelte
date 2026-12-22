<script lang="ts">
  import { postAuthRequest } from '$lib/auth/authRequest';
  import { NewPassword } from '$lib/auth/newPassword.svelte';
  import { errorMessage } from '$lib/utils/errorMessage';
  import { goto } from '$app/navigation';
  import { resolve } from '$app/paths';
  import AuthLayout from '$lib/components/AuthLayout.svelte';
  import NewPasswordFields from '$lib/components/auth/NewPasswordFields.svelte';
  import { m } from '$lib/i18n/messages';
  import { Hint, PageTitle } from '$lib/ui';
  import { Button, Form, FormError } from '$lib/ui/form';

  let { data } = $props();

  const token = $derived(data.token);

  const newPassword = new NewPassword();
  let error = $state('');
  let isLoading = $state(false);

  const canSubmit = $derived(token && newPassword.ready);

  async function handleSubmit() {
    if (!canSubmit) {
      error = newPassword.error || m('common.validation.fix_errors');
      return;
    }

    error = '';
    isLoading = true;

    try {
      await postAuthRequest(
        '/auth/reset-password',
        { token, password: newPassword.value },
        m('common.error.generic')
      );

      // Success - redirect to login with message
      const url = resolve('/login/password') + '?reset=success';
      // eslint-disable-next-line svelte/no-navigation-without-resolve -- url is resolved above
      goto(url);
    } catch (err) {
      error = errorMessage(err, m('common.error.network'));
    } finally {
      isLoading = false;
    }
  }
</script>

<PageTitle title={m('auth.reset_password.page_title')} />

<AuthLayout title={m('auth.reset_password.title')}>
  {#if !token}
    <Hint tone="danger">
      <p class="mb-2 font-medium">{m('auth.reset_password.invalid_title')}</p>
      <p class="text-sm">{m('auth.reset_password.invalid_text')}</p>
    </Hint>

    <p class="mt-6 text-center">
      <a href={resolve('/forgot-password')} class="link">
        {m('auth.reset_password.request_new_link')}
      </a>
    </p>
  {:else}
    <Form onsubmit={handleSubmit}>
      <NewPasswordFields id="password" {newPassword} disabled={isLoading} required />

      <FormError {error} />

      <Button
        type="submit"
        size="lg"
        disabled={!canSubmit}
        loading={isLoading}
        loadingText={m('auth.reset_password.resetting')}
      >
        {m('auth.reset_password.submit')}
      </Button>
    </Form>

    <p class="mt-6 text-center">
      {m('auth.forgot_password.remember_password')}
      <a href={resolve('/login/password')} class="link">{m('common.sign_in')}</a>
    </p>
  {/if}
</AuthLayout>
