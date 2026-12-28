import assert from 'node:assert/strict';
import test from 'node:test';
import { validateGenUI } from '@chatto/client';
import { allViews, apply, capacity, parsePoll, shared, finishInitialPublication } from './poll.ts';
import { Store } from './store.ts';

function lunch() {
  return parsePoll('  @PollBot Lunch? | Pizza | Sushi ', 'pollbot')!;
}

test('parse a direct mention and reject malformed or ambiguous polls', () => {
  assert.deepEqual(lunch(), { question: 'Lunch?', options: ['Pizza', 'Sushi'], votes: [] });
  for (const body of [
    'Lunch? | Pizza | Sushi',
    '@other Lunch? | Pizza | Sushi',
    '@pollbot | A | B',
    '@pollbot Q | A',
    '@pollbot Q | A | a',
    '@pollbot Q | A | ',
    '@pollbot Q | A | \u200b',
    '@pollbot Q | A | ' + 'b'.repeat(81),
    '@pollbot ' + '💥'.repeat(150) + ' | A | B',
    '@pollbot Q | 0|1|2|3|4|5|6|7|8|9|10'
  ]) {
    assert.equal(parsePoll(body, 'pollbot'), undefined);
  }
});

test('one choice per voter, only personal results and no hidden counts', () => {
  const poll = lunch();
  const form = shared(poll);
  for (const action of ['vote--1', 'vote-2', 'vote-01', 'change', 'pick-0', 'cancel'])
    assert.deepEqual(apply(poll, 'alice', action), []);
  assert.deepEqual(
    apply(poll, 'alice', 'vote-0').map((c) => c.userId),
    ['alice']
  );
  const previous = allViews(poll)[1];
  assert.deepEqual(apply(poll, 'alice', 'vote-1'), [previous]);
  assert.equal(poll.votes[0]?.choice, 0);
  assert.deepEqual(shared(poll), form);
  assert.deepEqual(
    apply(poll, 'bob', 'vote-1').map((c) => c.userId),
    ['alice', 'bob']
  );
  for (const view of allViews(poll)) assert.ok(validateGenUI(view.document).ok);
});

test('changing keeps the previous vote until replacement and cancel shows fresh totals', () => {
  const poll = lunch();
  apply(poll, 'alice', 'vote-0');
  const edit = apply(poll, 'alice', 'change');
  assert.ok(validateGenUI(edit[0]?.document).ok);
  assert.deepEqual(
    apply(poll, 'bob', 'vote-1').map((c) => c.userId),
    ['bob']
  );
  assert.equal(poll.votes[0]?.choice, 0);
  assert.deepEqual(apply(poll, 'alice', 'cancel')[0], allViews(poll)[1]);
  apply(poll, 'alice', 'change');
  apply(poll, 'alice', 'pick-1');
  assert.deepEqual(
    poll.votes.map((v) => v.choice),
    [1, 1]
  );
});

test('a full poll still allows changes but rejects new voters', () => {
  const poll = lunch();
  for (let i = 0; i < capacity; i++) apply(poll, String(i), 'vote-0');
  assert.deepEqual(apply(poll, 'extra', 'vote-0'), []);
  assert.match(JSON.stringify(shared(poll)), /poll is full/);
  apply(poll, '0', 'change');
  apply(poll, '0', 'pick-1');
  assert.equal(poll.votes[0]?.choice, 1);
});

test('a repeated interaction cannot reopen editing after cancel', (t) => {
  const db = new Store(':memory:', 'test');
  t.after(() => db.close());
  db.add('r', 'm', 'request', lunch(), false);
  assert.ok(db.hasRequest('request'));
  assert.equal(db.read('m', 'other'), undefined);
  const read = () => db.read('m', 'r')!;
  const click = (id: string, action: string) => db.record('m', read().poll, id, 'alice', action);
  click('1', 'vote-0');
  assert.equal(read().dirty, true);
  db.setDirty('m', false);
  assert.equal(read().dirty, false);
  click('2', 'change');
  click('3', 'cancel');
  assert.deepEqual(click('2', 'change'), []);
  assert.equal(read().poll.votes[0]?.editing, false);
  db.remove('m');
  assert.deepEqual(db.targets(), []);
});

test('private setups are independent and remember cancellation before retraction', (t) => {
  const store = new Store(':memory:', 'bot');
  t.after(() => store.close());
  store.start('room', 'first', 'one', 'alice');
  store.start('room', 'second', 'two', 'alice');
  store.addOption('first');
  store.cancel('second');
  assert.equal(store.setup('first', 'room')?.count, 3);
  assert.equal(store.setup('second', 'room')?.cancelled, true);
  assert.equal(store.setup('second', 'other'), undefined);
  assert.equal(store.hasRequest('two'), true);
  store.remove('second');
  assert.deepEqual(store.targets(), [{ roomId: 'room', messageId: 'first' }]);
});

test('repair a failed first publish only against the missing snapshot', async () => {
  const poll = lunch();
  let writes = 0;
  const ok = await finishInitialPublication(
    { status: 'unavailable' },
    {
      async getPublication() {
        return undefined;
      },
      async update(changes, options) {
        writes++;
        assert.equal(options?.expectedRevision, null);
        assert.deepEqual(changes, allViews(poll));
        return { status: 'available', revision: 'new' };
      }
    },
    allViews(poll)
  );
  assert.equal(ok, true);
  assert.equal(writes, 1);
});

test('a failed metadata read does not overwrite a successful first save', async () => {
  const ok = await finishInitialPublication(
    { status: 'unavailable' },
    {
      async getPublication() {
        return { status: 'available', revision: 'saved' };
      },
      async update() {
        throw new Error('unexpected write');
      }
    },
    allViews(lunch())
  );
  assert.equal(ok, true);
});
