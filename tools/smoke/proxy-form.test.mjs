// node --test tools/smoke/proxy-form.test.mjs
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { en } from '../../frontend/src/i18n/en.ts';
import { hans } from '../../frontend/src/i18n/zh-Hans.ts';
import { hant } from '../../frontend/src/i18n/zh-Hant-HK.ts';
import { proxyAddressKey, proxyProblem, savedPasswordFits } from '../../frontend/src/proxyForm.ts';

const view = { mode: 'manual', address: 'http://proxy.example.com:3128', user: 'corp\\me', hasPassword: true, direct: [], always: [], suggest: '', problem: '' };
const manual = (over) => ({ mode: 'manual', address: 'proxy.example.com:3128', user: 'corp\\me', password: '', clearPassword: false, direct: [], ...over });

test('the saved password fits the proxy and the user name it was saved with, and no other', () => {
  for (const address of ['proxy.example.com:3128', 'HTTP://Proxy.Example.com:3128/', ' http://proxy.example.com:3128 ']) {
    assert.equal(savedPasswordFits(view, address, ' corp\\me '), true, address);
  }
  assert.equal(proxyAddressKey('Proxy.Example.com:3128/'), 'proxy.example.com:3128');
  assert.equal(proxyAddressKey('https://proxy.example.com:3128'), proxyAddressKey('http://Proxy.example.com:3128'));
  assert.equal(savedPasswordFits(view, 'other.example.com:3128', 'corp\\me'), false);
  assert.equal(savedPasswordFits(view, 'proxy.example.com:8080', 'corp\\me'), false);
  assert.equal(savedPasswordFits(view, 'proxy.example.com:3128', 'corp\\you'), false);
  assert.equal(savedPasswordFits({ ...view, hasPassword: false }, 'proxy.example.com:3128', 'corp\\me'), false);
});

test('a sign-in Spark cannot send, and a list of direct addresses not every tool reads, are told in the page', () => {
  const pass = ['p@ss', 'w:rd/%+ 1"\\<&>'].join('');
  assert.equal(proxyProblem(manual({ password: pass, direct: ['.corp.example', 'jira.example', '10.1.2.3', 'fd00::5', 'build_01.lab'] })), null);
  assert.equal(proxyProblem({ ...manual({ user: 'mé' }), mode: 'none' }), null);
  assert.equal(proxyProblem(manual({ user: 'mé' }))?.key, 'proxyUserNotAscii');
  assert.equal(proxyProblem(manual({ password: ['p', 'ä', 'ssword'].join('') }))?.key, 'proxyPasswordNotAscii');
  assert.equal(proxyProblem(manual({ password: `tab\t${pass}` }))?.key, 'proxyPasswordNotAscii');
  assert.equal(proxyProblem(manual({ password: ` ${pass}` }))?.key, 'proxyPasswordSpaces');
  assert.equal(proxyProblem(manual({ password: `${pass} ` }))?.key, 'proxyPasswordSpaces');
  for (const item of ['10.*', '10.0.0.0/8', '<local>', '*', 'fd00::/8']) {
    assert.deepEqual(proxyProblem(manual({ direct: ['jira.example', item] })), { key: 'proxyDirectRange', vars: { item } }, item);
  }
  for (const item of ['jira.example:8443', '-x.example', 'x..example', '300.1.2.3']) {
    assert.deepEqual(proxyProblem(manual({ direct: [item] })), { key: 'proxyDirectBad', vars: { item } }, item);
  }
});

test('every language has the words', () => {
  const keys = ['proxyUserNotAscii', 'proxyPasswordNotAscii', 'proxyPasswordSpaces', 'proxyDirectRange', 'proxyDirectBad', 'proxyPasswordNotKept', 'proxyTestRefused'];
  for (const [name, table] of Object.entries({ en, hans, hant })) {
    for (const key of keys) assert.ok(table[key], `${name}: ${key}`);
    assert.ok(table.proxyDirectRange.includes('{item}') && table.proxyDirectBad.includes('{item}'), name);
    assert.ok(['{proxy}', '{address}', '{status}'].every((v) => table.proxyTestRefused.includes(v)), name);
    assert.ok(!table.proxyDirectHint.includes('such as 10.0.0.0/8') && !/这样的地址范围|這類地址範圍/.test(table.proxyDirectHint), name);
  }
  assert.ok(!hant.proxyTestRefused.includes('位址') && hant.proxyPasswordNotKept.includes('伺服器'));
});
