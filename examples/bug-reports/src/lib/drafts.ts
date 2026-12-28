/** Drafts never leave the page or cross a change of viewer, room or bot. */
export class Drafts {
  #key?: string;
  #items = new Map<string | null, { text: string; uncertain: boolean }>();
  #active?: string | null;

  clear() {
    this.#items.clear();
    this.#key = undefined;
    this.#active = undefined;
  }

  /** Keep an interrupted first message in its new conversation, even if older reports exist. */
  resume(key: string, root: string | null) {
    if (this.#key !== key) this.clear();
    this.#key = key;
    return this.#active === null && this.#items.has(null) ? null : root;
  }

  save(root: string | null, draft: string, pending = '', uncertain = false) {
    this.#active = root;
    const text = [pending, draft].filter(Boolean).join('\n\n');
    if (text) this.#items.set(root, { text, uncertain: uncertain || !!pending });
    else this.#items.delete(root);
  }

  take(root: string | null) {
    this.#active = root;
    const item = this.#items.get(root);
    this.#items.delete(root);
    return item ?? { text: '', uncertain: false };
  }
}
