import { emojiAssetUrls } from '../util/assetUrls.js';
import { hasCustomEmojiSyntax, isReservedEmojiName } from '../messaging/emojiShortcodes.js';
import { createPublicChattoClient } from './connect.js';
import { ServerDiscoveryService } from '@chatto/api-types/chatto/discovery/v1/server_connect';
import { AccountCreationPolicy } from '@chatto/api-types/api/v1/server_pb';
import { mapServerProfile } from './serverProfile.js';
import {
  FeatureMaturity,
  type ServerFeature
} from '@chatto/api-types/chatto/discovery/v1/server_pb';
import { Code, ConnectError } from '@connectrpc/connect';

/** A reported product stage. It never grants access or declares support. */
export type ServerFeatureMaturity = 'stable' | 'beta' | 'experimental' | 'deprecated';

function reportedMaturity(value: FeatureMaturity): ServerFeatureMaturity | undefined {
  switch (value) {
    case FeatureMaturity.STABLE:
      return 'stable';
    case FeatureMaturity.BETA:
      return 'beta';
    case FeatureMaturity.EXPERIMENTAL:
      return 'experimental';
    case FeatureMaturity.DEPRECATED:
      return 'deprecated';
    default:
      return undefined;
  }
}

/** Advisory product metadata. An empty introducedVersion means the release is unknown. */
export type PublicServerFeature = Pick<
  ServerFeature,
  'id' | 'name' | 'description' | 'introducedVersion'
> & {
  /** Missing for older servers and unrecognised stages. */
  maturity?: ServerFeatureMaturity;
  /** Equals id for a product. Absent on older servers. */
  productId?: string;
  /** App-only features need no dedicated server support. Older servers omit this. */
  clientOnly?: boolean;
};

export type PublicAuthProvider = {
  id: string;
  type: string;
  label: string;
  loginUrl: string;
  issuerUrl: string | null;
  autoProvision: boolean | null;
};

export type PublicEmojiDisplay = { name: string; imageUrl: string; stillUrl?: string };

export type PublicServerInfo = {
  /** Only the emoji referenced by this response's description and welcome message. */
  customEmojis?: readonly PublicEmojiDisplay[];
  /** Absent on older servers, where setup is unavailable. */
  setupRequired?: boolean;
  name: string;
  version: string;
  authorizeUrl: string;
  directRegistrationEnabled: boolean;
  directLoginEnabled: boolean;
  accountCreationPolicy: 'open' | 'invite_only';
  welcomeMessage: string | null;
  description: string | null;
  iconUrl: string | null;
  bannerUrl: string | null;
  authProviders: PublicAuthProvider[];
};

/** The discovery response did not contain a valid public Chatto server profile. */
export class InvalidPublicServerError extends Error {}

export async function getPublicServerInfo(
  baseUrl: string,
  options: { signal?: AbortSignal } = {}
): Promise<PublicServerInfo> {
  const client = createPublicChattoClient(ServerDiscoveryService, baseUrl);
  // Discovery must settle so startup recovery can retry a stalled endpoint.
  const response = await client.getServer({}, { signal: options.signal, timeoutMs: 10_000 });
  if (!response.profile?.name) {
    throw new InvalidPublicServerError('The response has no public Chatto server profile.');
  }
  const profile = mapServerProfile(response.profile);

  return {
    setupRequired: response.setupRequired,
    customEmojis: response.customEmojis.flatMap(({ name, imageUrl, stillUrl }) => {
      if (!hasCustomEmojiSyntax(name) || isReservedEmojiName(name)) return [];
      const images = emojiAssetUrls({ imageUrl, stillUrl }, baseUrl);
      return images ? [{ name, ...images }] : [];
    }),
    name: profile.name,
    version: profile.version,
    authorizeUrl: response.login?.authorizeUrl ?? '',
    directRegistrationEnabled: response.login?.directRegistrationEnabled ?? false,
    directLoginEnabled: response.login?.directLoginEnabled ?? true,
    accountCreationPolicy:
      response.login?.accountCreationPolicy === AccountCreationPolicy.INVITE_ONLY
        ? 'invite_only'
        : 'open',
    welcomeMessage: profile.welcomeMessage,
    description: profile.description,
    iconUrl: profile.logoUrl,
    bannerUrl: profile.bannerUrl,
    authProviders: (response.login?.providers ?? []).map((provider) => ({
      id: provider.id,
      type: provider.type,
      label: provider.label,
      loginUrl: provider.loginUrl,
      issuerUrl: provider.issuerUrl ?? null,
      autoProvision: provider.autoProvision ?? null
    }))
  };
}

/**
 * Read the public product catalog on demand. The optional version filter is
 * exclusive and compares Chatto releases. Older servers
 * without this RPC return an empty catalog; other failures remain errors.
 */
export async function listServerFeatures(
  baseUrl: string,
  options: { locale?: string; introducedAfterVersion?: string; signal?: AbortSignal } = {}
): Promise<readonly PublicServerFeature[]> {
  const client = createPublicChattoClient(ServerDiscoveryService, baseUrl);
  try {
    const response = await client.listFeatures(
      {
        locale: options.locale,
        introducedAfterVersion: options.introducedAfterVersion
      },
      { signal: options.signal, timeoutMs: 10_000 }
    );
    return response.features.map(
      ({ id, name, description, introducedVersion, maturity, productId, clientOnly }) => ({
        id,
        name,
        description,
        introducedVersion,
        productId: productId || undefined,
        clientOnly,
        maturity: reportedMaturity(maturity)
      })
    );
  } catch (error) {
    if (ConnectError.from(error).code === Code.Unimplemented) return [];
    throw error;
  }
}

/** Public profile fields of one server in a Neighborhood. */
export type NeighborhoodServerProfile = Pick<
  PublicServerInfo,
  'name' | 'version' | 'description' | 'iconUrl' | 'bannerUrl'
>;

/** One server in the Neighborhood that a Chatto server discovered. */
export type NeighborhoodServer = {
  origin: string;
  /**
   * Logo and banner URLs are server-relative paths of copies on the called
   * server. Resolve them against its origin.
   */
  profile: NeighborhoodServerProfile;
  /** Whether the called server advertises this server as a Neighbor. */
  directNeighbor: boolean;
  /** Other servers in the same response that mutually recommend this server. */
  recommendedByOrigins: string[];
};

/**
 * Read the Neighborhood that one server discovered and cached. The request goes
 * only to `baseUrl`; the called server does not contact other servers for it.
 */
export async function listNeighborhoodServers(
  baseUrl: string,
  options: { signal?: AbortSignal } = {}
): Promise<NeighborhoodServer[]> {
  const client = createPublicChattoClient(ServerDiscoveryService, baseUrl);
  const response = await client.listNeighborhoodServers(
    {},
    { signal: options.signal, timeoutMs: 10_000 }
  );
  return response.servers.flatMap((server) => {
    if (!server.origin || !server.profile?.name) return [];
    const profile = mapServerProfile(server.profile);
    return [
      {
        origin: server.origin,
        profile: {
          name: profile.name,
          version: profile.version,
          description: profile.description,
          iconUrl: profile.logoUrl,
          bannerUrl: profile.bannerUrl
        },
        directNeighbor: server.directNeighbor,
        recommendedByOrigins: [...server.recommendedByOrigins]
      }
    ];
  });
}
