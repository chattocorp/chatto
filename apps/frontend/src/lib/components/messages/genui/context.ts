import { createContext } from 'svelte';
import type { GenUIField, GenUIForm, MessageUIState } from '@chatto/client';

export type AvailableView = Extract<MessageUIState, { status: 'available' }>;

/** One mounted rendering of a message. Drafts are shared by the client. */
export interface ViewContext {
  readonly author?: string;
  readonly state: AvailableView;
  readonly disabled: boolean;
  readonly pending?: string;
  edit(form: GenUIForm, field: GenUIField, value: string): void;
  activate(id: string, values?: Record<string, string>): void;
}
export const [useView, provideView] = createContext<() => ViewContext>();

/** Controls under a form share this scope, even through nested rows and stacks. */
export const [useForm, provideForm, hasForm] = createContext<{
  readonly id: string;
  noticeId(actionId: string): string;
  readonly attempted: boolean;
  get(field: GenUIField): string;
  set(field: GenUIField, value: string): void;
  submit(id: string): void;
}>();
