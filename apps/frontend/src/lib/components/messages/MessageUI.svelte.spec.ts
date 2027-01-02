import '../../../app.css';
import { Code, ConnectError } from '@connectrpc/connect';
import {
  genUIFieldKey,
  type GenUIForm,
  type GenUIField,
  ui,
  validateGenUI,
  type MessageUIState,
  type Server
} from '@chatto/client';
import { it, expect, vi } from 'vitest';
import { userEvent } from 'vitest/browser';
import { tick } from 'svelte';
import { render } from 'vitest-browser-svelte';
import voting from '../../../../../../schema/genui/v1/examples/poll-voting.json';
import results from '../../../../../../schema/genui/v1/examples/poll-results.json';
import MessageUI from './MessageUI.svelte';

function available(id: string, input: unknown): MessageUIState {
  const result = validateGenUI(input);
  if (!result.ok) throw new Error(result.error);
  return { status: 'available', instanceId: 'preview', view: { id, document: result.document } };
}

async function setup(initial = available('choices', voting), archived = false, onlyContent = true) {
  let receive!: (state: MessageUIState) => void;
  let reset!: Parameters<Server['onReset']>[0];
  const submit = vi.fn(async () => ({ interactionId: 'click' }));
  const edits = new Map<string, string>();
  const stop = vi.fn();
  const refresh = vi.fn();
  const server = {
    sessionEnded: false,
    closed: false,
    onReset(listener: typeof reset) {
      reset = listener;
      return vi.fn();
    },
    messageUI: vi.fn(() => ({
      subscribe(listener: typeof receive) {
        receive = listener;
        listener(initial);
        return stop;
      },
      submit,
      edit: (form: GenUIForm, field: GenUIField, value: string) => {
        if (initial.status === 'available')
          receive({ ...initial, edits: edits.set(genUIFieldKey(form, field), value) });
      },
      setPending: vi.fn(),
      refresh
    }))
  };
  const rendered = await render(MessageUI, {
    props: {
      server,
      author: 'Poll Bot',
      roomId: 'room',
      messageId: 'original',
      archived,
      onlyContent
    }
  });
  return {
    rendered,
    server,
    submit,
    stop,
    refresh,
    update: (s: MessageUIState) => receive(s),
    reset: () => reset({ privacy: true, retainView: false })
  };
}

it('uses form spacing by default and respects an explicit gap', async () => {
  const form = ui.form('poll', ui.input('question', 'Question'));
  const { rendered, update } = await setup(available('default', ui.document(form)));
  const frame = rendered.container.querySelector<HTMLElement>('[role="group"]')!;
  const gap = () => getComputedStyle(frame.firstElementChild!).rowGap;
  await tick();
  expect(getComputedStyle(frame).paddingInlineStart).toBe('20px');
  expect(gap()).toBe('16px');
  update(available('compact', ui.document({ ...form, gap: 'small' })));
  await tick();
  expect(gap()).toBe('4px');
});

it.each([true, false])(
  'frames live views and hides empty frames (UI only: %s)',
  async (onlyContent) => {
    const { rendered, update } = await setup({ status: 'loading' }, false, onlyContent);
    const group = rendered.container.querySelector<HTMLElement>('[role="group"]')!;
    await tick();
    expect(group.hidden).toBe(!onlyContent);
    for (const state of [
      available('choices', voting),
      available('counts', results),
      { status: 'unavailable' } as const
    ]) {
      update(state);
      await tick();
      expect(group.checkVisibility()).toBe(true);
      const style = getComputedStyle(group);
      expect(style.borderTopStyle).toBe('solid');
      expect(style.borderTopColor).not.toBe(style.backgroundColor);
      expect(parseFloat(style.borderTopWidth)).toBeGreaterThan(0);
      expect(parseFloat(style.paddingInlineStart)).toBeGreaterThan(0);
    }
    update({ status: 'removed' });
    await tick();
    expect(group.checkVisibility()).toBe(false);
  }
);

