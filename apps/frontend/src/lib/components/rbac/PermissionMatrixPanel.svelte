<!--
@component

The shared frame of the permission matrices: a panel with a permission filter,
one row for each permission below category headings, and a help dialog for each
row. `PermissionMatrix` puts roles in the columns; `SubjectPermissionsMatrix`
puts scopes there. The caller owns the data, the column headings and the cells.
-->
<script lang="ts" generics="TColumn">
  import type { ComponentProps, Snippet } from 'svelte';
  import { Panel } from '$lib/ui';
  import { MatrixTable } from '$lib/ui/matrix';
  import { ShortcutTextInput } from '$lib/ui/form';
  import { getPermissionCategory, getPermissionCategoryLabel } from '$lib/permissions';
  import { filterPermissionIds } from './permissionMatrixRows';
  import PermissionHelpDialog from './PermissionHelpDialog.svelte';
  import PermissionRowLabel from './PermissionRowLabel.svelte';
  import { m } from '$lib/i18n/messages';

  type MatrixTableProps = ComponentProps<typeof MatrixTable<string, TColumn>>;

  let {
    title,
    subtitle,
    permissions,
    scopedRoles = false,
    columns,
    getColumnKey,
    columnAttribute,
    columnClass,
    columnHeader,
    cell,
    isCellInteractive,
    pinnedRow,
    loading,
    fillHeight = false,
    stickyHeader,
    trailingColumns,
    trailingHeader,
    trailingCell
  }: Pick<
    MatrixTableProps,
    | 'columns'
    | 'getColumnKey'
    | 'columnClass'
    | 'columnHeader'
    | 'isCellInteractive'
    | 'loading'
    | 'fillHeight'
    | 'stickyHeader'
    | 'trailingColumns'
    | 'trailingHeader'
    | 'trailingCell'
  > & {
    title: string;
    subtitle?: string | Snippet;
    /** Sorted permission IDs that apply here. */
    permissions: string[];
    scopedRoles?: boolean;
    /** Data attribute that carries the column key on headings and cells. */
    columnAttribute: 'data-role' | 'data-scope';
    /** Cell content for a permission ID, or for the key of `pinnedRow`. */
    cell: Snippet<[string, TColumn]>;
    /** A row above the permissions that the filter does not hide. */
    pinnedRow?: { key: string; label: string; onhelp: () => void };
  } = $props();

  let permissionFilter = $state('');
  let helpPermission = $state<string | null>(null);
  let helpVisible = $state(false);

  const filteredPermissions = $derived(filterPermissionIds(permissions, permissionFilter));
  const rows = $derived(pinnedRow ? [pinnedRow.key, ...filteredPermissions] : filteredPermissions);

  function showHelp(permission: string) {
    helpPermission = permission;
    helpVisible = true;
  }
</script>

<Panel {title} {subtitle} {fillHeight} layout="flush">
  {#snippet actions()}
    <div class="w-full md:w-80">
      <ShortcutTextInput
        id="permission-filter"
        testid="permission-filter"
        label={m('rbac.permissions.filter_label')}
        labelHidden
        shortcutKey="/"
        placeholder={m('rbac.permissions.filter_placeholder')}
        leadingIcon="iconify icon-[uil--search]"
        autocomplete="off"
        bind:value={permissionFilter}
      />
    </div>
  {/snippet}
  <MatrixTable
    label={title}
    {rows}
    {columns}
    getRowKey={(row) => row}
    {getColumnKey}
    getGroupKey={(row) => (row === pinnedRow?.key ? null : getPermissionCategory(row))}
    {loading}
    emptyMessage={m('rbac.permissions.no_filter_matches')}
    compact
    columnHeaderHeight="10rem"
    {stickyHeader}
    {fillHeight}
    {trailingColumns}
    spacerTestId="permission-matrix-spacer"
    {columnClass}
    columnAttributes={(column) => ({ [columnAttribute]: getColumnKey(column) })}
    cellAttributes={(row, column) => ({
      [columnAttribute]: getColumnKey(column),
      'data-permission': row
    })}
    {isCellInteractive}
    {columnHeader}
    {cell}
    {trailingHeader}
    {trailingCell}
  >
    {#snippet leadingHeader()}
      {m('rbac.permissions.permission')}
    {/snippet}
    {#snippet group(permission)}
      <h3 data-testid="permission-section-divider" class="text-sm font-medium text-muted">
        {getPermissionCategoryLabel(getPermissionCategory(permission))}
      </h3>
    {/snippet}
    {#snippet rowHeader(row, highlighted)}
      {@const pinned = row === pinnedRow?.key ? pinnedRow : undefined}
      {@const label = pinned?.label ?? row}
      <PermissionRowLabel
        {label}
        {highlighted}
        helpLabel={m('rbac.permissions.help.open', { permission: label })}
        onhelp={() => (pinned ? pinned.onhelp() : showHelp(row))}
      />
    {/snippet}
  </MatrixTable>
</Panel>
<PermissionHelpDialog
  bind:visible={helpVisible}
  bind:permission={helpPermission}
  {permissions}
  {scopedRoles}
/>
