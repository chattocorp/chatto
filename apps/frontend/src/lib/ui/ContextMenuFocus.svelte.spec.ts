import { tick } from 'svelte';
import { expect, it, onTestFinished, vi } from 'vitest';
import { userEvent } from 'vitest/browser';
import { render } from 'vitest-browser-svelte';
import { testSnippet } from '$lib/test-utils';
import ContextMenu from './ContextMenu.svelte';
import { navigationVisits } from '$lib/navigation/mutationCompletion';

// Use native popovers and dialogs here. ContextMenu.svelte.spec.ts stubs both.
async function openMenu({ point = false, focusCommand = true } = {}) {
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
  const view = await render(ContextMenu, {
    props: {
      ...(point ? { position: { x: 20, y: 30 } } : { anchor: trigger }),
      presentation: 'floating' as const,
      onclose: async () => view.unmount(),
      children: testSnippet('<button type="button">Command</button>')
    }
  });
  const command = view.container.querySelector('button')!;
  if (focusCommand) {
    command.focus();
    expect(command).toHaveFocus();
  }
  return { trigger, command, outside, dialog, close: view.unmount };
}

async function afterFocusReturn() {
  await tick();
  await new Promise(requestAnimationFrame);
}

it('returns lost focus once on Escape without scrolling', async () => {
  const { trigger } = await openMenu();
  const focus = vi.spyOn(trigger, 'focus');
  await userEvent.keyboard('{Escape}');
  await expect.element(trigger).toHaveFocus();
  expect(focus).toHaveBeenCalledExactlyOnceWith({ preventScroll: true });
});

it('returns focus to the previous control after entering a point menu', async () => {
  const { trigger } = await openMenu({ point: true });
  await userEvent.keyboard('{Escape}');
  await expect.element(trigger).toHaveFocus();
});

it('does not refocus a control if focus stayed outside the menu', async () => {
  const { trigger } = await openMenu({ focusCommand: false });
  const focus = vi.spyOn(trigger, 'focus');
  await userEvent.keyboard('{Escape}');
  await afterFocusReturn();
  expect(trigger).toHaveFocus();
  expect(focus).not.toHaveBeenCalled();
});

it('does not refocus the trigger after a blank outside press when focus never entered', async () => {
  const blank = document.createElement('div');
  blank.style.height = '2rem';
  document.body.prepend(blank);
  onTestFinished(() => blank.remove());
  const { trigger, command } = await openMenu({ focusCommand: false });
  const focus = vi.spyOn(trigger, 'focus');
  await new Promise(requestAnimationFrame);
  expect(trigger).toHaveFocus();
  await userEvent.click(blank);
  await expect.element(command).not.toBeInTheDocument();
  await afterFocusReturn();
  expect(focus).not.toHaveBeenCalled();
  expect(document.activeElement).toBe(document.body);
});

it('leaves focus with the control pressed outside', async () => {
  const { command, outside } = await openMenu();
  await tick();
  await userEvent.click(outside);
  await expect.element(command).not.toBeInTheDocument();
  await afterFocusReturn();
  expect(outside).toHaveFocus();
});

it('leaves focus with the target of an action', async () => {
  const { command, outside, close } = await openMenu();
  command.onclick = () => {
    close();
    outside.focus();
  };
  await userEvent.keyboard('{Enter}');
  await afterFocusReturn();
  expect(outside).toHaveFocus();
});

it('lets an editor take focus on the next frame without first focusing the trigger', async () => {
  const { trigger, command, outside, close } = await openMenu();
  const focus = vi.spyOn(trigger, 'focus');
  command.onclick = async () => {
    // The composer waits for the picker to close, then TipTap focuses on a frame.
    const closed = tick();
    close();
    await closed;
    requestAnimationFrame(() => outside.focus());
  };
  await userEvent.keyboard('{Enter}');
  await expect.element(outside).toHaveFocus();
  expect(focus).not.toHaveBeenCalled();
});

it('leaves focus in a dialog opened by an action', async () => {
  const { command, dialog, close } = await openMenu();
  command.onclick = () => {
    close();
    dialog.showModal();
  };
  await userEvent.keyboard('{Enter}');
  await afterFocusReturn();
  expect(dialog).toHaveFocus();
});

it('does not focus a removed trigger', async () => {
  const { trigger, close } = await openMenu();
  const focus = vi.spyOn(trigger, 'focus');
  trigger.remove();
  close();
  await afterFocusReturn();
  expect(focus).not.toHaveBeenCalled();
});

it('cancels the return on navigation even when the trigger persists', async () => {
  const { trigger, close } = await openMenu();
  close();
  navigationVisits.leave();
  await afterFocusReturn();
  expect(trigger).not.toHaveFocus();
});
