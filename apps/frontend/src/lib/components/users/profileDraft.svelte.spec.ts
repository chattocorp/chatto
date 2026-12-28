import { flushSync } from 'svelte';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { loadLocaleMessages } from '$lib/i18n/messages';
import { ProfileDraft } from './profileDraft.svelte';

describe('ProfileDraft', () => {
  let profile = $state({ login: 'alice', displayName: 'Alice', bio: null as string | null });
  let canEditDisplayName = $state(true);
  let draft: ProfileDraft;
  let stop: () => void;

  beforeEach(async () => {
    await loadLocaleMessages('en-GB');
    profile = { login: 'alice', displayName: 'Alice', bio: null };
    canEditDisplayName = true;
    stop = $effect.root(() => {
      draft = new ProfileDraft(
        () => profile,
        () => canEditDisplayName
      );
    });
    flushSync();
  });

  afterEach(() => stop());

  it('returns only the changed fields in normalized form', () => {
    expect(draft.changed).toBe(false);
    expect(draft.validate()).toEqual({ input: {} });
    draft.displayName.value = '  Ada  ';
    draft.bio.value = ' Engines ';
    expect(draft.changed).toBe(true);
    expect(draft.validate()).toEqual({ input: { displayName: 'Ada', bio: 'Engines' } });
  });

  it('sends an empty bio when the user clears it', () => {
    profile = { ...profile, bio: 'Old text' };
    flushSync();
    draft.bio.value = '';
    expect(draft.validate()).toEqual({ input: { bio: '' } });
  });

  it.each([
    ['displayName', 'John\u200BDoe'],
    ['login', '-alice'],
    ['bio', 'a'.repeat(1001)]
  ] as const)('returns a message for an invalid %s', (field, value) => {
    draft[field].value = value;
    const result = draft.validate();
    expect(result.input).toBeUndefined();
    expect(result.error).toBeTruthy();
  });

  it('does not send back an untouched field that changed elsewhere', () => {
    draft.displayName.value = 'Ada';
    profile = { ...profile, login: 'alice2' };
    flushSync();
    expect(draft.login.value).toBe('alice2');
    expect(draft.validate()).toEqual({ input: { displayName: 'Ada' } });
  });

  it('ignores the display name while it cannot be edited', () => {
    draft.displayName.value = 'John\u200BDoe';
    canEditDisplayName = false;
    expect(draft.changed).toBe(false);
    draft.login.value = 'alice2';
    expect(draft.validate()).toEqual({ input: { login: 'alice2' } });
  });

  it('restores the saved values on reset', () => {
    draft.login.value = 'alice2';
    draft.displayName.value = 'Ada';
    draft.bio.value = 'Text';
    draft.reset();
    expect(draft.changed).toBe(false);
    expect(draft.login.value).toBe('alice');
  });
});
