// node --test tools/smoke/schedule-notes.test.mjs
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { en } from '../../frontend/src/i18n/en.ts';
import { hans } from '../../frontend/src/i18n/zh-Hans.ts';
import { hant } from '../../frontend/src/i18n/zh-Hant-HK.ts';
import { endedKey, endNotes, placeEnded, planTurns, runEvents, shownAs, verdict, withoutMarker } from '../../frontend/src/scheduleNotes.ts';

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
    for (const key of [...Object.values(endedKey), 'schedulePaused', 'scheduleResume', 'scheduleRunEvent', 'scheduleRunsFolded']) {
      assert.ok(words[key], key);
    }
    for (const key of Object.values(endedKey)) assert.match(words[key], /\{name\}.*\{at\}/s, key);
    assert.match(words.schedulePaused, /\{name\}.*\{when\}/s);
  }
});

// --- the messages of scheduled runs ---

const again = 'Check it again now, and end with the `[DONE]` or `[WAITING]` line as before.';
const brief = '\n\n---\nSpark asks this again every 10 minutes, in this conversation, until you say it is over. Each time, check it now.';
const prompt = (name, lead = 'Check build #490.') => `${lead}\n\n(Sent by the schedule “${name}”, 2026-12-10 09:00 Thu, Hong Kong time.)${brief}`;
let clock = at('09:00');
const text = (t, mark) => ({ id: `p${clock}`, type: 'text', text: t, ...(mark ? { schedule: mark } : {}) });
const turn = (words, reply, mark) => {
  clock += 600000;
  return {
    user: { id: `u${clock}`, sessionId: 's', role: 'user', created: clock, completed: 0, parts: [text(words, mark)] },
    replies: [{ id: `a${clock}`, sessionId: 's', role: 'assistant', created: clock + 1000, completed: clock + 5000, parts: [text(reply)] }],
  };
};
const mark = { id: 'sch_490', run: 'run_1', name: 'release-build #490' };
const run = (reply, first = false) => turn(first ? prompt(mark.name) : again, reply, mark);
const waiting = '[WAITING] Still building.';
const shape = (items) => items.map((x) => (x.kind === 'turn' ? x.index : x.kind === 'fold' ? x.indexes : `ended:${x.schedule.id}`));

test('a watch\'s checks still waiting fold; done, news, the member and an ended row break the fold', () => {
  clock = at('09:00');
  const turns = [
    turn('Watch build #490 for me.', 'Proposed.'),
    run(waiting, true), run(waiting), run(`**${waiting}**`),
    run('The build moved to the test stage.'), // news
    run(waiting), run(waiting),
    run('Build #490 passed.\n\n[DONE] Build #490 passed.'),
    turn('Thanks.', 'You are welcome.'),
  ];
  const ended = sch('sch_490', { ended: new Date(turns[7].user.created + 30000).toISOString(), endedWhy: 'done' });
  const { items, events } = planTurns(turns, [ended], [ended]);
  assert.deepEqual(shape(items), [0, [1, 2, 3], 4, [5, 6], 7, 'ended:sch_490', 8]);
  assert.deepEqual(events.map((e) => e?.n), [undefined, 1, 2, 3, 4, 5, 6, 7, undefined]);
  assert.equal(events[1].name, 'release-build #490');
  assert.equal(events[1].text, prompt(mark.name));
  assert.equal(verdict('Done.\n> **[done]** it passed'), 'done');
  assert.equal(verdict('No marker here.'), '');
});

test('the latest check of a watch still going stays shown; one ended row closes the sequence', () => {
  clock = at('09:00');
  const turns = [run(waiting, true), run(waiting), run(waiting)];
  const on = sch('sch_490', { on: true, runs: [{ outcome: 'running' }] });
  assert.deepEqual(shape(planTurns(turns, [], [on]).items), [[0, 1], 2]);
  // A skipped due time goes ahead of a run that still waits for the member.
  const skipped = sch('sch_490', { on: false, runs: [{ outcome: 'skipped' }, { outcome: 'waiting' }] });
  assert.deepEqual(shape(planTurns(turns, [], [skipped]).items), [[0, 1], 2]);
  // Not known (a conversation's own window): the latest stays shown.
  assert.deepEqual(shape(planTurns(turns, [], undefined).items), [[0, 1], 2]);
  // Over (or gone), the last one folds too.
  assert.deepEqual(shape(planTurns(turns, [], []).items), [[0, 1, 2]]);
  // An ended row between two checks parts them.
  const mid = sch('other', { ended: new Date(turns[1].user.created + 1000).toISOString(), endedWhy: 'once' });
  assert.deepEqual(shape(planTurns(turns, [mid], []).items), [[0, 1], 'ended:other', 2]);
});

