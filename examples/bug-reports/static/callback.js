/* global URL, location, history, BroadcastChannel, window */
// Remove the query before handing the result to the opener for validation.
const callback = new URL(location.href);
history.replaceState(null, '', location.pathname);
const state = callback.searchParams.get('state');
if (state && callback.pathname === '/servers/callback') {
  const channel = new BroadcastChannel('bug-reports:' + state);
  channel.postMessage(callback.href);
  channel.close();
  window.close();
}
