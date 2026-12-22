import { expect, it, vi } from 'vitest';
import { render } from 'vitest-browser-svelte';
import { serverConfig } from '$lib/frontendConfig';
import ServerHandoffCard from './ServerHandoffCard.svelte';

it('explains a locked destination without offering to add or contacting it', ({
  onTestFinished
}) => {
  serverConfig.locked = true;
  const request = vi.spyOn(window, 'fetch').mockRejectedValue(new Error('unexpected request'));
  onTestFinished(() => {
    request.mockRestore();
    serverConfig.locked = false;
  });
  const { container } = render(ServerHandoffCard, { origin: 'https://unknown.example' });
  expect(container.querySelector('h1')?.textContent).toBe('This server is not available here.');
  expect(container.querySelector('button, a, img')).toBeNull();
  expect(request).not.toHaveBeenCalled();
});
