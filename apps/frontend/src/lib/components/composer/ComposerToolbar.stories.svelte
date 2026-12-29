<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';
  import ComposerToolbar from './ComposerToolbar.svelte';

  const { Story } = defineMeta({
    title: 'Features/Composer/ComposerToolbar',
    tags: ['autodocs'],
    component: ComposerToolbar,
    parameters: {
      docs: {
        description: {
          component:
            'Actions use 44 px targets on touch-capable devices at every viewport width. Mouse-only devices keep compact controls. Container width determines wrapping and labels.'
        }
      }
    }
  });
</script>

<script lang="ts">
  let createThread = $state(false);
</script>

<Story name="Narrow actions" asChild>
  <div class="@container/composer chat-input-surface w-80 p-2">
    <ComposerToolbar
      serverId="storybook"
      editorApi={null}
      inputDisabled={false}
      canAttach
      isEditing={false}
      canSubmit
      showCreateThread
      {createThread}
      onToggleCreateThread={() => (createThread = !createThread)}
      onsubmit={() => {}}
    />
  </div>
</Story>

<Story name="Very narrow thread reply" asChild>
  <div class="@container/composer chat-input-surface w-[180px] p-2">
    <ComposerToolbar
      serverId="storybook"
      editorApi={null}
      inputDisabled={false}
      canAttach
      isEditing={false}
      canSubmit={false}
      showAlsoSendToChannel
      alsoSendToChannel
      onsubmit={() => {}}
    />
  </div>
</Story>

<Story name="With labels" asChild>
  <div class="@container/composer flex chat-input-surface w-[640px] justify-end p-2">
    <ComposerToolbar
      serverId="storybook"
      editorApi={null}
      inputDisabled={false}
      canAttach
      isEditing={false}
      canSubmit
      showCreateThread
      {createThread}
      onToggleCreateThread={() => (createThread = !createThread)}
      onsubmit={() => {}}
    />
  </div>
</Story>

<Story name="Expanded draft actions" asChild>
  <div class="@container/composer chat-input-surface w-[640px] p-2">
    <ComposerToolbar
      serverId="storybook"
      editorApi={null}
      inputDisabled={false}
      canAttach
      isEditing={false}
      canSubmit
      showAlsoSendToChannel
      onsubmit={() => {}}
    />
  </div>
</Story>

<Story name="Post with cancel" asChild>
  <div class="@container/composer flex chat-input-surface w-[640px] justify-end p-2">
    <ComposerToolbar
      serverId="storybook"
      editorApi={null}
      inputDisabled={false}
      canAttach
      isEditing={false}
      canSubmit
      submitLabel="Create topic"
      onCancel={() => {}}
      onsubmit={() => {}}
    />
  </div>
</Story>
