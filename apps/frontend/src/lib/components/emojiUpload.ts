import { createContext } from 'svelte';
/** The server route owns the modal so closing the picker cannot dismiss it. */
export const [useEmojiUpload, provideEmojiUpload, hasEmojiUpload] = createContext<() => void>();
