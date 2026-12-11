// node --test tools/smoke/proposals.test.mjs
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';
import { en } from '../../frontend/src/i18n/en.ts';
import { hans } from '../../frontend/src/i18n/zh-Hans.ts';
import { hant } from '../../frontend/src/i18n/zh-Hant-HK.ts';
import { proposalRefusal, savedMark, savedStill } from '../../frontend/src/proposals.ts';

const at = Date.parse('2026-12-10T09:00:00Z');
const msg = (id, role, created) => ({ id, sessionId: 's', role, created, completed: 0, parts: [] });

test('a change saved in a conversation the page shows ends its line at the next message of the member', () => {
  const shown = [msg('msg_01', 'user', at - 60000), msg('msg_02', 'assistant', at - 50000)];
  const mark = savedMark(shown, new Date(at).toISOString(), at);
  assert.deepEqual(mark, { after: 'msg_02' });
  assert.equal(savedStill(mark, shown), true);
  assert.equal(savedStill(mark, [...shown, msg('msg_03', 'assistant', at + 1000)]), true);
  assert.equal(savedStill(mark, [...shown, msg('msg_03', 'user', at + 1000)]), false);
});

test('a change saved in a conversation the page never loaded is a line until the member writes after the save', () => {
  // Saved from another window: this page had none of the conversation's messages.
  const mark = savedMark([], new Date(at).toISOString(), at + 5000);
  // The conversation loads later, with what came before the save: the line is shown.
  const before = [msg('msg_01', 'user', at - 60000), msg('msg_02', 'assistant', at - 50000)];
  assert.equal(savedStill(mark, before), true, 'the line is shown once the conversation loads');
  // A reply after the save leaves it; the member's next message ends it.
  assert.equal(savedStill(mark, [...before, msg('msg_03', 'assistant', at + 1000)]), true);
  assert.equal(savedStill(mark, [...before, msg('msg_03', 'user', at + 1000)]), false);
  // By the time Go gives, not the page's clock.
  assert.deepEqual(mark, { since: at });
});

test('with no time of the save, the page takes its own clock', () => {
  assert.deepEqual(savedMark([], undefined, at), { since: at });
  assert.deepEqual(savedMark([], 'not a time', at), { since: at });
  assert.equal(savedStill(undefined, []), false);
});

test('the refusals Go gives a code to are said in each language, and nothing else is', () => {
  // Go's own errors, as connectors_answer.go makes them.
  const go = readFileSync(new URL('../../internal/desktop/connectors_answer.go', import.meta.url), 'utf8');
  const said = [...go.matchAll(/errors\.New\("([^"]+)"\)/g)].map((m) => m[1]);
  for (const e of said) assert.ok(proposalRefusal(e), `Go's "${e}" is said in the member's language`);
  const keys = said.map((e) => proposalRefusal(e));
  assert.deepEqual(keys, ['connProposalAnswering', 'connProposalAnswered']);
  for (const table of [en, hans, hant]) for (const key of keys) assert.ok(table[key]?.trim(), key);
  assert.notEqual(hans.connProposalAnswering, en.connProposalAnswering);
  assert.notEqual(hant.connProposalAnswered, hans.connProposalAnswered);
  // Words of another error that happen to say the same are not taken for it.
  assert.equal(proposalRefusal('that proposal is being saved or declined already'), '');
  assert.equal(proposalRefusal('the card main is no longer there: the proposal is out of date'), '');
});
