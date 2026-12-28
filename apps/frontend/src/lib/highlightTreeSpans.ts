import type { lowlight } from './codeHighlighting';

type HighlightTreeNode = ReturnType<typeof lowlight.highlight>['children'][number];

/** A styled range in the original code, with an exclusive end offset. */
export type HighlightSpan = {
  from: number;
  to: number;
  classes: string;
};

/** Convert Lowlight's nested HAST token tree into non-overlapping editor spans. */
export function highlightTreeSpans(nodes: HighlightTreeNode[]): HighlightSpan[] {
  const spans: HighlightSpan[] = [];
  let offset = 0;

  function visit(node: HighlightTreeNode, inheritedClasses: string[]): void {
    if (node.type === 'text') {
      const from = offset;
      offset += node.value.length;
      if (inheritedClasses.length > 0 && offset > from) {
        spans.push({ from, to: offset, classes: inheritedClasses.join(' ') });
      }
      return;
    }

    if (node.type !== 'element') return;
    const className = node.properties.className;
    const ownClasses = Array.isArray(className)
      ? className.filter((value): value is string => typeof value === 'string')
      : typeof className === 'string'
        ? [className]
        : [];
    const classes = [...inheritedClasses, ...ownClasses];
    for (const child of node.children) visit(child, classes);
  }

  for (const node of nodes) visit(node, []);
  return spans;
}
