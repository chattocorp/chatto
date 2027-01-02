import '../../../app.css';
import { beforeEach, expect, it, vi } from 'vitest';
import { page } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';
import { flushSync } from 'svelte';
import { loadLocaleMessages } from '$lib/i18n/messages';
import { setReactiveLocale } from '$lib/i18n/state.svelte';
import SubjectPermissionsMatrix, { type MatrixData } from './SubjectPermissionsMatrix.svelte';

beforeEach(async () => {
  await page.viewport(1280, 900);
  await loadLocaleMessages('en-GB');
  setReactiveLocale('en-GB');
});

const data: MatrixData = {
  applicablePermissions: ['message.post', 'message.delete'],
  scopes: [
    { id: 'server', label: 'Server', kind: 'SERVER', parentGroupId: '' },
    { id: 'group:general', label: 'General', kind: 'GROUP', parentGroupId: '' }
  ],
  cells: [
    {
      permission: 'message.post',
      scopeId: 'server',
      override: 'ALLOW',
      effective: 'ALLOW'
    },
    {
      permission: 'message.post',
      scopeId: 'group:general',
      override: 'NONE',
      effective: 'ALLOW'
    },
    {
      permission: 'message.delete',
      scopeId: 'server',
      override: 'NONE',
      effective: 'NONE'
    },
    {
      permission: 'message.delete',
      scopeId: 'group:general',
      override: 'DENY',
      effective: 'DENY'
    }
  ]
};

it('highlights the hovered permission row and scope column', async () => {
  const { container } = await render(SubjectPermissionsMatrix, {
    props: { data, onCycle: vi.fn() }
  });
  const intersection = container.querySelector(
    'td[data-scope="group:general"][data-permission="message.post"]'
  ) as HTMLTableCellElement;
  const sameRow = container.querySelector(
    'td[data-scope="server"][data-permission="message.post"]'
  ) as HTMLTableCellElement;
  const sameColumn = container.querySelector(
    'td[data-scope="group:general"][data-permission="message.delete"]'
  ) as HTMLTableCellElement;
  const unrelated = container.querySelector(
    'td[data-scope="server"][data-permission="message.delete"]'
  ) as HTMLTableCellElement;
  const columnHeader = container.querySelector('th[data-scope="group:general"]') as HTMLElement;
  const columnLabel = columnHeader.querySelector('span[title]') as HTMLElement;
  const permissionName = intersection.parentElement!.querySelector(
    '[data-testid="permission-name"]'
  ) as HTMLElement;

  intersection.dispatchEvent(new MouseEvent('mouseenter'));
  flushSync();

  expect(intersection.className).toContain('bg-action/15');
  expect(sameRow.className).toContain('bg-action/8');
  expect(sameColumn.className).toContain('bg-action/8');
  expect(unrelated.className).not.toContain('bg-action/');
  expect(columnHeader.className).toContain('bg-action/10');
  expect(columnLabel.className).toContain('text-action');
  expect(permissionName.className).toContain('text-action');
  expect(getComputedStyle(intersection).backgroundColor).not.toBe(
    getComputedStyle(sameRow).backgroundColor
  );
});

it('mutes only the room headings', async () => {
  const { container } = await render(SubjectPermissionsMatrix, {
    props: {
      data: {
        ...data,
        scopes: [
          ...data.scopes,
          { id: 'dm', label: 'Direct messages', kind: 'DM' as const, parentGroupId: '' },
          { id: 'room:1', label: 'random', kind: 'ROOM' as const, parentGroupId: 'general' }
        ],
        cells: [
          ...data.cells,
          ...['dm', 'room:1'].map((scopeId) => ({
            permission: 'message.post',
            scopeId,
            override: 'NONE' as const,
            effective: 'ALLOW' as const
          }))
        ]
      },
      onCycle: vi.fn()
    }
  });
  const heading = (scope: string) =>
    container.querySelector<HTMLElement>(`th[data-scope="${scope}"] span[title]`)!.className;

  for (const scope of ['server', 'group:general', 'dm']) {
    expect(heading(scope)).toContain('text-text');
  }
  expect(heading('room:1')).toContain('text-muted');
});