it('submits the rendered view via keyboard and locks all controls until a new view arrives', async () => {
  const { rendered, server, submit, update } = await setup();
  expect(server.messageUI).toHaveBeenCalledWith({ roomId: 'room', messageId: 'original' });
  const pizza = rendered.getByRole('button', { name: 'Pizza' });
  await expect.element(pizza).toBeEnabled();
  (pizza.element() as HTMLButtonElement).focus();
  await userEvent.keyboard('{Enter}');
  expect(submit).toHaveBeenCalledExactlyOnceWith({ id: 'choices', document: voting }, 'vote-pizza');
  for (const button of rendered.container.querySelectorAll('button'))
    expect(button.disabled).toBe(true);
  update(available('choices', voting));
  await expect.element(pizza).toBeDisabled();
  update(available('counts', results));
  const meter = rendered.getByRole('meter', { name: 'Pizza' });
  await expect.element(meter).toHaveAttribute('aria-valuenow', '6');
  await expect.element(meter).toHaveAttribute('aria-valuemax', '10');
  await expect.element(rendered.getByRole('group')).toHaveFocus();
  expect(rendered.container.textContent).toContain('You voted for Pizza');
  expect(rendered.container.querySelector('button')).toBeNull();
});

it('keeps focus on a surviving action, then drops controls on removal', async () => {
  const { rendered, update } = await setup();
  const sushi = rendered.getByRole('button', { name: 'Sushi' });
  await expect.element(sushi).toBeEnabled();
  (sushi.element() as HTMLButtonElement).focus();
  update(available('replacement', ui.document(ui.button('Fish', { id: 'vote-sushi' }))));
  await expect.element(rendered.getByRole('button', { name: 'Fish' })).toHaveFocus();
  update({ status: 'removed' });
  await tick();
  expect(rendered.container.querySelector('button')).toBeNull();
});

it('renders only literal content, wraps long labels in a narrow RTL layout and respects archived rooms', async () => {
  const label = 'long'.repeat(32);
  const { rendered } = await setup(
    available(
      'literal',
      ui.document(
        ui.stack(
          ui.text('<img src="https://invalid.example/">'),
          ui.row(ui.button(label, { id: 'test' }), ui.button('Other', { id: 'other' }))
        )
      )
    ),
    true
  );
  rendered.container.style.width = '210px';
  rendered.container.dir = 'rtl';
  await expect.element(rendered.getByRole('button', { name: label })).toBeDisabled();
  expect(rendered.container.querySelector('img,a')).toBeNull();
  expect(rendered.container.textContent).toContain('<img');
  expect(rendered.container.scrollWidth).toBeLessThanOrEqual(210);
});

it('shows stale feedback without resubmitting and retries a failed read explicitly', async () => {
  const { rendered, submit, refresh, update } = await setup();
  submit.mockRejectedValueOnce(new ConnectError('stale', Code.FailedPrecondition));
  await rendered.getByRole('button', { name: 'Pizza' }).click();
  await expect.element(rendered.getByRole('status')).toMatchTextContent('Choices changed');
  expect(submit).toHaveBeenCalledOnce();
  update({ status: 'error', error: new Error('private') });
  await rendered.getByRole('button', { name: 'Try again' }).click();
  expect(refresh).toHaveBeenCalledOnce();
  expect(rendered.container.textContent).not.toContain('private');
  update({ status: 'unsupported' });
  await tick();
  expect(rendered.container.textContent).toContain('Interactive message');
  expect(rendered.container.querySelector('button')).toBeNull();
});

it('clears private results before a new session subscribes', async () => {
  const { rendered, update, reset, server, stop } = await setup();
  update(available('personal', results));
  await tick();
  expect(rendered.container.textContent).toContain('You voted');
  reset();
  await tick();
  expect(rendered.container.textContent).not.toContain('You voted');
  await expect.element(rendered.getByRole('button', { name: 'Pizza' })).toBeEnabled();
  expect(server.messageUI).toHaveBeenCalledTimes(2);
  expect(stop).toHaveBeenCalledOnce();
});

