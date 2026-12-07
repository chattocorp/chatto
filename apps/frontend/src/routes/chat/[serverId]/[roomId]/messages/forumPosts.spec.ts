import { describe, expect, it } from 'vitest';
import { forumPostRole } from './forumPosts';

const catalog = [
  { name: 'everyone', displayName: 'Everyone', isSystem: true, position: 0, pingable: false },
  { name: 'moderator', displayName: 'Moderator', isSystem: true, position: 500, pingable: true },
  { name: 'admin', displayName: 'Admin', isSystem: true, position: 900, pingable: true },
  { name: 'helpers', isSystem: false, position: 10, pingable: true }
];

describe('forumPostRole', () => {
  it('shows the most senior assigned role', () => {
    expect(forumPostRole(['everyone', 'moderator', 'admin'], catalog)).toBe('Admin');
    expect(forumPostRole(['moderator', 'helpers'], catalog)).toBe('Moderator');
  });

  it('falls back to the role name without a display name', () => {
    expect(forumPostRole(['helpers'], catalog)).toBe('helpers');
  });

  it('never shows the implicit everyone role or unknown roles', () => {
    expect(forumPostRole(['everyone'], catalog)).toBeNull();
    expect(forumPostRole(['unknown'], catalog)).toBeNull();
    expect(forumPostRole(undefined, catalog)).toBeNull();
  });
});
