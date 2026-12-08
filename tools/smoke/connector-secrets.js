// A connector's credentials in the built app: run with -Script connector-secrets.js.
// Signs in to the demo's stand-in Portal and opens Connectors. Confluence follows
// the group, so its token reads as set by the group, never shown. Jira is the
// member's own: its token reads as saved, a save that leaves it empty keeps it,
// Clear empties it, and a token typed in is stored again.
(async () => {
  const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
  while (!(window.go && window.go.desktop && window.go.desktop.Smoke)) await sleep(100);
  const smoke = window.go.desktop.Smoke;
  const app = window.go.desktop.App;
  const report = (line) => smoke.Report(String(line));
  const until = async (what, test, timeout = 60000) => {
    const start = Date.now();
    while (Date.now() - start < timeout) {
      try { const v = await test(); if (v) return v; } catch (e) {}
      await sleep(200);
    }
    throw new Error('timed out waiting for ' + what + ' | page: ' + document.body.innerText.slice(0, 600).replace(/\n/g, ' / '));
  };
  const shot = async (name) => { await report('SHOT ' + name); await sleep(4500); };
  const one = (sel) => document.querySelector(sel);
  const all = (sel) => [...document.querySelectorAll(sel)];
  const expect = (ok, what) => { if (!ok) throw new Error('not as expected: ' + what); };
  const fill = (el, text) => {
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set.call(el, text);
    el.dispatchEvent(new Event('input', { bubbles: true }));
  };
  const token = () => one('.conn-form [data-field=token]');
  const state = () => token().dataset.secret + ' | ' + token().placeholder;
  const save = async () => {
    one('[data-action=connector-save]').click();
    await sleep(200);
    await until('the save', () => one('[data-action=connector-save]').disabled && !one('.conn-form .spinner'));
    await sleep(800);
  };
  // What the Portal holds, as the app reads it: never the token itself.
  const jiraRow = async () => JSON.parse(JSON.stringify(await app.ConnectorForm('jira'))).items.find((i) => i.kind === 'rows').rows[0];
  try {
    await until('the page', () => one('.app'));
    all('button').find((b) => /演示|示範|demo/i.test(b.textContent)).click();
    await until('the agent to connect', () => one('.pill.ready'));
    await app.PortalSignIn();
    one('[data-nav=connectors]').click();
    await until('the Portal connectors', () => one('[data-connector="tool:confluence"]'));

    one('[data-connector="tool:confluence"]').click();
    await until('the group\'s form', () => one('.conn-form') && token());
    one('.conn-form').scrollIntoView();
    await report('confluence (group): ' + state() + ' | disabled=' + token().disabled);
    expect(token().dataset.secret === 'set' && /Demo team/.test(token().placeholder) && token().disabled && token().value === '', 'the group\'s token is set, not shown');
    await sleep(500);
    await shot('c1-group-token');

    one('[data-connector="tool:jira"]').click();
    await until('the member\'s form', () => one('.conn-form[data-form=custom]') && token());
    one('.conn-form').scrollIntoView();
    await report('jira (own): ' + state() + ' | value="' + token().value + '"');
    expect(token().dataset.secret === 'set' && token().value === '' && one('[data-action=clear-token]'), 'the member\'s own token is saved, not shown, with Clear');
    await sleep(500);
    await shot('c2-own-token');

    // A save of something else keeps the token.
    const url = all('.conn-card input[type=text]')[1];
    fill(url, 'https://jira2.demo.example');
    await sleep(200);
    await save();
    let row = await jiraRow();
    await report('after a save that left it empty: set=' + JSON.stringify(row.set) + ' url=' + row.values.url + ' token value="' + row.values.token + '"');
    expect(row.set.token === true && row.values.url === 'https://jira2.demo.example' && row.values.token === '', 'kept, and never sent');

    // Clear, shown as such, then saved.
    one('[data-action=clear-token]').click();
    await until('the cleared state', () => token().dataset.secret === 'cleared');
    await report('cleared before saving: ' + state());
    await sleep(400);
    await shot('c3-cleared');
    await save();
    row = await jiraRow();
    await report('after saving the clear: ' + state() + ' | set=' + JSON.stringify(row.set));
    expect(row.set.token === false && token().dataset.secret === 'unset', 'cleared on the Portal');

    // A new one typed in is stored.
    fill(token(), 'made-up-new-token');
    await sleep(200);
    await save();
    row = await jiraRow();
    await report('after typing a new one: ' + state() + ' | set=' + JSON.stringify(row.set));
    expect(row.set.token === true && token().dataset.secret === 'set' && token().value === '', 'stored again, field empty');
    await shot('c4-saved-again');
    await report('PASSED');
  } catch (e) {
    await report('FAILED ' + (e && e.stack ? e.stack : e));
  }
  await report('DONE');
})();