it('reports uncertainty on a lost response and clears it on a late replacement', async () => {
  const { rendered, submit, update } = await setup();
  submit.mockRejectedValueOnce(new ConnectError('lost', Code.Unavailable));
  await rendered.getByRole('button', { name: 'Pizza' }).click();
  await expect.element(rendered.getByRole('status')).toMatchTextContent('No confirmation');
  update(available('counts', results));
  await tick();
  expect(rendered.container.textContent).toContain('You voted');
  expect(rendered.container.textContent).not.toContain('No confirmation');
  expect(submit).toHaveBeenCalledOnce();
});

it('does not confirm a vote when no reply arrives', async () => {
  const { rendered, submit } = await setup();
  const choice = rendered.getByRole('button', { name: 'Sushi' });
  await choice.click();
  await expect.element(choice).toBeDisabled();
  await expect
    .element(rendered.getByRole('status'), { timeout: 8000 })
    .toMatchTextContent('No confirmation');
  await expect.element(choice).toBeEnabled();
  expect(submit).toHaveBeenCalledOnce();
}, 10000);

it('keeps multiline Enter local and submits only the selected form', async () => {
  const doc = ui.document(
    ui.stack(
      ui.form(
        'a',
        ui.textarea('notes', 'Notes', { value: 'First', rows: 3 }),
        ui.button('Send', { id: 'send', submit: true })
      ),
      ui.form('b', ui.input('notes', 'Private', { value: 'Other' }))
    )
  );
  const { rendered, submit } = await setup(available('form', doc));
  const field = rendered.getByRole('textbox', { name: 'Notes' });
  await expect.element(field).toBeVisible();
  await field.click();
  await userEvent.keyboard('{End}{Enter}');
  expect(submit).not.toHaveBeenCalled();
  await expect.element(field).toHaveValue('First\n');
  await rendered.getByRole('button', { name: 'Send' }).click();
  expect(submit).toHaveBeenCalledExactlyOnceWith({ id: 'form', document: doc }, 'send', {
    values: { notes: 'First\n' }
  });
});

it('focuses the added field when an existing row remounts', async () => {
  const row = ui.row(ui.input('first', 'First'));
  const add = ui.button('Add', { id: 'add' });
  const { rendered, update } = await setup(
    available('one', ui.document(ui.form('poll', row, add)))
  );
  await rendered.getByRole('button', { name: 'Add' }).click();
  update(
    available(
      'two',
      ui.document(ui.form('poll', ui.text('Options'), row, ui.input('second', 'Second'), add))
    )
  );
  await expect.element(rendered.getByRole('textbox', { name: 'Second' })).toHaveFocus();
});

it('clears delivery feedback when editing before local validation', async () => {
  const form = ui.form(
    'poll',
    ui.input('name', 'Name', { required: true, value: 'A' }),
    ui.button('Send', { id: 'send', submit: true })
  );
  const { rendered, submit } = await setup(available('one', ui.document(form)));
  submit.mockRejectedValueOnce(new ConnectError('lost', Code.Unavailable));
  const send = rendered.getByRole('button', { name: 'Send' });
  await send.click();
  await expect.element(rendered.getByRole('status')).toMatchTextContent('No confirmation');
  const field = rendered.getByRole('textbox');
  await field.fill('');
  await send.click();
  await expect.element(field).toHaveAttribute('aria-invalid', 'true');
  expect(rendered.container.textContent).not.toContain('No confirmation');
  expect(submit).toHaveBeenCalledOnce();
});

