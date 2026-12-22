/** Apply a saved order to the current rows, omitting lost rows and appending new ones. */
export function orderVisibleItems<T extends { id: string }>(items: T[], ids: string[]): T[] {
  const remaining = new Map(items.map((item) => [item.id, item]));
  const result: T[] = [];
  for (const id of ids) {
    const item = remaining.get(id);
    if (!item) continue;
    result.push(item);
    remaining.delete(id);
  }
  return result.concat([...remaining.values()]);
}
