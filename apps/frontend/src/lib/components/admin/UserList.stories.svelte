<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';
  import UserList from './UserList.svelte';

  const { Story } = defineMeta({
    title: 'Features/Admin/UserList',
    component: UserList,
    tags: ['autodocs']
  });
</script>

<script lang="ts">
  import { provideServerScope } from '$lib/state/servers/scope.svelte';
  import type { ServerConnection } from '@chatto/client/server/serverConnection';
  import type { ServerStateStore } from '@chatto/client/server/store';
  import Panel from '$lib/ui/Panel.svelte';

  provideServerScope({
    serverId: 'storybook',
    connection: {} as ServerConnection,
    store: {} as ServerStateStore,
    isCurrent: () => true
  });
  const users = [
    { id: 'user-1', login: 'alex', displayName: 'Alex' },
    { id: 'user-2', login: 'sam', displayName: 'Sam' }
  ];
</script>

<Story name="Partial page" asChild>
  <Panel title="Role members" layout="flush">
    <UserList {users} hasMore loadingMore clickable={false} />
  </Panel>
</Story>

<Story name="Complete list" asChild>
  <Panel title="Role members" layout="flush">
    <UserList {users} clickable={false} />
  </Panel>
</Story>

<Story name="Loading" asChild>
  <Panel title="Role members" layout="flush">
    <UserList users={[]} loading clickable={false} />
  </Panel>
</Story>

<Story name="Empty" asChild>
  <Panel title="Role members" layout="flush">
    <UserList users={[]} emptyMessage="No members have this role yet." clickable={false} />
  </Panel>
</Story>
