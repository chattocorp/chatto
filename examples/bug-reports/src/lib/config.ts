/** Only build settings select the server and the destination of a report. */
export const serverOrigin = new URL(
  import.meta.env.PUBLIC_CHATTO_SERVER || 'https://chat.chatto.run'
).origin;
export const serverName = new URL(serverOrigin).host;
export const roomName = import.meta.env.PUBLIC_CHATTO_ROOM || 'bug-reports';
export const botName = import.meta.env.PUBLIC_CHATTO_BOT || 'ChattoBot';
export const appOrigin = import.meta.env.PUBLIC_APP_ORIGIN || 'http://localhost';
