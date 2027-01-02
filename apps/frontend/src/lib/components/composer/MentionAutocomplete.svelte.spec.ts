import { PresenceStatus } from '@chatto/api-types/api/v1/presence_pb';
import { describe, it, expect, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import { flushSync } from 'svelte';
import MentionAutocomplete from './MentionAutocomplete.svelte';
import type { RoomMember } from '$lib/state/room';

vi.mock('$lib/state/userProfiles.svelte', () => ({
  getLiveBotOwnerUserId: (_userId: string, fallback: string | null) => fallback,
  getLiveBio: () => null,
  getLiveTimezone: () => null,
  getLiveAvatarUrl: (_userId: string, fallback: string | null) => fallback,
  getLiveAvatarUrlLarge: (_userId: string, fallback: string | null) => fallback,
  isCustomStatusActive: (status: unknown) => !!status,
  getLiveCustomStatus: (_userId: string, fallback: unknown) => fallback
}));

function member(login: string, displayName?: string, deleted = false): RoomMember {
  return {
    id: `u_${login}`,
    login,
    displayName: displayName ?? login,
    deleted,
    avatarUrl: null,
    presenceStatus: PresenceStatus.OFFLINE
  };
}

function renderAutocomplete(props: {
  query: string;
  members: RoomMember[];
  roles?: { name: string; isSystem?: boolean; position?: number; pingable?: boolean }[];
  prioritizedUserIds?: ReadonlySet<string>;
  onSelect?: (login: string, key: string) => void;
  onClose?: () => void;
}) {
  return render(MentionAutocomplete, {
    props: {
      query: props.query,
      members: props.members,
      roles: props.roles ?? [],
      prioritizedUserIds: props.prioritizedUserIds,
      onSelect: props.onSelect ?? (() => {}),
      onClose: props.onClose ?? (() => {})
    }
  });
}

function visibleLogins(container: HTMLElement): string[] {
  return Array.from(container.querySelectorAll('bdi[dir="ltr"]'))
    .map((s) => s.textContent ?? '')
    .filter((t) => t.startsWith('@'))
    .map((t) => t.slice(1));
}

function activeLogin(container: HTMLElement): string | null {
  const active = container.querySelector('.menu-item-active');
  if (!active) return null;
  const span = Array.from(active.querySelectorAll('bdi[dir="ltr"]'))
    .map((s) => s.textContent ?? '')
    .find((t) => t.startsWith('@'));
  return span ? span.slice(1) : null;
}

describe('MentionAutocomplete', () => {
  describe('filtering', () => {
    it('renders nothing when no members match', async () => {
      const { container } = await renderAutocomplete({
        query: 'zzznomatch',
        members: [member('alice'), member('bob')]
      });
      expect(container.querySelector('[data-testid="mention-autocomplete"]')).toBeNull();
    });

    it('renders members whose login fuzzy-matches the query', async () => {
      const { container } = await renderAutocomplete({
        query: 'ali',
        members: [member('alice'), member('bob'), member('charlie')]
      });
      expect(visibleLogins(container)).toContain('alice');
      expect(visibleLogins(container)).not.toContain('bob');
    });

    it('matches on display name as well as login', async () => {
      const { container } = await renderAutocomplete({
        query: 'wonder',
        members: [member('alice', 'Alice Wonderland'), member('bob', 'Bob Smith')]
      });
      expect(visibleLogins(container)).toEqual(['alice']);
      expect(container.querySelector('span > bdi:not([dir])')?.textContent).toBe(
        'Alice Wonderland'
      );
    });

    it('marks bot mention targets beside their names', async () => {
      const bot = { ...member('helper_bot', 'Helper Bot'), isBot: true };
      const { container } = await renderAutocomplete({ query: 'helper', members: [bot] });

      expect(visibleLogins(container)).toEqual(['helper_bot']);
      expect(container.querySelector('[data-testid="bot-badge"]')?.textContent).toBe('BOT');
    });

    it('does not render deleted members as mention targets', async () => {
      const { container } = await renderAutocomplete({
        query: 'deleted',
        members: [member('', 'Deleted User', true), member('deleted-alice', 'Deleted Alice', true)]
      });
      expect(container.querySelector('[data-testid="mention-autocomplete"]')).toBeNull();
    });

    it('includes every fuzzy match beyond the first ten results', async () => {
      const members = Array.from({ length: 20 }, (_, i) => member('user' + i, 'User ' + i));
      const { container } = await renderAutocomplete({ query: 'usr', members });
      expect(visibleLogins(container)).toHaveLength(20);
    });

    it('orders results by descending fuzzy score (exact match first)', async () => {
      const { container } = await renderAutocomplete({
        query: 'al',
        members: [member('alistair'), member('al'), member('aldous')]
      });
      const order = visibleLogins(container);
      expect(order[0]).toBe('al'); // exact match wins
    });

    it('lists prioritized users, such as thread participants, first', async () => {
      const { container } = await renderAutocomplete({
        query: 'cha',
        members: [member('chaz6'), member('chatto'), member('chatto_bot', 'ChattoBot')],
        prioritizedUserIds: new Set(['u_chatto_bot'])
      });
      expect(visibleLogins(container)).toEqual(['chatto_bot', 'chaz6', 'chatto']);
      expect(activeLogin(container)).toBe('chatto_bot');
    });

    it('includes virtual mention handles and pingable role names', async () => {
      const { container } = await renderAutocomplete({
        query: 'he',
        members: [],
        roles: [
          { name: 'helpdesk', pingable: true },
          { name: 'helpdesk-quiet', pingable: false },
          { name: 'everyone', pingable: true }
        ]
      });
      const order = visibleLogins(container);
      expect(order).toContain('here');
      expect(order).toContain('helpdesk');
      expect(order).not.toContain('helpdesk-quiet');
      expect(order).not.toContain('everyone');
    });

    it('ranks by max(loginScore, displayScore): a strong displayName match beats a weak login match', async () => {
      // m1's login contains "alpha" deep in the string (low score), but its
      // displayName is an *exact* match (highest possible score).
      // m2's login is a prefix match (decent score), displayName doesn't match.
      // If the component used only loginScore, m2 would rank above m1.
      // With Math.max(login, display), m1 must come first.
      const m1 = member('zzz_alpha_user', 'alpha');
      const m2 = member('alphaa', 'zzz');
      const { container } = await renderAutocomplete({
        query: 'alpha',
        members: [m2, m1]
      });
      const order = visibleLogins(container);
      expect(order[0]).toBe('zzz_alpha_user');
      expect(order[1]).toBe('alphaa');
    });
  });

  describe('keyboard forwarding', () => {
    it('forwards keydown to the underlying popup and reports it as handled', async () => {
      const { container, component } = await renderAutocomplete({
        query: 'a',
        members: [member('alice'), member('amos')]
      });
      const ev = new KeyboardEvent('keydown', { key: 'ArrowDown', cancelable: true });
      const handled = component.handleKeyDown(ev);
      flushSync();
      expect(handled).toBe(true);
      expect(activeLogin(container)).not.toBeNull();
    });

    it('returns false when there are no items to navigate', async () => {
      const { component } = await renderAutocomplete({
        query: 'zzz',
        members: [member('alice')]
      });
      const ev = new KeyboardEvent('keydown', { key: 'ArrowDown', cancelable: true });
      expect(component.handleKeyDown(ev)).toBe(false);
    });

    it('Tab confirms the highlighted member among multiple matches', async () => {
      const onSelect = vi.fn();
      const { component } = await renderAutocomplete({
        query: '',
        members: [member('alice'), member('bob')],
        onSelect
      });
      component.handleKeyDown(new KeyboardEvent('keydown', { key: 'ArrowDown' }));
      component.handleKeyDown(new KeyboardEvent('keydown', { key: 'Tab', cancelable: true }));
      expect(onSelect).toHaveBeenCalledWith('bob', 'Tab');
    });

    it('Enter forwards the selection key', async () => {
      const onSelect = vi.fn();
      const { component } = await renderAutocomplete({
        query: 'al',
        members: [member('alice')],
        onSelect
      });
      const ev = new KeyboardEvent('keydown', { key: 'Enter', cancelable: true });
      const handled = component.handleKeyDown(ev);
      expect(handled).toBe(true);
      expect(ev.defaultPrevented).toBe(true);
      expect(onSelect).toHaveBeenCalledWith('alice', 'Enter');
    });

    it('Escape calls onClose', async () => {
      const onClose = vi.fn();
      const { component } = await renderAutocomplete({
        query: 'al',
        members: [member('alice')],
        onClose
      });
      component.handleKeyDown(new KeyboardEvent('keydown', { key: 'Escape', cancelable: true }));
      expect(onClose).toHaveBeenCalledOnce();
    });
  });

  describe('selection', () => {
    it('clicking a result forwards the click selection', async () => {
      const onSelect = vi.fn();
      const { container } = await renderAutocomplete({
        query: 'al',
        members: [member('alice'), member('aldous')],
        onSelect
      });
      const buttons = container.querySelectorAll('button');
      (buttons[0] as HTMLButtonElement).click();
      // Pointer selection keeps its own insertion policy.
      expect(onSelect).toHaveBeenCalledTimes(1);
      const [, key] = onSelect.mock.calls[0];
      expect(key).toBe('click');
    });
  });
});
