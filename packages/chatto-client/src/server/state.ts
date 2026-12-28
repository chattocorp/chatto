/**
 * Server info state — public branding plus authenticated runtime settings.
 */

import { batch, signal } from '../reactivity/index.js';
import {
  getPublicServerInfo,
  listServerFeatures,
  type PublicAuthProvider,
  type ServerFeatureMaturity,
  type PublicServerInfo
} from '../api/server.js';
import type { ServerPublicProfile } from '@chatto/api-types/api/v1/server_pb';
import type { ProjectedServerState } from './projection.js';
import {
  compareReleaseVersions,
  evaluateServerCompatibility,
  isConnectableServerVersion,
  isSupportedServerVersion,
  limitedServerFeatures,
  privateRoomCreationSupport,
  type ServerFeature,
  type ServerCompatibilityProblem,
  type ServerCompatibilityResult
} from './compatibility.js';

const DEFAULT_MAX_UPLOAD_SIZE = 25 * 1024 * 1024;
const DEFAULT_MESSAGE_EDIT_WINDOW_SECONDS = 3 * 60 * 60;
/** Name of a server until discovery returns its own name. */
const DEFAULT_SERVER_NAME = 'Chatto';

/**
 * A server's name for display. Until discovery returns a name,
 * `ServerInfoState.name` keeps the default name; `savedName`, for example the
 * name saved at registration, then takes precedence over the default.
 */
export function serverDisplayName(
  serverInfo: Pick<ServerInfoState, 'name'>,
  savedName?: string | null
): string {
  return serverInfo.name !== DEFAULT_SERVER_NAME ? serverInfo.name : savedName || serverInfo.name;
}

export class ServerInfoState {
  #capabilityGeneration = 0;
  readonly #features = signal<ReadonlyMap<string, ServerFeatureMaturity | undefined>>(new Map());

  /** Current stage by discovery ID. Missing or unknown values let the host use its own label. */
  featureMaturity(id: string): ServerFeatureMaturity | undefined {
    return this.#features.get().get(id);
  }

  /** True only when this server advertises the server-wide read RPC. */
  get supportsMarkServerRead(): boolean {
    return this.error === null && this.#features.get().has('markServerRead');
  }

  /** Whether this server advertises private-room history controls. */
  get supportsPrivateRoomHistory(): boolean {
    return this.#features.get().has('privateRoomHistory');
  }

