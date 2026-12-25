<script lang="ts">
  import { CompactActionButton, ContextMenu } from '$lib/ui';
  import { tick } from 'svelte';
  import { Button, FormError, FormField, Select, TextInput } from '$lib/ui/form';
  import { m } from '$lib/i18n/messages';
  import { createMessageTimestampToken } from '@chatto/client/messaging/timestampTokens';
  import { dateToDatetimeLocalValue, localDatetimeToEpochSeconds } from '$lib/messageTimestamps';
  import { formatHourOfDay, type TimeFormatSettings } from '$lib/utils/formatTime';
  import type { ComposerEditorApi } from './editorTypes';

  let {
    disabled,
    editorApi,
    timeSettings
  }: {
    disabled: boolean;
    editorApi: ComposerEditorApi | null;
    /** The viewer's time zone and clock. Unset values use the browser defaults. */
    timeSettings?: TimeFormatSettings;
  } = $props();

  const timezoneListId = `timestamp-timezones-${Math.random().toString(36).slice(2)}`;
  const dateInputId = $props.id();
  const hourSelectId = `${dateInputId}-hour`;
  const minuteSelectId = `${dateInputId}-minute`;
  const timezoneInputId = `${dateInputId}-timezone`;
  const timezoneOptions = Intl.supportedValuesOf?.('timeZone') ?? [];
  const twoDigits = (value: number) => String(value).padStart(2, '0');
  // Native time inputs always use the browser's clock (whatwg/html#6698), so the
  // time is chosen with selects. Their labels follow the viewer's 12/24-hour setting.
  const hourOptions = $derived(
    Array.from({ length: 24 }, (_, hour) => ({
      value: twoDigits(hour),
      label: formatHourOfDay(hour, { effectiveHour12: timeSettings?.effectiveHour12 })
    }))
  );
  const minuteOptions = Array.from({ length: 60 }, (_, minute) => ({
    value: twoDigits(minute),
    label: twoDigits(minute)
  }));
  let triggerElement = $state<HTMLButtonElement>();
  let dateInput = $state<HTMLInputElement>();
  let pickerOpen = $state(false);
  let pickerAnchor = $state<{ top: number; bottom: number; left: number } | null>(null);
  let dateValue = $state('');
  let hourValue = $state('00');
  let minuteValue = $state('00');
  // The `YYYY-MM-DDTHH:mm` wall time that the timezone conversion reads.
  const localValue = $derived(dateValue ? `${dateValue}T${hourValue}:${minuteValue}` : '');
  let timezoneSearch = $state('');
  const timezoneSuggestions = $derived(
    timezoneOptions
      .filter((timezone) => timezone.toLowerCase().includes(timezoneSearch.trim().toLowerCase()))
      .slice(0, 60)
  );
  const timezoneValid = $derived(isValidTimeZone(timezoneSearch));
  const epochSeconds = $derived(
    timezoneValid ? localDatetimeToEpochSeconds(localValue, timezoneSearch.trim()) : null
  );
  const pickerError = $derived.by(() => {
    if (!localValue) return m('composer.timestamp.error_required');
    if (!timezoneValid) return m('composer.timestamp.error_timezone');
    if (epochSeconds === null) return m('composer.timestamp.error_invalid');
    return null;
  });

  function browserTimeZone(): string {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC';
  }

  function isValidTimeZone(timezone: string): boolean {
    const trimmed = timezone.trim();
    if (!trimmed) return false;
    try {
      new Intl.DateTimeFormat('en-US', { timeZone: trimmed }).format(new Date());
      return true;
    } catch {
      return false;
    }
  }

  function preferredTimeZone(): string {
    const timezone = timeSettings?.effectiveTimezone ?? browserTimeZone();
    return isValidTimeZone(timezone) ? timezone : 'UTC';
  }

  function openPicker(event: MouseEvent): void {
    if (disabled) return;
    const button = event.currentTarget as HTMLButtonElement;
    const rect = button.getBoundingClientRect();
    const timezone = preferredTimeZone();
    triggerElement = button;
    timezoneSearch = timezone;
    const now = dateToDatetimeLocalValue(new Date(), timezone);
    [dateValue, hourValue, minuteValue] = now.split(/[T:]/);
    pickerAnchor = { top: rect.top, bottom: rect.bottom, left: rect.left };
    pickerOpen = true;
    tick().then(() => {
      if (!pickerOpen) return;
      dateInput?.focus();
    });
  }

  function closePicker({ restoreFocus = true }: { restoreFocus?: boolean } = {}): void {
    pickerOpen = false;
    pickerAnchor = null;
    if (restoreFocus) triggerElement?.focus();
  }

  function insertTimestamp(event: SubmitEvent): void {
    event.preventDefault();
    const timestamp = epochSeconds;
    if (timestamp === null || !editorApi) return;

    const token = createMessageTimestampToken(timestamp);
    const beforeCursor = editorApi.getTextBeforeCursor();
    const prefix = beforeCursor.length > 0 && !/\s$/.test(beforeCursor) ? ' ' : '';
    editorApi.insertText(`${prefix}${token} `);
    closePicker({ restoreFocus: false });
  }