it('renders one compact matrix grouped and ordered by internal permission IDs', async () => {
  const { container } = await render(SubjectPermissionsMatrix, {
    props: {
      data: {
        ...data,
        applicablePermissions: ['user.delete-self', 'room.manage', 'server.manage'],
        cells: [
          {
            permission: 'user.delete-self',
            scopeId: 'server',
            override: 'NONE',
            effective: 'NONE'
          },
          {
            permission: 'room.manage',
            scopeId: 'server',
            override: 'NONE',
            effective: 'NONE'
          },
          {
            permission: 'server.manage',
            scopeId: 'server',
            override: 'NONE',
            effective: 'NONE'
          }
        ]
      },
      onCycle: vi.fn()
    }
  });

  expect(container.querySelectorAll('table')).toHaveLength(1);
  expect(container.querySelector('.panel-header')?.textContent).toContain('Permissions');
  expect(container.querySelector('table')?.className).toContain('w-full');
  expect(container.querySelector('.data-table-viewport')?.className).toContain('overflow-x-auto');
  expect(container.querySelector('.data-table-viewport')?.className).not.toContain('max-h-[70dvh]');
  expect(container.querySelector('thead')?.className).not.toContain('sticky');
  expect(container.querySelectorAll('[data-testid="permission-matrix-spacer"]')).toHaveLength(3);
  expect(container.querySelector('thead th:last-child')?.className).toContain('bg-background');
  expect(
    [...container.querySelectorAll('[data-testid="permission-section-divider"]')].map((heading) =>
      heading.textContent?.trim()
    )
  ).toEqual(['Rooms', 'Server', 'Users']);
  expect(
    [...container.querySelectorAll('[data-testid="permission-name"]')].map((row) => row.textContent)
  ).toEqual(['room.manage', 'server.manage', 'user.delete-self']);
  expect(container.querySelector('tbody th[scope="row"]')?.className).toContain('py-0.5');
});

it('filters permission names as the query changes', async () => {
  const { container } = await render(SubjectPermissionsMatrix, {
    props: { data, onCycle: vi.fn() }
  });
  const filter = container.querySelector<HTMLInputElement>('[data-testid="permission-filter"]')!;

  filter.value = 'delete';
  filter.dispatchEvent(new Event('input', { bubbles: true }));
  flushSync();

  expect(
    [...container.querySelectorAll('[data-testid="permission-name"]')].map((row) => row.textContent)
  ).toEqual(['message.delete']);
});

it('visually hides the redundant filter label and focuses the filter with Cmd/Ctrl-/', async () => {
  const { container } = await render(SubjectPermissionsMatrix, {
    props: { data, onCycle: vi.fn() }
  });
  const filter = container.querySelector<HTMLInputElement>('[data-testid="permission-filter"]')!;
  const label = container.querySelector<HTMLLabelElement>('label[for="permission-filter"]')!;
  const shortcut = new KeyboardEvent('keydown', {
    key: '/',
    metaKey: true,
    bubbles: true,
    cancelable: true
  });

  filter.value = 'message';
  filter.dispatchEvent(new Event('input', { bubbles: true }));
  flushSync();
  window.dispatchEvent(shortcut);

  expect(label.className).toContain('sr-only');
  expect(filter.placeholder).toMatch(/(⌘\/|Ctrl-\/)/);
  expect(shortcut.defaultPrevented).toBe(true);
  expect(document.activeElement).toBe(filter);
  expect(filter.selectionStart).toBe(0);
  expect(filter.selectionEnd).toBe(7);
});

it('locks inherited binary grants and only clears direct grants', async () => {
  const onCycle = vi.fn();
  const { container } = await render(SubjectPermissionsMatrix, {
    props: {
      data,
      onCycle,
      decisionMode: 'binary'
    }
  });

  const inheritedAllow = container.querySelector(
    'td[data-scope="group:general"][data-permission="message.post"] button'
  ) as HTMLButtonElement;
  expect(inheritedAllow.querySelector('[class~="bg-success/15"]')).not.toBeNull();
  expect(inheritedAllow.querySelector('[class~="icon-[uil--lock]"]')).not.toBeNull();
  expect(inheritedAllow.disabled).toBe(true);
  inheritedAllow.click();
  expect(onCycle).not.toHaveBeenCalled();

  const directAllow = container.querySelector(
    'td[data-scope="server"][data-permission="message.post"] button'
  ) as HTMLButtonElement;
  directAllow.click();
  expect(onCycle).toHaveBeenLastCalledWith(
    expect.objectContaining({ id: 'server' }),
    'message.post',
    'neutral'
  );

  const legacyDeny = container.querySelector(
    'td[data-scope="group:general"][data-permission="message.delete"] button'
  ) as HTMLButtonElement;
  legacyDeny.click();
  expect(onCycle).toHaveBeenLastCalledWith(
    expect.objectContaining({ id: 'group:general' }),
    'message.delete',
    'neutral'
  );
  expect(container.querySelector('[class~="icon-[uil--times]"]')).toBeNull();
});

