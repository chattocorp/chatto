import type { UpdateUserProfileInput } from '@chatto/client/api/users';
import { DraftField } from '$lib/components/settings/DraftField.svelte';
import { m } from '$lib/i18n/messages';
import {
  validateAndNormalizeBio,
  validateAndNormalizeDisplayName,
  validateAndNormalizeLogin
} from '$lib/validation';

type Profile = { login: string; displayName: string; bio?: string | null };

/** The changed fields to save, or the message for the first invalid field. */
export type ProfileDraftResult =
  { input: UpdateUserProfileInput; error?: undefined } | { input?: undefined; error: string };

/**
 * Edits of the public profile of one account. A pristine field follows a
 * concurrent change, so a save never sends back its stale value. Create it
 * during component initialization, and key the component by account.
 */
export class ProfileDraft {
  readonly login: DraftField<string>;
  readonly displayName: DraftField<string>;
  readonly bio: DraftField<string>;

  readonly #canEditDisplayName: () => boolean;

  /**
   * When `canEditDisplayName` returns false, the draft of the display name is
   * not saved and does not count as a change, so it cannot block other fields.
   */
  constructor(
    read: () => Profile | null | undefined,
    canEditDisplayName: () => boolean = () => true
  ) {
    this.#canEditDisplayName = canEditDisplayName;
    this.login = new DraftField(() => read()?.login ?? '');
    this.displayName = new DraftField(() => read()?.displayName ?? '');
    this.bio = new DraftField(() => read()?.bio ?? '');
  }

  get #displayNameChanged(): boolean {
    return this.#canEditDisplayName() && this.displayName.changed;
  }

  get changed(): boolean {
    return this.login.changed || this.#displayNameChanged || this.bio.changed;
  }

  reset(): void {
    this.login.reset();
    this.displayName.reset();
    this.bio.reset();
  }

  /** Validates and normalizes only the changed fields. */
  validate(): ProfileDraftResult {
    const input: UpdateUserProfileInput = {};
    if (this.#displayNameChanged) {
      const result = validateAndNormalizeDisplayName(this.displayName.value);
      if (result.normalized === undefined) {
        return { error: result.error ?? m('settings.profile.display_name.invalid') };
      }
      input.displayName = result.normalized;
    }
    if (this.login.changed) {
      const result = validateAndNormalizeLogin(this.login.value);
      if (result.normalized === undefined) {
        return { error: result.error ?? m('settings.profile.username.invalid') };
      }
      input.login = result.normalized;
    }
    if (this.bio.changed) {
      const result = validateAndNormalizeBio(this.bio.value);
      if (result.normalized === undefined) {
        return { error: result.error ?? m('settings.profile.save_failed') };
      }
      input.bio = result.normalized;
    }
    return { input };
  }
}
