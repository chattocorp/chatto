import assert from 'node:assert/strict';
import test from 'node:test';
import { ClientTestSequencer } from './client-test-sequencer.ts';

function shard(files, index, count) {
  const sequencer = new ClientTestSequencer({
    config: { project: ['client'], shard: { index, count } }
  });
  return sequencer.shard(files);
}

test('independent runners cover every file once regardless of discovery order', async () => {
  const files = ['a/new', 'b/new', 'c/another', 'd/extra', 'e/last'].map((path) => ({
    moduleId: `/src/${path}.svelte.spec.ts`
  }));
  for (const count of [1, 2, 3, files.length]) {
    const seen = [];
    for (let index = 1; index <= count; index++) {
      const owned = await shard(index % 2 ? files : files.toReversed(), index, count);
      assert.ok(owned.length);
      seen.push(...owned);
    }
    assert.equal(seen.length, files.length);
    assert.deepEqual(new Set(seen), new Set(files));
  }
});

test('the lighter shard gets the short files while the composer runs', async () => {
  const files = ['tiny', 'RoomSidebar', 'MessageComposer', 'another'].map((name) => ({
    moduleId: `/src/${name}.svelte.spec.ts`
  }));
  assert.deepEqual(await shard(files, 1, 2), [files[2]]);
  assert.deepEqual(new Set(await shard(files, 2, 2)), new Set([files[0], files[1], files[3]]));
});
