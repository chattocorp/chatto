<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';
  import {
    genUIFieldKey,
    visitGenUI,
    ui,
    validateGenUI,
    type MessageUIState
  } from '@chatto/client';
  import { ReactiveMap } from '@chatto/client/reactivity';
  import type { ComponentProps } from 'svelte';
  import create from '../../../../../../schema/genui/v1/examples/poll-create.json';
  import errors from '../../../../../../schema/genui/v1/examples/poll-errors.json';
  import voting from '../../../../../../schema/genui/v1/examples/poll-voting.json';
  import results from '../../../../../../schema/genui/v1/examples/poll-results.json';
  import MessageUI from './MessageUI.svelte';

  const { Story } = defineMeta({
    title: 'Features/Messages/MessageUI',
    component: MessageUI,
    tags: ['autodocs']
  });

  // Exercise the real frame, bindings and focus handling with a local message source.
  function preview(
    input: unknown,
    pendingAction?: string
  ): ComponentProps<typeof MessageUI>['server'] {
    const edits = new ReactiveMap<string, string>();
    let revision = 0;
    function state(source: unknown): MessageUIState {
      if (source === 'loading' || source === 'unavailable') return { status: source };
      const checked = validateGenUI(source);
      if (!checked.ok) throw new Error(checked.error);
      return {
        status: 'available',
        view: { id: String(++revision), document: checked.document },
        edits,
        pendingAction
      };
    }
    const initial = state(input);
    let send: (next: MessageUIState) => void;
    return {
      closed: false,
      sessionEnded: false,
      onReset: () => () => {},
      messageUI: () => ({
        subscribe(listener) {
          send = listener;
          listener(initial);
          return () => {};
        },
        refresh() {
          send(initial);
        },
        edit(form, field, value) {
          edits.set(genUIFieldKey(form, field), value);
        },
        setPending() {},
        async submit(view, id, { values } = {}) {
          if (id === 'add-option') {
            const doc = structuredClone(view.document);
            visitGenUI(doc.root, (group) => {
              if (group.type !== 'fieldGroup') return;
              const i = group.children.length;
              group.children.splice(
                i - 1,
                i === 10 ? 1 : 0,
                ui.input('option-' + i, 'Option ' + i, { required: true, maxLength: 80 })
              );
            });
            send(state(doc));
          } else if (values) {
            const options = Object.entries(values).filter(([key]) => key !== 'question');
            send(
              state(
                ui.document(
                  ui.stack(
                    ui.heading(values.question ?? 'Choose a time'),
                    ui.row(...options.map(([key, label]) => ui.button(label, { id: key })))
                  )
                )
              )
            );
          } else if (id === 'cancel') send(state(ui.document(ui.text('Poll cancelled.'))));
          else {
            const choices: ReturnType<typeof ui.meter>[] = [];
            visitGenUI(view.document.root, (node) => {
              if (node.type === 'button')
                choices.push(
                  ui.meter(node.label, { value: Number(node.action.id === id), max: 1 })
                );
            });
            send(state(ui.document(ui.stack(ui.heading('Results'), ...choices))));
          }
          return { interactionId: 'preview' };
        }
      })
    };
  }
  const rtl = ui.document(
    ui.form(
      'poll',
      ui.section(
        'إنشاء استطلاع',
        ui.input('question', 'السؤال', { required: true, placeholder: 'ما سؤالك؟' }),
        ui.fieldGroup(
          'الخيارات',
          ui.input('option-1', 'الخيار الأول', { required: true }),
          ui.input('option-2', 'الخيار الثاني', { required: true })
        )
      ),
      ui.actions(
        ui.button('إلغاء', { id: 'cancel' }, { variant: 'quiet' }),
        ui.button('إنشاء استطلاع', { id: 'create', submit: true }, { variant: 'primary' })
      )
    )
  );
  const maximum = ui.document(
    ui.form(
      'many',
      ui.section(
        'Choose a time for the next design review with the whole team',
        ui.fieldGroup(
          'Times',
          ...Array.from({ length: 10 }, (_, i) =>
            ui.input('time' + i, 'Time ' + (i + 1), { required: true })
          )
        )
      ),
      ui.actions(
        ui.button('Cancel', { id: 'cancel' }, { variant: 'quiet' }),
        ui.button(
          'Publish the poll for everyone in this room',
          { id: 'publish', submit: true },
          { variant: 'primary' }
        )
      )
    )
  );
</script>

{#snippet example(input: unknown, pending?: string)}
  <MessageUI
    server={preview(input, pending)}
    author="Poll Bot"
    roomId="room"
    messageId="poll"
    archived={false}
    onlyContent
  />
{/snippet}

<Story name="Create poll" globals={{ theme: 'light' }} asChild>{@render example(create)}</Story>
<Story name="Dark" globals={{ theme: 'dark' }} asChild>{@render example(create)}</Story>
<Story name="Narrow" asChild><div class="w-80 max-w-full">{@render example(create)}</div></Story>
<Story name="Right to left" asChild><div dir="rtl">{@render example(rtl)}</div></Story>
<Story name="Field error" asChild>{@render example(errors)}</Story>
<Story name="Maximum options and long labels" asChild
  ><div class="w-80 max-w-full">{@render example(maximum)}</div></Story
>
<Story name="Pending" asChild>{@render example(create, 'create')}</Story>
<Story name="Voting" asChild>{@render example(voting)}</Story>
<Story name="Results" asChild>{@render example(results)}</Story>
<Story name="Loading" asChild>{@render example('loading')}</Story>
<Story name="Unavailable" asChild>{@render example('unavailable')}</Story>
