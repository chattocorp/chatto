import { expect, it } from 'vitest';
import { Drafts } from './drafts';

it('restores an interrupted first send and a subsequent draft after reauthorization', () => {
  const drafts = new Drafts();
  drafts.resume('viewer-room', 'older');
  drafts.save('older', 'another draft');
  drafts.save(null, 'next', 'pending');
  const root = drafts.resume('viewer-room', 'older');
  expect(root).toBeNull();
  expect(drafts.take(root)).toEqual({ text: 'pending\n\nnext', uncertain: true });
  expect(drafts.take('older').text).toBe('another draft');
});
it('recovers pending replies only for the same viewer and destination', () => {
  const drafts = new Drafts();
  drafts.resume('original', 'root');
  drafts.save('root', '', 'unsent');
  expect(drafts.take(drafts.resume('original', 'root')).text).toBe('unsent');
  drafts.save('root', 'private');
  drafts.resume('different', 'root');
  expect(drafts.take('root').text).toBe('');
  drafts.save('root', 'private');
  drafts.clear();
  expect(drafts.take('root').text).toBe('');
});
