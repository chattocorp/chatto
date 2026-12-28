import { validatePassword } from '@chatto/client/auth/passwordPolicy';
import { m } from '$lib/i18n/messages';

/** Translate the shared new-password policy result for form validation. */
function passwordPolicyError(password: string): string | undefined {
  const error = validatePassword(password);
  if (error === 'too_short') return m('common.validation.password_min_bytes');
  if (error === 'too_long') return m('common.validation.password_max');
  return undefined;
}

/**
 * A new password with its confirmation, for every form that sets one.
 * Render it with `NewPasswordFields`. Empty fields show no error, but the
 * password is not `ready` until both are filled and valid.
 */
export class NewPassword {
  #value = $state('');
  #rejection = $state('');
  confirmation = $state('');

  readonly valueError = $derived(
    this.#rejection || (this.#value ? passwordPolicyError(this.#value) : undefined)
  );
  readonly confirmationError = $derived(
    this.confirmation && this.#value !== this.confirmation
      ? m('common.validation.passwords_match')
      : undefined
  );
  /** The first error of the two fields, for a form-level message. */
  readonly error = $derived(this.valueError || this.confirmationError);
  readonly ready = $derived(Boolean(this.#value && this.confirmation && !this.error));

  get value(): string {
    return this.#value;
  }

  set value(value: string) {
    this.#value = value;
    this.#rejection = '';
  }

  /** Show why the server refused the password, until the user changes it. */
  reject(message: string): void {
    this.#rejection = message;
  }

  clear(): void {
    this.value = '';
    this.confirmation = '';
  }
}
