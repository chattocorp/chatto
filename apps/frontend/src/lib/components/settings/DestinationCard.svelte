<!-- @component Shared overview link with decorative artwork and a description. -->
<script lang="ts">
  import { m } from '$lib/i18n/messages';
  import { resolve } from '$app/paths';
  import FeatureBadge from './FeatureBadge.svelte';
  import type { ServerFeatureMaturity } from '@chatto/client/api/server';
  import type maturity from '$lib/featureMaturity.json';
  import SettingsCardArtwork from './SettingsCardArtwork.svelte';
  import type { Snippet } from 'svelte';
  import { privilegedModeIcon } from '$lib/components/privilegedModeIcon';

  let {
    href,
    label,
    icon,
    description,
    feature,
    serverMaturity,
    artwork,
    requestAccess,
    shieldActive,
    onclick
  }: {
    href: string;
    label: string;
    icon: string;
    description?: string;
    /** Discovery ID for the maturity label. */
    feature?: keyof typeof maturity;
    /** A known server value takes priority over the bundled catalog. */
    serverMaturity?: ServerFeatureMaturity;
    /** Optional destination-specific illustration; kept decorative by the card. */
    artwork?: Snippet;
    /** Open privileged mode to request access to this page. */
    requestAccess?: () => void;
    /** This page uses the active privileged mode roles. */
    shieldActive?: boolean;
    /** Runs when the link is followed, for example to close a containing dialog. */
    onclick?: () => void;
  } = $props();
  const hitArea =
    'absolute inset-0 z-10 cursor-pointer rounded-lg focus-visible:outline-2 focus-visible:outline-offset-4 focus-visible:outline-action';
  const titleId = $props.id();
</script>

<div class="group hover-lift-group relative min-w-0 rounded-lg">
  <!-- Keep the hit area fixed and the description separate from the link's label. -->
  {#if requestAccess}
    <button
      type="button"
      class={hitArea}
      aria-haspopup="dialog"
      onclick={requestAccess}
      aria-labelledby={titleId}
      title={m('chat.privileged_mode.enable')}
      aria-describedby={description
        ? `${titleId}-shield ${titleId}-description`
        : `${titleId}-shield`}
      ><span id={`${titleId}-shield`} class="sr-only">{m('chat.privileged_mode.enable')}</span
      ></button
    >
  {:else}
    {#if shieldActive}
      <span id={`${titleId}-active`} hidden>{m('settings.overview.shield_active')}</span>
    {/if}
    <a
      href={resolve(href as '/')}
      {onclick}
      title={shieldActive ? m('settings.overview.shield_active') : undefined}
      aria-labelledby={titleId}
      aria-describedby={[
        shieldActive && `${titleId}-active`,
        description && `${titleId}-description`
      ]
        .filter(Boolean)
        .join(' ') || undefined}
      class={hitArea}><span class="sr-only">{label}</span></a
    >
  {/if}
  <div
    class={[
      'flex h-full hover-lift flex-row inset-frame sm:flex-col',
      requestAccess && 'opacity-65'
    ]}
  >
    <div class="w-24 shrink-0 overflow-hidden inset-content sm:w-auto">
      {#if artwork}<div aria-hidden="true">{@render artwork()}</div>{:else}<SettingsCardArtwork
          {href}
          {icon}
        />{/if}
    </div>
    <div class="flex min-w-0 flex-1 flex-col gap-2 p-3">
      <span id={titleId} class="text-base font-bold tracking-tight text-text-top"
        >{label}
        {#if requestAccess}<span
            class={['iconify align-middle', privilegedModeIcon(false)]}
            aria-hidden="true"
          ></span>{:else if shieldActive}<span
            class={['iconify align-middle text-warning', privilegedModeIcon(true)]}
            aria-hidden="true"
          ></span>{/if}</span
      >
      {#if description}<p id={`${titleId}-description`} class="text-sm text-muted sm:min-h-[3lh]">
          {#if feature}<FeatureBadge {feature} {serverMaturity} />
          {/if}
          {description}
        </p>{/if}
    </div>
  </div>
</div>
