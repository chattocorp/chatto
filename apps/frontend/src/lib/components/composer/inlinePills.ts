/** ProseMirror decorations show Chatto links and timestamps as pills without changing the editable document. */
import { Plugin, PluginKey, TextSelection, type EditorState } from '@tiptap/pm/state';
import { closeHistory } from '@tiptap/pm/history';
import { Decoration, DecorationSet, type EditorView } from '@tiptap/pm/view';
import type { Node } from '@tiptap/pm/model';
import { entityLinkPill, revealsPillSource, timestampPills, type InlinePill } from './pillSources';

/** Only automatic links to known Chatto entities or messages get pills. */
function linkPill(node: Node, from: number): InlinePill | undefined {
  const link = node.marks.find((mark) => mark.type.name === 'link');
  if (!link || link.attrs.explicitLabel || link.attrs.title) return;
  const href = link.attrs.href as string;
  if (node.text !== href && `http://${node.text}` !== href) return;
  return entityLinkPill(href, from, from + node.nodeSize);
}

/** Message rendering shows timestamps outside code, links, and quotes only. */
function showsTimestamps(doc: Node, node: Node, from: number): boolean {
  if (node.marks.some((mark) => mark.type.name === 'code' || mark.type.name === 'link'))
    return false;
  const $from = doc.resolve(from);
  for (let depth = $from.depth; depth > 0; depth--) {
    const name = $from.node(depth).type.name;
    if (name === 'blockquote' || name === 'codeBlock') return false;
  }
  return true;
}

/** All pills in document order. A pill never spans more than one text node. */
function findPills(doc: Node): InlinePill[] {
  const pills: InlinePill[] = [];
  doc.descendants((node, from) => {
    if (!node.isText || !node.text) return;
    const link = linkPill(node, from);
    if (link) pills.push(link);
    else if (node.text.includes('<t:') && showsTimestamps(doc, node, from))
      pills.push(...timestampPills(node.text, from));
  });
  return pills;
}

/** The pill that ends (direction -1) or starts (direction 1) at the position. */
function adjacentPill(state: EditorState, position: number, direction: -1 | 1) {
  return findPills(state.doc).find((pill) => (direction < 0 ? pill.to : pill.from) === position);
}

/** Delete a collapsed pill as one unit; visible source text keeps normal character deletion. */
function deleteAdjacentPill(view: EditorView, direction: -1 | 1): boolean {
  if (!view.editable) return false;
  const { selection } = view.state;
  if (!(selection instanceof TextSelection) || !selection.empty) return false;
  const pill = adjacentPill(view.state, selection.head, direction);
  if (!pill) return false;
  // Removing a whole pill must be undoable without also undoing its insertion.
  view.dispatch(closeHistory(view.state.tr).delete(pill.from, pill.to).scrollIntoView());
  return true;
}

/**
 * Move a selection end out of a collapsed pill, to the edge in the direction of
 * motion. Native caret motion (word, line, and vertical moves) does not
 * reach the hidden source in Chromium, but this keeps the rule independent of
 * the browser.
 */
function snapOutOfPill(pill: InlinePill, position: number, previous: number): number {
  if (position <= pill.from || position >= pill.to) return position;
  if (position < previous) return pill.from;
  if (position > previous) return pill.to;
  return position - pill.from < pill.to - position ? pill.from : pill.to;
}

