<script module lang="ts">
  import { defineMeta } from '@storybook/addon-svelte-csf';
  import { ui, type GenUIComponent } from '@chatto/client';
  import { people } from '../../../stories/screens/fixtures';
  import MessageView from './MessageView.svelte';
  import MessageUI from './MessageUI.svelte';
  import { preview } from './genUIPreview';

  const { Story } = defineMeta({
    title: 'GenUI/Bot scenarios',
    parameters: { layout: 'fullscreen' },
    tags: ['autodocs']
  });

  // Each response replaces the whole view, just as a bot would. No network or shared state.
  type Scenario = {
    bot: string;
    request: string;
    start: GenUIComponent;
    respond: (id: string, values: Record<string, string>) => GenUIComponent;
  };

  function simulate({ start, respond }: Scenario) {
    return preview(ui.document(start), (id, _, values) =>
      ui.document(id === 'back' ? start : respond(id, values ?? {}))
    );
  }

  const back = (label: string) => ui.button(label, { id: 'back' }, { variant: 'quiet' });
  const primary = (label: string, id: string) => ui.button(label, { id }, { variant: 'primary' });

  const meeting = {
    bot: 'Calendar Bot',
    request: 'Can we find half an hour for the design review tomorrow?',
    start: ui.section(
      'Design review',
      ui.keyValueList(
        { label: 'When', value: 'Tuesday, 12 January' },
        { label: 'Duration', value: '30 minutes' },
        { label: 'Guests', value: 'Alice, Amara and Haruka' }
      ),
      ui.row(ui.badge('Everyone available', 'success'), ui.text('Berlin time', 'muted')),
      ui.row(
        ...['09:30', '11:00', '15:30'].map((time) =>
          ui.button(time, { id: 'slot-' + time.replace(':', '') })
        )
      )
    ),
    respond(id) {
      const time = id.slice(-4);
      const slot = time.slice(0, 2) + ':' + time.slice(2);
      return id.startsWith('slot-')
        ? ui.section(
            'Meet at ' + slot + '?',
            ui.text('This will invite Alice, Amara and Haruka.'),
            ui.actions(back('Other times'), primary('Send invitations', 'book-' + time))
          )
        : ui.section(
            'Invitations sent',
            ui.text('Design review · Tuesday at ' + slot + ' in Berlin'),
            back('Reschedule')
          );
    }
  } satisfies Scenario;

  const task = {
    bot: 'Task Bot',
    request: 'Who can finish the onboarding work before Friday?',
    start: ui.stack(
      ui.row(ui.text('WEB-184', 'code'), ui.badge('Ready for review', 'info')),
      ui.heading('Simplify the sign-up flow'),
      ui.keyValueList({ label: 'Due', value: 'Friday' }, { label: 'Owner', value: 'Unassigned' }),
      ui.progress('Checks passed', { value: 3, max: 4 }),
      ui.divider(),
      ui.text('Still to do · Test keyboard navigation on the welcome screen.'),
      ui.actions(primary('Assign to me', 'claim'))
    ),
    respond(id) {
      return id === 'claim'
        ? ui.section(
            'Assigned to Alice Winter',
            ui.text('Test keyboard navigation on the welcome screen.'),
            ui.actions(back('Unassign'), primary('Mark complete', 'done'))
          )
        : ui.section(
            'WEB-184 complete',
            ui.progress('Checks passed', { value: 4, max: 4 }),
            back('Reopen')
          );
    }
  } satisfies Scenario;

  const release = {
    bot: 'Release Bot',
    request: 'Is the checkout fix ready for production?',
    start: ui.stack(
      ui.heading('Approve production release?'),
      ui.row(ui.badge('Production', 'warning'), ui.badge('Staging healthy', 'success')),
      ui.keyValueList(
        { label: 'Service', value: 'checkout-api' },
        { label: 'Version', value: 'v2.8.3 → v2.8.4' }
      ),
      ui.text('Fixes duplicate receipts when a payment is retried.'),
      ui.progress('Tests passed', { value: 128, max: 128 }),
      ui.actions(
        ui.button('Block release', { id: 'block' }, { variant: 'danger' }),
        primary('Approve release', 'approve')
      )
    ),
    respond(id) {
      if (id === 'refresh')
        return ui.section(
          'Release complete',
          ui.progress('Instances updated', { value: 20, max: 20 }),
          ui.text('All instances healthy.', 'muted')
        );
      return id === 'block'
        ? ui.section(
            'Release blocked',
            ui.badge('On hold', 'danger'),
            ui.text('Production remains on v2.8.3.'),
            back('Review again')
          )
        : ui.section(
            'Rolling out v2.8.4',
            ui.progress('Instances updated', { value: 5, max: 20 }),
            ui.progress('Checking error rates'),
            primary('Refresh status', 'refresh')
          );
    }
  } satisfies Scenario;

  const priorities = [
    { value: 'normal', label: 'Normal' },
    { value: 'urgent', label: 'Meeting blocked' }
  ];
  const support = {
    bot: 'Help Desk',
    request: 'The projector in Studio 2 keeps cutting out. Can someone take a look?',
    start: ui.form(
      'ticket',
      ui.section(
        'Open a support ticket',
        ui.input('location', 'Room', { value: 'Studio 2', required: true, maxLength: 64 }),
        ui.choice('priority', 'Priority', priorities, {
          appearance: 'select',
          value: 'normal',
          required: true
        }),
        ui.textarea('details', 'What went wrong?', {
          value: 'The projector loses its signal every few minutes.',
          required: true,
          rows: 3,
          maxLength: 300
        })
      ),
      ui.actions(ui.button('Send to IT', { id: 'send', submit: true }, { variant: 'primary' }))
    ),
    respond(_, values) {
      return ui.section(
        'Ticket IT-428 opened',
        ui.badge('Open', 'info'),
        ui.keyValueList(
          { label: 'Room', value: values.location },
          { label: 'Priority', value: priorities.find((p) => p.value === values.priority)!.label },
          { label: 'Team', value: 'Workplace support' }
        ),
        ui.text(values.details),
        back('Edit ticket')
      );
    }
  } satisfies Scenario;

  const quiz = {
    bot: 'Language Tutor',
    request: 'Give me a quick Spanish vocabulary challenge.',
    start: ui.form(
      'quiz',
      ui.row(ui.badge('Spanish', 'info'), ui.text('False friends', 'muted')),
      ui.choice(
        'translation',
        'What does “actualmente” mean?',
        [
          { value: 'actually', label: 'Actually' },
          { value: 'currently', label: 'Currently' },
          { value: 'eventually', label: 'Eventually' }
        ],
        { required: true }
      ),
      ui.actions(ui.button('Check answer', { id: 'answer', submit: true }, { variant: 'primary' }))
    ),
    respond(_, values) {
      return ui.stack(
        values.translation === 'currently'
          ? ui.badge('Correct!', 'success')
          : ui.badge('It means “currently”.', 'warning'),
        ui.text('Actualmente vivo en Madrid.'),
        ui.text('I currently live in Madrid.', 'muted'),
        back('Try again')
      );
    }
  } satisfies Scenario;

  const menu = [
    { value: 'squash', label: 'Roast squash bowl' },
    { value: 'soup', label: 'Miso noodle soup' },
    { value: 'wrap', label: 'Falafel wrap' }
  ];
  const lunch = {
    bot: 'Kitchen Bot',
    request: 'What’s on the lunch menu today?',
    start: ui.form(
      'lunch',
      ui.section(
        'Lunch at the studio',
        ui.keyValueList(
          { label: 'Order by', value: '11:30' },
          { label: 'Collection', value: 'Kitchen · 12:30' }
        ),
        ui.choice('dish', 'Main dish', menu, { required: true }),
        ui.checkbox('fruit', 'Add seasonal fruit', { description: 'Included in the price' })
      ),
      ui.actions(ui.button('Review order', { id: 'review', submit: true }, { variant: 'primary' }))
    ),
    respond(id, values) {
      if (id === 'order')
        return ui.section(
          'Lunch order',
          ui.badge('Confirmed', 'success'),
          ui.text('Pick up at 12:30 in the kitchen.'),
          back('Cancel order')
        );
      return ui.section(
        'Review order',
        ui.keyValueList(
          { label: 'Lunch', value: menu.find((d) => d.value === values.dish)!.label },
          { label: 'Fruit', value: values.fruit ? 'Included' : 'No' },
          { label: 'Total', value: '€6.50' }
        ),
        ui.actions(back('Change order'), primary('Place order', 'order'))
      );
    }
  } satisfies Scenario;
