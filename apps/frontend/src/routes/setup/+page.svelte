<script lang="ts">
  import { MAX_LOGIN_LENGTH } from '$lib/validation/login';
  import { NewPassword } from '$lib/auth/newPassword.svelte';
  import NewPasswordFields from '$lib/components/auth/NewPasswordFields.svelte';
  import { Code, ConnectError } from '@connectrpc/connect';
  import { goto } from '$app/navigation';
  import { resolve } from '$app/paths';
  import { completeServerSetup } from '$lib/api/setup';
  import { signInWithPassword } from '$lib/auth/passwordSignIn';
  import { markOwnerOnboardingPending } from '$lib/state/ownerOnboarding';
  import { getPublicServerInfo } from '@chatto/client/api/server';
  import { m } from '$lib/i18n/messages';
  import chattoIcon from '$lib/assets/chatto-icon.png';
  import { PageTitle, Hint, PaneHeader, CenteredPage, Panel, FormSection } from '$lib/ui';
  import { TextInput, TextArea, Button, Form } from '$lib/ui/form';

  let { data } = $props();
  let serverName = $state('');
  let description = $state('');
  let login = $state('');
  let displayName = $state('');
  const newPassword = new NewPassword();
  let fieldErrors = $state<Record<string, string>>({});
  let busy = $state(false);
  let error = $state('');
  let closed = $state(false);

  /**
   * Sign in with the new owner credentials through the normal password login.
   * Setup never mints a session itself. If sign-in fails, the installer can
   * still sign in on the login page.
   */
  async function signInAsOwner() {
    const password = newPassword.value;
    newPassword.clear();
    try {
      await signInWithPassword(login, password, m('auth.login.failed'));
      const { completeOriginAuthentication } = await import('$lib/auth/originAuthentication');
      if (await completeOriginAuthentication({ resumeReturnNavigation: false })) return;
      await goto(resolve('/chat'));
    } catch {
      await goto(resolve('/login'), { invalidateAll: true });
    }
  }

  async function submit(event: SubmitEvent) {
    event.preventDefault();
    if (busy || !newPassword.ready) return;

    error = '';
    fieldErrors = {};
    busy = true;
    try {
      await completeServerSetup(window.location.origin, {
        serverName,
        description,
        login,
        displayName,
        password: newPassword.value
      });
      markOwnerOnboardingPending();
      await signInAsOwner();
    } catch (cause) {
      // A failed response can follow a committed batch. Re-read discovery
      // before offering a retry, and retain ordinary sign-in as recovery.
      try {
        closed = !(await getPublicServerInfo(window.location.origin)).setupRequired;
      } catch {
        /* Keep the draft for a retry. */
      }
      if (closed) {
        newPassword.clear();
      }
      const field = cause instanceof ConnectError ? cause.metadata.get('Chatto-Error-Field') : null;
      if (
        !closed &&
        cause instanceof ConnectError &&
        field &&
        ['login', 'display_name', 'password'].includes(field)
      ) {
        if (field === 'password') newPassword.reject(cause.rawMessage);
        else fieldErrors[field] = cause.rawMessage;
      } else {
        error =
          cause instanceof ConnectError && cause.code === Code.InvalidArgument
            ? cause.rawMessage
            : m('auth.setup.failed');
      }
    } finally {
      busy = false;
    }
  }
</script>

<!-- @component Welcomes the installer before origin-server setup in the shared client shell. -->
<PageTitle title={m('auth.setup.title')} />
<CenteredPage>
  {#snippet header()}
    {#if !data.setupServer.directLoginEnabled}
      <PaneHeader title={m('auth.setup.title')} onBack={() => history.back()} />
    {:else if data.step !== 'welcome'}
      <PaneHeader title={m('auth.setup.title')} backHref={resolve('/setup')} />
    {/if}
  {/snippet}
  {#if data.step === 'welcome' && data.setupServer.directLoginEnabled}
    <div class="mx-auto flex w-full max-w-3xl flex-col items-center text-center">
      <img
        src={chattoIcon}
        alt=""
        width="112"
        height="112"
        class="mb-8 size-24 outline-none sm:mb-10 sm:size-28"
      />
      <h1 class="title-hero">
        {m('add_server.directory.welcome_title')}
      </h1>
      <p
        class="mt-6 max-w-2xl text-2xl leading-relaxed font-semibold text-pretty whitespace-pre-line text-muted sm:text-3xl"
      >
        {m('auth.setup.intro')}
      </p>
      <div class="mt-10">
        <Button size="lg" href={`${resolve('/setup')}?step=details`}>
          {m('auth.setup.title')}
        </Button>
      </div>
    </div>
  {:else}
    <Panel topEdge="text" title={m('auth.setup.title')}>
      {#if closed}
        <div class="flex flex-col items-start gap-4">
          <Hint>{m('auth.setup.closed')}</Hint>
          <Button href={resolve('/login')}>{m('auth.login.title')}</Button>
        </div>
      {:else if !data.setupServer.directLoginEnabled}
        <Hint tone="warning">{m('auth.setup.login_disabled')}</Hint>
      {:else}
        <Form onsubmit={submit} {error}>
          <div class="grid gap-8 md:grid-cols-2">
            <FormSection title={m('auth.setup.server_details')}>
              <div class="flex flex-col gap-4">
                <TextInput
                  id="setup-server-name"
                  label={m('auth.setup.server_name')}
                  description={m('auth.setup.server_name_help')}
                  bind:value={serverName}
                  required
                  maxlength={80}
                  disabled={busy}
                />
                <TextArea
                  id="setup-description"
                  label={m('auth.setup.description')}
                  description={m('auth.setup.description_help')}
                  bind:value={description}
                  maxlength={500}
                  rows={4}
                  disabled={busy}
                />
                <p class="text-sm text-muted">{m('auth.setup.change_later')}</p>
              </div>
            </FormSection>
            <FormSection title={m('auth.setup.owner')}>
              <div class="flex flex-col gap-4">
                <TextInput
                  id="setup-login"
                  error={fieldErrors.login}
                  oninput={() => {
                    delete fieldErrors.login;
                  }}
                  label={m('common.username')}
                  bind:value={login}
                  autocomplete="username"
                  maxlength={MAX_LOGIN_LENGTH}
                  required
                  disabled={busy}
                />
                <TextInput
                  id="setup-display-name"
                  error={fieldErrors.display_name}
                  oninput={() => {
                    delete fieldErrors.display_name;
                  }}
                  label={m('auth.setup.display_name')}
                  bind:value={displayName}
                  maxlength={32}
                  required
                  disabled={busy}
                />
                <NewPasswordFields
                  id="setup-password"
                  label={m('common.password')}
                  {newPassword}
                  disabled={busy}
                  required
                />
              </div>
            </FormSection>
          </div>
          {#snippet footer()}
            <div class="flex w-full justify-end">
              <Button type="submit" loading={busy} disabled={busy}>
                <span class="iconify icon-[uil--rocket]" aria-hidden="true"></span>
                {m('auth.setup.finish')}
              </Button>
            </div>
          {/snippet}
        </Form>
      {/if}
    </Panel>
  {/if}
</CenteredPage>
