/** Show Chatto link and timestamp pills while CodeMirror retains the complete Markdown source. */
import { syntaxTree } from '@codemirror/language';
import { isolateHistory } from '@codemirror/commands';
import { EditorSelection, Prec, type EditorState, type Range } from '@codemirror/state';
import {
  Decoration,
  EditorView,
  ViewPlugin,
  WidgetType,
  keymap,
  type ViewUpdate
} from '@codemirror/view';
import { entityLinkPill, timestampPills, type InlinePill } from './pillSources';

// CodeMirror can reuse DOM with a new WidgetType instance. Keep cleanup with the DOM.
const previewDisposers = new WeakMap<HTMLElement, () => void>();

/** Each rendered widget owns a Svelte preview until CodeMirror removes its DOM. */
class PillPreview extends WidgetType {
  constructor(
    readonly pill: InlinePill,
    readonly context: Map<unknown, unknown>
  ) {
    super();
  }

  eq(other: PillPreview) {
    return this.pill.key === other.pill.key;
  }

  toDOM(view: EditorView) {
    const preview = document.createElement('span');
    preview.className = 'composer-pill-preview';
    previewDisposers.set(preview, this.pill.render(preview, this.context));
    preview.addEventListener(
      'click',
      (event) => {
        event.preventDefault();
        event.stopImmediatePropagation();
        const from = view.posAtDOM(preview);
        view.dispatch({ selection: EditorSelection.cursor(from + 1), scrollIntoView: true });
        view.focus();
      },
      true
    );
    return preview;
  }

  destroy(dom: HTMLElement) {
    previewDisposers.get(dom)?.();
    previewDisposers.delete(dom);
  }
}

/** Syntax that keeps its source visible. Explicit labels, images, and code are not pills. */
const LINK_EXCLUDED = [
  'Link',
  'LinkReference',
  'Image',
  'InlineCode',
  'FencedCode',
  'CodeBlock',
  'HTMLBlock'
];
/** Message rendering also shows timestamps outside links, autolinks, and quotes only. */
const TIMESTAMP_EXCLUDED = new Set([...LINK_EXCLUDED, 'Autolink', 'URL', 'HTMLTag', 'Blockquote']);

function showsTimestamp(state: EditorState, position: number): boolean {
  const start = syntaxTree(state).resolveInner(position, 1);
  for (let node: typeof start | null = start; node; node = node.parent)
    if (TIMESTAMP_EXCLUDED.has(node.name)) return false;
  return true;
}

/** Pills in the viewport, in document order. */
function findPills(view: EditorView): InlinePill[] {
  const { state } = view;
  const { from, to } = view.viewport;
  const pills: InlinePill[] = [];
  syntaxTree(state).iterate({
    from,
    to,
    enter(node) {
      if (LINK_EXCLUDED.includes(node.name)) return false;
      if (node.name !== 'URL') return;
      const href = state.doc.sliceString(node.from, node.to);
      const range = node.node.parent?.name === 'Autolink' ? node.node.parent : node;
      const pill = entityLinkPill(href, range.from, range.to);
      if (pill) pills.push(pill);
    }
  });
  for (const pill of timestampPills(state.doc.sliceString(from, to), from))
    if (showsTimestamp(state, pill.from)) pills.push(pill);
  return pills.sort((a, b) => a.from - b.from);
}

/** Remove one adjacent pill without joining its deletion to surrounding text edits. */
function deleteAdjacentPreview(view: EditorView, direction: -1 | 1): boolean {
  if (view.state.readOnly) return false;
  const selection = view.state.selection.main;
  if (!selection.empty) return false;
  const pill = findPills(view).find(
    (pill) => selection.head === (direction < 0 ? pill.to : pill.from)
  );
  if (!pill) return false;
  view.dispatch({
    changes: { from: pill.from, to: pill.to },
    selection: EditorSelection.cursor(pill.from),
    annotations: isolateHistory.of('full'),
    userEvent: 'delete',
    scrollIntoView: true
  });
  return true;
}

/** Reveal source on click or caret entry; replacements never change clipboard or message text. */
export function sourceInlinePills(context: Map<unknown, unknown>) {
  function decorations(view: EditorView) {
    const ranges: Range<Decoration>[] = [];
    for (const pill of findPills(view)) {
      const { from, to } = pill;
      if (
        view.hasFocus &&
        view.state.selection.ranges.some((range) => range.from < to && range.to > from)
      )
        continue;
      ranges.push(Decoration.replace({ widget: new PillPreview(pill, context) }).range(from, to));
    }
    return Decoration.set(ranges, true);
  }

  return [
    EditorView.domEventHandlers({
      beforeinput(event, view) {
        const direction =
          event.inputType === 'deleteContentBackward'
            ? -1
            : event.inputType === 'deleteContentForward'
              ? 1
              : null;
        return direction !== null && deleteAdjacentPreview(view, direction);
      }
    }),
    ViewPlugin.fromClass(
      class {
        decorations;

        constructor(view: EditorView) {
          this.decorations = decorations(view);
        }

        update(update: ViewUpdate) {
          if (
            update.docChanged ||
            update.selectionSet ||
            update.focusChanged ||
            update.viewportChanged ||
            syntaxTree(update.startState) !== syntaxTree(update.state)
          )
            this.decorations = decorations(update.view);
        }
      },
      { decorations: (plugin) => plugin.decorations }
    ),
    Prec.high(
      keymap.of([
        { key: 'Backspace', run: (view) => deleteAdjacentPreview(view, -1) },
        { key: 'Delete', run: (view) => deleteAdjacentPreview(view, 1) },
        ...([-1, 1] as const).map((direction) => ({
          key: direction < 0 ? 'ArrowLeft' : 'ArrowRight',
          run(view: EditorView) {
            const selection = view.state.selection.main;
            if (!selection.empty) return false;
            const pill = findPills(view).find(
              (pill) => selection.head === (direction < 0 ? pill.to : pill.from)
            );
            if (!pill) return false;
            view.dispatch({ selection: EditorSelection.cursor(selection.head + direction) });
            return true;
          }
        }))
      ])
    )
  ];
}
