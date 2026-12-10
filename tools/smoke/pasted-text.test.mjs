// Run with Node 24: node --test tools/smoke/pasted-text.test.mjs
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { serializePastes, splitPastes, pastedLines } from '../../frontend/src/pastedText.ts';

test('pasted content round-trips exactly, including nested markers and whitespace', () => {
  const first = { id: 'a', name: 'Pasted text #1', content: '\r\nHello 🧪\r\n  \n' };
  const second = { id: 'b', name: 'Pasted text #2', content: serializePastes('nested', [first]) };
  assert.deepEqual(splitPastes(serializePastes('Investigate', [first, second])), { text: 'Investigate', pastes: [first, second] });
  assert.deepEqual(splitPastes(serializePastes('', [first])), { text: '', pastes: [first] });
  assert.equal(pastedLines('a\r\nb\rc\n'), 3);
  assert.equal(pastedLines('a\n\nb'), 3);
  assert.equal(pastedLines(''), 1);
});

test('ordinary or malformed text is never silently removed', () => {
  for (const text of ['ordinary text', '\n\n--- Spark pasted text v1: invalid ---\nhello', serializePastes('prompt', [{ id: 'a', name: 'test', content: 'hello' }]).slice(0, -4)]) {
    assert.deepEqual(splitPastes(text), { text, pastes: [] });
  }
});
