import { describe, expect, it } from 'vitest';

import type { HealthCheck } from './systemHealth';
import { systemSectionStatus } from './systemSections';

function check(id: HealthCheck['id'], status: HealthCheck['status']): HealthCheck {
  return { id, status, detail: { kind: 'unavailable' } };
}

describe('systemSectionStatus', () => {
  it('returns the most severe status of the checks that the section explains', () => {
    const checks = [check('broker', 'warning'), check('workers', 'critical')];
    expect(systemSectionStatus(checks, 'diagnostics')).toBe('critical');
    expect(systemSectionStatus([check('projections', 'warning')], 'diagnostics')).toBe('warning');
  });

  it('ignores checks of other sections and checks without a problem', () => {
    const checks = [check('projections', 'critical'), check('workers', 'ok')];
    expect(systemSectionStatus(checks, 'resources')).toBeNull();
    expect(systemSectionStatus([check('voice_calls', 'unknown')], 'diagnostics')).toBeNull();
  });
});