</script>

<CompactActionButton
  touchFriendly
  label={m('composer.timestamp.insert_label')}
  type="button"
  onpointerdown={(event) => event.preventDefault()}
  onclick={openPicker}
  {disabled}
  title={m('composer.timestamp.insert_label')}
>
  <span aria-hidden="true" class="iconify icon-[uil--clock] text-[15px]"></span>
</CompactActionButton>

{#snippet cancelAction(sheet = false)}
  <Button size={sheet ? 'md' : 'sm'} variant="secondary" onclick={() => closePicker()}>
    {m('common.cancel')}
  </Button>
{/snippet}

{#if pickerOpen}
  <ContextMenu
    anchor={pickerAnchor}
    role="dialog"
    ariaLabel={m('composer.timestamp.title')}
    class="w-[min(22rem,calc(100vw-1rem))]"
    onclose={closePicker}
  >
    {#snippet children({ sheet })}
      <form class="flex flex-col gap-1" onsubmit={insertTimestamp}>
        <header
          class={[
            'flex items-center gap-2 menu-section px-3 py-2',
            sheet ? 'title-section' : 'text-sm font-medium'
          ]}
        >
          {#if !sheet}
            <span aria-hidden="true" class="iconify icon-[uil--clock] text-muted"></span>
          {/if}
          <span>{m('composer.timestamp.title')}</span>
        </header>

        <section class="flex flex-col gap-3 menu-section px-3 py-2">
          <TextInput
            id={dateInputId}
            type="date"
            name="timestamp-date"
            label={m('composer.timestamp.date')}
            bind:element={dateInput}
            bind:value={dateValue}
            required
          />

          <div class="grid grid-cols-2 gap-2">
            <Select
              id={hourSelectId}
              name="timestamp-hour"
              label={m('composer.timestamp.hour')}
              options={hourOptions}
              bind:value={hourValue}
              required
            />
            <Select
              id={minuteSelectId}
              name="timestamp-minute"
              label={m('composer.timestamp.minute')}
              options={minuteOptions}
              bind:value={minuteValue}
              required
            />
          </div>

          <!-- A native datalist keeps the time zone suggestions inside this popover.
             Combobox would open a second floating layer above the context menu. -->
          <FormField id={timezoneInputId} label={m('composer.timestamp.timezone')} required>
            <input
              id={timezoneInputId}
              class="input"
              name="timestamp-timezone"
              list={timezoneListId}
              bind:value={timezoneSearch}
              autocomplete="off"
              spellcheck="false"
              required
            />
            <datalist id={timezoneListId}>
              {#each timezoneSuggestions as timezone (timezone)}
                <option value={timezone}></option>
              {/each}
            </datalist>
          </FormField>

          <FormError error={pickerError} />
        </section>

        <!-- A sheet stacks the actions like a dialog does, with the main action first. -->
        <footer
          class={['flex justify-end gap-2 menu-section px-3 py-2', sheet && 'dialog-actions-sheet']}
        >
          {#if !sheet}{@render cancelAction()}{/if}
          <Button type="submit" size={sheet ? 'md' : 'sm'} disabled={pickerError !== null}>
            {m('composer.timestamp.insert')}
          </Button>
          {#if sheet}{@render cancelAction(true)}{/if}
        </footer>
      </form>
    {/snippet}
  </ContextMenu>
{/if}
