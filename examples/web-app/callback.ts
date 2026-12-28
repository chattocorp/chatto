import { completeBrowserAuthCallback } from '@chatto/client/auth/browserCallback';

// This window only delivers the response. The opener owns the session.
const hint = document.querySelector('p')!;
try {
  const result = await completeBrowserAuthCallback();
  if (result !== 'launched') hint.textContent = 'You can close this window.';
} catch {
  hint.textContent = 'Sign-in failed. Close this window and try again.';
}
