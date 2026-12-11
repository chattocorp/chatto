import { SvelteMap } from 'svelte/reactivity';
import type { FileWithUrl } from './attachments.svelte';

const draftFilesMap = new SvelteMap<string, FileWithUrl[]>();

export function draftKey(roomId: string, threadRootEventId?: string): string {
  return threadRootEventId
    ? `chatto:draft:${roomId}:thread:${threadRootEventId}`
    : `chatto:draft:${roomId}`;
}

/** The draft of a new Forum topic, apart from the room draft. */
export function newTopicDraftKey(roomId: string): string {
  return `chatto:draft:${roomId}:new-topic`;
}

export class DraftState {
  key = '';

  switchKey(key: string): string {
    this.key = key;
    return sessionStorage.getItem(key) ?? '';
  }

  persistText(message: string): void {
    if (!this.key) return;
    if (message) {
      sessionStorage.setItem(this.key, message);
    } else {
      sessionStorage.removeItem(this.key);
    }
  }

  clearText(key = this.key): void {
    if (key) sessionStorage.removeItem(key);
  }

  takeFiles(): FileWithUrl[] {
    if (!this.key) return [];
    const saved = draftFilesMap.get(this.key) ?? [];
    draftFilesMap.delete(this.key);
    return saved;
  }

  stashFiles(files: FileWithUrl[]): void {
    if (!this.key) return;
    if (files.length > 0) {
      draftFilesMap.set(this.key, files);
    } else {
      draftFilesMap.delete(this.key);
    }
  }

  /**
   * Adds a draft's text and files to the draft at `key`, after any draft that
   * is already there. The composer for `key` loads them when it opens.
   */
  appendTo(key: string, message: string, files: FileWithUrl[]): void {
    const existing = sessionStorage.getItem(key);
    const merged = existing && message ? `${existing}\n\n${message}` : existing || message;
    if (merged) sessionStorage.setItem(key, merged);
    if (files.length > 0) draftFilesMap.set(key, [...(draftFilesMap.get(key) ?? []), ...files]);
  }

  discardFiles(key = this.key): FileWithUrl[] {
    if (!key) return [];
    const files = draftFilesMap.get(key) ?? [];
    draftFilesMap.delete(key);
    return files;
  }
}
