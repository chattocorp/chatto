<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';
  import { Button, Checkbox, Select, TextArea, TextInput } from '$lib/ui/form';
  import FormDialog from './FormDialog.svelte';

  const componentDescription = `
    Use FormDialog for modal forms with a single submit action and cancel/close behavior. It owns
    the footer action pattern, loading state, disabled state, and top-level form error treatment.
    Below 768 px, touch-capable windows use a bottom sheet with full-width submit and Cancel actions.
    Mouse windows retain the centred dialog.
    The optional oncloserequest callback runs at dismissal start. Use it to cancel pending
    work; onclose runs after the closing animation, or immediately for the Cancel action.
  `.trim();

  const { Story } = defineMeta({
    title: 'UI/FormDialog',
    component: FormDialog,
    tags: ['autodocs'],
    parameters: {
      docs: {
        description: { component: componentDescription }
      }
    }
  });
</script>

<script lang="ts">
  let readyVisible = $state(false);
  let basicVisible = $state(false);
  let basicName = $state('');
  let basicDesc = $state('');

  let loadingVisible = $state(false);
  let loadingName = $state('');
  let loading = $state(false);

  let dangerVisible = $state(false);
  let dangerConfirm = $state('');
  const expectedConfirmation = 'delete my account';

  let inviteVisible = $state(false);
  let inviteEmail = $state('');
  let inviteRole = $state('member');
  let inviteWelcome = $state('');
  let inviteSendEmail = $state(true);

  let validationErrorVisible = $state(false);
  let validationEmail = $state('not-an-email');

  let narrowVisible = $state(false);
  let narrowName = $state('');

  let statusVisible = $state(false);
  let statusText = $state('In focus mode');

  function fakeSubmit() {
    loading = true;
    setTimeout(() => {
      loading = false;
      loadingVisible = false;
      loadingName = '';
    }, 1200);
  }
</script>

<Story
  name="Basic"
  asChild
  parameters={{
    docs: {
      description: {
        story:
          'Basic form dialog with description copy, required field state, and generated footer actions.'
      }
    }
  }}
