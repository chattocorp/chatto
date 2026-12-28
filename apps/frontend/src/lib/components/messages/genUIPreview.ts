import {
  genUIFieldKey,
  type GenUIDocument,
  validateGenUI,
  type MessageUIState
} from '@chatto/client';
import { ReactiveMap } from '@chatto/client/reactivity';
import type { ComponentProps } from 'svelte';
import type MessageUI from './MessageUI.svelte';

// Exercise the real frame, bindings and focus handling with a local message source.
export function preview(
  input: unknown,
  respond: (
    action: string,
    document: GenUIDocument,
    values?: Record<string, string>
  ) => GenUIDocument,
  pendingAction?: string
): ComponentProps<typeof MessageUI>['server'] {
  const edits = new ReactiveMap<string, string>();
  let revision = 0;
  function state(source: unknown): MessageUIState {
    if (source === 'loading' || source === 'unavailable') return { status: source };
    const checked = validateGenUI(source);
    if (!checked.ok) throw new Error(checked.error);
    return {
      status: 'available',
      instanceId: 'preview',
      view: { id: String(++revision), document: checked.document },
      edits,
      pendingAction
    };
  }
  const initial = state(input);
  let send: (next: MessageUIState) => void;
  return {
    closed: false,
    sessionEnded: false,
    onReset: () => () => {},
    messageUI: () => ({
      subscribe(listener) {
        send = listener;
        listener(initial);
        return () => {};
      },
      refresh() {
        send(initial);
      },
      edit(form, field, value) {
        edits.set(genUIFieldKey(form, field), value);
      },
      setPending() {},
      async submit(view, id, { values } = {}) {
        send(state(respond(id, view.document, values)));
        return { interactionId: 'preview' };
      }
    })
  };
}
