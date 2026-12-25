import type { ChatModal } from '$lib/modal';

// See https://svelte.dev/docs/kit/types#app.d.ts
// for information about these interfaces
declare global {
  namespace App {
    // interface Error {}
    // interface Locals {}
    // interface PageData {}
    interface PageState {
      /** Consumed on arrival in Rooms, including same-path navigation. */
      roomSearch?: string;
      /** Opaque key for this window's in-memory Rooms visit. */
      directoryVisitId?: string;
      threadFilter?: 'all' | 'unread';
      threadTab?: 'mine' | 'followed';
      threadOrder?: 'activity' | 'created';
      welcome?: boolean;
      modal?: ChatModal;
      /** Single-use reference to this window’s in-memory share. */
      incomingShare?: string;
    }
    // interface Platform {}
  }
}

export {};