>
  <Button onclick={() => (basicVisible = true)}>Create Room...</Button>

  <FormDialog
    bind:visible={basicVisible}
    title="Create a New Room"
    submitLabel="Create Room"
    disabled={!basicName.trim()}
    onsubmit={() => (basicVisible = false)}
    onclose={() => (basicVisible = false)}
  >
    {#snippet description()}
      Rooms are conversations within your space.
    {/snippet}

    <TextInput id="story-room-name" label="Room Name" bind:value={basicName} />
    <TextArea id="story-room-desc" label="Description (optional)" bind:value={basicDesc} rows={3} />
  </FormDialog>
</Story>

<Story
  name="Secondary action"
  asChild
  parameters={{
    docs: {
      description: {
        story:
          'Use `secondaryActions` for an alternative that does not submit the form, such as clearing the record being edited. It sits between Cancel and the submit action.'
      }
    }
  }}
>
  <Button onclick={() => (statusVisible = true)}>Set a status...</Button>

  <FormDialog
    bind:visible={statusVisible}
    title="Set a status"
    submitLabel="Save status"
    disabled={!statusText.trim()}
    onsubmit={() => (statusVisible = false)}
    onclose={() => (statusVisible = false)}
  >
    <TextInput id="story-status" label="Status" bind:value={statusText} />

    {#snippet secondaryActions()}
      <Button type="button" variant="secondary" onclick={() => (statusText = '')}>
        <span aria-hidden="true" class="iconify icon-[uil--times]"></span>
        Clear status
      </Button>
    {/snippet}
  </FormDialog>
</Story>

<Story
  name="Validation error"
  asChild
  parameters={{
    docs: {
      description: {
        story: 'Submission errors stay with the form fields and above the fixed action footer.'
      }
    }
  }}
>
  <Button onclick={() => (validationErrorVisible = true)}>Open invalid form</Button>

  <FormDialog
    bind:visible={validationErrorVisible}
    title="Invite Member"
    submitLabel="Send Invite"
    error="Enter a complete email address."
    onsubmit={() => undefined}
    onclose={() => (validationErrorVisible = false)}
  >
    <TextInput
      id="story-validation-email"
      label="Email address"
      type="email"
      bind:value={validationEmail}
    />
  </FormDialog>
</Story>

<Story
  name="Narrow layout"
  asChild
  parameters={{
    docs: {
      description: {
        story:
          'Resize the canvas to 375 pixels. The form becomes a full-width sheet with submit first and Cancel last. Long labels wrap.'
      }
    }
  }}
>
  <Button onclick={() => (narrowVisible = true)}>Open narrow form</Button>

  <FormDialog
    bind:visible={narrowVisible}
    title="Create a New Conversation Room"
    submitLabel="Create Conversation Room"
    disabled={!narrowName.trim()}
    onsubmit={() => (narrowVisible = false)}
    onclose={() => (narrowVisible = false)}
  >
    {#snippet description()}
      Give the room a clear name that members can recognize on a narrow screen.
    {/snippet}

    <TextInput id="story-narrow-name" label="Room name" bind:value={narrowName} />
  </FormDialog>
</Story>

<Story
  name="Loading state"
  asChild
  parameters={{
    docs: {
      description: {
        story: 'Loading state locks the footer action while async submission is in progress.'
      }
    }
  }}
>
  <Button onclick={() => (loadingVisible = true)}>Open loading form</Button>

  <FormDialog
    bind:visible={loadingVisible}
    title="Invite Member"
    submitLabel="Send Invite"
    submitLoadingText="Sending…"
    {loading}
    disabled={!loadingName.trim()}
    onsubmit={fakeSubmit}
    onclose={() => (loadingVisible = false)}
  >
    <TextInput
      id="story-invite-email"
      label="Email address"
      placeholder="hendrik@example.com"
      bind:value={loadingName}
    />
  </FormDialog>
</Story>

<Story
  name="Danger submit (typed confirmation)"
  asChild
  parameters={{
    docs: {
      description: {
        story:
          'Danger submit uses the dialog footer button tone while the field handles typed confirmation.'
      }
    }
  }}
>
  <Button variant="danger" onclick={() => (dangerVisible = true)}>Delete account...</Button>

  <FormDialog
    bind:visible={dangerVisible}
    title="Delete Account"
    submitLabel="Delete Account"
    submitTone="danger"
    disabled={dangerConfirm.trim() !== expectedConfirmation}
    error={dangerConfirm && dangerConfirm.trim() !== expectedConfirmation
      ? 'Confirmation text does not match.'
      : undefined}
    onsubmit={() => (dangerVisible = false)}
    onclose={() => (dangerVisible = false)}
  >
    {#snippet description()}
      This permanently deletes all your data. This cannot be undone.
    {/snippet}

    <TextInput
      id="story-delete-confirm"
      label={`Type "${expectedConfirmation}" to confirm`}
      bind:value={dangerConfirm}
    />
  </FormDialog>
</Story>

<Story
  name="Rich form (icons + select + checkbox)"
  asChild
  parameters={{
    docs: {
      description: {
        story: 'A denser form combines shared field primitives without adding custom dialog layout.'
      }
    }
  }}
>
  <Button onclick={() => (inviteVisible = true)}>Invite member...</Button>

  <FormDialog
    bind:visible={inviteVisible}
    title="Invite Member"
    submitLabel="Send Invite"
    disabled={!inviteEmail.trim()}
    onsubmit={() => (inviteVisible = false)}
    onclose={() => (inviteVisible = false)}
  >
    {#snippet description()}
      We'll send a one-time link they can use to join this space.
    {/snippet}

    <TextInput
      id="story-invite-email-rich"
      label="Email address"
      bind:value={inviteEmail}
      type="email"
      leadingIcon="icon-[uil--envelope]"
      placeholder="hendrik@example.com"
      required
    />
    <Select
      id="story-invite-role"
      label="Role"
      bind:value={inviteRole}
      options={[
        { value: 'member', label: 'Member — can post in joined rooms' },
        { value: 'moderator', label: 'Moderator — can manage rooms and members' },
        { value: 'admin', label: 'Admin — full control of this space' }
      ]}
    />
    <TextArea
      id="story-invite-welcome"
      label="Welcome note (optional)"
      bind:value={inviteWelcome}
      rows={2}
      maxlength={140}
      placeholder="Welcome to the team!"
    />
    <Checkbox
      id="story-invite-send-email"
      label="Send a welcome email to this address"
      bind:checked={inviteSendEmail}
    />
  </FormDialog>
</Story>

<Story name="Completed action without Cancel" asChild>
  <Button onclick={() => (readyVisible = true)}>Show completed action</Button>
  <FormDialog
    bind:visible={readyVisible}
    hideCancel
    title="#garden is ready"
    submitLabel="Open room"
    onsubmit={() => (readyVisible = false)}
    onclose={() => (readyVisible = false)}
  >
    <p role="status">You joined it. You can change its settings and invite people.</p>
  </FormDialog>
</Story>
