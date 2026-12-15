<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';
  import TextInput from './TextInput.svelte';

  const componentDescription = `
    Use TextInput for short text, search, email, password, and numeric string entry. Labels stay
    visible, helper text explains constraints, and validation errors are rendered by the field so
    forms keep one consistent error treatment.
  `.trim();

  const { Story } = defineMeta({
    title: 'Form/TextInput',
    component: TextInput,
    tags: ['autodocs'],
    parameters: {
      docs: {
        description: { component: componentDescription }
      }
    }
  });
</script>

<script lang="ts">
  let value = $state('');
  let email = $state('');
  let pw = $state('');
  let withError = $state('not-an-email');
  let withDescription = $state('');
  let search = $state('');
  let port = $state('8080');
  let status = $state('In focus mode');
  let expiresAt = $state('2026-10-01T17:30');
  let topicTitle = $state('');
</script>

<Story
  name="Default"
  asChild
  parameters={{
    docs: {
      description: {
        story:
          'The default field includes a persistent label and the shared rounded, subtly recessed input frame.'
      }
    }
  }}
>
  <div class="max-w-md">
    <TextInput id="default" label="Display name" bind:value placeholder="Jane Doe" />
  </div>
</Story>

<Story
  name="Required"
  asChild
  parameters={{
    docs: {
      description: {
        story:
          'Required fields use the same layout and rely on form-level validation for blocking submission.'
      }
    }
  }}
>
  <div class="max-w-md">
    <TextInput id="req" label="Login" bind:value required placeholder="jane" />
  </div>
</Story>

<Story
  name="With description"
  asChild
  parameters={{
    docs: {
      description: {
        story:
          'Use descriptions for stable constraints or consequences, not transient validation messages.'
      }
    }
  }}
>
  <div class="max-w-md">
    <TextInput
      id="desc"
      label="Login"
      bind:value={withDescription}
      description="Lowercase letters, numbers, and dashes only."
    />
  </div>
</Story>

<Story
  name="With error"
  asChild
  parameters={{
    docs: {
      description: {
        story: 'Validation errors appear below the field with the shared error color and spacing.'
      }
    }
  }}
>
  <div class="max-w-md">
    <TextInput
      id="err"
      label="Email"
      bind:value={withError}
      type="email"
      error="Please enter a valid email address."
    />
  </div>
</Story>

<Story
  name="Field actions"
  asChild
  parameters={{
    docs: {
      description: {
        story:
          'Use the leading and trailing snippets for one field-action button each, such as an emoji trigger and a clear button.'
      }
    }
  }}
>
  <div class="max-w-md">
    <TextInput id="status" label="Status" labelHidden bind:value={status} maxlength={100}>
      {#snippet leading()}
        <button type="button" class="field-action" aria-label="Choose emoji" title="Choose emoji">
          <span aria-hidden="true">🌿</span>
        </button>
      {/snippet}
      {#snippet trailing()}
        {#if status}
          <button
            type="button"
            class="field-action"
            aria-label="Clear"
            title="Clear"
            onclick={() => (status = '')}
          >
            <span class="iconify icon-[uil--times]" aria-hidden="true"></span>
          </button>
        {/if}
      {/snippet}
    </TextInput>
  </div>
</Story>

<Story name="Date and time" asChild>
  <div class="max-w-md">
    <TextInput
      id="expires-at"
      type="datetime-local"
      label="Clear status at"
      bind:value={expiresAt}
    />
  </div>
</Story>

<Story name="Disabled" asChild>
  <div class="max-w-md">
    <TextInput id="disabled" label="Login" value="jane" disabled />
  </div>
</Story>

<Story
  name="Leading icon"
  asChild
  parameters={{
    docs: {
      description: {
        story: 'Leading icons are for recognizable input types such as search, email, and password.'
      }
    }
  }}
>
  <div class="flex max-w-md flex-col gap-4">
    <TextInput
      id="search"
      label="Search"
      bind:value={search}
      placeholder="Search rooms…"
      leadingIcon="icon-[uil--search]"
    />
    <TextInput
      id="email-icon"
      label="Email"
      bind:value={email}
      type="email"
      placeholder="you@example.com"
      leadingIcon="icon-[uil--envelope]"
    />
    <TextInput
      id="pw-icon"
      label="Password"
      bind:value={pw}
      type="password"
      leadingIcon="icon-[uil--lock]"
    />
  </div>
</Story>

<Story
  name="Trailing unit"
  asChild
  parameters={{
    docs: {
      description: {
        story: 'Trailing text is for units or protocol hints that belong visually inside the field.'
      }
    }
  }}
>
  <div class="max-w-md">
    <TextInput id="port" label="Port" bind:value={port} trailingText="tcp" />
  </div>
</Story>

<Story
  name="On a panel surface"
  asChild
  parameters={{
    docs: {
      description: {
        story:
          'Inputs remain distinct from panel backgrounds, including dialogs and raised surfaces.'
      }
    }
  }}
>
  <div class="rounded-lg border border-border bg-surface p-6">
    <p class="mb-4 text-sm text-muted">
      How the input looks inside a dialog or panel (<code>bg-surface</code>). Inputs sit on
      <code>--color-input</code>, distinct from any container surface.
    </p>
    <div class="flex flex-col gap-4">
      <TextInput id="panel-name" label="Room name" bind:value placeholder="general" required />
      <TextInput
        id="panel-search"
        label="Search members"
        bind:value={search}
        leadingIcon="icon-[uil--search]"
        placeholder="Search…"
      />
    </div>
  </div>
</Story>

<Story name="Email + password" asChild>
  <div class="flex max-w-md flex-col gap-4">
    <TextInput
      id="email"
      label="Email"
      type="email"
      bind:value={email}
      placeholder="you@example.com"
      autocomplete="email"
    />
    <TextInput
      id="pw"
      label="Password"
      type="password"
      bind:value={pw}
      autocomplete="current-password"
    />
  </div>
</Story>

<Story
  name="Composer surface"
  asChild
  parameters={{
    docs: {
      description: {
        story:
          'The `composer` surface matches the message composer, so a title field and a composer read as one form.'
      }
    }
  }}
>
  <div class="flex max-w-md flex-col gap-2">
    <TextInput
      id="topic-title"
      label="Title"
      labelHidden
      surface="composer"
      bind:value={topicTitle}
      placeholder="What is this topic about?"
    />
    <div class="chat-input-surface px-3 py-3 text-muted">Write the first post</div>
  </div>
</Story>
