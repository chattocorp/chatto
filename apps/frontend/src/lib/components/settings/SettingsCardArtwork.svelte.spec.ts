import { beforeAll, describe, expect, it } from 'vitest';
import { render } from 'vitest-browser-svelte';
import { NO_SERVER_PERMISSIONS, type ServerPermissions } from '@chatto/client/server/permissions';
import { getAdminNavItems } from '$lib/components/chat/adminNav';
import { loadLocaleMessages } from '$lib/i18n/messages';
import { getSettingsNavGroups } from '$lib/navigation/settingsNav';
import DestinationCard from './DestinationCard.svelte';
import SettingsCardArtwork from './SettingsCardArtwork.svelte';

beforeAll(() => loadLocaleMessages('en-GB'));

describe('SettingsCardArtwork', () => {
  it('draws a scene for each settings destination', () => {
    const permissions = Object.fromEntries(
      Object.keys(NO_SERVER_PERMISSIONS).map((name) => [name, true])
    ) as unknown as ServerPermissions;
    // Only Overview cards have a description. Actions such as signing out do not.
    const destinations = getSettingsNavGroups({
      serverId: 'local',
      serverSegment: '-',
      managementNavItems: getAdminNavItems({ serverSegment: '-', permissions })
    })
      .flatMap((group) => group.items)
      .filter((item) => item.description);
    expect(destinations.map((item) => item.label)).toEqual(
      expect.arrayContaining(['Keyboard shortcuts', 'Roles', 'Jobs'])
    );

    const empty = destinations.filter(async ({ href, icon }) => {
      const { container } = await render(SettingsCardArtwork, { href, icon });
      return !container.querySelector('[aria-hidden="true"] > div > * > *');
    });
    expect(empty.map((item) => item.label)).toEqual([]);
  });

  it.each(['composer', 'shortcuts'])(
    'keeps the %s scene still until the card is hovered',
    async (kind) => {
      const { container } = await render(DestinationCard, {
        href: `/chat/preferences/${kind}`,
        icon: '',
        label: kind
      });
      const moving = [...container.querySelectorAll('.send, .press')];
      expect(moving).toHaveLength(1);
      expect(getComputedStyle(moving[0]).animationName).toBe('none');
    }
  );
});
