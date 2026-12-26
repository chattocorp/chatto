import { m } from '$lib/i18n/messages';
import type { HealthStatus } from './systemHealth';

/** Shared indicators for Overview and the LiveKit configuration checks. */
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
