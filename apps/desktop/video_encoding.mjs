/**
 * Chromium features that offer a hardware encoder for H.264 Constrained
 * Baseline, the H.264 profile that LiveKit negotiates. Chromium turns both off
 * by default. Without them, H.264 uses the OpenH264 software encoder, and the
 * frontend keeps screen shares on VP8. macOS Chromium has no such encoder;
 * Chatto Desktop on macOS uses its native publisher instead.
 */
const hardwareH264Features = Object.freeze({
  win32: ['PlatformH264CbpEncoding'],
  linux: ['AcceleratedVideoEncoder']
});

/**
 * Enable hardware H.264 encoding for WebRTC. Call before the app is ready.
 * Keeps features that the user already enabled on the command line.
 */
export function enableHardwareVideoEncoding(commandLine, platform = process.platform) {
  const features = hardwareH264Features[platform];
  if (!features) return;
  const existing = commandLine.getSwitchValue('enable-features');
  const enabled = new Set(existing ? existing.split(',') : []);
  for (const feature of features) enabled.add(feature);
  commandLine.appendSwitch('enable-features', [...enabled].join(','));
}
