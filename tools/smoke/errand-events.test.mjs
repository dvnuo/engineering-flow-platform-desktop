// node --test tools/smoke/errand-events.test.mjs
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { errandEvent, errandRuns, eventState } from '../../frontend/src/errandEvents.ts';
import { fill } from '../../frontend/src/i18n/fill.ts';

const mark = { id: 'e7', agent: 'billing', title: 'Invoice numbers', state: 'done' };
const user = (parts) => ({ id: 'm', sessionId: 's', role: 'user', created: 1, completed: 0, parts });

test('the message Spark sends when an errand ends is an event, by its mark', () => {
  const event = errandEvent(user([
    { id: 'p1', type: 'text', text: 'Errand e7 “Invoice numbers” is done: billing has replied.\n\n(Sent by Spark for the assistant “billing”.)', errand: mark },
    { id: 'p2', type: 'note', title: 'What billing replied', text: 'INV-<year>-<n>' },
  ]));
  assert.deepEqual(event?.mark, mark);
  assert.equal(event?.line, 'Errand e7 “Invoice numbers” is done: billing has replied.');
  assert.equal(event?.reply?.text, 'INV-<year>-<n>');
  // One with nothing folded under it, such as a failed errand's, is one too.
  const failed = errandEvent(user([{ id: 'p1', type: 'text', text: 'Errand e8 failed.', errand: { ...mark, state: 'failed', error: 'x' } }]));
  assert.equal(failed?.mark?.state, 'failed');
  assert.equal(failed?.reply, undefined);
});

test('one sent before Spark marked them is told by the reply folded under it', () => {
  const event = errandEvent(user([
    { id: 'p1', type: 'text', text: '交办 e7「发票编号」已完成：billing 已回复。\n\n（由 Spark 代助手「billing」发送，香港时间 2026-12-10 15:04 Thu。）' },
    { id: 'p2', type: 'note', title: 'billing 的回复', text: '…' },
  ]));
  assert.equal(event?.mark, undefined);
  assert.equal(event?.line, '交办 e7「发票编号」已完成：billing 已回复。');
  // It does not say how the errand ended, so its row gives no sign of it: a stopped one carries a note too.
  assert.equal(eventState(event), 'old');
  const stopped = errandEvent(user([
    { id: 'p1', type: 'text', text: 'Errand e9 “Export” was stopped before billing had finished.' },
    { id: 'p2', type: 'note', title: 'What billing replied', text: 'It was stopped where it ran.' },
  ]));
  assert.equal(eventState(stopped), 'old');
});

test('a marked row tells how the errand ended', () => {
  const of = (state) => eventState(errandEvent(user([{ id: 'p1', type: 'text', text: 'x', errand: { ...mark, state } }])));
  assert.equal(of('done'), 'done');
  assert.equal(of('failed'), 'failed');
  assert.equal(of('stopped'), 'stopped');
  assert.equal(of('something new'), 'done');
});

test("a row's words take a title as it is written", () => {
  assert.equal(fill('“{title}” failed at {name}: {error}', { name: 'billing', title: 'Fix {error} now', error: 'it broke' }),
    '“Fix {error} now” failed at billing: it broke');
  assert.equal(fill('{name} replied on “{title}”', { name: 'a{title}', title: 't' }), 'a{title} replied on “t”');
  assert.equal(fill('{count} errands came back {other}', { count: '3' }), '3 errands came back {other}');
});

test("the member's own words, a skill they called and a reply are no event", () => {
  assert.equal(errandEvent(user([{ id: 'p1', type: 'text', text: 'Ask billing how invoices are numbered.' }])), undefined);
  assert.equal(errandEvent(user([{ id: 'p1', type: 'skill', title: 'pptx', text: '…' }, { id: 'p2', type: 'text', text: '/pptx' }])), undefined);
  assert.equal(errandEvent({ ...user([{ id: 'p1', type: 'text', text: 'x', errand: mark }]), role: 'assistant' }), undefined);
  assert.equal(errandEvent(undefined), undefined);
});

test('events that follow each other with nothing between them go under one heading', () => {
  const e = (replies = 0) => ({ event: true, replies });
  const m = (replies = 1) => ({ event: false, replies });
  assert.deepEqual(errandRuns([m(), e(0), e(0), e(2), m()]), [0, 3, 0, 0, 0]);
  // A reply between two events parts them.
  assert.deepEqual(errandRuns([e(1), e(1)]), [0, 0]);
  assert.deepEqual(errandRuns([e(0), e(1), e(0), e(0)]), [2, 0, 2, 0]);
  // One alone has no heading.
  assert.deepEqual(errandRuns([m(), e(0), m()]), [0, 0, 0]);
  assert.deepEqual(errandRuns([]), []);
});
