// node --test tools/smoke/chat-echoes.test.mjs
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { afterRead, fitsCommand, hasUserBubble } from '../../frontend/src/store/echoes.ts';

const user = (id, text) => ({ id, role: 'user', parts: text === undefined ? [] : [{ id: 'text', type: 'text', text }] });

test('a delayed read cannot erase a live echo, even after its placeholder is gone', () => {
  const first = user('1', 'old');
  const before = { messages: [first], live: true, loaded: true, pending: [{ text: 'mine' }] };
  const snapshot = { messages: [first], live: true };
  const now = { ...before, messages: [first, user('2', 'mine')], pending: [] };
  assert.equal(afterRead(before, now, snapshot), undefined);
  // A later read that starts after the echo can legitimately remove it.
  assert.equal(afterRead(now, now, snapshot), snapshot);
  // A snapshot that removed a message must not be undone by a slower read.
  assert.equal(afterRead(now, before, { messages: now.messages }), undefined);
});

test('the first read still brings the history and preserves parts received during the read', () => {
  const before = { messages: [], loaded: false, live: false };
  const now = { ...before, messages: [user('2', 'mine'), user('3', 'next')] };
  const read = { messages: [user('1', 'older'), user('2')], live: true };
  assert.deepEqual(afterRead(before, now, read).messages, [read.messages[0], ...now.messages]);
});

test('a message from another window cannot settle a known command, even if it mentions the arguments', () => {
  const commands = [{ name: 'review', lead: 'Review the following:', words: true }];
  const fits = (text) => fitsCommand('/review a', text, commands);
  assert.equal(fits('from another window'), false);
  assert.equal(fits('Review the following: a longer argument'), false);
  assert.equal(fits('Review the following: a'), true);
  assert.equal(fitsCommand('/review', 'Review the following:', commands), true);
  assert.equal(fitsCommand('/dynamic', 'server-generated prompt', [{ name: 'dynamic' }]), true);
});

test('a bubble waits for text or a file, even if folded details arrive first', () => {
  assert.equal(hasUserBubble(user('1')), false);
  assert.equal(hasUserBubble(user('1', '  ')), false);
  assert.equal(hasUserBubble(user('1', '/review')), true);
  assert.equal(hasUserBubble({ parts: [{ id: 'part', type: 'file' }] }), true);
  for (const type of ['skill', 'note']) {
    assert.equal(hasUserBubble({ parts: [{ id: 'part', type, text: 'folded' }] }), false);
  }
});
