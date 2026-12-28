import { m } from '$lib/i18n/messages';

/** Call after deletion checks. Never include a private view in a preview. */
export function messagePreviewText(
  body: string | null | undefined,
  attachmentCount: number,
  hasUI: boolean | undefined
): string {
  if (body?.trim()) return body;
  return !attachmentCount && hasUI ? m('room.genui.label') : '';
}
