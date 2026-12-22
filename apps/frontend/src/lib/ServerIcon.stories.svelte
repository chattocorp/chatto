<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';
  import ServerIcon from './ServerIcon.svelte';

  const { Story } = defineMeta({
    title: 'Features/Servers/ServerIcon',
    component: ServerIcon,
    tags: ['autodocs'],
    parameters: {
      docs: {
        description: {
          component:
            'Server gutter icon with a soft shell rim and a broad single hover shimmer over its artwork, plus the original two-pixel selection outline, notification, and warning states.'
        }
      }
    }
  });

  const origin = { name: 'Origin Server', logoUrl: null };
  const remote = { name: 'Remote Server', logoUrl: null };
  const legacy = { name: 'Legacy Server', logoUrl: null };

  // The sidebar always makes the indicator clickable, which also sets its position.
  const noop = () => {};
</script>

<Story name="Gutter states" asChild>
  <div class="inline-flex flex-col gap-2 rounded-xl border border-border bg-background p-2">
    <ServerIcon server={origin} href="/chat/-" title="Origin Server" selected />
    <ServerIcon
      server={remote}
      href="/chat/remote"
      title="Remote Server needs sign-in"
      appearance="sign-in"
    />
    <ServerIcon
      server={remote}
      href="#offline"
      title="Remote Server — Connection unavailable"
      appearance="faded"
    />
    <ServerIcon server={legacy} href="#limited" title="Legacy Server — Older server version" />
    <ServerIcon
      server={legacy}
      href="/chat/legacy"
      title="Legacy Server — Server version is not supported"
      appearance="faded"
    />
  </div>
</Story>

<Story name="Sign-in required" asChild>
  <div class="inline-flex rounded-xl border border-border bg-background p-2">
    <ServerIcon
      server={remote}
      href="/chat/remote"
      title="Remote Server needs sign-in"
      appearance="sign-in"
    />
  </div>
</Story>

<Story name="Offline with notification" asChild>
  <div class="inline-flex rounded-xl border border-border bg-background p-2">
    <ServerIcon
      server={origin}
      href="#origin"
      title="Origin Server — Connection unavailable"
      appearance="faded"
      selected
      indicator="notification"
      onIndicatorClick={noop}
      notificationCount={3}
      importantNotificationCount={3}
    />
  </div>
</Story>

<Story name="Route and attention" asChild>
  <div class="inline-flex flex-col gap-2 rounded-xl border border-border bg-background p-2">
    <ServerIcon server={origin} href="#origin" title="Origin Server" selected />
    <ServerIcon
      server={remote}
      href="#remote"
      title="Remote Server"
      indicator="unread"
      onIndicatorClick={noop}
    />
    <ServerIcon
      server={legacy}
      href="#legacy"
      title="Legacy Server"
      indicator="notification"
      onIndicatorClick={noop}
      notificationCount={3}
      importantNotificationCount={3}
    />
  </div>
</Story>
