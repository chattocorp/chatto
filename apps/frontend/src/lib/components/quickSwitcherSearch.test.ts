import { describe, it, expect } from 'vitest';
import { EXACT_MATCH_SCORE } from '$lib/fuzzyMatch';
import {
  scoreItem,
  discoverRooms,
  indexDirectories,
  type SwitcherDirectory,
  type Searchable
} from './quickSwitcherSearch';

const generalEng: Searchable = {
  label: 'general',
  detail: 'Engineering',
  serverName: 'Work'
};

const generalChatto: Searchable = {
  label: 'general',
  detail: 'Chatto Community',
  serverName: 'Chatto Community'
};

const random: Searchable = {
  label: 'random',
  detail: 'Engineering',
  serverName: 'Work'
};

describe('scoreItem', () => {
  it('scores a hyphenated name as one ordered token', () => {
    expect(scoreItem('design-critique', { ...random, label: 'design-critique' })).toBe(
      EXACT_MATCH_SCORE
    );
    expect(scoreItem('design-critique', { ...random, label: 'critique-design' })).toBeNull();
  });

  it('preserves exact matches for logins with underscores', () => {
    expect(scoreItem('dev_ops', { ...random, searchTerms: ['dev_ops'] })).toBe(EXACT_MATCH_SCORE);
  });

  it('returns null for an empty query', () => {
    expect(scoreItem('', generalEng)).toBeNull();
    expect(scoreItem('   ', generalEng)).toBeNull();
  });

  it('matches a single token against the label', () => {
    expect(scoreItem('general', generalEng)).not.toBeNull();
    expect(scoreItem('general', random)).toBeNull();
  });

  it('matches a single token against the space name (detail)', () => {
    expect(scoreItem('engineering', generalEng)).not.toBeNull();
  });

  it('matches a single token against the instance name', () => {
    expect(scoreItem('chatto', generalChatto)).not.toBeNull();
  });

  it('requires every token to match somewhere', () => {
    expect(scoreItem('general xyz', generalChatto)).toBeNull();
  });

  it('matches multi-token query across label and detail/instance', () => {
    // The motivating case: "general chatto" should match the room in
    // Chatto Community but not the one in Engineering / Work.
    expect(scoreItem('general chatto', generalChatto)).not.toBeNull();
    expect(scoreItem('general chatto', generalEng)).toBeNull();
  });

  it('is order-independent across tokens', () => {
    const forward = scoreItem('general chatto', generalChatto);
    const reverse = scoreItem('chatto general', generalChatto);
    expect(forward).not.toBeNull();
    expect(reverse).not.toBeNull();
    // Same tokens, same per-token best — total should match.
    expect(forward).toBe(reverse);
  });

  it('ranks label hits above detail hits above instance hits', () => {
    const labelHit: Searchable = { label: 'foo', detail: 'bar', serverName: 'baz' };
    const detailHit: Searchable = { label: 'bar', detail: 'foo', serverName: 'baz' };
    const serverHit: Searchable = { label: 'bar', detail: 'baz', serverName: 'foo' };

    const labelScore = scoreItem('foo', labelHit)!;
    const detailScore = scoreItem('foo', detailHit)!;
    const serverScore = scoreItem('foo', serverHit)!;

    expect(labelScore).toBeGreaterThan(detailScore);
    expect(detailScore).toBeGreaterThan(serverScore);
  });

  it('a label match beats a detail-only match for tie-breaking similar items', () => {
    // generalEng (label "general") vs generalChatto (label "general"); query
    // "general" alone — both match in label, scores equal.
    expect(scoreItem('general', generalEng)).toBe(scoreItem('general', generalChatto));
  });
});

