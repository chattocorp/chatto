import type { TimelineOverlayFocus } from '../timeline/TimelineRowRetention.svelte';
import type { UserAvatarUserView } from '@chatto/client/timeline/users';
import type { RoomMember } from '$lib/state/room';
import type { ContextMenuTriggerDetails } from '$lib/ui';
import type { UserMenuTrigger } from '$lib/components/users/UserMenuState.svelte';

export type OpenMessageUser = (
  user: UserAvatarUserView | RoomMember,
  trigger: UserMenuTrigger
) => void;

export class MessageUserInteractionState {
  user = $state<RoomMember | null>(null);
  placement = $state.raw<{ anchor: HTMLElement } | ContextMenuTriggerDetails | null>(null);

  constructor(
    private readonly getMembers: () => RoomMember[],
    private readonly focus?: TimelineOverlayFocus
  ) {}

  showUser(user: UserAvatarUserView | RoomMember, trigger: UserMenuTrigger | null): void {
    this.focus?.open(trigger instanceof HTMLElement ? trigger : null);
    this.user =
      this.getMembers().find((candidate) => candidate.id === user.id) ??
      ({
        id: user.id,
        login: user.login,
        displayName: user.displayName,
        deleted: user.deleted ?? false,
        isBot: user.isBot,
        ...(user.bot ? { bot: { ownerUserId: user.bot.ownerUserId } } : {}),
        avatarUrl: user.avatarUrl,
        customStatus: user.customStatus,
        presenceStatus: user.presenceStatus
      } satisfies RoomMember);
    this.placement = trigger instanceof HTMLElement ? { anchor: trigger } : trigger;
  }

  hasCurrentMember(userId: string): boolean {
    return this.getMembers().some((member) => member.id === userId);
  }

  close(): void {
    void this.focus?.close();
    this.user = null;
    this.placement = null;
  }
}
