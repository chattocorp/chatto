import { describe, expect, it } from 'vitest';
import { postCardRole } from './postCards';

const catalog = [
  { name: 'everyone', displayName: 'Everyone', isSystem: true, position: 0, pingable: false },
  { name: 'moderator', displayName: 'Moderator', isSystem: true, position: 500, pingable: true },
  { name: 'admin', displayName: 'Admin', isSystem: true, position: 900, pingable: true },
  { name: 'helpers', isSystem: false, position: 10, pingable: true }
];

describe('postCardRole', () => {
  it('shows the most senior assigned role', () => {
    expect(postCardRole(['everyone', 'moderator', 'admin'], catalog)).toBe('Admin');
    expect(postCardRole(['moderator', 'helpers'], catalog)).toBe('Moderator');
  });

  it('falls back to the role name without a display name', () => {
    expect(postCardRole(['helpers'], catalog)).toBe('helpers');
  });

  it('never shows the implicit everyone role or unknown roles', () => {
    expect(postCardRole(['everyone'], catalog)).toBeNull();
    expect(postCardRole(['unknown'], catalog)).toBeNull();
    expect(postCardRole(undefined, catalog)).toBeNull();
  });
});
