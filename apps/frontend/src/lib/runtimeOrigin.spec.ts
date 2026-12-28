import { Capacitor } from '@capacitor/core';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { originCanHostServer } from './runtimeOrigin';

describe('originCanHostServer', () => {
  afterEach(() => vi.restoreAllMocks());

  it('accepts HTTP and HTTPS origins in a browser', () => {
    vi.spyOn(Capacitor, 'isNativePlatform').mockReturnValue(false);
    expect(originCanHostServer({ protocol: 'https:' })).toBe(true);
    expect(originCanHostServer({ protocol: 'http:' })).toBe(true);
    expect(originCanHostServer({ protocol: 'capacitor:' })).toBe(false);
  });

  it('rejects the HTTPS origin of a native shell', () => {
    vi.spyOn(Capacitor, 'isNativePlatform').mockReturnValue(true);
    expect(originCanHostServer({ protocol: 'https:' })).toBe(false);
  });
});
