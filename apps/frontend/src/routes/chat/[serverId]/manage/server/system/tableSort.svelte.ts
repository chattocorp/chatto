/** Per-table ordering. Sort a copy so refreshes never mutate the shared snapshot. */
export class TableSort<Key extends string> {
  field = $state<Key>()!;
  descending = $state(true);
  constructor(initial: Key) {
    this.field = initial;
  }
  toggle(field: Key) {
    this.descending = this.field === field ? !this.descending : field !== 'name';
    this.field = field;
  }
  rows<T extends Record<Key, number | string>>(items: T[]) {
    const key = this.field;
    return [...items].sort((a, b) => {
      const left = a[key],
        right = b[key];
      const order =
        typeof left === 'string'
          ? left.localeCompare(String(right), undefined, { numeric: true })
          : Number(left) - Number(right);
      return this.descending ? -order : order;
    });
  }
}