it('locks an ungrantable binary permission', async () => {
  const onCycle = vi.fn();
  const { container } = await render(SubjectPermissionsMatrix, {
    props: {
      data: {
        applicablePermissions: ['message.post'],
        scopes: [{ id: 'server', label: 'Server', kind: 'SERVER', parentGroupId: '' }],
        cells: [
          {
            permission: 'message.post',
            scopeId: 'server',
            override: 'NONE',
            effective: 'NONE',
            allowPermitted: false
          }
        ]
      },
      onCycle,
      decisionMode: 'binary'
    }
  });
  const button = container.querySelector(
    'button[aria-label^="message.post is"]'
  ) as HTMLButtonElement;

  expect(button.disabled).toBe(true);
  expect(button.className).toContain('cursor-not-allowed');
  expect(button.className).not.toContain('cursor-pointer');
  expect(button.firstElementChild!.className).not.toContain('hover:');
  expect(button.querySelector('[class~="icon-[uil--lock]"]')).not.toBeNull();
  expect(button.querySelector('[class~="icon-[uil--exclamation-triangle]"]')).toBeNull();

  button.click();
  expect(onCycle).not.toHaveBeenCalled();
});

it('locks an inherited room grant while allowing an older denial to be cleared', async () => {
  const onCycle = vi.fn();
  const roomData: MatrixData = {
    applicablePermissions: ['message.post'],
    scopes: [
      { id: 'server', label: 'Server', kind: 'SERVER', parentGroupId: '' },
      { id: 'group:general', label: 'General', kind: 'GROUP', parentGroupId: '' },
      { id: 'room:lobby', label: 'Lobby', kind: 'ROOM', parentGroupId: 'general' }
    ],
    cells: [
      {
        permission: 'message.post',
        scopeId: 'server',
        override: 'NONE',
        effective: 'NONE'
      },
      {
        permission: 'message.post',
        scopeId: 'group:general',
        override: 'ALLOW',
        effective: 'ALLOW'
      },
      {
        permission: 'message.post',
        scopeId: 'room:lobby',
        override: 'NONE',
        effective: 'ALLOW',
        allowPermitted: false
      }
    ]
  };
  const rendered = await render(SubjectPermissionsMatrix, {
    props: { data: roomData, onCycle, decisionMode: 'binary' }
  });
  const roomCell = () =>
    rendered.container.querySelector(
      'td[data-scope="room:lobby"][data-permission="message.post"] button'
    ) as HTMLButtonElement;

  expect(roomCell().title).toContain('Enabled · Inherited from a broader scope');
  expect(roomCell().title).toContain('Currently unavailable');
  expect(roomCell().title).toContain("bot's owner");
  expect(roomCell().querySelector('[class~="bg-warning/20"]')).not.toBeNull();
  expect(roomCell().querySelector('[class~="icon-[uil--lock]"]')).not.toBeNull();
  expect(roomCell().disabled).toBe(true);
  roomCell().click();
  expect(onCycle).not.toHaveBeenCalled();

  await rendered.rerender({
    data: {
      ...roomData,
      cells: roomData.cells.map((cell) =>
        cell.scopeId === 'room:lobby' ? { ...cell, override: 'DENY' as const } : cell
      )
    },
    onCycle,
    decisionMode: 'binary'
  });
  expect(roomCell().disabled).toBe(false);
  roomCell().click();
  expect(onCycle).toHaveBeenLastCalledWith(
    expect.objectContaining({ id: 'room:lobby' }),
    'message.post',
    'neutral'
  );

  await rendered.rerender({ data: roomData, onCycle, decisionMode: 'binary' });
  expect(roomCell().title).toContain('Enabled · Inherited from a broader scope');
  expect(roomCell().querySelector('[class~="bg-warning/20"]')).not.toBeNull();
  expect(roomCell().querySelector('[class~="icon-[uil--lock]"]')).not.toBeNull();
  expect(roomCell().disabled).toBe(true);
});

