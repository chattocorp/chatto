import type { roomGroupLayout } from './roomGroupLayout.svelte';
import { createContext } from 'svelte';
import type { AdminRoomGroup } from '$lib/api/adminRoomLayout';
import type { buildRoomGroupSettingsUpdate } from './roomGroupSettings';

/** Live layout state. Children mount only with access and a loaded group. */
export interface RoomGroupManagementContext {
  readonly layout: ReturnType<typeof roomGroupLayout>;
  readonly backHref: string;
  readonly groupId: string;
  readonly group: AdminRoomGroup;
  readonly canManageGroup: boolean;
  readonly saving: boolean;
  /**
   * Saves a sparse patch with session, route, and snapshot protection. Resolves
   * to true when the group accepted the patch and the page still shows that group.
   */
  saveGeneralSettings(input: ReturnType<typeof buildRoomGroupSettingsUpdate>): Promise<boolean>;
}
const [getRoomGroupManagement, setRoomGroupManagement] =
  createContext<RoomGroupManagementContext>();
/** Provides the layout's live state to its sections. */
export function provideRoomGroupManagement(context: RoomGroupManagementContext): void {
  setRoomGroupManagement(context);
}
/** Reads the enclosing room-group layout's state. */
export function useRoomGroupManagement(): RoomGroupManagementContext {
  return getRoomGroupManagement();
}
