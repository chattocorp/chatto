<!--
@component

Asks for confirmation before a username change. Call `confirm` during a save. It
resolves to false when the user cancels, so that the form can keep its edits.
-->
<script lang="ts">
  import { m } from '$lib/i18n/messages';
  import { ConfirmDialog } from '$lib/ui';

  let {
    title,
    prompt,
    cooldownNotice
  }: {
    title: string;
    /** The question for the new username. */
    prompt: (login: string) => string;
    /** Shown when the change starts the username cooldown. */
    cooldownNotice?: string;
  } = $props();

  let pending = $state<{ login: string; answer: (confirmed: boolean) => void } | null>(null);

  export function confirm(login: string): Promise<boolean> {
    return new Promise((resolve) => {
      pending = {
        login,
        answer: (confirmed) => {
          pending = null;
          resolve(confirmed);
        }
      };
    });
  }
</script>

{#if pending}
  <ConfirmDialog
    {title}
    tone="info"
    actionLabel={m('settings.profile.username.confirm_button')}
    actionIcon="iconify icon-[uil--check]"
    onconfirm={() => pending?.answer(true)}
    onclose={() => pending?.answer(false)}
  >
    <p>{prompt(pending.login)}</p>
    {#if cooldownNotice}
      <p class="mt-3">{cooldownNotice}</p>
    {/if}
  </ConfirmDialog>
{/if}
