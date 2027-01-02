<script lang="ts">
  import { isIdentityLinkPath } from '$lib/auth/identityLink';
  import { refreshExperimentalFeatures } from '$lib/state/experimentalFeatures.svelte';
  import { initialPageReveal } from '$lib/dom/initialPageReveal';
  import { watchMotionPreference } from '$lib/dom/motionPreference';
  import {
    deactivateManagementLocaleMessages,
    deactivateHelpLocaleMessages
  } from '$lib/i18n/messages';
  import { afterNavigate, beforeNavigate, goto, onNavigate } from '$app/navigation';
  import { stopViewTransition } from '$lib/dom/viewTransitions';
  import { fadePageContent } from '$lib/dom/pageFade';
  import { navigationVisits } from '$lib/navigation/mutationCompletion';
  import { resolve } from '$app/paths';
  import { page } from '$app/state';
  import { getAllContexts, onDestroy, onMount } from 'svelte';
  import { enhanceEntityLinks } from '$lib/components/messages/enhanceEntityLinks';
  import { discardOtherShares } from '$lib/pwa/incomingShare';
  import { retireOfflineShell } from '$lib/pwa/retireOfflineShell';
  import { onNotificationClick } from '$lib/notifications/notificationClick';
  import { prepareUiForNotificationPath } from '$lib/notifications/notificationNavigationUi';
  import { setAuthServerInfo } from '$lib/components/authServerInfo';
  import GlobalKeyboardShortcuts from '$lib/components/GlobalKeyboardShortcuts.svelte';
  import SignInWindowHeader from '$lib/components/auth/SignInWindowHeader.svelte';
  import { provideKeyboardShortcuts } from '$lib/keyboardShortcuts';
  import InputModalityTracker from '$lib/components/InputModalityTracker.svelte';
  import TouchPressFeedback from '$lib/components/TouchPressFeedback.svelte';
  import MobileSidebarChrome from '$lib/components/MobileSidebarChrome.svelte';
  import NotificationSync from '$lib/components/NotificationSync.svelte';
  import UpdateNotifier from '$lib/components/UpdateNotifier.svelte';
  import { usePinchZoomPrevention } from '$lib/hooks/usePinchZoomPrevention.svelte';
  import { sidebarSwipe } from '$lib/hooks/useSidebarSwipe.svelte';
  import { useVisualViewport } from '$lib/hooks/useVisualViewport.svelte';
  import { chatRoomIdFromRoute } from '$lib/navigation/chatRoomRoute';
  import { userPath } from '$lib/navigation/conversationPath';
  import { recentQuickSwitcher } from '$lib/state/recentQuickSwitcher.svelte';
  import { serverRegistry } from '$lib/client';
  import { isSafeInternalPath } from '$lib/navigation/safeInternalPath';
  import { getActiveServer } from '$lib/state/activeServer.svelte';
  import { sidebarNav } from '$lib/state/globals.svelte';
  import { AppUiState, provideAppUiState } from '$lib/state/appUi.svelte';
  import ServerRuntimeCoordinator from '$lib/state/servers/ServerRuntimeCoordinator.svelte';
  import { ToastContainer } from '$lib/ui/toast';
  import { AppHeader, dismissFloatingMenus, Frame } from '$lib/ui';
  import AppCallControls from '$lib/components/voice/AppCallControls.svelte';
  import '../app.css';
  import { desktopUpdates } from '$lib/desktop/updates.svelte';

  let { data, children } = $props();
  // Native status belongs to this document, independently of routes and server identities.
  onMount(() => desktopUpdates.start());
  let modalContainerModule: Promise<typeof import('./chat/ModalContainer.svelte')> | null = null;

  onMount(() => {
    // Best effort: blocked storage or an unavailable update must not stop startup.
    // Each visit retries cleanup; fresh browsers never register a root worker.
    if ('serviceWorker' in navigator) {
      void navigator.serviceWorker.register('/share-target/worker.js').catch(() => {});
    }
    void retireOfflineShell().catch(() => {});
  });

  function loadModalContainer() {
    modalContainerModule ??= import('./chat/ModalContainer.svelte');
    return modalContainerModule;
  }

  setAuthServerInfo(() => data.serverInfo);
  const appUi = provideAppUiState(
    new AppUiState(({ serverId, roomId }) => {
      serverRegistry.tryGetStore(serverId)?.loadRoomMembers(roomId);
    })
  );
  provideKeyboardShortcuts();
  beforeNavigate(() => navigationVisits.leave());
  let stopPageFade = () => {};
  onNavigate(({ from, to }) => {
    // Remove inert before the next room mounts and focuses its composer.
    if (sidebarNav.isMobile) sidebarNav.close();
    dismissFloatingMenus();
    stopPageFade();
    stopViewTransition();
    // Query, hash, and shallow overlay changes keep the current page steady.
    if (!from || !to || from.url.pathname === to.url.pathname) return;
    // Thread and message links use path segments but keep the same room pane.
    if (
      from.route.id?.startsWith('/chat/[serverId]/[roomId]') &&
      to.route.id?.startsWith('/chat/[serverId]/[roomId]') &&
      from.params?.serverId === to.params?.serverId &&
      from.params?.roomId === to.params?.roomId
    )
      return;
    return () => {
      stopPageFade = fadePageContent();
    };
  });
  onDestroy(() => stopPageFade());
  useVisualViewport();
  usePinchZoomPrevention();

  const activeServerId = $derived(getActiveServer());
  const activeRoomId = $derived(
    chatRoomIdFromRoute(
      page.route.id,
      page.params.roomId,
      page.params.userId,
      serverRegistry.tryGetStore(activeServerId)
    )
  );

  // OAuth and provider sign-in windows replace app navigation with a window
  // bar that shows this server's identity and address.
  const standaloneOAuth = $derived.by(() => {
    if (
      page.route.id === '/oauth/consent' ||
      page.route.id === '/servers/authorize' ||
      page.route.id === '/sso/handle' ||
      page.route.id === '/sso/link'
    )
      return true;
    if (page.route.id === '/servers/callback') {
      return page.url.searchParams.get('mode') === 'popup';
    }
    if (
      page.route.id !== '/login' &&
      page.route.id !== '/login/password' &&
      page.route.id !== '/register'
    )
      return false;
    const redirect = page.url.searchParams.get('redirect');
    if (!isSafeInternalPath(redirect)) return false;
    const target = new URL(redirect, page.url.href).pathname;
    return (
      target === '/oauth/authorize' || target === '/oauth/consent' || isIdentityLinkPath(target)
    );
  });

  $effect(() => {
    if (typeof activeRoomId === 'string' && activeRoomId) {
      appUi.setActiveRoomScope(activeServerId, activeRoomId);
      return;
    }
    appUi.setActiveServer(activeServerId);
  });

  // Route push-notification clicks via SvelteKit's client-side navigation
  // instead of letting the SW do a full document navigation. Same-URL
  // clicks become a no-op; cross-URL clicks just update the route.
  $effect(() =>
    onNotificationClick(async (url) => {
      try {
        const target = new URL(url);
        if (target.origin !== window.location.origin) return;
        prepareUiForNotificationPath(appUi, target.pathname);
        await goto(resolve((target.pathname + target.search + target.hash) as '/'));
      } catch {
        // Ignore invalid or obsolete notification routes.
      }
    })
  );

  $effect(() => sidebarNav.initViewportTracking());
  afterNavigate(async ({ from, to }) => {
    discardOtherShares(page.state.incomingShare);
    if (to?.route.id?.startsWith('/chat/[serverId]/user/[userId]') && page.params.userId)
      recentQuickSwitcher.record(userPath(activeServerId, page.params.userId));
    // The room can mount after this event while the server completes its snapshot.
    appUi.loadVisibleRoomMembers();
    // Only a completed exit changes the active catalogs; canceled navigation
    // must leave management ready for subsequent language changes.
    const management = '/chat/[serverId]/manage';
    if (from?.route.id?.startsWith(management) && !to?.route.id?.startsWith(management)) {
      await deactivateManagementLocaleMessages();
    }
    if (from?.route.id?.startsWith('/help') && !to?.route.id?.startsWith('/help')) {
      await deactivateHelpLocaleMessages();
    }
  });

  /** Chatto room, server, and message links in the header MOTD show as pills, as in messages. */
  const enhanceMotdLink = enhanceEntityLinks(getAllContexts(), getActiveServer);
