// SPDX-FileCopyrightText: 2026 ChattoCorp GmbH
// SPDX-License-Identifier: Apache-2.0

const { contextBridge, ipcRenderer, webFrame } = require('electron');

// These listeners belong to this document. Cancel both halves of a side-button
// click so Chromium cannot also navigate on release.
function handleMouseNavigation(event) {
  if (event.button !== 3 && event.button !== 4) return;
  event.preventDefault();
  event.stopImmediatePropagation();
  if (event.type !== 'mousedown') return;
  if (event.button === 3) window.history.back();
  else window.history.forward();
}

window.addEventListener('mousedown', handleMouseNavigation, true);
window.addEventListener('mouseup', handleMouseNavigation, true);

// Mouse drivers can send navigation shortcuts instead of raw button events.
window.addEventListener(
  'keydown',
  (event) => {
    if (event.shiftKey || event.ctrlKey) return;
    const macShortcut = process.platform === 'darwin' && event.metaKey && !event.altKey;
    const altShortcut = process.platform !== 'darwin' && event.altKey && !event.metaKey;
    const back = (macShortcut && event.key === '[') || (altShortcut && event.key === 'ArrowLeft');
    const forward =
      (macShortcut && event.key === ']') || (altShortcut && event.key === 'ArrowRight');
    if (!back && !forward) return;
    event.preventDefault();
    event.stopImmediatePropagation();
    if (back) window.history.back();
    else window.history.forward();
  },
  true
);

const gameCaptureListSourcesChannel = 'chatto:game-capture:list-sources';
const gameCaptureCancelListSourcesChannel = 'chatto:game-capture:cancel-list-sources';
const gameCaptureStartChannel = 'chatto:game-capture:start';
const gameCapturePublisherChannel = 'chatto:game-capture:publisher';

ipcRenderer.on(gameCapturePublisherChannel, (event, message) => {
  if (typeof message?.requestId !== 'string' || event.ports.length !== 1) return;
  window.postMessage(
    { type: gameCapturePublisherChannel, requestId: message.requestId },
    window.origin,
    event.ports
  );
});

contextBridge.exposeInMainWorld(
  'chattoDesktop',
  Object.freeze({
    windowButtons:
      process.platform === 'darwin'
        ? Object.freeze({
            // Leave four points above and below the 14-point AppKit buttons.
            minimumHeaderHeight: () => 22 / webFrame.getZoomFactor(),
            alignToHeader: (cssHeight) => {
              if (Number.isFinite(cssHeight)) {
                ipcRenderer.send(
                  'chatto:window-buttons:header-height',
                  cssHeight * webFrame.getZoomFactor()
                );
              }
            }
          })
        : undefined,
    pushToTalk: Object.freeze({
      set: (chord, token) => ipcRenderer.invoke('chatto:ptt:set', chord, token),
      onEdge: (callback) => {
        const listener = (_event, token, edge) => callback(token, edge);
        ipcRenderer.on('chatto:ptt:edge', listener);
        return () => ipcRenderer.removeListener('chatto:ptt:edge', listener);
      }
    }),
    muteShortcut: Object.freeze({
      available: (chord) => ipcRenderer.invoke('chatto:mute-shortcut:available', chord),
      set: (chord, token) => ipcRenderer.invoke('chatto:mute-shortcut:set', chord, token),
      onPress: (callback) => {
        const listener = (_event, token) => callback(token);
        ipcRenderer.on('chatto:mute-shortcut:pressed', listener);
        return () => ipcRenderer.removeListener('chatto:mute-shortcut:pressed', listener);
      }
    }),
    updates: Object.freeze({
      getStatus: () => ipcRenderer.invoke('chatto:updates:status'),
      check: () => ipcRenderer.invoke('chatto:updates:check'),
      setPreference: (key, value) =>
        ipcRenderer.invoke('chatto:updates:preference', { key, value }),
      install: () => ipcRenderer.invoke('chatto:updates:install'),
      onStatus: (callback) => {
        const listener = (_event, state) => callback(state);
        ipcRenderer.on('chatto:updates:changed', listener);
        return () => ipcRenderer.removeListener('chatto:updates:changed', listener);
      }
    }),
    notifications: Object.freeze({
      show: (request) =>
        ipcRenderer.invoke('chatto:notifications:show', {
          id: request?.id,
          title: request?.title,
          body: request?.body
        }),
      clear: (ids) => ipcRenderer.send('chatto:notifications:clear', ids),
      onClick: (callback) => {
        const listener = (_event, id) => {
          if (typeof id === 'string') callback(id);
        };
        ipcRenderer.on('chatto:notifications:click', listener);
        return () => ipcRenderer.removeListener('chatto:notifications:click', listener);
      }
    }),
    onAuthorizationWindowClosed: (callback) => {
      const listener = (_event, frameName) => callback(frameName);
      ipcRenderer.on('chatto:authorization:closed', listener);
      return () => ipcRenderer.removeListener('chatto:authorization:closed', listener);
    },
    browserAuthorization: process.argv.includes('--chatto-browser-authorization')
      ? Object.freeze({
          start: (origin, url) => ipcRenderer.invoke('chatto:authorization:start', origin, url),
          cancel: (state) => ipcRenderer.send('chatto:authorization:cancel', state)
        })
      : undefined,
    passwordLogin: (request) =>
      ipcRenderer.invoke('chatto:password-login', {
        serverUrl: request?.serverUrl,
        identifier: request?.identifier,
        password: request?.password
      }),
    screenShare: process.argv.includes('--chatto-native-screen-share')
      ? Object.freeze({
          listSources: () => {
            if (!navigator.userActivation?.isActive) {
              return Promise.reject(new Error('Native screen sharing requires a user gesture.'));
            }
            return ipcRenderer.invoke(gameCaptureListSourcesChannel);
          },
          cancelSourceList: () => ipcRenderer.send(gameCaptureCancelListSourcesChannel),
          startPublisher: (request) => {
            const requestId = crypto.randomUUID();
            ipcRenderer.send(gameCaptureStartChannel, {
              sourceId: request?.sourceId,
              livekitUrl: request?.livekitUrl,
              token: request?.token,
              e2eeKey: request?.e2eeKey,
              requestId
            });
            return requestId;
          }
        })
      : undefined
  })
);
