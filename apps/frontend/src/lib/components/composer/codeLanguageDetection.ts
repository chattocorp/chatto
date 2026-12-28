/** Save language guesses only for code blocks changed during this editing session. */
import type { Node } from '@tiptap/pm/model';
import { Plugin, PluginKey, type EditorState } from '@tiptap/pm/state';
import type { EditorView } from '@tiptap/pm/view';
import { detectCodeLanguage } from '$lib/codeHighlighting';

type ChangedBlock = { node: Node; trigger: 'edit' | 'paste' | 'load' };
const detectionKey = new PluginKey<Map<number, ChangedBlock>>('codeLanguageDetection');

function selectedCodeBlock(state: EditorState): number | null {
  const { $from } = state.selection;
  for (let depth = $from.depth; depth > 0; depth--) {
    if ($from.node(depth).type.name === 'codeBlock') return $from.before(depth);
  }
  return null;
}

/** Own detection requests with the editor view; stale results never change its document. */
export function createCodeLanguageDetectionPlugin(
  detect: (code: string) => Promise<string | null> = detectCodeLanguage
): Plugin<Map<number, ChangedBlock>> {
  const attempted = new WeakSet<ChangedBlock>();

  function detectChangedBlocks(view: EditorView, blurred = false) {
    const selected = selectedCodeBlock(view.state);
    for (const [position, entry] of detectionKey.getState(view.state) ?? []) {
      const { node, trigger } = entry;
      if ((!blurred && trigger === 'edit' && selected === position) || attempted.has(entry))
        continue;
      attempted.add(entry);
      void detect(node.textContent).then(
        (language) => {
          if (view.isDestroyed || !language) return;
          // The state retains this entry only while the same code and attributes survive.
          const current = [...(detectionKey.getState(view.state) ?? [])].find(
            ([, candidate]) => candidate === entry
          );
          if (!current) return;
          const tr = view.state.tr.setNodeMarkup(current[0], undefined, {
            ...node.attrs,
            language
          });
          if (trigger === 'load') {
            // Highlight restored drafts without emitting a draft edit or an undo step.
            tr.setMeta('preventUpdate', true)
              .setMeta('addToHistory', false)
              .setMeta(detectionKey, true);
          }
          view.dispatch(tr);
        },
        // Detection is optional. A failed load leaves the user's code unchanged.
        () => {}
      );
    }
  }

  return new Plugin({
    key: detectionKey,
    state: {
      init: () => new Map(),
      apply(transaction, previous, _oldState, newState) {
        const loading = transaction.getMeta('preventUpdate') && !transaction.getMeta(detectionKey);
        if (!transaction.docChanged) return loading ? new Map() : previous;
        const changed = new Map<number, ChangedBlock>();
        const inverse = transaction.mapping.invert();
        // A completed fence can put the selection in the next paragraph.
        // Map inside each block so a decoration refresh keeps pending work.
        newState.doc.descendants((node, position) => {
          if (node.type.name !== 'codeBlock') return;
          if (node.attrs.language || !node.textContent.trim()) return;
          const old = inverse.mapResult(position + 1);
          const entry = previous.get(old.pos - 1);
          if (!loading && !old.deleted && entry?.node.eq(node)) {
            changed.set(position, entry);
            return;
          }
          const trigger = loading
            ? 'load'
            : transaction.getMeta('uiEvent') === 'paste'
              ? 'paste'
              : 'edit';
          changed.set(position, { node, trigger });
        });
        return changed;
      }
    },
    props: {
      handleDOMEvents: {
        blur(view) {
          detectChangedBlocks(view, true);
          return false;
        }
      }
    },
    view: () => ({
      // Tiptap recreates plugin views when it registers the read-only filter.
      // The editor view and pending detections survive that reconfiguration.
      update: (view) => detectChangedBlocks(view)
    })
  });
}
