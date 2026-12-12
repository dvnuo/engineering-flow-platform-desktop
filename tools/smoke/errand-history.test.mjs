// node --test tools/smoke/errand-history.test.mjs
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { groupEnded } from '../../frontend/src/components/agents/errandHistory.ts';

// Local midnight, even when the timestamps on the wire use a different day.
const now = new Date(2026, 0, 2, 12).getTime();
const at = (daysAgo, hour = 0, minute = 0) => new Date(2026, 0, 2 - daysAgo, hour, minute).toISOString();
const errand = (id, state, ended) => ({ id, state, ended, sent: at(10), started: at(11) });

test('ended errands follow their finish time across local midnights and leave the live list alone', () => {
  const midnight = errand('midnight', 'failed', at(0));
  const latest = errand('latest', 'done', at(0, 11));
  const previous = errand('previous', 'stopped', at(1, 23, 59));
  const lastYear = errand('last-year', 'done', at(2));
  const older = errand('older', 'done', at(10));
  const live = ['waiting', 'working', 'starting'].map((state) => errand(state, state, at(0)));
  const list = [previous, midnight, ...live, older, latest, lastYear];
  const before = structuredClone(list);
  assert.deepEqual(groupEnded(list, now), [
    { key: 'today', rows: [latest, midnight] },
    { key: 'yesterday', rows: [previous] },
    { key: 'last7', rows: [lastYear] },
    { key: 'earlier', rows: [older] },
  ]);
  assert.deepEqual(list, before);
  assert.deepEqual(groupEnded(live, now), []);
});

test('a missing or invalid finish time falls back to the last send, then the start, then the end of Earlier', () => {
  const sent = { ...errand('sent', 'done'), sent: at(1) };
  const started = { ...errand('started', 'failed', 'invalid'), sent: '', started: at(0, 10) };
  const unknown = { ...errand('unknown', 'stopped', ''), sent: 'invalid', started: 'invalid' };
  const old = errand('old', 'done', at(9));
  assert.deepEqual(groupEnded([unknown, sent, old, started], now), [
    { key: 'today', rows: [started] },
    { key: 'yesterday', rows: [sent] },
    { key: 'earlier', rows: [old, unknown] },
  ]);
});

test('all retained errands remain available beyond the former 40-row limit', () => {
  const list = Array.from({ length: 45 }, (_, i) => errand(String(i), 'done', at(0, 9, i)));
  assert.deepEqual(groupEnded(list, now), [{ key: 'today', rows: list.toReversed() }]);
});
