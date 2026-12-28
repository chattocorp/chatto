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
      ui.text('Tuesday, 12 January · 30 minutes · Berlin time', 'muted'),
      ui.text('Alice, Amara and Haruka are all free at these times.'),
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
      ui.text('WEB-184  /  Ready for review', 'code'),
      ui.heading('Simplify the sign-up flow'),
      ui.meter('Checks passed (of 4)', { value: 3, max: 4 }),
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
            ui.meter('Checks passed (of 4)', { value: 4, max: 4 }),
            back('Reopen')
          );
    }
  } satisfies Scenario;

  const release = {
    bot: 'Release Bot',
    request: 'Is the checkout fix ready for production?',
    start: ui.stack(
      ui.heading('Approve production release?'),
      ui.text('checkout-api  ·  v2.8.3 → v2.8.4', 'code'),
      ui.text('Fixes duplicate receipts when a payment is retried.'),
      ui.divider(),
      ui.text('128 tests passed · Staging healthy', 'muted'),
      ui.actions(
        ui.button('Block release', { id: 'block' }, { variant: 'danger' }),
        primary('Approve release', 'approve')
      )
    ),
    respond(id) {
      if (id === 'refresh')
        return ui.section(
          'Release complete',
          ui.meter('Updated (of 20)', { value: 20, max: 20 }),
          ui.text('All instances healthy.', 'muted')
        );
      return id === 'block'
        ? ui.section(
            'Release blocked',
            ui.text('Production remains on v2.8.3.'),
            back('Review again')
          )
        : ui.section(
            'Rolling out v2.8.4',
            ui.meter('Updated (of 20)', { value: 5, max: 20 }),
            ui.text('No new errors in the last five minutes.', 'muted'),
            primary('Refresh status', 'refresh')
          );
    }
  } satisfies Scenario;

  const support = {
    bot: 'Help Desk',
    request: 'The projector in Studio 2 keeps cutting out. Can someone take a look?',
    start: ui.form(
      'ticket',
      ui.section(
        'Open a support ticket',
        ui.input('location', 'Room', { value: 'Studio 2', required: true, maxLength: 64 }),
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
        ui.text(values.location + ' · Assigned to workplace support', 'muted'),
        ui.text(values.details),
        back('Edit ticket')
      );
    }
  } satisfies Scenario;

  const quiz = {
    bot: 'Language Tutor',
    request: 'Give me a quick Spanish vocabulary challenge.',
    start: ui.stack(
      ui.text('Spanish · False friends', 'muted'),
      ui.heading('What does “actualmente” mean?'),
      ui.row(
        ui.button('Actually', { id: 'actually' }),
        ui.button('Currently', { id: 'currently' }),
        ui.button('Eventually', { id: 'eventually' })
      )
    ),
    respond(id) {
      return ui.section(
        id === 'currently' ? 'Correct!' : 'It means “currently”.',
        ui.text('Actualmente vivo en Madrid.'),
        ui.text('I currently live in Madrid.', 'muted'),
        back('Try again')
      );
    }
  } satisfies Scenario;

  const menu = ['Roast squash bowl', 'Miso noodle soup', 'Falafel wrap'];
  const lunch = {
    bot: 'Kitchen Bot',
    request: 'What’s on the lunch menu today?',
    start: ui.section(
      'Lunch at the studio',
      ui.text('Order by 11:30 · Collect from the kitchen at 12:30', 'muted'),
      ...menu.map((dish, i) => ui.button(dish, { id: 'dish-' + i }))
    ),
    respond(id) {
      const dish = menu[Number(id.at(-1))];
      return id.startsWith('dish-')
        ? ui.section(
            dish,
            ui.text('One portion · €6.50'),
            ui.actions(back('Change dish'), primary('Place order', 'order-' + id.at(-1)))
          )
        : ui.section(
            'Order confirmed',
            ui.text(dish + ' · Pick up at 12:30'),
            back('Cancel order')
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
