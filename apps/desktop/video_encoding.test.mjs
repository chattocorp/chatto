import assert from 'node:assert/strict';
import test from 'node:test';
import { enableHardwareVideoEncoding } from './video_encoding.mjs';

/** Record switches like Electron's command line. */
function commandLine(initial = '') {
  const switches = new Map(initial ? [['enable-features', initial]] : []);
  return {
    switches,
    getSwitchValue: (name) => switches.get(name) ?? '',
    appendSwitch: (name, value) => switches.set(name, value)
  };
}

test('enables the hardware H.264 encoder feature on Windows and Linux', () => {
  for (const [platform, feature] of [
    ['win32', 'PlatformH264CbpEncoding'],
    ['linux', 'AcceleratedVideoEncoder']
  ]) {
    const line = commandLine();
    enableHardwareVideoEncoding(line, platform);
    assert.equal(line.switches.get('enable-features'), feature);
  }
});

test('keeps user features and does not repeat them', () => {
  const line = commandLine('Foo,AcceleratedVideoEncoder');
  enableHardwareVideoEncoding(line, 'linux');
  assert.equal(line.switches.get('enable-features'), 'Foo,AcceleratedVideoEncoder');
});

test('changes nothing on macOS', () => {
  const line = commandLine();
  enableHardwareVideoEncoding(line, 'darwin');
  assert.deepEqual([...line.switches], []);
});
