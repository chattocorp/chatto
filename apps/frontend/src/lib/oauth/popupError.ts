import type { CallbackRegistrationFailure } from '$lib/desktop/bridge';
import { m } from '$lib/i18n/messages';

import { OAuthPopupError } from '@chatto/client/auth/oauthPopup';
export { OAuthPopupError };

/** Platform recovery instructions belong to this frontend. */
export class DesktopCallbackError extends Error {
  constructor(readonly reason: CallbackRegistrationFailure) {
    super('Cannot register the Desktop sign-in callback.');
  }
}

/** Return safe UI feedback, or an empty string when the person closed the window. */
export function popupErrorMessage(error: unknown, fallback: string): string {
  if (error instanceof OAuthPopupError || error instanceof DesktopCallbackError) {
    if (error.reason === 'cancelled') return '';
    if (error.reason === 'install-in-applications')
      return m('auth.desktop.install_in_applications');
    if (error.reason === 'missing-xdg-mime') return m('auth.desktop.missing_xdg_mime');
    if (error.reason === 'callback-registration') return m('auth.desktop.callback_registration');
    if (error.reason === 'blocked') return m('auth.popup.blocked');
  }
  return fallback;
}
