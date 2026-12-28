import { Code, isConnectCode } from '@chatto/client/api/connect';
import {
  type MessageUIHandle,
  type MessageUIPublicationStatus,
  ui,
  validateGenUI,
  type MessageUIViewChange
} from '@chatto/client';

interface Vote {
  userId: string;
  choice: number;
  editing: boolean;
}

export interface Poll {
  question: string;
  options: string[];
  votes: Vote[];
}

// Keep a batch of encrypted personal documents well below the snapshot limit.
export const capacity = 24;

export function parsePoll(body: string, login: string): Poll | undefined {
  const match = /^@(\S+)\s+([\s\S]+)$/.exec(body.trim());
  if (match?.[1]?.toLowerCase() !== login.toLowerCase()) return;
  const [question, ...options] = match[2]!.split('|').map((part) => part.trim());
  return makePoll(question ?? '', options);
}

export function makePoll(question: string, options: string[]): Poll | undefined {
  if (
    !question ||
    options.length < 2 ||
    options.length > 10 ||
    new Set(options.map((option) => option.toLowerCase())).size !== options.length ||
    options.some((option) => !option || [...option].length > 80) ||
    Buffer.byteLength(JSON.stringify([question, ...options])) > 600
  )
    return;
  const poll = { question, options, votes: [] };
  if (validateGenUI(shared(poll)).ok) return poll;
}

function choices(poll: Poll, current?: Vote) {
  return poll.options.map((label, index) =>
    ui.button(
      label,
      { id: (current ? 'pick-' : 'vote-') + index },
      { variant: current?.choice === index ? 'primary' : 'default' }
    )
  );
}

export function shared(poll: Poll) {
  const title = ui.text(poll.question, 'heading');
  return ui.document(
    poll.votes.length >= capacity
      ? ui.stack(title, ui.text('This poll is full.'))
      : ui.stack(title, ...choices(poll))
  );
}

function personal(poll: Poll, vote: Vote) {
  const title = ui.text(poll.question, 'heading');
  const selection = ui.text('You voted for ' + poll.options[vote.choice]);
  if (vote.editing)
    return ui.document(
      ui.stack(
        title,
        selection,
        ...choices(poll, vote),
        ui.divider(),
        ui.button('Cancel', { id: 'cancel' })
      )
    );

  const meters = poll.options.map((label, index) => {
    const value = poll.votes.filter((v) => v.choice === index).length;
    return ui.meter(label, { value, max: poll.votes.length });
  });
  return ui.document(
    ui.stack(
      title,
      ...meters,
      ui.divider(),
      selection,
      ui.row(ui.button('Change vote', { id: 'change' }))
    )
  );
}

export function allViews(poll: Poll): MessageUIViewChange[] {
  return [
    { document: shared(poll) },
    ...poll.votes.map((vote) => ({
      userId: vote.userId,
      document: personal(poll, vote)
    }))
  ];
}

// Only accept actions that make sense for this voter's current step.
export function apply(poll: Poll, userId: string, action: string): MessageUIViewChange[] {
  const vote = poll.votes.find((v) => v.userId === userId);
  if (vote && action === (vote.editing ? 'cancel' : 'change')) {
    vote.editing = !vote.editing;
    return [{ userId, document: personal(poll, vote) }];
  }
  // A returning voter may see the shared form after a rebuild. Restore
  // their own view without counting a second vote.
  if (vote && poll.options.some((_, i) => action === 'vote-' + i))
    return [{ userId, document: personal(poll, vote) }];
  if (vote && !vote.editing) return [];
  const choice = poll.options.findIndex((_, i) => action === (vote ? 'pick-' : 'vote-') + i);
  if (choice < 0 || (!vote && poll.votes.length >= capacity)) return [];
  if (vote) {
    vote.choice = choice;
    vote.editing = false;
  } else poll.votes.push({ userId, choice, editing: false });

  const changes: MessageUIViewChange[] = [];
  if (!vote && poll.votes.length === capacity) changes.push({ document: shared(poll) });
  for (const voter of poll.votes) {
    if (!voter.editing) changes.push({ userId: voter.userId, document: personal(poll, voter) });
  }
  return changes;
}

export const preparing = ui.document(ui.text('A poll is being prepared.'));

export function setupForm(count: number, error?: { index: number; message: string }) {
  return ui.document(
    ui.form(
      'poll',
      ui.section(
        'Create a poll',
        ui.input('question', 'Question', {
          required: true,
          maxLength: 200,
          error: error?.index === -1 ? error.message : undefined,
          placeholder: 'What would you like to ask?'
        }),
        ui.fieldGroup(
          'Options',
          ...Array.from({ length: count }, (_, i) =>
            ui.input('option' + i, 'Option ' + (i + 1), {
              required: true,
              maxLength: 80,
              error: i === error?.index ? error.message : undefined
            })
          ),
          ...(count < 10
            ? [ui.button('Add option', { id: 'add-' + count }, { variant: 'quiet', icon: 'plus' })]
            : [])
        )
      ),
      ui.text('The room will see the question and options.', 'muted'),
      ui.actions(
        ui.button('Cancel', { id: 'cancel-setup' }, { variant: 'quiet' }),
        ui.button('Create poll', { id: 'create', submit: true }, { variant: 'primary' })
      )
    )
  );
}

// Only a fresh post can repair its missing first write. At startup a missing
// snapshot may be a moderator's removal, so never call this from sync.
export async function finishInitialPublication(
  publication: MessageUIPublicationStatus | undefined,
  handle: Pick<MessageUIHandle, 'update' | 'getPublication'>,
  changes: MessageUIViewChange[]
) {
  if (publication?.status !== 'unavailable') return false;
  const current = await handle.getPublication();
  if (current?.status === 'available') return true;
  if (current?.status === 'unsupported' || (!current && publication.revision)) return false;
  try {
    const result = await handle.update(changes, { expectedRevision: current?.revision ?? null });
    return result.status === 'available';
  } catch (error) {
    if (!isConnectCode(error, Code.Aborted)) throw error;
    return (await handle.getPublication())?.status === 'available';
  }
}
