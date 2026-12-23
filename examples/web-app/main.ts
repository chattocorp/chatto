import { createClient } from '@chatto/client';
import { createBrowserAuth, OAuthPopupError } from '@chatto/client/auth/browser';
import { RoomKind } from '@chatto/client/api/roomDirectory';
import { effect, signal } from '@chatto/client/reactivity';
import type { settings } from './config';

declare const __CONFIG__: Omit<ReturnType<typeof settings>, 'metadata'>;
const { appOrigin, auth: options } = __CONFIG__;
const status = document.querySelector('#status')!;
const message = document.querySelector('#message')!;
const button = (id: string) => document.querySelector<HTMLButtonElement>('#' + id)!;
const search = document.querySelector('input')!;
const rooms = document.querySelector('ul')!;
const query = signal('');
search.oninput = () => query.set(search.value.trim().toLowerCase());

if (location.origin !== appOrigin) {
  status.textContent = 'Open Room Finder at ' + appOrigin;
} else {
  start();
}

function start() {
  const client = createClient({ storage: 'device' });
  const auth = createBrowserAuth(client, options);
  client.start();
  const host = new URL(options.serverUrl).host;
  document.querySelector('#host')!.textContent = host;
  const name = document.querySelector('#name')!;
  name.textContent = host;

  // Do not await discovery in a click handler. The popup needs the user gesture.
  async function enter(signup = false, providerId?: string) {
    message.textContent = '';
    try {
      if (signup) await auth.signUp();
      else await auth.signIn({ providerId });
    } catch (error) {
      if (error instanceof OAuthPopupError) {
        if (error.reason === 'cancelled') return;
        if (error.reason === 'blocked') {
          message.textContent = 'Allow popups for this site and try again.';
          return;
        }
        switch (error.code) {
          case 'access-denied':
            message.textContent = 'Access was denied. Sign in again to retry.';
            return;
          case 'timeout':
            message.textContent = 'Sign-in timed out. Start again.';
            return;
          case 'discovery-failed':
            message.textContent = 'Could not reach Chatto. Check your connection and try again.';
            return;
        }
      }
      message.textContent = 'Could not sign in. Try again.';
    }
  }
  button('login').onclick = () => enter();
  button('signup').onclick = () => enter(true);
  button('cancel').onclick = () => auth.cancel();
  button('logout').onclick = async () => {
    message.textContent = '';
    try {
      const { revoked } = await auth.signOut();
      if (!revoked) message.textContent = 'Signed out here. The server did not confirm sign-out.';
    } catch {
      message.textContent = 'Could not sign out. Try again.';
    }
  };

  const retry = button('retry');
  async function loadOptions() {
    retry.hidden = true;
    try {
      const info = await auth.discover();
      const providers = document.querySelector('#providers')!;
      providers.replaceChildren();
      name.textContent = info.name;
      button('signup').hidden = !info.directRegistrationEnabled;
      document.querySelector<HTMLElement>('#invite')!.hidden =
        info.accountCreationPolicy !== 'invite_only';
      for (const provider of info.authProviders) {
        const action = document.createElement('button');
        action.textContent = 'Continue with ' + provider.label;
        action.onclick = () => enter(false, provider.id);
        providers.append(action);
      }
    } catch {
      retry.hidden = false;
    }
  }
  retry.onclick = loadOptions;
  void loadOptions();

  auth.subscribe((state) => {
    const restoring = state.status === 'restoring';
    const pending = state.signingIn || state.signingOut;
    document.querySelector<HTMLElement>('#welcome')!.hidden =
      !!state.server || restoring || pending;
    document.querySelector('footer')!.hidden = state.status === 'signed-out' || state.signingIn;
    button('logout').disabled = state.signingOut;
    button('cancel').hidden = !state.signingIn;
    document.querySelector('#user')!.textContent =
      state.user?.displayName || state.user?.login || '';
    status.textContent = state.signingIn
      ? 'Continue in the sign-in window.'
      : state.signingOut
        ? 'Signing out…'
        : restoring
          ? state.error
            ? 'Cannot reach the server. Retrying…'
            : 'Restoring your session…'
          : state.status === 'reauthentication-required'
            ? 'Your session expired. Sign in again.'
            : '';
    if (!state.server) {
      search.value = '';
      query.set('');
    }
  });

  // Read the current store in the effect. Session changes replace it.
  const stop = effect(() => {
    const server = auth.server;
    document.querySelector<HTMLElement>('#directory')!.hidden = !server;
    rooms.replaceChildren();
    const count = document.querySelector('#count')!;
    count.textContent = '';
    if (!server) return;
    if (server.realtimeUnsupported || server.roomList.isLoading) {
      count.textContent = server.realtimeUnsupported
        ? 'This server does not support live updates.'
        : 'Loading rooms…';
      return;
    }
    const filter = query.get();
    const visible = server.roomList.rooms.filter(
      (room) =>
        room.type === RoomKind.CHANNEL &&
        !room.isConversation &&
        room.name.toLowerCase().includes(filter)
    );
    count.textContent = visible.length
      ? visible.length + (visible.length === 1 ? ' room' : ' rooms')
      : filter
        ? 'No matching rooms.'
        : 'No rooms available.';
    for (const room of visible) {
      const row = document.createElement('li');
      const label = document.createElement('strong');
      label.textContent = room.name;
      const access = document.createElement('small');
      access.textContent = room.isPrivate ? 'Private' : 'Public';
      row.append(label, access);
      rooms.append(row);
    }
  });
  import.meta.hot?.dispose(() => {
    stop();
    auth.dispose();
    client.close();
  });
}
