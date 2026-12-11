// node --test tools/smoke/schedule-notes.test.mjs
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { en } from '../../frontend/src/i18n/en.ts';
import { hans } from '../../frontend/src/i18n/zh-Hans.ts';
import { hant } from '../../frontend/src/i18n/zh-Hant-HK.ts';
import { endedKey, endNotes, placeEnded, shownAs } from '../../frontend/src/scheduleNotes.ts';

const at = (hhmm) => Date.parse(`2026-12-10T${hhmm}:00+08:00`);
const sch = (id, more) => ({ id, name: id, on: false, proposed: false, ...more });

const proposed = sch('proposed', { proposed: true });
const on = sch('on', { on: true });
const paused = sch('paused');
const done = sch('done', { ended: new Date(at('10:30')).toISOString(), endedWhy: 'done' });
const once = sch('once', { ended: new Date(at('09:00')).toISOString(), endedWhy: 'once' });
const limit = sch('limit', { ended: new Date(at('12:00')).toISOString(), endedWhy: 'limit' });

test('each schedule shows as proposed, on, paused or ended', () => {
  assert.equal(shownAs(proposed), 'proposed');
  assert.equal(shownAs(on), 'on');
  assert.equal(shownAs(paused), 'paused');
  assert.equal(shownAs(done), 'ended');
  // Saved before Spark said why: off with no reason is paused.
  assert.equal(shownAs(sch('old', { ended: '' })), 'paused');
  // A proposal again after it ended is a proposal.
  assert.equal(shownAs({ ...done, proposed: true }), 'proposed');
});

test('the end of the conversation keeps proposals and what is on or paused, in order', () => {
  assert.deepEqual(endNotes([proposed, done, on, once, paused, limit]).map((s) => s.id), ['proposed', 'on', 'paused']);
});

test('an ended schedule is placed among the turns by the time it ended', () => {
  const starts = [at('08:00'), at('10:00'), at('11:00')];
  const slots = placeEnded([limit, on, done, paused, once], starts);
  assert.equal(slots.length, 4);
  assert.deepEqual(slots.map((s) => s.map((x) => x.id)), [[], ['once'], ['done'], ['limit']]);
  // Before the first turn, and several in one place by time.
  const early = sch('early', { ended: new Date(at('07:00')).toISOString(), endedWhy: 'once' });
  assert.deepEqual(placeEnded([done, early, once], [at('08:00'), at('11:00')]).map((s) => s.map((x) => x.id)), [['early'], ['once', 'done'], []]);
  // No turns loaded: all after; a time that does not read goes last.
  const odd = sch('odd', { ended: 'not a time', endedWhy: 'done' });
  assert.deepEqual(placeEnded([odd, done], []).map((s) => s.map((x) => x.id)), [['done', 'odd']]);
});

test('the words of each row and the paused line are there in each language', () => {
  for (const words of [en, hans, hant]) {
    for (const key of [...Object.values(endedKey), 'schedulePaused', 'scheduleResume']) {
      assert.ok(words[key], key);
    }
    for (const key of Object.values(endedKey)) assert.match(words[key], /\{name\}.*\{at\}/s, key);
    assert.match(words.schedulePaused, /\{name\}.*\{when\}/s);
  }
});
