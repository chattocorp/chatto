<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';
  import { ui, visitGenUI, type GenUIDocument } from '@chatto/client';
  import { preview } from './genUIPreview';
  import create from '../../../../../../schema/genui/v1/examples/poll-create.json';
  import errors from '../../../../../../schema/genui/v1/examples/poll-errors.json';
  import voting from '../../../../../../schema/genui/v1/examples/poll-voting.json';
  import results from '../../../../../../schema/genui/v1/examples/poll-results.json';
  import MessageUI from './MessageUI.svelte';

  const { Story } = defineMeta({
    title: 'GenUI/Poll Bot',
    component: MessageUI,
    tags: ['autodocs']
  });

  function pollAction(id: string, document: GenUIDocument, values?: Record<string, string>) {
    if (id === 'add-option') {
      const doc = structuredClone(document);
      visitGenUI(doc.root, (group) => {
        if (group.type !== 'fieldGroup') return;
        const i = group.children.length;
        group.children.splice(
          i - 1,
          i === 10 ? 1 : 0,
          ui.input('option-' + i, 'Option ' + i, { required: true, maxLength: 80 })
        );
      });
      return doc;
    } else if (values) {
      const options = Object.entries(values).filter(([key]) => key !== 'question');
      return ui.document(
        ui.stack(
          ui.heading(values.question ?? 'Choose a time'),
          ui.row(...options.map(([key, label]) => ui.button(label, { id: key })))
        )
      );
    } else if (id === 'cancel') return ui.document(ui.text('Poll cancelled.'));
    else {
      const choices: ReturnType<typeof ui.meter>[] = [];
      visitGenUI(document.root, (node) => {
        if (node.type === 'button')
          choices.push(ui.meter(node.label, { value: Number(node.action.id === id), max: 1 }));
      });
      return ui.document(ui.stack(ui.heading('Results'), ...choices));
    }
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
    server={preview(input, pollAction, pending)}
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
