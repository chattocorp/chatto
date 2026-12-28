<!-- @component Story-only screen around the real member administration page. -->
<script lang="ts">
  import type { AdminMember, AdminUserManagementAPI } from '$lib/api/adminUsers';
  import MembersPage from '../../routes/chat/[serverId]/manage/server/members/+page.svelte';
  import { ownerPermissions, people } from './fixtures';
  import ServerScreen from './ServerScreen.svelte';

  const roles: Record<string, string> = { alice: 'owner', bob: 'moderator', priya: 'moderator' };
  const users = Object.values(people).map((person, index): AdminMember => {
    const email = person.login === 'ingrid' ? null : `${person.login}@example.com`;
    return {
      id: person.id,
      login: person.login,
      displayName: person.displayName,
      avatarUrl: null,
      roles: ['everyone', ...(roles[person.login] ? [roles[person.login]] : [])],
      createdAt: `2026-${String(index + 3).padStart(2, '0')}-14T10:00:00Z`,
      deleted: false,
      hasVerifiedEmail: email !== null,
      verifiedEmails: email ? [email] : [],
      primaryVerifiedEmail: email,
      viewerCanDeleteAccount: true
    };
  });
  const api: Pick<AdminUserManagementAPI, 'listMembers'> = {
    listMembers: async ({ search }) => {
      const matches = users.filter((user) =>
        `${user.displayName} ${user.login}`.toLowerCase().includes(search?.toLowerCase() ?? '')
      );
      return {
        users: matches,
        roles: [
          { name: 'owner', displayName: 'Owner' },
          { name: 'moderator', displayName: 'Moderator' }
        ],
        totalCount: matches.length,
        hasMore: false,
        consumedCount: matches.length
      };
    }
  };
</script>

<ServerScreen name="members" scope={{ api, permissions: ownerPermissions }}>
  <MembersPage />
</ServerScreen>