describe('directory suggestions', () => {
  function room(name: string, fields: Partial<SwitcherDirectory['rooms'][number]> = {}) {
    return {
      id: name,
      name,
      archived: false,
      isUniversal: false,
      viewerCanJoinRoom: true,
      viewerIsMember: false,
      ...fields
    };
  }
  function directory(serverId: string, rooms: SwitcherDirectory['rooms'], group = 'Development') {
    return {
      serverId,
      logo: { name: serverId },
      rooms,
      groups: [{ name: group, roomIds: rooms.map((r) => r.id) }]
    };
  }
  function search(
    query: string,
    servers: SwitcherDirectory[],
    current: string | null = 'local',
    listed: { serverId: string; id: string }[] = []
  ) {
    return discoverRooms(
      query,
      indexDirectories(servers),
      current,
      listed,
      new Intl.Collator('en')
    );
  }
  it('folds every fuzzy field, but keeps subsequence matching out of room discovery', () => {
    expect(
      scoreItem('cafe straße Łódź freja', {
        label: 'Café crew',
        serverName: 'Lodz',
        detail: 'STRASSE',
        searchTerms: ['Fréja']
      })
    ).not.toBeNull();
    expect(scoreItem('bakend', { ...random, label: 'backend' })).not.toBeNull();
    expect(search('bakend', [directory('local', [room('backend')])]).suggestions).toEqual([]);
  });
  it('still finds rooms to join by separate words in a hyphenated name', () => {
    const servers = [directory('local', [room('design-critique')])];
    expect(search('design crit', servers).suggestions[0].match.rank).toBe(2);
  });
  it('uses rank before current server, then name, server order and ID, capped at five', () => {
    const servers = [
      directory('first', [room('cafe'), room('cafe a', { id: '2' }), room('cafe a', { id: '1' })]),
      directory('second', [room('cafe a')]),
      directory('local', [room('Café zoo'), room('Café crew'), room('also cafe')])
    ];
    const { suggestions, more } = search('cafe', servers);
    expect(suggestions.map((s) => s.room.id)).toEqual(['cafe', 'Café crew', 'Café zoo', '1', '2']);
    expect(more?.serverId).toBe('local');
    expect(search('cafe', servers, null).more).toBeUndefined();
  });
  it('requires a join action or invitation on an active, non-member, non-Universal channel', () => {
    const servers = [
      directory('local', [
        room('open'),
        room('invited', {
          viewerCanJoinRoom: false,
          viewerInvitation: { id: 'i', senderId: 's', expiresAt: new Date(), viewerCanAccept: true }
        }),
        room('archived', { archived: true }),
        room('universal', { isUniversal: true }),
        room('member', { viewerIsMember: true }),
        room('conversation', { isConversation: true }),
        room('restricted', { viewerCanJoinRoom: false })
      ])
    ];
    const { suggestions } = search('dev', servers);
    expect(suggestions.map((s) => s.room.id)).toEqual(['invited', 'open']);
    expect(suggestions[0].match.group).toEqual([{ start: 0, end: 3 }]);
    for (const text of ['archived', 'conversation', '#', ''])
      expect(search(text, servers).more).toBeUndefined();
  });
  it('offers only additional matches on the target server, including descriptions', () => {
    const servers = [
      directory('local', [
        room('recipes', { description: 'Crème brûlée' }),
        room('crew', { viewerIsMember: true })
      ])
    ];
    expect(search('recipes', servers).more).toBeUndefined();
    expect(
      search('crew', servers, 'local', [{ serverId: 'local', id: 'crew' }]).more
    ).toBeUndefined();
    const { suggestions, more } = search('creme brulee', servers);
    expect(suggestions).toEqual([]);
    expect(more?.serverId).toBe('local');
    expect(search('creme', servers, null).more?.serverId).toBe('local');
    expect(
      search(
        're',
        [directory('remote', [room('red'), room('restricted', { viewerCanJoinRoom: false })])],
        null
      ).more?.serverId
    ).toBe('remote');
  });
  it('uses the first extra directory match only without a current server or suggestion', () => {
    const servers = [
      directory('local', [room('payroll', { viewerIsMember: true })]),
      directory('remote', [room('payroll', { viewerCanJoinRoom: false })]),
      directory('other', [room('recipes', { description: 'payroll' })])
    ];
    const listed = [{ serverId: 'local', id: 'payroll' }];
    expect(search('payroll', servers, null, listed).more?.serverId).toBe('remote');
    expect(search('payroll', servers, 'local', listed).more).toBeUndefined();
    servers.push(directory('suggested', [room('payroll-help')]));
    expect(search('payroll', servers, null, listed).more).toBeUndefined();
  });
});
