/**
 * Unit tests must not reach the network. Each request that a test does not
 * stub fails immediately, as a request to an unreachable server fails. Thus,
 * a result does not depend on the network of the test machine, and no request
 * can complete after its test.
 */
globalThis.fetch = async () => {
  throw new TypeError('fetch failed: unit tests do not use the network');
};