it('localizes binary cell labels, state details, and owner ceilings', async () => {
  await loadLocaleMessages('de-DE');
  setReactiveLocale('de-DE');
  const { container } = await render(SubjectPermissionsMatrix, {
    props: {
      data: {
        applicablePermissions: ['message.post'],
        scopes: [{ id: 'server', label: 'Server', kind: 'SERVER', parentGroupId: '' }],
        cells: [
          {
            permission: 'message.post',
            scopeId: 'server',
            override: 'ALLOW',
            effective: 'ALLOW',
            allowPermitted: false
          }
        ]
      },
      onCycle: vi.fn(),
      subjectKind: 'Bot',
      decisionMode: 'binary'
    }
  });
  const button = container.querySelector('button[aria-label^="message.post"]') as HTMLButtonElement;
  const helpButton = container.querySelector('button[aria-label$="message.post"]') as HTMLElement;

  expect(helpButton.ariaLabel).toBe('Über message.post');
  expect(button.ariaLabel).toBe('message.post ist für Bot in Server aktiviert');
  expect(button.title).toContain('Derzeit nicht verfügbar');
  expect(button.title).toContain('Du kannst message.post in Server nicht vergeben');
});

it('puts bot membership first and keeps it separate from filtered permission rows', async () => {
  const onMembershipChange = vi.fn();
  const onCycle = vi.fn();
  const room = {
    id: 'room:work',
    label: 'work',
    kind: 'ROOM' as const,
    parentGroupId: 'general',
    membership: { joined: false, automatic: false, canJoin: true, canLeave: false }
  };
  const { container } = await render(SubjectPermissionsMatrix, {
    props: {
      data: {
        ...data,
        scopes: [...data.scopes, room],
        cells: [
          ...data.cells,
          { permission: 'message.post', scopeId: room.id, override: 'NONE', effective: 'NONE' }
        ]
      },
      onCycle,
      onMembershipChange,
      decisionMode: 'binary'
    }
  });
  expect(container.querySelector('[data-testid="permission-name"]')?.textContent).toBe('Joined');
  expect(
    container.querySelector('td[data-scope="server"][data-permission="$membership"] button')
  ).toBeNull();
  const button = container.querySelector(
    'button[aria-label="Add account to #work"]'
  ) as HTMLButtonElement;
  expect(button.disabled).toBe(false);
  button.click();
  expect(onMembershipChange).toHaveBeenCalledWith(room, true);
  expect(onCycle).not.toHaveBeenCalled();
  const filter = container.querySelector('input')!;
  filter.value = 'no permission matches';
  filter.dispatchEvent(new Event('input', { bubbles: true }));
  flushSync();
  expect(container.querySelectorAll('[data-testid="permission-name"]')).toHaveLength(1);
  expect(container.querySelector('button[aria-label="Add account to #work"]')).not.toBeNull();

  (container.querySelector('button[aria-label="About Joined"]') as HTMLButtonElement).click();
  await expect
    .element(page.getByRole('dialog', { name: 'Joined' }))
    .toMatchTextContent('Room membership does not grant message permissions.');
  await expect
    .element(page.getByRole('dialog', { name: 'Joined' }))
    .toMatchTextContent('In a Universal room, room.join controls membership.');
});

it.each([
  { joined: false, automatic: false, canJoin: false, canLeave: false, disabled: true },
  { joined: true, automatic: false, canJoin: false, canLeave: true, disabled: false },
  { joined: true, automatic: true, canJoin: false, canLeave: false, disabled: true },
  { joined: false, automatic: true, canJoin: false, canLeave: false, disabled: true }
])('respects bot membership action availability: %j', async (membership) => {
  const onMembershipChange = vi.fn();
  const room = {
    id: 'room:work',
    label: 'work',
    kind: 'ROOM' as const,
    parentGroupId: '',
    membership: membership
  };
  const { container } = await render(SubjectPermissionsMatrix, {
    props: {
      data: {
        ...data,
        scopes: [room],
        cells: [
          { permission: 'message.post', scopeId: room.id, override: 'NONE', effective: 'NONE' }
        ]
      },
      onCycle: vi.fn(),
      onMembershipChange,
      decisionMode: 'binary'
    }
  });
  const button = container.querySelector(
    'td[data-permission="$membership"] button'
  ) as HTMLButtonElement;
  expect(button.disabled).toBe(membership.disabled);
  expect(button.getAttribute('aria-pressed')).toBe(String(membership.joined));
  if (membership.automatic) {
    expect(button.title).toBe(
      membership.joined
        ? '#work is Universal. room.join adds this account automatically.'
        : '#work is Universal. Allow room.join to add this account automatically.'
    );
  }
  button.click();
  expect(onMembershipChange).toHaveBeenCalledTimes(membership.disabled ? 0 : 1);
});

