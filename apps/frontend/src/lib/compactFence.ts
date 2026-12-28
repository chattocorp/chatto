/** Recognise the chat shorthand only at a block boundary. Leave language
 * labels, artifact hints and longer Markdown fences to the host parser. */
export function opensCompactFence(line: string): boolean {
  if (!line.startsWith('```') || line.startsWith('````')) return false;
  const body = line.slice(3);
  if (!body.trim()) return false;
  if (closesCompactFence(body)) return true;
  return !body.includes('```') && !/^[\w+#.-]+(?:\s+[\w+#.-]+)*$/.test(body.trim());
}

/** A closing delimiter can follow code directly or stand on its own line. */
export function closesCompactFence(line: string): boolean {
  return /(?:^|[^`])```[ \t]*$/.test(line);
}
