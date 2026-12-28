/** Keep missing labels distinct from explicit plain text for automatic detection. */
export function normalizeLanguageToken(info: string | null | undefined): string | null {
  return (
    info
      ?.trim()
      .toLowerCase()
      .match(/[a-z0-9+#_.-]+/)?.[0] ?? null
  );
}

/** Use plain text for display when the fence has no language. */
export function normalizeCodeLanguage(info: string | null | undefined): string {
  return normalizeLanguageToken(info) ?? 'text';
}
