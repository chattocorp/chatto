import { m } from '$lib/i18n/messages';
import { toast } from '$lib/ui/toast';

type CopyMessages = {
  success?: string;
  failure?: string;
};

/**
 * Copy text and show a toast with the result. Call from a user gesture: the
 * clipboard write starts immediately. Resolve to true if the write succeeds,
 * or false if it fails or the Clipboard API is unavailable.
 */
export async function copyToClipboard(value: string, messages?: CopyMessages): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(value);
  } catch {
    toast.error(messages?.failure ?? m('common.copy_failed'));
    return false;
  }

  toast.success(messages?.success ?? m('common.copied_to_clipboard'));
  return true;
}