it('localizes tri-state cell labels, titles, and scope headings', async () => {
  await loadLocaleMessages('de-DE');
  setReactiveLocale('de-DE');
  const { container } = await render(SubjectPermissionsMatrix, {
    props: {
      data: {
        ...data,
        scopes: [...data.scopes, { id: 'dm', label: 'DMs', kind: 'DM', parentGroupId: '' }],
        cells: [
          ...data.cells,
          { permission: 'message.post', scopeId: 'dm', override: 'NONE', effective: 'ALLOW' }
        ]
      },
      onCycle: vi.fn(),
      subjectKind: 'Rolle'
    }
  });
  const cellButton = (permission: string, scopeId: string) =>
    container.querySelector(
      `td[data-scope="${scopeId}"][data-permission="${permission}"] button`
    ) as HTMLButtonElement;

  const override = cellButton('message.post', 'server');
  expect(override.ariaLabel).toBe('Überschreibung für message.post in Server: erlauben');
  expect(override.title).toBe('Erlauben (Überschreibung für Rolle in Server)');

  const inherited = cellButton('message.post', 'group:general');
  expect(inherited.ariaLabel).toBe(
    'Keine Überschreibung für message.post in General, wirksam: erlauben'
  );
  expect(inherited.title).toBe('Wirksam: Erlauben (geerbt)');

  expect(cellButton('message.delete', 'server').title).toBe('Keine Entscheidung');
  expect(container.querySelector('span[title="General (Gruppe)"]')).not.toBeNull();
  expect(container.querySelector('span[title="DMs (DM)"]')).not.toBeNull();
  expect(container.textContent).toContain('Berechtigung');
});

it('fills the parent and keeps column headings visible while permission rows scroll', async () => {
  const label = 'Testing (Threads Encouraged)';
  const { container } = await render(SubjectPermissionsMatrix, {
    props: {
      data: {
        ...data,
        scopes: [
          ...data.scopes,
          { id: 'room:testing', kind: 'ROOM', label, parentGroupId: 'general' }
        ],
        cells: [...data.cells, { ...data.cells[0], scopeId: 'room:testing' }]
      },
      fillHeight: true,
      onCycle: vi.fn()
    }
  });
  container.dir = 'rtl';
  container.style.cssText = 'display: flex; flex-direction: column; height: 300px; width: 900px;';
  const matrix = container.querySelector<HTMLElement>(
    '[data-testid="subject-permissions-matrix"]'
  )!;
  const viewport = container.querySelector<HTMLElement>('.data-table-viewport > [role="region"]')!;
  const header = container.querySelector('thead')!;
  await vi.waitFor(() => {
    expect(Math.round(matrix.getBoundingClientRect().height)).toBe(300);
    expect(viewport.scrollHeight).toBeGreaterThan(viewport.clientHeight);
  });
  const top = header.getBoundingClientRect().top;
  viewport.scrollTop = 100;
  await vi.waitFor(() => {
    expect(viewport.scrollTop).toBeGreaterThan(0);
    expect(header.getBoundingClientRect().top).toBeCloseTo(top, 0);
  });
  const fade = container.querySelector<HTMLElement>('.scroll-edge-fade')!;
  expect(fade.getBoundingClientRect().top).toBeCloseTo(header.getBoundingClientRect().bottom);
  const room = page.getByRole('columnheader', { name: `#${label}` });
  const text = room.element().querySelector<HTMLElement>('[title]')!;
  expect(text.title).toContain(label);
  expect(getComputedStyle(text).direction).toBe('ltr');
  expect(text.scrollHeight).toBeGreaterThan(text.clientHeight);
  expect(getComputedStyle(text).textOverflow).toBe('ellipsis');
  expect(matrix.getBoundingClientRect().bottom).toBeLessThanOrEqual(
    container.getBoundingClientRect().bottom
  );
});
