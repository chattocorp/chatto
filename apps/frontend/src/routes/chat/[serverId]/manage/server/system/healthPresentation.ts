import { m } from '$lib/i18n/messages';
import type { HealthStatus, HealthCheck } from './systemHealth';

/** Shared indicators for section headers and the LiveKit configuration checks. */
export const statusIcon: Record<HealthStatus, string> = {
  ok: 'icon-[uil--check-circle] text-success',
  warning: 'icon-[uil--exclamation-triangle] text-warning',
  critical: 'icon-[uil--times-circle] text-danger',
  unknown: 'icon-[uil--question-circle] text-muted'
};

/** Resolve the labels in the current locale. */
export function healthLabels(): Record<HealthStatus, string> {
  return {
    ok: m('admin.system.health.status_ok'),
    warning: m('admin.system.health.status_warning'),
    critical: m('admin.system.health.status_critical'),
    unknown: m('admin.system.health.status_unknown')
  };
}

/** Describe the latest check in its section header. */
export function checkDetail({ detail }: HealthCheck): string {
  switch (detail.kind) {
    case 'unavailable':
      return m('admin.system.health.unavailable');
    case 'broker_connected':
      return m('admin.system.connected');
    case 'broker_disconnected':
      return m('admin.system.health.broker_disconnected');
    case 'projections_failed':
      return m('admin.system.health.projections_failed_count', { count: detail.count });
    case 'projections_stalled':
      return m('admin.system.health.projections_stalled_count', { count: detail.count });
    case 'projections_catching_up':
      return m('admin.system.health.projections_catching_up_count', { count: detail.count });
    case 'projections_running':
      return m('admin.system.health.projections_running_count', { count: detail.count });
    case 'workers_failing':
      return m('admin.system.health.workers_failing_count', { count: detail.count });
    case 'workers_unconfirmed':
      return m('admin.system.health.workers_unconfirmed_count', { count: detail.count });
    case 'workers_running':
      return m('admin.system.health.workers_running_count', { count: detail.count });
    case 'storage_used':
      return m('admin.system.health.storage_used', { percent: detail.percent });
    case 'storage_unlimited':
      return m('admin.system.health.storage_unlimited');
    case 'livekit_connected':
      return m('admin.system.health.livekit_connected');
    case 'livekit_unreachable':
      return m('admin.system.health.livekit_unreachable');
    case 'livekit_unauthorized':
      return m('admin.system.health.livekit_unauthorized');
    case 'livekit_error':
      return m('admin.system.health.livekit_error');
    case 'livekit_insecure_url':
      return m('admin.system.health.livekit_insecure_url');
    case 'livekit_webhooks_rejected':
      return m('admin.system.health.livekit_webhooks_rejected');
  }
}
