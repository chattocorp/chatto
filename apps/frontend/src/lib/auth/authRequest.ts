/**
 * Post JSON to an auth endpoint of the origin server.
 *
 * Throws an `Error` with the server message, or `fallbackMessage`, when the
 * server refuses the request. Network errors propagate unchanged.
 */
export async function postAuthRequest(
  path: string,
  body: Record<string, unknown>,
  fallbackMessage: string,
  headers: Record<string, string> = {}
): Promise<Response> {
  const response = await fetch(path, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', ...headers },
    body: JSON.stringify(body),
    credentials: 'include'
  });
  if (response.ok) return response;
  const result = await response.json().catch(() => ({}));
  throw new Error(result.error || fallbackMessage);
}
