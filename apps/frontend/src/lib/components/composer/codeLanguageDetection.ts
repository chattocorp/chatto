/** Save language guesses only for code blocks changed during this editing session. */
import type { Node } from '@tiptap/pm/model';
import { Plugin, PluginKey, type EditorState } from '@tiptap/pm/state';
import { Decoration, DecorationSet, type EditorView } from '@tiptap/pm/view';
import { detectCodeLanguage, lowlight, isCodeLanguageLoaded } from '$lib/codeHighlighting';

import { highlightTreeSpans, type HighlightTreeNode } from './highlightTreeSpans';

type Preview = { language: string; spans: ReturnType<typeof highlightTreeSpans> };
type ChangedBlock = { node: Node; trigger: 'edit' | 'paste' | 'load'; preview?: Preview };
/** Metadata for display-only changes to restored code blocks. */
export const detectionKey = new PluginKey<Map<number, ChangedBlock>>('codeLanguageDetection');

function selectedCodeBlock(state: EditorState): number | null {
  const { $from } = state.selection;
  for (let depth = $from.depth; depth > 0; depth--) {
    if ($from.node(depth).type.name === 'codeBlock') return $from.before(depth);
  }
  return null;
}

/** Return the preview label without adding it to the saved document. */
export function selectedPreviewLanguage(state: EditorState): string | undefined {
  const pos = selectedCodeBlock(state);
  return pos === null ? undefined : detectionKey.getState(state)?.get(pos)?.preview?.language;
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
      if (
        entry.preview ||
        (!blurred && trigger === 'edit' && selected === position) ||
        attempted.has(entry)
      )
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
          if (trigger === 'load') {
            if (!isCodeLanguageLoaded(language)) return;
            const tree = lowlight.highlight(language, node.textContent);
            const spans = highlightTreeSpans(tree.children as HighlightTreeNode[]);
            view.dispatch(
              view.state.tr.setMeta(detectionKey, { position: current[0], language, spans })
            );
            return;
          }
          view.dispatch(
            view.state.tr.setNodeMarkup(current[0], undefined, { ...node.attrs, language })
          );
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
        const preview: (Preview & { position: number }) | undefined =
          transaction.getMeta(detectionKey);
        if (preview) {
          const entry = previous.get(preview.position);
          if (entry) return new Map(previous).set(preview.position, { ...entry, preview });
        }
        const loading = transaction.getMeta('preventUpdate');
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
      decorations(state) {
        const decorations: Decoration[] = [];
        for (const [pos, { node, preview }] of detectionKey.getState(state) ?? []) {
          if (!preview) continue;
          decorations.push(
            Decoration.node(pos, pos + node.nodeSize, { 'data-preview-language': preview.language })
          );
          for (const span of preview.spans)
            decorations.push(
              Decoration.inline(pos + 1 + span.from, pos + 1 + span.to, { class: span.classes })
            );
        }
        return DecorationSet.create(state.doc, decorations);
      },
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