test('a run sent before Spark marked them is told by its text, in each language', () => {
  clock = at('09:00');
  const zh = `汇总昨天失败的构建。\n\n（由定时任务「每天早上汇总构建」发送，香港时间 2026-12-10 09:00 Thu。）\n\n附带的文件：\n- /workspace/uploads/build-owners.md`;
  const hk = `看看構建。\n\n（由定時任務「構建」發送，香港時間 2026-12-10 09:00 Thu。）`;
  const turns = [turn(prompt('nightly'), waiting), turn(again, waiting), turn(zh, 'ok'), turn(hk, 'ok')];
  const events = runEvents(turns.map((t) => t.user));
  assert.deepEqual(events.map((e) => e && [e.key, e.name, e.n]), [
    ['name:nightly', 'nightly', 1], ['name:nightly', 'nightly', 2], ['name:每天早上汇总构建', '每天早上汇总构建', 1], ['name:構建', '構建', 1],
  ]);
});

test('the member\'s own words that look like a run are theirs', () => {
  clock = at('09:00');
  const line = '(Sent by the schedule “nightly”, 2026-12-10 09:00 Thu, Hong Kong time.)';
  const looks = [
    again, // a check's words with no run before them
    line, // the line alone, with no prompt before it
    `Why does it say\n\n> ${line}`, // quoted
    `What is this?\n\n${line}\n\nAnd why?`, // words after it
    `Look:\n\n(Sent by the schedule “nightly”, yesterday, Hong Kong time.)`, // not Spark's time
    `Look: ${line}`, // not a paragraph of its own
  ];
  const events = runEvents(looks.map((t) => turn(t, 'ok').user));
  assert.deepEqual(events, looks.map(() => undefined));
  // An errand's outcome is never a run, whatever it says.
  const errand = turn(prompt('nightly'), 'ok').user;
  errand.parts[0].errand = { id: 'e', agent: 'x', title: 't', state: 'done' };
  assert.equal(runEvents([errand])[0], undefined);
});

test('a fold is broken by the member\'s own message between the checks', () => {
  clock = at('09:00');
  const turns = [run(waiting, true), run(waiting), turn('Any news?', 'Not yet.'), run(waiting), run(waiting)];
  assert.deepEqual(shape(planTurns(turns, [], []).items), [[0, 1], 2, [3, 4]]);
});

test('a check\'s reply is shown without its mark, and the stored text keeps it', () => {
  const stored = 'Build #490 passed: 1,212 tests.\n\n[DONE] Build #490 passed.';
  assert.equal(withoutMarker(stored), 'Build #490 passed: 1,212 tests.\n\nBuild #490 passed.');
  assert.equal(stored, 'Build #490 passed: 1,212 tests.\n\n[DONE] Build #490 passed.');
  assert.equal(verdict(stored), 'done', 'what is stored still reads as done');
  assert.equal(withoutMarker('[WAITING] Still building.'), 'Still building.');
  assert.equal(withoutMarker('**[WAITING]** Still building.'), 'Still building.');
  assert.equal(withoutMarker('**[waiting] Still building.**'), '**Still building.**');
  assert.equal(withoutMarker('`[DONE]`: it passed'), 'it passed');
  assert.equal(withoutMarker('It is still compiling. [WAITING]'), 'It is still compiling.');
  assert.equal(withoutMarker('Still going.\n\n[WAITING]'), 'Still going.');
  // A mark within the reply, not at a start or end, stays.
  assert.equal(withoutMarker('Line one.\nThe [DONE] list.\nLast line.'), 'Line one.\nThe [DONE] list.\nLast line.');
});
