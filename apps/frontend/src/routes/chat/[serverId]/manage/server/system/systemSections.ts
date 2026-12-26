import type { HealthCheck, HealthCheckId, HealthStatus } from './systemHealth';

export const systemTabs = ['overview', 'resources', 'diagnostics'] as const;
export type SystemTab = (typeof systemTabs)[number];
export type SystemSection = SystemTab | 'streams' | 'projections' | 'workers' | 'livekit';

/** Existing deep links open one diagnostic in isolation. */
export function systemTab(section: SystemSection): SystemTab {
  return section === 'overview' || section === 'resources' ? section : 'diagnostics';
}

const base = '/chat/[serverId]/manage/server/system' as const;

/** Route ID of each section, for `resolve()` with the `serverId` parameter. */
export const systemSectionRoutes = {
  overview: base,
  resources: `${base}/resources`,
  diagnostics: `${base}/diagnostics`,
  streams: `${base}/streams`,
  projections: `${base}/projections`,
  workers: `${base}/workers`,
  livekit: `${base}/livekit`
} as const satisfies Record<SystemSection, string>;

/** Each check links to this section and contributes to its tab’s status dot. */
export const healthCheckSection: Record<HealthCheckId, SystemSection> = {
  broker: 'diagnostics',
  storage: 'resources',
  backlog: 'streams',
  projections: 'projections',
  workers: 'workers',
  voice_calls: 'livekit'
};

/**
 * Returns the most severe status of the health checks that a section shows,
 * or `null` when none of them is a warning or a problem.
 */
export function systemSectionStatus(
  checks: HealthCheck[],
  section: SystemTab
): Extract<HealthStatus, 'warning' | 'critical'> | null {
  const statuses = checks
    .filter((check) => systemTab(healthCheckSection[check.id]) === section)
    .map((check) => check.status);
  if (statuses.includes('critical')) return 'critical';
  if (statuses.includes('warning')) return 'warning';
  return null;
}
