<script lang="ts">
  import { Panel, ChoiceGroup, PageTitle, PaneContent, PaneHeader } from '$lib/ui';
  import SwatchPicker from './SwatchPicker.svelte';
  import { emojiPreferences } from '$lib/state/emojiPreferences.svelte';
  import { emojiTones } from '$lib/emojiTones';
  import { emojiWithTone } from '$lib/emoji';
  import { m } from '$lib/i18n/messages';
  import SettingsColumns from './SettingsColumns.svelte';
  import {
    userPreferences,
    type ComposerEditorKind,
    type ComposerSendMode
  } from '$lib/state/userPreferences.svelte';

  const tones = emojiTones.map(({ tone }) => tone);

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
    <div class="flex flex-col gap-6">
      <SettingsColumns>
        {#snippet start()}
          <Panel
            layout="options"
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
            layout="options"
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
      <Panel layout="swatches" title={m('emoji.skin_tone')} icon="iconify icon-[uil--smile]">
        <SwatchPicker
          label={m('emoji.skin_tone')}
          options={tones}
          value={emojiPreferences.savedTone}
          optionLabel={(value) =>
            m(`emoji.${emojiTones.find(({ tone }) => tone === value)!.label}`)}
          columns="grid-cols-3 @min-[36rem]:grid-cols-6"
          swatchClass="items-center justify-center bg-surface-hover text-3xl"
          compact
          onchange={(tone) => (emojiPreferences.savedTone = tone)}
        >
          {#snippet sample(tone)}
            {emojiWithTone('thumbsup', tone).emoji}
          {/snippet}
        </SwatchPicker>
      </Panel>
    </div>
  </PaneContent>
</div>
