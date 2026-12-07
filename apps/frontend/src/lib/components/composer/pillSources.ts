/** The Chatto references that both composer editors show as inline pills. */
import { mount, unmount, type Component } from 'svelte';
import EntityLink from '../messages/EntityLink.svelte';
import ComposerTimestampPill from './ComposerTimestampPill.svelte';
import { hasEntityLinkData, parseEntityLink, parseMessageLink } from '$lib/chatLinks';
import {
  messageTimestampTokenPattern,
  parseMessageTimestampToken
} from '@chatto/client/messaging/timestampTokens';

/**
 * A source range that an editor replaces with a preview while the caret is
 * outside it. The document keeps the source text, so the message body, the
 * clipboard, and undo do not change.
 */
export type InlinePill = {
  from: number;
  to: number;
  /** Identifies the preview content. Equal keys reuse the rendered preview. */
  key: string;
  /** Mount the preview into `target` and return its cleanup. */
  render: (target: HTMLElement, context: Map<unknown, unknown>) => () => void;
};

/**
 * Whether a selection edits the pill source. Only a selection end strictly
 * inside the pill reveals the source; a caret at its edge or a selection that
 * covers the whole pill keeps the preview.
 */
export function revealsPillSource(pill: InlinePill, from: number, to: number): boolean {
  return (from > pill.from && from < pill.to) || (to > pill.from && to < pill.to);
}

function mounter<Props extends Record<string, unknown>>(
  component: Component<Props>,
  props: Props
): InlinePill['render'] {
  return (target, context) => {
    const instance = mount(component, { target, context, props });
    return () => void unmount(instance);
  };
}

/** A pill for a link to a known Chatto entity or message, or undefined for other URLs. */
export function entityLinkPill(href: string, from: number, to: number): InlinePill | undefined {
  const entity = parseEntityLink(href);
  if (!(entity ? hasEntityLinkData(entity) : parseMessageLink(href)?.serverId)) return;
  return { from, to, key: `link:${href}`, render: mounter(EntityLink, { href }) };
}

/**
 * Pills for the valid timestamp tokens in one run of plain text that starts at
 * `offset`. Callers skip code, links, and quotes, as message rendering does.
 */
export function timestampPills(text: string, offset: number): InlinePill[] {
  if (!text.includes('<t:')) return [];
  const pills: InlinePill[] = [];
  for (const match of text.matchAll(messageTimestampTokenPattern())) {
    const token = parseMessageTimestampToken(match[0]);
    if (!token) continue;
    const from = offset + match.index;
    pills.push({
      from,
      to: from + match[0].length,
      key: `timestamp:${token.epochSeconds}`,
      render: mounter(ComposerTimestampPill, { epochSeconds: token.epochSeconds })
    });
  }
  return pills;
}
