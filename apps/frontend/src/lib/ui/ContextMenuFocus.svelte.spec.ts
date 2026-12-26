import { tick } from 'svelte';
import { expect, it, onTestFinished, vi } from 'vitest';
import { userEvent } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';
import { testSnippet } from '$lib/test-utils';
import ContextMenu from './ContextMenu.svelte';
import { navigationVisits } from '$lib/navigation/mutationCompletion';

// Use native popovers and dialogs here. ContextMenu.svelte.spec.ts stubs both.
function openMenu() {
  const trigger = document.createElement('button');
  const outside = document.createElement('button');
  outside.textContent = 'Outside';
  const dialog = document.createElement('dialog');
  document.body.prepend(trigger, outside, dialog);
  onTestFinished(() => {
    trigger.remove();
    outside.remove();
    dialog.remove();
  });
  trigger.focus();
  const view = render(ContextMenu, {
    props: {
      anchor: trigger,
      focusOrigin: trigger,
      presentation: 'floating' as const,
      onclose: () => view.unmount(),
      children: testSnippet('<button type="button">Command</button>')
    }
  });
  const command = view.container.querySelector('button')!;
  command.focus();
  expect(command).toHaveFocus();
  return { trigger, command, outside, dialog, close: view.unmount };
}

it('returns lost focus once on Escape without scrolling', async () => {
  const { trigger } = openMenu();
  const focus = vi.spyOn(trigger, 'focus');
  await userEvent.keyboard('{Escape}');
  await expect.element(trigger).toHaveFocus();
  expect(focus).toHaveBeenCalledExactlyOnceWith({ preventScroll: true });
});

it('leaves focus with the control pressed outside', async () => {
  const { command, outside } = openMenu();
  await tick();
  await userEvent.click(outside);
  await expect.element(command).not.toBeInTheDocument();
  await tick();
  expect(outside).toHaveFocus();
});

it('leaves focus with the target of an action', async () => {
  const { command, outside, close } = openMenu();
  command.onclick = () => {
    close();
    outside.focus();
  };
  await userEvent.keyboard('{Enter}');
  await tick();
  expect(outside).toHaveFocus();
});

it('leaves focus in a dialog opened by an action', async () => {
  const { command, dialog, close } = openMenu();
  command.onclick = () => {
    close();
    dialog.showModal();
  };
  await userEvent.keyboard('{Enter}');
  await tick();
  expect(dialog).toHaveFocus();
});

it('does not focus a removed trigger', async () => {
  const { trigger, close } = openMenu();
  const focus = vi.spyOn(trigger, 'focus');
  trigger.remove();
  close();
  await tick();
  expect(focus).not.toHaveBeenCalled();
});

it('cancels the return on navigation even when the trigger persists', async () => {
  const { trigger, close } = openMenu();
  close();
  navigationVisits.leave();
  await tick();
  expect(trigger).not.toHaveFocus();
});
