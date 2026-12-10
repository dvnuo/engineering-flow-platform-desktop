// node --test tools/smoke/names.test.mjs
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { checkTitle, fixedName, MAX_TITLE, nameAmong, nameFromFolder, nameKey, newName, shownName, trimSpace, whoIs } from '../../frontend/src/names.ts';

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

test('a name is made as the Go side makes it, with a number when it is taken or reserved', () => {
  for (const [folder, taken, want] of [
    ['billing', ['billing'], 'billing-2'],
    ['billing', ['billing', 'billing-2', 'billing-3'], 'billing-4'],
    ['Billing', ['billing'], 'Billing-2'],
    ['billing', ['BILLING-2', 'Billing'], 'billing-3'],
    ['账单', ['assistant'], 'assistant-2'],
    ['ops', ['ｏｐｓ'], 'ops-2'],
    ['ops', ['o\u200bps', 'OPS-2'], 'ops-3'],
    ['CON', [], 'CON-2'],
    ['nul', [], 'nul-2'],
    ['Aux', [], 'Aux-2'],
    ['prn', [], 'prn-2'],
    ['com1', [], 'com1-2'],
    ['COM0', [], 'COM0-2'],
    ['lpt9', [], 'lpt9-2'],
    ['COM1调试', [], 'COM1-2'],
    ['aux 资料', [], 'aux-2'],
    ['nul.报表', [], 'nul-2'],
    ['con', ['con-2'], 'con-3'],
    ['opencode', [], 'opencode-2'],
    ['OpenCode', [], 'OpenCode-2'],
    ['com10', [], 'com10'],
    ['con-1', [], 'con-1'],
    ['console', [], 'console'],
    ['opencode-billing', [], 'opencode-billing'],
  ]) {
    assert.equal(nameFromFolder(folder, taken), want, `${folder} with ${taken} taken`);
  }
});

test('the dialog names a new assistant from the list as the Go side will, and says when a sandbox has the name', () => {
  const list = [
    { name: 'billing', title: '', managed: true },
    { name: 'hand', title: 'Ledger', titles: ['Ops', 'Docs'], managed: true },
    { name: 'scratch', title: '', managed: false },
    { name: 'scratch-2', title: '', managed: false },
  ];
  assert.deepEqual(newName(list, 'billing'), { name: 'billing-2', sandbox: '' });
  assert.deepEqual(newName(list, 'ledger'), { name: 'ledger-2', sandbox: '' });
  // A display name hand had before: a model told it would be sent to the new one.
  assert.deepEqual(newName(list, 'ops'), { name: 'ops-2', sandbox: '' });
  assert.deepEqual(newName(list, 'DOCS'), { name: 'DOCS-2', sandbox: '' });
  // A sandbox Spark does not manage has the name: it may be this folder's.
  assert.deepEqual(newName(list, 'scratch'), { name: 'scratch-3', sandbox: 'scratch' });
  assert.deepEqual(newName(list, 'Scratch'), { name: 'Scratch-3', sandbox: 'scratch' });
  assert.deepEqual(newName(list, 'new'), { name: 'new', sandbox: '' });
  assert.deepEqual(newName(list, 'con'), { name: 'con-2', sandbox: '' });
  // The display name typed is checked against the name that will be made: BILLING is the existing billing's.
  const made = newName(list, 'billing').name;
  assert.equal(checkTitle(list, made, 'BILLING').error, '"billing" is the name of another assistant; choose another display name');
  assert.equal(checkTitle(list, made, 'Scratch').error, 'there is a sandbox named "scratch" that Spark does not manage; choose another display name');
  assert.deepEqual(checkTitle(list, made, '账单'), { title: '账单' });
});

test('what shows nothing, and what looks like another name, is no display name', () => {
  const list = [{ name: 'ops', title: '' }, { name: 'hand', title: '' }, { name: 'lead', title: '' }];
  for (const title of [
    'ops\u200b', '\u200b', 'o\u200dps', '\u2060', '\ufeffops', '\u00adops', '\u202eops', 'ｏｐｓ', 'ＯＰＳ', 'ops\u3164', '\u3164',
    '\u2800', 'ops\ufe0f', '\u0301', 'ｌｅａｄ', '\u3000ops\u3000',
  ]) {
    assert.ok('error' in checkTitle(list, 'hand', title), JSON.stringify(title));
  }
  const cafe = [{ name: 'ops', title: 'Café' }, { name: 'hand', title: '' }];
  assert.ok('error' in checkTitle(cafe, 'hand', 'CAFE\u0301'));
  for (const title of ['ｈｅｌｐ', '❤️ Team', '账单助手']) assert.deepEqual(checkTitle(list, 'hand', title), { title });
  // Trimmed as Go trims: a byte order mark stays, and is refused.
  assert.equal(trimSpace('\u3000 ops\u0085'), 'ops');
  assert.equal(trimSpace('\ufeffops'), '\ufeffops');
});

test('names are compared by the key the Go side compares them by (TestNamesAreComparedAsThePageComparesThem)', () => {
  for (const [text, want] of [
    ['Billing', 'billing'],
    ['ｏｐｓ', 'ops'],
    ['ＯＰＳ', 'ops'],
    ['Cafe\u0301', 'caf\u00e9'],
    ['o\u200bp\u2060s', 'ops'],
    ['ops\u3164\ufe0f', 'ops'],
    ['İstanbul', 'istanbul'],
    ['ΣΑΣ', 'σασ'],
    ['ﬁle①', 'file1'],
    ['账单 助手', '账单 助手'],
    ['\ufeffops\u00ad', 'ops'],
  ]) {
    assert.equal(nameKey(text), want, JSON.stringify(text));
  }
});