/** Widgets own their Svelte previews; ProseMirror owns source text, selection, and clipboard data. */
export function inlinePills(context: Map<unknown, unknown>): Plugin {
  const key = new PluginKey('inlinePills');
  let focused = false;
  return new Plugin({
    key,
    appendTransaction(transactions, oldState, newState) {
      // Edits and a click on a pill keep their selection.
      if (transactions.some((tr) => tr.docChanged || tr.getMeta(key) === 'reveal')) return null;
      const { selection } = newState;
      if (!(selection instanceof TextSelection)) return null;
      let { anchor, head } = selection;
      for (const pill of findPills(newState.doc)) {
        // Inside revealed source, the caret moves normally.
        if (revealsPillSource(pill, oldState.selection.from, oldState.selection.to)) continue;
        anchor = snapOutOfPill(pill, anchor, oldState.selection.anchor);
        head = snapOutOfPill(pill, head, oldState.selection.head);
      }
      if (anchor === selection.anchor && head === selection.head) return null;
      return newState.tr.setSelection(TextSelection.create(newState.doc, anchor, head));
    },
    props: {
      handleKeyDown(view, event) {
        if (event.altKey || event.ctrlKey || event.metaKey) return false;
        if (event.key === 'Backspace') return deleteAdjacentPill(view, -1);
        if (event.key === 'Delete') return deleteAdjacentPill(view, 1);
        if (event.key !== 'ArrowLeft' && event.key !== 'ArrowRight') return false;
        const { selection } = view.state;
        if (!(selection instanceof TextSelection) || !selection.empty) return false;
        const direction = event.key === 'ArrowLeft' ? -1 : 1;
        const { head } = selection;
        let next: number | undefined;
        for (const pill of findPills(view.state.doc)) {
          // Jump over a collapsed pill as one unit; a click reveals its source.
          if (head === (direction < 0 ? pill.to : pill.from))
            next = direction < 0 ? pill.from : pill.to;
          // Leaving revealed source from its first or last character collapses
          // the text, which changes the DOM caret. Move the caret explicitly.
          else if (head === (direction < 0 ? pill.from + 1 : pill.to - 1)) next = head + direction;
        }
        if (next === undefined) return false;

        // Native caret movement skips display:none source text and can leave the
        // caret in a widget boundary, so set the document position explicitly.
        view.dispatch(
          view.state.tr.setSelection(
            TextSelection.create(view.state.doc, event.shiftKey ? selection.anchor : next, next)
          )
        );
        return true;
      },
      handleDOMEvents: {
        beforeinput(view, event) {
          const direction =
            event.inputType === 'deleteContentBackward'
              ? -1
              : event.inputType === 'deleteContentForward'
                ? 1
                : null;
          if (direction === null || !deleteAdjacentPill(view, direction)) return false;
          // DOM event handlers must cancel the native edit themselves.
          event.preventDefault();
          return true;
        },
        focus(view) {
          focused = true;
          view.dispatch(view.state.tr.setMeta(key, true));
          return false;
        },
        blur(view) {
          focused = false;
          view.dispatch(view.state.tr.setMeta(key, false));
          return false;
        }
      },
      decorations(state) {
        const decorations: Decoration[] = [];
        for (const pill of findPills(state.doc)) {
          const { from, to } = pill;
          // A caret beside the source (including just after paste) does not edit its text.
          if (focused && revealsPillSource(pill, state.selection.from, state.selection.to))
            continue;

          decorations.push(Decoration.inline(from, to, { class: 'composer-pill-source' }));
          // Give the browser a visible caret boundary on both sides of hidden
          // source text, including when the pill is the only paragraph content.
          for (const position of [from, to])
            decorations.push(
              Decoration.widget(
                position,
                () => {
                  const boundary = document.createElement('span');
                  boundary.textContent = '\u200b';
                  boundary.setAttribute('aria-hidden', 'true');
                  return boundary;
                },
                { key: `${position}:pill-boundary`, side: -1, marks: [] }
              )
            );
          let dispose: (() => void) | undefined;
          decorations.push(
            Decoration.widget(
              from,
              (view, getPos) => {
                const preview = document.createElement('span');
                preview.className = 'composer-pill-preview';
                dispose = pill.render(preview, context);
                preview.addEventListener(
                  'click',
                  (event) => {
                    event.preventDefault();
                    event.stopImmediatePropagation();
                    const position = getPos();
                    if (position === undefined) return;
                    focused = true;
                    view.dispatch(
                      view.state.tr
                        .setSelection(TextSelection.create(view.state.doc, position + 1))
                        .setMeta(key, 'reveal')
                    );
                    view.focus();
                  },
                  true
                );
                return preview;
              },
              {
                key: `${from}:${pill.key}`,
                // The source's start position belongs before its preview. When
                // text collapses back to a pill, keep the caret on that side.
                side: 1,
                marks: [],
                stopEvent: () => true,
                destroy: () => dispose?.()
              }
            )
          );
        }
        return DecorationSet.create(state.doc, decorations);
      }
    }
  });
}
