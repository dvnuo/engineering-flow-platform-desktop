// node --test tools/smoke/errand-doing.test.mjs
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { errandDoing, shorten, SHORT } from '../../frontend/src/errandDoing.ts';

const msg = (role, parts) => ({ id: 'm', sessionId: 's', role, created: 1, completed: 1, parts });
const tool = (name, summary) => ({ id: name + summary, type: 'tool', tool: name, summary });

test('the last text the assistant wrote, and its last three steps in order', () => {
  const doing = errandDoing([
    msg('user', [{ id: 'u', type: 'text', text: 'Tidy the release. (Sent by the member’s main assistant.)' }]),
    msg('assistant', [{ id: 't1', type: 'text', text: 'First I read the checklist.' }, tool('read', 'docs/RELEASE.md')]),
    msg('assistant', [tool('bash', 'git tag'), { id: 'r', type: 'reasoning', text: 'thinking' }, tool('glob', 'build/**'),
      { id: 't2', type: 'text', text: '  Two things need your word.  ' }, tool('question', 'Which notes?')]),
  ]);
  assert.equal(doing?.text, 'Two things need your word.');
  assert.equal(doing?.short, 'Two things need your word.');
  assert.deepEqual(doing?.steps, [{ tool: 'bash', title: 'git tag' }, { tool: 'glob', title: 'build/**' }, { tool: 'question', title: 'Which notes?' }]);
});

test('what the member wrote is not what the assistant was doing', () => {
  assert.equal(errandDoing([msg('user', [{ id: 'u', type: 'text', text: 'Do it.' }])]), null);
  assert.equal(errandDoing([]), null);
  // Steps and no text: the steps alone.
  const steps = errandDoing([msg('assistant', [{ id: 'p', type: 'tool', tool: 'edit', title: 'Edit src/config.go' }])]);
  assert.equal(steps?.text, '');
  assert.deepEqual(steps?.steps, [{ tool: 'edit', title: 'Edit src/config.go' }]);
});

test('the folded line is one line of at most 140 characters, counted as characters', () => {
  const long = 'word '.repeat(60);
  const short = shorten(long, SHORT);
  assert.ok(short.endsWith('…') && Array.from(short).length <= SHORT + 1 && !short.includes('  '), short);
  assert.equal(shorten('a\n\nb', SHORT), 'a b');
  // A character outside the basic plane counts once and is never cut in two.
  const han = '𠀀'.repeat(SHORT + 5);
  assert.equal(Array.from(shorten(han, SHORT)).length, SHORT + 1);
});
