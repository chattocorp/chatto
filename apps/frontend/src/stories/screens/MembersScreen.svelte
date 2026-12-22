<!-- @component Story-only admin screen: metrics, a filterable table, and a form. -->
<script lang="ts">
  import UserAvatar from '$lib/components/UserAvatar.svelte';
  import { DataTable, Hint, PaneContent, PaneHeader, Panel, Pill, StatCard } from '$lib/ui';
  import { Button, TextInput } from '$lib/ui/form';
  import ScreenFrame from './ScreenFrame.svelte';
  import ScreenSettingsNav from './ScreenSettingsNav.svelte';
  import { people } from './fixtures';

  const users = Object.values(people);
  const roles: Record<string, string> = { alice: 'Owner', bob: 'Moderator', priya: 'Moderator' };
</script>

<ScreenFrame>
  {#snippet sidebar()}<ScreenSettingsNav />{/snippet}
  <div class="pane-page">
    <PaneHeader title="Members" subtitle="View and manage server members and their roles" />
    <PaneContent>
      <div class="flex flex-col gap-6">
        <div class="grid gap-4 sm:grid-cols-3">
          <StatCard label="Members" value={users.length} icon="iconify icon-[uil--users-alt]" />
          <StatCard label="Online" value={2} icon="iconify icon-[uil--signal]" color="success" />
          <StatCard
            label="Open invites"
            value={1}
            icon="iconify icon-[uil--envelope]"
            color="warning"
          />
        </div>
        <Hint>New members can join with an invite link.</Hint>
        <Panel title="Members" count={users.length} noPadding>
          {#snippet actions()}
            <div class="w-48 sm:w-64">
              <TextInput
                label="Search members"
                labelHidden
                leadingIcon="iconify icon-[uil--search]"
                placeholder="Search members"
              />
            </div>
          {/snippet}
          <DataTable items={users} columns={4}>
            {#snippet header()}
              <th class="table-header-cell">User</th>
              <th class="table-header-cell">Login</th>
              <th class="table-header-cell">Joined</th>
              <th class="table-header-cell">Roles</th>
            {/snippet}
            {#snippet row(user)}
              <td class="px-4 py-3">
                <div class="flex items-center gap-2">
                  <UserAvatar {user} size="sm" />{user.displayName}
                </div>
              </td>
              <td class="px-4 py-3 text-muted">@{user.login}</td>
              <td class="px-4 py-3 text-muted">21 Dec 2026</td>
              <td class="px-4 py-3">
                {#if roles[user.login]}<Pill>{roles[user.login]}</Pill>{/if}
              </td>
            {/snippet}
          </DataTable>
        </Panel>
        <Panel title="Invite someone" icon="iconify icon-[uil--envelope]">
          <div class="flex flex-col gap-4">
            <TextInput label="Email address" placeholder="name@example.com" />
            <div class="flex gap-2">
              <Button>Send invite</Button>
              <Button variant="secondary">Copy link</Button>
              <Button variant="ghost">Cancel</Button>
            </div>
          </div>
        </Panel>
      </div>
    </PaneContent>
  </div>
</ScreenFrame>
