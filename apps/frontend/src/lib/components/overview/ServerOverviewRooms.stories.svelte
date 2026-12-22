<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';
  import { previewDirectory, previewRoom } from '$lib/test-utils/roomDirectory';
  import ServerOverviewRooms from './ServerOverviewRooms.svelte';

  const { Story } = defineMeta({
    title: 'Features/Servers/ServerOverviewRooms',
    component: ServerOverviewRooms,
    tags: ['autodocs']
  });
  const rooms = [
    previewRoom('general', {
      memberCount: 1204,
      description: 'General discussion and questions about our community',
      createdAt: new Date().toISOString()
    }),
    previewRoom('planning', {
      isPrivate: true,
      memberCount: 1,
      viewerCanJoinRoom: false,
      viewerInvitation: {
        id: 'invite',
        senderId: 'sender',
        viewerCanAccept: true,
        expiresAt: new Date('2099-01-01')
      }
    })
  ];
</script>

<Story name="Rooms to join" asChild>
  <div class="max-w-lg">
    <ServerOverviewRooms directory={previewDirectory(rooms)} serverSegment="-" />
  </div>
</Story>
<Story name="Empty preview" asChild>
  <ServerOverviewRooms directory={previewDirectory([])} serverSegment="-" />
</Story>
