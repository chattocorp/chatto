<script lang="ts">
  import { toastError } from '$lib/utils/errorMessage';
  import { formatAccountName } from '@chatto/client/timeline/accountName';
  import { PresenceStatus } from '@chatto/api-types/api/v1/presence_pb';
  import ImageUpload from '$lib/components/settings/ImageUpload.svelte';
  import UserAvatar from '$lib/components/UserAvatar.svelte';
  import { m } from '$lib/i18n/messages';
  import { Panel } from '$lib/ui';
  import { toast } from '$lib/ui/toast';

  type AvatarEditorUser = {
    id: string;
    login: string;
    displayName: string;
    avatarUrl?: string | null;
    deleted?: boolean;
    isBot?: boolean;
  };

  let {
    user,
    onupload,
    ondelete
  }: {
    user: AvatarEditorUser;
    onupload: (file: File) => Promise<boolean>;
    ondelete: () => Promise<boolean>;
  } = $props();

  let pending = $state<'upload' | 'delete' | null>(null);
  const avatarUser = $derived({
    id: user.id,
    login: user.login,
    displayName: user.displayName,
    avatarUrl: user.avatarUrl ?? null,
    deleted: user.deleted ?? false,
    isBot: user.isBot ?? false,
    presenceStatus: PresenceStatus.OFFLINE
  });

  async function uploadAvatar(file: File) {
    pending = 'upload';
    try {
      if (await onupload(file)) toast.success(m('settings.profile.avatar.uploaded'));
    } catch (error) {
      toastError(error, m('settings.profile.avatar.upload_failed'));
    } finally {
      pending = null;
    }
  }

  async function deleteAvatar() {
    pending = 'delete';
    try {
      if (await ondelete()) toast.success(m('settings.profile.avatar.removed'));
    } catch (error) {
      toastError(error, m('settings.profile.avatar.delete_failed'));
    } finally {
      pending = null;
    }
  }
</script>

<Panel title={m('settings.profile.avatar.title')} icon="iconify icon-[uil--image]">
  <div class="max-w-md">
    <ImageUpload
      title={m('settings.profile.avatar.title')}
      subject={formatAccountName(user.displayName, user)}
      description={m('settings.profile.avatar.description')}
      dropSubtitle={m('settings.profile.avatar.drop_subtitle')}
      uploadLabel={user.avatarUrl
        ? m('settings.profile.avatar.change')
        : m('settings.profile.avatar.upload')}
      hasImage={!!user.avatarUrl}
      {pending}
      testid="avatar-drop-zone"
      onupload={uploadAvatar}
      ondelete={deleteAvatar}
    >
      {#snippet preview()}
        <UserAvatar user={avatarUser} size="xl" useLiveProfile={false} class="shadow-md" />
      {/snippet}
    </ImageUpload>
  </div>
</Panel>