it('numbers alternatives, aligns the actions and describes only the submit button', async () => {
  const form = ui.form(
    'poll',
    ui.section(
      'Create a poll',
      ui.fieldGroup(
        'Options',
        ui.input('first', 'Option 1', { required: true }),
        ui.input('second', 'Option 2', { required: true }),
        ui.button('Add option', { id: 'add' }, { variant: 'quiet', icon: 'plus' })
      )
    ),
    ui.actions(
      ui.button('Cancel', { id: 'cancel' }, { variant: 'quiet' }),
      ui.button('Create poll', { id: 'create', submit: true }, { variant: 'primary' })
    )
  );
  const { rendered } = await setup(available('grouped', ui.document(form)));
  const group = rendered.getByRole('group', { name: 'Options' });
  await expect.element(group).toBeVisible();
  const second = group.getByRole('textbox', { name: 'Option 2' });
  await second.click({ position: { x: 16, y: 18 } });
  await expect.element(second).toHaveFocus();
  const cancel = rendered.getByRole('button', { name: 'Cancel' });
  const send = rendered.getByRole('button', { name: 'Create poll' });
  expect(cancel.element().getBoundingClientRect().top).toEqual(
    send.element().getBoundingClientRect().top
  );
  expect(cancel.element().hasAttribute('aria-describedby')).toBe(false);
  const notice = document.getElementById(send.element().getAttribute('aria-describedby')!);
  expect(notice?.textContent).toContain('“Create poll” sends your answers to Poll Bot');
  await send.click();
  await expect.element(group.getByRole('textbox', { name: 'Option 1' })).toHaveFocus();
});

it('focuses an unanswered choice and sends only the selected IDs and checkbox state', async () => {
  const options = [
    { label: 'Morning', value: 'am' },
    { label: 'Afternoon', value: 'pm' }
  ];
  const { rendered, submit } = await setup(
    available(
      'choice',
      ui.document(
        ui.form(
          'signup',
          ui.choice('time', 'Time', options, { required: true }),
          ui.choice('backup', 'Backup', options, { appearance: 'select', value: 'pm' }),
          ui.checkbox('notify', 'Notify me', { required: true }),
          ui.button('Book', { id: 'book', submit: true })
        )
      )
    )
  );
  const book = rendered.getByRole('button', { name: 'Book' });
  await book.click();
  const first = rendered.getByRole('radio', { name: 'Morning' });
  await expect.element(first).toHaveFocus();
  await userEvent.keyboard('{ArrowDown}');
  await expect
    .element(rendered.getByRole('radio', { name: 'Afternoon' }))
    .toHaveAttribute('aria-checked', 'true');
  const backup = rendered.getByRole('combobox', { name: 'Backup' });
  await backup.selectOptions('No selection');
  await expect.element(backup).toHaveValue('');
  await book.click();
  expect(submit).not.toHaveBeenCalled();
  await expect.element(rendered.getByRole('checkbox')).toHaveFocus();
  await userEvent.keyboard(' ');
  await book.click();
  expect(submit).toHaveBeenCalledWith(expect.anything(), 'book', {
    values: { time: 'pm', backup: '', notify: 'true' }
  });
});

it('distinguishes measurements, determinate and unknown progress, and renders literal details', async () => {
  const { rendered } = await setup(
    available(
      'summary',
      ui.document(
        ui.stack(
          ui.badge('Active', 'success'),
          ui.keyValueList({ label: 'Owner', value: '<b>Alice</b>' }),
          ui.meter('Votes', { value: 2, max: 5 }),
          ui.progress('Deploy', { value: 3, max: 4 }),
          ui.progress('Scanning')
        )
      )
    )
  );
  await expect.element(rendered.getByText('Active')).toBeVisible();
  await expect.element(rendered.getByText('<b>Alice</b>')).toBeVisible();
  await expect.element(rendered.getByRole('meter')).toHaveAttribute('aria-valuetext', '2 / 5');
  await expect
    .element(rendered.getByRole('progressbar', { name: 'Deploy' }))
    .toHaveAttribute('aria-valuenow', '3');
  await expect
    .element(rendered.getByRole('progressbar', { name: 'Scanning' }))
    .not.toHaveAttribute('aria-valuenow');
});