</script>

<script lang="ts">
  import { provideUserProfiles } from '$lib/state/userProfiles.svelte';

  provideUserProfiles();
</script>

{#snippet conversation(scenario: Scenario)}
  {@const login = scenario.bot.toLowerCase().replaceAll(' ', '-')}
  {@const actor = { ...people.bob, id: login, login, displayName: scenario.bot, isBot: true }}
  <div class="mx-auto max-w-3xl space-y-3 py-4">
    <MessageView
      eventId={login + '-request'}
      actor={people.alice}
      displayName={people.alice.displayName}
      body={scenario.request}
    >
      {#snippet headerMeta()}<span class="text-xs text-muted">09:41</span>{/snippet}
    </MessageView>
    <MessageView eventId={login} {actor} displayName={scenario.bot}>
      {#snippet headerMeta()}<span class="text-xs text-muted">09:42</span>{/snippet}
      {#snippet afterBody()}
        <MessageUI
          server={simulate(scenario)}
          author={scenario.bot}
          roomId="general"
          messageId={login}
          archived={false}
          onlyContent
        />
      {/snippet}
    </MessageView>
  </div>
{/snippet}

<Story name="Schedule a meeting" asChild>{@render conversation(meeting)}</Story>
<Story name="Claim a task" asChild>{@render conversation(task)}</Story>
<Story name="Review a release" asChild>{@render conversation(release)}</Story>
<Story name="File a support ticket" asChild>{@render conversation(support)}</Story>
<Story name="Vocabulary quiz" asChild>{@render conversation(quiz)}</Story>
<Story name="Order lunch" asChild>{@render conversation(lunch)}</Story>
