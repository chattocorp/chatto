<script lang="ts">
  import { Panel, ChoiceGroup, FormSection, PageTitle, PaneContent, PaneHeader } from '$lib/ui';
  import { m } from '$lib/i18n/messages';
  import {
    userPreferences,
    contrastAgeStep,
    type DisplayTheme,
    type ThreadPanePresentation
  } from '$lib/state/userPreferences.svelte';
  import AccentColorPicker from './AccentColorPicker.svelte';
  import SettingsColumns from './SettingsColumns.svelte';
  import SurfaceTonePicker from './SurfaceTonePicker.svelte';
  import { RangeField } from '$lib/ui/form';
  import { transitionTheme } from '$lib/dom/viewTransitions';
  import type { AnimationPreference } from '$lib/dom/motionPreference';

  const animationOptions = $derived([
    {
      value: 'automatic',
      label: m('settings.preferences.animations.automatic.label'),
      description: m('settings.preferences.animations.automatic.description')
    },
    {
      value: 'enabled',
      label: m('settings.preferences.animations.enabled.label'),
      description: m('settings.preferences.animations.enabled.description')
    },
    {
      value: 'disabled',
      label: m('settings.preferences.animations.disabled.label'),
      description: m('settings.preferences.animations.disabled.description')
    }
  ] satisfies Array<{ value: AnimationPreference; label: string; description: string }>);

  const contrastDisplayValue = $derived(`${Math.round((userPreferences.contrastAge - 20) * 5)}%`);
  const contrastValueText = $derived(
    `${contrastDisplayValue}, ${m(
      userPreferences.contrastAge < 30
        ? 'settings.preferences.contrast.softer'
        : userPreferences.contrastAge > 30
          ? 'settings.preferences.contrast.stronger'
          : 'settings.preferences.contrast.current'
    )}`
  );
  const contrastTicks = Array.from({ length: 11 }, (_, index) => 20 + index * contrastAgeStep);
  const themeOptions = $derived([
    {
      value: 'system',
      label: m('settings.preferences.theme.system.label'),
      description: m('settings.preferences.theme.system.description')
    },
    {
      value: 'light',
      label: m('settings.preferences.theme.light.label'),
      description: m('settings.preferences.theme.light.description')
    },
    {
      value: 'dark',
      label: m('settings.preferences.theme.dark.label'),
      description: m('settings.preferences.theme.dark.description')
    }
  ] satisfies Array<{
    value: DisplayTheme;
    label: string;
    description: string;
  }>);

  const threadPaneOptions = $derived([
    {
      value: 'overlay',
      label: m('settings.preferences.thread_pane.overlay.label'),
      description: m('settings.preferences.thread_pane.overlay.description')
    },
    {
      value: 'split',
      label: m('settings.preferences.thread_pane.split.label'),
      description: m('settings.preferences.thread_pane.split.description')
    }
  ] satisfies Array<{
    value: ThreadPanePresentation;
    label: string;
    description: string;
  }>);
</script>

<PageTitle title={m('settings.app_preferences.appearance.title')} scope="app" />

<div class="pane-page">
  <PaneHeader
    title={m('settings.app_preferences.appearance.title')}
    subtitle={m('settings.app_preferences.subtitle')}
  />

  <PaneContent>
    <div class="flex flex-col gap-6">
      <SettingsColumns>
        {#snippet start()}
          <Panel
            layout="options"
            fillHeight
            title={m('settings.preferences.theme.title')}
            icon="iconify icon-[uil--palette]"
          >
            <div class="max-w-md">
              <ChoiceGroup
                label={m('settings.preferences.theme.title')}
                options={themeOptions}
                value={userPreferences.displayTheme}
                onchange={(value, event) => {
                  transitionTheme(event, () => (userPreferences.displayTheme = value));
                }}
              />
            </div>
          </Panel>
        {/snippet}
        {#snippet end()}
          <Panel
            layout="options"
            fillHeight
            title={m('settings.preferences.animations.title')}
            icon="iconify icon-[uil--play-circle]"
          >
            <div class="max-w-md">
              <ChoiceGroup
                label={m('settings.preferences.animations.title')}
                options={animationOptions}
                value={userPreferences.animations}
                onchange={(value) => (userPreferences.animations = value)}
              />
            </div>
          </Panel>
        {/snippet}
      </SettingsColumns>

      <Panel
        topEdge="text"
        bottomEdge="range"
        title={m('settings.preferences.customization.title')}
        icon="iconify icon-[uil--palette]"
      >
        <div class="flex flex-col gap-6">
          <FormSection title={m('settings.preferences.accent.title')}>
            <AccentColorPicker
              value={userPreferences.accentColor}
              onchange={(value) => (userPreferences.accentColor = value)}
            />
          </FormSection>
          <FormSection title={m('settings.preferences.tone.title')}>
            {#if userPreferences.effectiveDisplayTheme === 'dark'}
              <SurfaceTonePicker
                theme="dark"
                value={userPreferences.darkSurfaceTone}
                onchange={(value) => (userPreferences.darkSurfaceTone = value)}
              />
            {:else}
              <SurfaceTonePicker
                theme="light"
                value={userPreferences.lightSurfaceTone}
                onchange={(value) => (userPreferences.lightSurfaceTone = value)}
              />
            {/if}
          </FormSection>
          <div class="max-w-md">
            <RangeField
              id="ui-contrast"
              label={m('settings.preferences.contrast.label')}
              min={20}
              max={40}
              step={contrastAgeStep}
              ticks={contrastTicks}
              value={userPreferences.contrastAge}
              displayValue={contrastDisplayValue}
              ariaValueText={contrastValueText}
              oninput={(event) =>
                (userPreferences.contrastAge = (
                  event.currentTarget as HTMLInputElement
                ).valueAsNumber)}
            />
          </div>
        </div>
      </Panel>

      <Panel
        layout="options"
        title={m('settings.preferences.thread_pane.title')}
        icon="iconify icon-[uil--window-section]"
      >
        <div class="max-w-md">
          <ChoiceGroup
            label={m('settings.preferences.thread_pane.title')}
            options={threadPaneOptions}
            value={userPreferences.threadPanePresentation}
            onchange={(value) => (userPreferences.threadPanePresentation = value)}
          />
        </div>
      </Panel>
    </div>
  </PaneContent>
</div>