</script>

<svelte:window
  onstorage={refreshExperimentalFeatures}
  onresize={() => appUi.loadVisibleRoomMembers()}
/>

{#if !standaloneOAuth && page.route.id !== '/share'}
  <GlobalKeyboardShortcuts />
{/if}
<InputModalityTracker />
<TouchPressFeedback />
<ServerRuntimeCoordinator />
<NotificationSync />
<UpdateNotifier />

{#if page.route.id === '/share'}
  <div
    {@attach initialPageReveal}
    {@attach watchMotionPreference}
    class="h-full overflow-y-auto overscroll-contain bg-background pt-[env(safe-area-inset-top,0px)] pb-[env(safe-area-inset-bottom,0px)]"
  >
    {@render children?.()}
  </div>
{:else if standaloneOAuth}
  <div
    {@attach initialPageReveal}
    {@attach watchMotionPreference}
    class="flex h-full w-full flex-col overflow-hidden bg-surface pt-[env(safe-area-inset-top,0px)] pb-[env(safe-area-inset-bottom,0px)] desktop-presentation:px-3 desktop-presentation:pb-3"
  >
    <SignInWindowHeader />
    <Frame class="flex-col">
      {@render children?.()}
      <p class="shrink-0 pb-3 text-center text-sm text-muted">Chatto</p>
    </Frame>
  </div>
{:else}
  <div
    {@attach initialPageReveal}
    {@attach watchMotionPreference}
    data-mobile-swipe-host
    use:sidebarSwipe
    class="flex h-full w-full flex-col overscroll-y-contain bg-surface pt-[env(safe-area-inset-top,0px)] desktop-presentation:px-3 desktop-presentation:pb-3"
  >
    <AppHeader {enhanceMotdLink}>
      {#snippet callControls(activeStore)}
        <AppCallControls {activeStore} />
      {/snippet}
    </AppHeader>

    <!-- Keep a wide call visible when the navigation would take its space. -->
    <Frame
      class="relative flex-col max-lg:has-[[data-room-call-wide]]:[&_[data-app-sidebar]]:hidden"
    >
      <MobileSidebarChrome>
        {@render children?.()}
      </MobileSidebarChrome>
    </Frame>
  </div>
{/if}

<!-- Give WebKit a fixed, opaque bottom edge to extend behind Safari's toolbar.
     The native iOS shell hides it because it paints its own keyboard backdrop.
     This surface must not intercept input or change the app's available height. -->
<div
  data-safari-bottom-edge
  aria-hidden="true"
  class={[
    'pointer-events-none fixed inset-x-0 bottom-0 hidden h-px mobile-presentation:block',
    standaloneOAuth ? 'bg-background' : 'bg-surface'
  ]}
></div>

{#if page.state.modal}
  {#await loadModalContainer() then { default: ModalContainer }}
    <ModalContainer />
  {/await}
{/if}

<ToastContainer />
