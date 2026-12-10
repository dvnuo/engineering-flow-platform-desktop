// node --test tools/smoke/names.test.mjs
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { checkTitle, fixedName, MAX_TITLE, nameAmong, nameFromFolder, shownName, whoIs } from '../../frontend/src/names.ts';

const agents = [
  { name: 'opencode-billing-service', title: '账单助手' },
  { name: 'ops', title: '' },
  { name: 'docs' },
];

test('an assistant is shown by its display name, else by its name', () => {
  assert.equal(shownName(agents[0]), '账单助手');
  assert.equal(shownName(agents[1]), 'ops');
  assert.equal(shownName(agents[2]), 'docs');
  assert.equal(nameAmong(agents, 'opencode-billing-service'), '账单助手');
  assert.equal(nameAmong(agents, 'ops'), 'ops');
  // One that is gone, or never was Spark's, by the name it had.
  assert.equal(nameAmong(agents, 'removed-one'), 'removed-one');
});

test('the fixed name goes beside the shown one only when they differ', () => {
  assert.equal(fixedName(agents[0]), 'opencode-billing-service');
  assert.equal(fixedName(agents[1]), '');
  assert.equal(fixedName({ name: 'hand', title: 'hand' }), '');
  assert.equal(whoIs(agents[0]), '账单助手\nopencode-billing-service');
  assert.equal(whoIs(agents[1]), 'ops');
});

test('a new assistant is named after its folder, as the Go side names it', () => {
  const long = 'a'.repeat(70);
  for (const [folder, want] of [
    ['billing-service_2', 'billing-service_2'],
    ['Billing', 'Billing'],
    ['billing service', 'billing-service'],
    ['  billing   service. ', 'billing-service'],
    ['账单', 'assistant'],
    ['账单 billing v2', 'billing-v2'],
    ['v1.2.3', 'v1-2-3'],
    ['---', 'assistant'],
    ['café', 'caf'],
    [long, 'a'.repeat(60)],
    ['a'.repeat(59) + ' x', 'a'.repeat(59)],
  ]) {
    assert.equal(nameFromFolder(folder), want, folder);
  }
});

test('a display name is checked as the Go side checks it', () => {
  assert.deepEqual(checkTitle(agents, 'ops', '  运维助手 '), { title: '运维助手' });
  assert.deepEqual(checkTitle(agents, 'ops', '账'.repeat(MAX_TITLE)), { title: '账'.repeat(MAX_TITLE) });
  // Empty, or its own name: shown by its name.
  assert.deepEqual(checkTitle(agents, 'ops', '   '), { title: '' });
  assert.deepEqual(checkTitle(agents, 'ops', ' ops '), { title: '' });
  assert.deepEqual(checkTitle(agents, 'ops', 'OPS'), { title: 'OPS' });
  for (const [what, title] of [
    ['65 characters', '账'.repeat(MAX_TITLE + 1)],
    ['a line break', '运维\n助手'],
    ['a tab inside', '运维\t助手'],
    ['a line separator', '运维 助手'],
    ["another assistant's name", 'DOCS'],
    ["another assistant's display name", '账单助手'],
  ]) {
    assert.ok('error' in checkTitle(agents, 'ops', title), what);
  }
  assert.equal(checkTitle(agents, 'ops', 'docs').error, '"docs" is the name of another assistant; choose another display name');
  assert.equal(checkTitle(agents, 'ops', '账单助手').error, 'another assistant is shown as "账单助手"; choose another display name');
  // Its own display name again is no clash.
  assert.deepEqual(checkTitle(agents, 'opencode-billing-service', '账单助手'), { title: '账单助手' });
});
