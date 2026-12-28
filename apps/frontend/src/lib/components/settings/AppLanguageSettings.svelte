<script lang="ts">
  import { Panel, ChoiceGroup, PageTitle, PaneContent, PaneHeader } from '$lib/ui';
  import { m } from '$lib/i18n/messages';
  import { localeDisplayName, selectableLocales } from '$lib/i18n/locales';
  import { getLocale, setLocale, type Locale } from '$lib/i18n/runtime';

  const activeLocale = $derived(getLocale());
  const languageOptions = $derived(
    selectableLocales.map((locale) => ({
      value: locale,
      label: localeDisplayName(locale, activeLocale)
    }))
  );

  function handleLocaleSelect(locale: Locale) {
    // Changes apply in order. Do not skip the active locale: it can be the last
    // choice while the catalog of another one still loads.
    void setLocale(locale);
  }
</script>

<PageTitle title={m('settings.preferences.language.title')} scope="app" />

<div class="pane-page">
  <PaneHeader
    title={m('settings.preferences.language.title')}
    subtitle={m('settings.overview.descriptions.language')}
  />

  <PaneContent>
    <Panel
      layout="options"
      title={m('settings.preferences.language.title')}
      icon="iconify icon-[uil--language]"
    >
      <div class="max-w-md">
        <ChoiceGroup
          label={m('settings.preferences.language.title')}
          options={languageOptions}
          value={activeLocale}
          onchange={handleLocaleSelect}
        />
      </div>
    </Panel>
  </PaneContent>
</div>
