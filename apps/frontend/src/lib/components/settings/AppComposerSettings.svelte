<script lang="ts">
  import { Panel, ChoiceGroup, PageTitle, PaneContent, PaneHeader } from '$lib/ui';
  import { m } from '$lib/i18n/messages';
  import SettingsColumns from './SettingsColumns.svelte';
  import {
    userPreferences,
    type ComposerEditorKind,
    type ComposerSendMode
  } from '$lib/state/userPreferences.svelte';

  const editorOptions = $derived([
    {
      value: 'markdown',
      label: m('settings.preferences.editor.markdown.label'),
      description: m('settings.preferences.editor.markdown.description')
    },
    {
      value: 'visual',
      label: m('settings.preferences.editor.visual.label'),
      description: m('settings.preferences.editor.visual.description')
    }
  ] satisfies Array<{ value: ComposerEditorKind; label: string; description: string }>);

  const sendModeOptions = $derived([
    {
      value: 'enter',
      label: m('settings.preferences.send_mode.enter.label'),
      description: m('settings.preferences.send_mode.enter.description')
    },
    {
      value: 'modifier-enter',
      label: m('settings.preferences.send_mode.modifier_enter.label'),
      description: m('settings.preferences.send_mode.modifier_enter.description')
    }
  ] satisfies Array<{ value: ComposerSendMode; label: string; description: string }>);
</script>

<PageTitle title={m('settings.app_preferences.composer.title')} scope="app" />

<div class="pane-page">
  <PaneHeader
    title={m('settings.app_preferences.composer.title')}
    subtitle={m('settings.app_preferences.subtitle')}
  />

  <PaneContent>
    <SettingsColumns>
      {#snippet start()}
        <Panel
          optionRows
          fillHeight
          title={m('settings.preferences.editor.title')}
          icon="iconify icon-[uil--edit]"
        >
          <div class="max-w-md">
            <ChoiceGroup
              label={m('settings.preferences.editor.title')}
              options={editorOptions}
              value={userPreferences.composerEditor}
              onchange={(value) => (userPreferences.composerEditor = value)}
            />
          </div>
        </Panel>
      {/snippet}
      {#snippet end()}
        <Panel
          optionRows
          fillHeight
          title={m('settings.preferences.send_mode.title')}
          icon="iconify icon-[uil--message]"
        >
          <div class="max-w-md">
            <ChoiceGroup
              label={m('settings.preferences.send_mode.title')}
              options={sendModeOptions}
              value={userPreferences.composerSendMode}
              onchange={(value) => (userPreferences.composerSendMode = value)}
            />
          </div>
        </Panel>
      {/snippet}
    </SettingsColumns>
  </PaneContent>
</div>
