import type { AdminRoomGroup, AdminRoomLayoutAPI } from '$lib/api/adminRoomLayout';
import { signal } from '@chatto/client/reactivity/index';
import { Code, isConnectCode } from '@chatto/client/api/connect';

/** Server-wide layout snapshot. Active editors own their transient order. */
export class AdminRoomLayoutStore {
  readonly #groupsSignal = signal<AdminRoomGroup[]>([]);
  get groups(): AdminRoomGroup[] {
    return this.#groupsSignal.get();
  }
  set groups(value: AdminRoomGroup[]) {
    this.#groupsSignal.set(value);
  }
  readonly #initializedSignal = signal(false);
  get initialized() {
    return this.#initializedSignal.get();
  }
  set initialized(value) {
    this.#initializedSignal.set(value);
  }
  readonly #isRefreshingSignal = signal(false);
  get isRefreshing() {
    return this.#isRefreshingSignal.get();
  }
  set isRefreshing(value) {
    this.#isRefreshingSignal.set(value);
  }
  readonly #errorSignal = signal<unknown>(null);
  /** The error of the latest failed load, or null. */
  get error(): unknown {
    return this.#errorSignal.get();
  }
  set error(value: unknown) {
    this.#errorSignal.set(value);
  }

  /** In-flight row queues by group, shared across editor mounts in this server session. */
  readonly pendingMoves = new Map<string, Promise<void>>();

  #loadId = 0;
  #latest?: Promise<void>;
  #generation = 0;
  #timer: ReturnType<typeof setTimeout> | undefined;
  constructor(private readonly api: AdminRoomLayoutAPI) {}
  get loading() {
    return this.isRefreshing && !this.initialized;
  }
  resetProjectionState() {
    this.deactivateProjectionRefresh();
    this.groups = [];
    this.initialized = false;
    this.error = null;
  }
  async refreshPermissions() {
    await this.refresh(true);
  }
  /** Superseded readers also wait for the snapshot that will be displayed. */
  refresh(reauthorize = false): Promise<void> {
    this.#latest = this.#load(++this.#loadId, reauthorize);
    return this.#latest;
  }
  async #load(id: number, reauthorize: boolean): Promise<void> {
    this.isRefreshing = true;
    try {
      const groups = await this.api.listRoomGroups();
      if (id !== this.#loadId) return this.#latest;
      this.groups = groups;
      this.initialized = true;
      this.error = null;
    } catch (error) {
      if (id !== this.#loadId) return this.#latest;
      if (
        reauthorize ||
        isConnectCode(error, Code.PermissionDenied) ||
        isConnectCode(error, Code.NotFound)
      ) {
        this.groups = [];
        this.initialized = false;
      }
      this.error = error;
    } finally {
      if (id === this.#loadId) this.isRefreshing = false;
    }
  }
  requestProjectionRefresh() {
    clearTimeout(this.#timer);
    this.#timer = setTimeout(() => void this.refresh(), 50);
  }
  deactivateProjectionRefresh() {
    clearTimeout(this.#timer);
    this.#loadId++;
    this.#latest = undefined;
    this.#generation++;
    this.isRefreshing = false;
  }
  async move(groupId: string, beforeGroupId?: string) {
    const generation = this.#generation;
    const groups = await this.api.moveRoomGroup({ groupId, beforeGroupId });
    if (generation !== this.#generation) return;
    this.#loadId++;
    this.#latest = undefined;
    this.isRefreshing = false;
    this.groups = groups;
  }
  async createGroup(name: string) {
    const generation = this.#generation;
    const group = await this.api.createRoomGroup({ name });
    if (generation === this.#generation) await this.refresh();
    return group;
  }
  async deleteGroup(id: string) {
    const generation = this.#generation;
    await this.api.deleteRoomGroup(id);
    if (generation === this.#generation) await this.refresh();
  }
}