  /** Probe unknown and development servers. Only a known older release skips the RPC. */
  get supportsRoomGroupLayout(): boolean | undefined {
    if (this.#features.get().has('roomGroupLayout')) return true;
    if (this.error || /-dev(?:\+|$)|\+ws/.test(this.version)) return undefined;
    const comparison = compareReleaseVersions(this.version, '0.7.0-beta.0');
    return comparison === null ? undefined : comparison >= 0;
  }

  /** True when this server advertises room formats. */
  get supportsRoomFormats(): boolean {
    return this.error === null && this.#features.get().has('roomFormats');
  }
  /** Only show key management on servers advertising ApiKeyService. */
  get supportsApiKeys(): boolean {
    return this.#features.get().has('apiKeys');
  }
  /** Only a known older release needs an upgrade. Discovery may still be pending. */
  get apiKeyUpgradeVersion(): string | undefined {
    if (this.supportsApiKeys || this.error || /-dev(?:\+|$)|\+ws/.test(this.version))
      return undefined;
    const firstVersion = '0.7.0-beta.0';
    const comparison = compareReleaseVersions(this.version, firstVersion);
    return comparison !== null && comparison < 0 ? firstVersion : undefined;
  }
  /** True only after this server advertises global session revocation. */
  get supportsAllSessionsSignOut(): boolean {
    return this.#features.get().has('allSessionsSignOut');
  }
  /** Whether this release, or an advertising development build, supports private creation. */
  get supportsPrivateRooms(): boolean {
    if (this.error !== null) return false;
    const support = privateRoomCreationSupport(this.version);
    return (
      support === 'supported' ||
      (support === 'development' && this.#features.get().has('privateRooms'))
    );
  }
  #label: string;
  #getPublicServerInfo: (baseUrl: string) => Promise<PublicServerInfo>;
  #initializing: Promise<void> | null = null;
  readonly #discoverySignal = signal<PublicServerInfo | null>(null);

  /** Public discovery for startup and session replacement; null after a failed read. */
  get discovery(): PublicServerInfo | null {
    return this.error === null ? this.#discoverySignal.get() : null;
  }

  readonly #nameSignal = signal(DEFAULT_SERVER_NAME);
  get name() {
    return this.#nameSignal.get();
  }
  set name(value) {
    this.#nameSignal.set(value);
  }
  readonly #versionSignal = signal('');
  get version() {
    return this.#versionSignal.get();
  }
  set version(value) {
    this.#versionSignal.set(value);
  }
  readonly #lastDiscoveredAtSignal = signal<number | null>(null);
  get lastDiscoveredAt(): number | null {
    return this.#lastDiscoveredAtSignal.get();
  }
  set lastDiscoveredAt(value: number | null) {
    this.#lastDiscoveredAtSignal.set(value);
  }
  readonly #welcomeMessageSignal = signal<string | null>(null);
  get welcomeMessage(): string | null {
    return this.#welcomeMessageSignal.get();
  }
  set welcomeMessage(value: string | null) {
    this.#welcomeMessageSignal.set(value);
  }
  readonly #descriptionSignal = signal<string | null>(null);
  get description(): string | null {
    return this.#descriptionSignal.get();
  }
  set description(value: string | null) {
    this.#descriptionSignal.set(value);
  }
  readonly #bannerUrlSignal = signal<string | null>(null);
  get bannerUrl(): string | null {
    return this.#bannerUrlSignal.get();
  }
  set bannerUrl(value: string | null) {
    this.#bannerUrlSignal.set(value);
  }
  readonly #iconUrlSignal = signal<string | null>(null);
  get iconUrl(): string | null {
    return this.#iconUrlSignal.get();
  }
  set iconUrl(value: string | null) {
    this.#iconUrlSignal.set(value);
  }
  readonly #directRegistrationEnabledSignal = signal(true);
  get directRegistrationEnabled() {
    return this.#directRegistrationEnabledSignal.get();
  }
  set directRegistrationEnabled(value) {
    this.#directRegistrationEnabledSignal.set(value);
  }
  readonly #directLoginEnabledSignal = signal(true);
  get directLoginEnabled() {
    return this.#directLoginEnabledSignal.get();
  }
  set directLoginEnabled(value) {
    this.#directLoginEnabledSignal.set(value);
  }
  readonly #accountCreationPolicySignal = signal<PublicServerInfo['accountCreationPolicy'] | null>(
    null
  );
  /** Public admission hint, or null before discovery. Account creation enforces the policy. */
  get accountCreationPolicy(): PublicServerInfo['accountCreationPolicy'] | null {
    return this.#accountCreationPolicySignal.get();
  }
  readonly #authProvidersSignal = signal<readonly PublicAuthProvider[]>([]);
  /** Configured sign-in providers from public discovery, in server-defined order. */
  get authProviders(): readonly PublicAuthProvider[] {
    return this.#authProvidersSignal.get();
  }
  #getProjectedState: () => ProjectedServerState | null;

  readonly #loadingSignal = signal(true);
  get loading() {
    return this.#loadingSignal.get();
  }
  set loading(value) {
    this.#loadingSignal.set(value);
  }

  /**
   * Set when `init()` failed to fetch server info (e.g. unreachable host,
   * CORS misconfiguration). Consumers can use this to render a degraded UI
   * for that server without taking down the rest of the app. Null when the
   * latest load succeeded. A retry keeps the error until the new attempt
   * settles, so the degraded UI stays stable.
   */
  readonly #errorSignal = signal<unknown>(null);
  get error(): unknown {
    return this.#errorSignal.get();
  }
  set error(value: unknown) {
    this.#errorSignal.set(value);
  }

  // Authenticated runtime settings read the realtime projection directly, so a
  // projection reset also resets them. Defaults apply until the projection has them.

  /** Message of the day. */
  get motd(): string | null {
    return this.#getProjectedState()?.motd ?? null;
  }

  /** Whether the server sends Web Push notifications. */
  get pushNotificationsEnabled(): boolean {
    return this.#runtime?.pushNotificationsEnabled ?? false;
  }

  /** Public VAPID key for Web Push subscriptions. */
  get vapidPublicKey(): string | null {
    return this.#runtime?.vapidPublicKey ?? null;
  }

  /** LiveKit URL for voice and video calls, or null when calls are not set up. */
  get livekitUrl(): string | null {
    return this.#runtime?.livekitUrl ?? null;
  }

  /** Whether the server accepts video uploads for processing. */
  get videoProcessingEnabled(): boolean {
    return this.#runtime?.videoProcessingEnabled ?? false;
  }

  /** Largest upload in bytes for all files, including GIFs and videos. Default: 25 MB. */
  get maxUploadSize(): number {
    const runtime = this.#runtime;
    return runtime ? Number(runtime.maxUploadSize) : DEFAULT_MAX_UPLOAD_SIZE;
  }

  /** @deprecated Use maxUploadSize. This alias has the same value. */
  get maxVideoUploadSize(): number {
    return this.maxUploadSize;
  }

  /** How long after posting a message can be edited. Default: 3 hours. */
  get messageEditWindowSeconds(): number {
    return this.#runtime?.messageEditWindowSeconds ?? DEFAULT_MESSAGE_EDIT_WINDOW_SECONDS;
  }

  get #runtime() {
    return this.#getProjectedState()?.runtime;
  }

  /** Whether this server provides the host's bundled frontend. */
  get isOriginServer(): boolean {
    return this.originServer;
  }

  /** Known feature limitations after discovery. The origin serves its own client. */
  get limitedFeatures(): ServerFeature[] {
    if (
      this.originServer ||
      this.error !== null ||
      (this.loading && this.lastDiscoveredAt === null)
    )
      return [];
    return limitedServerFeatures(this.version);
  }

