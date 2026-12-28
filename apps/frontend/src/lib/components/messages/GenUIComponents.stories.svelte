<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';
  import { ui, type GenUIComponent } from '@chatto/client';
  import MessageUI from './MessageUI.svelte';
  import { preview } from './genUIPreview';

  const { Story } = defineMeta({
    title: 'GenUI/Components',
    component: MessageUI,
    tags: ['autodocs']
  });

  const text = ui.stack(
    ui.heading('Design review'),
    ui.text('A short update for the team.'),
    ui.text('Updated five minutes ago', 'muted'),
    ui.text('<strong>Plain text stays literal</strong>', 'code')
  );
  const meters = ui.stack(
    ui.meter('Backlog', { value: 0, max: 8 }),
    ui.meter('In progress', { value: 3, max: 8 }),
    ui.meter('Done', { value: 8, max: 8 })
  );
  const buttons = ui.row(
    ui.button('Save', { id: 'save' }, { variant: 'primary' }),
    ui.button('Edit', { id: 'edit' }),
    ui.button('Add item', { id: 'add' }, { variant: 'quiet', icon: 'plus' }),
    ui.button('Delete', { id: 'delete' }, { variant: 'danger' }),
    ui.button('Locked', { id: 'locked' }, { disabled: true })
  );
  const actions = ui.actions(
    ui.button('Cancel', { id: 'cancel' }, { variant: 'quiet' }),
    ui.button('Save changes', { id: 'save', submit: true }, { variant: 'primary' })
  );
  const input = ui.input('title', 'Title', {
    required: true,
    placeholder: 'What needs to change?'
  });
  const notes = ui.textarea('notes', 'Notes', {
    description: 'Use at least ten characters or leave this blank.',
    rows: 4,
    minLength: 10
  });
  const mixed = ui.fieldGroup(
    'Review topics',
    ui.input('first', 'First topic', { required: true, value: 'Navigation' }),
    ui.input('second', 'Second topic', {
      required: true,
      error: 'Choose a different topic.',
      value: 'Navigation'
    }),
    ui.input('third', 'Third topic', { disabled: true, value: 'Typography' })
  );
  function topics(expanded = false) {
    return ui.form(
      'topics',
      ui.fieldGroup(
        'Review topics',
        ui.input('first', 'First topic', { required: true }),
        ui.input('second', 'Second topic', { required: true }),
        expanded
          ? ui.input('third', 'Third topic', { required: true })
          : ui.button('Add topic', { id: 'add-topic' }, { variant: 'quiet', icon: 'plus' })
      ),
      actions
    );
  }
  const badges = ui.row(
    ui.badge('Draft'),
    ui.badge('In review', 'info'),
    ui.badge('Ready', 'success'),
    ui.badge('Expiring', 'warning'),
    ui.badge('Blocked', 'danger')
  );
  const details = ui.keyValueList(
    { label: 'Owner', value: 'Alice Winter' },
    { label: 'Destination', value: 'Production' },
    { label: 'Region', value: 'Europe · Frankfurt' }
  );
  const progress = ui.stack(
    ui.progress('Waiting for a runner'),
    ui.progress('Build', { value: 0, max: 8 }),
    ui.progress('Tests', { value: 64, max: 100 }),
    ui.progress('Published', { value: 1, max: 1 })
  );
  const options = [
    { value: 'today', label: 'Today' },
    { value: 'tomorrow', label: 'Tomorrow' }
  ];
  const layout = ui.stack(
    { ...ui.section('Release checklist', meters), description: 'Progress by team' },
    ui.divider(),
    ui.row(ui.text('Next review'), ui.text('Friday at 10:00', 'muted'))
  );

  function sample(root: GenUIComponent) {
    let current = root;
    return preview(ui.document(root), (id) => {
      if (id === 'add-topic') {
        current = topics(true);
        return ui.document(current);
      }
      const feedback = ui.text('Preview action · ' + id, 'muted');
      return ui.document(
        current.type === 'form'
          ? { ...current, children: current.children.toSpliced(-1, 0, feedback) }
          : ui.stack(current, feedback)
      );
    });
  }
</script>

{#snippet example(root: GenUIComponent)}
  <MessageUI
    server={sample(root)}
    author="Review Bot"
    roomId="room"
    messageId="preview"
    archived={false}
    onlyContent
  />
{/snippet}

<Story name="Text" asChild>{@render example(text)}</Story>
<Story name="Meter" asChild>{@render example(meters)}</Story>
<Story name="Button" asChild>{@render example(buttons)}</Story>
<Story name="Stack and row" asChild>{@render example(ui.stack(text, buttons))}</Story>
<Story name="Section and divider" asChild>{@render example(layout)}</Story>
<Story name="Input" asChild>{@render example(ui.form('title', input, actions))}</Story>
<Story name="Textarea" asChild>{@render example(ui.form('notes', notes, actions))}</Story>
<Story name="Field group" asChild>{@render example(topics())}</Story>
<Story name="Field group with mixed requirements" asChild
  >{@render example(ui.form('mixed', mixed, actions))}</Story
>
<Story name="Form and actions" asChild
  >{@render example(ui.form('review', input, notes, actions))}</Story
>
<Story name="Narrow actions" asChild
  ><div class="w-64 max-w-full">{@render example(ui.form('compact', input, actions))}</div></Story
>

<Story name="Badges" asChild>{@render example(badges)}</Story>
<Story name="Key-value list" asChild>{@render example(details)}</Story>
<Story name="Progress" asChild>{@render example(progress)}</Story>
<Story name="Radio choice" asChild
  >{@render example(
    ui.form('day', ui.choice('day', 'Delivery day', options, { required: true }), actions)
  )}</Story
>
<Story name="Dropdown choice" asChild
  >{@render example(
    ui.form(
      'delivery',
      ui.choice('day', 'Preferred day', options, { appearance: 'select', value: 'today' }),
      actions
    )
  )}</Story
>
<Story name="Checkboxes" asChild
  >{@render example(
    ui.form(
      'notifications',
      ui.checkbox('email', 'Email me', { value: 'true' }),
      ui.checkbox('digest', 'Weekly digest'),
      ui.checkbox('agree', 'Confirm these changes', { required: true }),
      actions
    )
  )}</Story
>
