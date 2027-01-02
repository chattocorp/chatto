<!--
@component

One screen-share control for both web and native hosts. An optional native host
capability opens Chatto's source chooser; without it, the same click delegates
to the browser's `getDisplayMedia` picker through LiveKit.
-->
<script lang="ts">
  import { onMount } from 'svelte';
  import { m } from '$lib/i18n/messages';
  import type { VoiceCallState } from '$lib/state/servers/voiceCall.svelte';
  import {
    cancelNativeScreenShareSourceList,
    isNativeScreenShareAvailable,
    listNativeScreenShareSources,
    type NativeScreenShareSource
  } from '$lib/desktop/nativeScreenShare';
  import { toast } from '$lib/ui/toast';
  import NativeScreenShareDialog from './NativeScreenShareDialog.svelte';
  import VoiceCallControlButton from './VoiceCallControlButton.svelte';

  let {
    voiceCallState,
    class: className,
    testId,
    iconClass
  }: {
    voiceCallState: VoiceCallState;
    class: string;
    testId: string;
    iconClass?: string;
  } = $props();
  // Controls also live outside a server route, in the app header.
  let mounted = false;

  const nativeAvailable = isNativeScreenShareAvailable();
  // Mobile browsers other than iOS 27+ cannot capture a screen. Chrome for
  // Android 89+ no longer exposes the method; see MDN browser compatibility.
  const browserAvailable = typeof navigator.mediaDevices?.getDisplayMedia === 'function';
  let dialogVisible = $state(false);
  let sources = $state.raw<NativeScreenShareSource[]>([]);
  let sourcesLoading = $state(false);
  let sourcesFailed = $state(false);
  let sourceRequestGeneration = 0;
  let pending = $derived(
    sourcesLoading ||
      voiceCallState.isScreenSharePending ||
      voiceCallState.isNativeScreenSharePending
  );

  onMount(() => {
    mounted = true;
    // The chooser dialog does not report a close when this control unmounts,
    // for example when the call ends. Cancel a running source listing here.
    return () => {
      mounted = false;
      if (dialogVisible) clearChooserState();
    };
  });

  async function refreshSources() {
    const generation = ++sourceRequestGeneration;
    sourcesLoading = true;
    sourcesFailed = false;
    try {
      const nextSources = await listNativeScreenShareSources();
      if (generation === sourceRequestGeneration && dialogVisible) sources = nextSources;
    } catch {
      if (generation !== sourceRequestGeneration || !dialogVisible) return;
      sources = [];
      sourcesFailed = true;
    } finally {
      if (generation === sourceRequestGeneration) sourcesLoading = false;
    }
  }

  function clearChooserState(preserveSelectedOffer = false) {
    sourceRequestGeneration += 1;
    if (!preserveSelectedOffer) cancelNativeScreenShareSourceList();
    sources = [];
    sourcesLoading = false;
    sourcesFailed = false;
  }

  function openNativeChooser() {
    dialogVisible = true;
    void refreshSources();
  }

  async function handleControl() {
    if (!voiceCallState.isScreenShareEnabled && !voiceCallState.canScreenShare) return;
    try {
      if (voiceCallState.isScreenShareEnabled) {
        await voiceCallState.toggleScreenShare();
        return;
      }
      if (nativeAvailable) {
        openNativeChooser();
        return;
      }
      await voiceCallState.toggleScreenShare();
    } catch {
      if (!mounted) return;
      toast.error(m('voice.screen_share_failed'));
    }
  }

  async function selectSource(source: NativeScreenShareSource) {
    dialogVisible = false;
    clearChooserState(true);
    const sourceName =
      source.kind === 'window'
        ? source.title || source.applicationName
        : source.isMainDisplay
          ? m('voice.main_display')
          : m('voice.display_number', { number: source.displayIndex });
    try {
      await voiceCallState.startNativeScreenShare(source.id, sourceName);
    } catch {
      if (!mounted) return;
      toast.error(m('voice.screen_share_failed'));
    }
  }
</script>

<!-- Hide an action that cannot work here, but keep a running share stoppable. -->
{#if nativeAvailable || browserAvailable || voiceCallState.isScreenShareEnabled}
  <VoiceCallControlButton
    class={className}
    label={voiceCallState.isScreenShareEnabled
      ? m('voice.stop_share_screen')
      : m('voice.share_screen')}
    {testId}
    icon={voiceCallState.isScreenShareEnabled ? 'icon-[uil--desktop]' : 'icon-[uil--desktop-slash]'}
    {iconClass}
    onclick={() => void handleControl()}
    {pending}
    disabled={!voiceCallState.canScreenShare && !voiceCallState.isScreenShareEnabled}
  />
{/if}

{#if nativeAvailable}
  <NativeScreenShareDialog
    bind:visible={dialogVisible}
    {sources}
    loading={sourcesLoading}
    failed={sourcesFailed}
    onretry={() => void refreshSources()}
    onselect={selectSource}
    ondismiss={clearChooserState}
  />
{/if}