  get compatibility(): ServerCompatibilityResult {
    if (this.originServer && this.error === null) {
      return { status: 'supported', reason: 'version-confirmed' };
    }
    return evaluateServerCompatibility({
      serverVersion: this.version,
      unreachable: this.error !== null
    });
  }

  /**
   * Compatibility warning or failure, or null. It is null while the first
   * discovery is in flight and when the server is supported. A retry keeps the
   * previous problem until the new attempt settles.
   */
  get compatibilityProblem(): ServerCompatibilityProblem | null {
    const discovered = !this.loading || this.lastDiscoveredAt !== null || this.error !== null;
    if (!discovered) return null;
    const { reason } = this.compatibility;
    return reason === 'version-confirmed' ? null : reason;
  }

  /** Failure that replaces the server UI. Unknown and limited versions may try. */
  get blockingCompatibilityProblem(): ServerCompatibilityProblem | null {
    const problem = this.compatibilityProblem;
    return problem === 'unreachable' ||
      (problem === 'server-too-old' && this.compatibility.status === 'unsupported')
      ? problem
      : null;
  }

  /**
   * Whether to attempt normal operations. The origin bypasses version checks.
   * Remote servers wait for successful discovery; retries retain its result.
   */
  get canConnect(): boolean {
    if (this.originServer) return true;
    return (
      this.lastDiscoveredAt !== null &&
      this.error === null &&
      isConnectableServerVersion(this.version)
    );
  }

  /**
   * Whether discovery confirmed a server release that this client supports.
   * The origin serves its own frontend and bypasses this check. Use canConnect
   * to decide whether to attempt operations on a remote server.
   */
  get isSupportedVersion(): boolean {
    return this.originServer || isSupportedServerVersion(this.version);
  }

  /**
   * Human-readable label for this server, used in log messages so console
   * errors can be traced back to a specific server. Pass the URL (or any
   * stable identifier) — used purely for diagnostics.
   */
  constructor(
    label = 'unknown',
    publicServerInfoLoader = getPublicServerInfo,
    getProjectedState: () => ProjectedServerState | null = () => null,
    private readonly originServer = false,
    private readonly discoverFeatures = false
  ) {
    this.#label = label;
    this.#getPublicServerInfo = publicServerInfoLoader;
    this.#getProjectedState = getProjectedState;
  }

  /**
   * Fetch server info, sharing the request with concurrent callers. Read
   * `discovery` for the response or `error` for failure. A later call makes
   * a fresh request.
   *
   * Sets `loading = true` for the duration so consumers can gate their UI,
   * for example a redirect that waits for server metadata.
   */
  init(): Promise<void> {
    if (this.#initializing) return this.#initializing;
    this.loading = true;
    this.#initializing = this.refreshProfile().finally(() => {
      this.loading = false;
      this.#initializing = null;
    });
    return this.#initializing;
  }

  /** Refresh discovery without changing loading; retain the error on failure. */
  async refreshProfile(): Promise<void> {
    const generation = ++this.#capabilityGeneration;
    this.#features.set(new Map());
    try {
      const info = await this.#getPublicServerInfo(this.#label);
      if (generation !== this.#capabilityGeneration) return;
      this.applyDiscovery(info);
    } catch (err) {
      if (generation !== this.#capabilityGeneration) return;
      this.error = err;
      console.error(`[server:${this.#label}] failed to load server info`, err);
    }
  }

  /** Adopt discovery already fetched by a caller, including before registration. */
  applyDiscovery(info: PublicServerInfo): void {
    const generation = ++this.#capabilityGeneration;
    this.#features.set(new Map());
    batch(() => {
      this.#discoverySignal.set(info);
      this.error = null;
      this.name = info.name;
      this.version = info.version;
      this.lastDiscoveredAt = Date.now();
      this.welcomeMessage = info.welcomeMessage;
      this.description = info.description;
      this.iconUrl = info.iconUrl;
      this.bannerUrl = info.bannerUrl;
      this.directRegistrationEnabled = info.directRegistrationEnabled;
      this.directLoginEnabled = info.directLoginEnabled;
      this.#accountCreationPolicySignal.set(info.accountCreationPolicy);
      this.#authProvidersSignal.set(info.authProviders);
    });
    // Also read capabilities when the registry supplies an existing profile.
    // This read must not delay discovery or sign-in. Hosts such as bots opt out.
    if (this.discoverFeatures) {
      void listServerFeatures(this.#label)
        .catch(() => [])
        .then((features) => {
          if (generation === this.#capabilityGeneration && this.error === null) {
            this.#features.set(new Map(features.map(({ id, maturity }) => [id, maturity])));
          }
        });
    }
  }

  /** Apply the public profile carried by the realtime projection stream. */
  applyProjectionProfile(profile: ServerPublicProfile): void {
    batch(() => {
      this.name = profile.name;
      this.version = profile.version;
      this.welcomeMessage = profile.welcomeMessage ?? null;
      this.description = profile.description ?? null;
      this.iconUrl = profile.logoUrl ?? null;
      this.bannerUrl = profile.bannerUrl ?? null;
      this.error = null;
      this.loading = false;
    });
  }
}
