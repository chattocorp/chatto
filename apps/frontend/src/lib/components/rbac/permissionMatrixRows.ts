/** Shared permission row preparation for matrices that edit roles and subjects. */
import { getIncludingPermissions, getPermissionDescription } from '$lib/permissions';

/** Copy and sort the applicable permission IDs for display. */
export function sortPermissionIds(permissions: readonly string[]): string[] {
  return [...permissions].sort();
}

/** Index the applicable permissions that include each permission, in lookup order. */
export function buildInclusionChains(permissions: string[]): Map<string, string[]> {
  return new Map(
    permissions.map((permission) => [permission, getIncludingPermissions(permissions, permission)])
  );
}

/** Match a trimmed query against permission IDs and their localised descriptions. */
export function filterPermissionIds(permissions: string[], filter: string): string[] {
  const query = filter.trim().toLowerCase();
  return query
    ? permissions.filter(
        (permission) =>
          permission.toLowerCase().includes(query) ||
          getPermissionDescription(permission).toLowerCase().includes(query)
      )
    : permissions;
}
