// A connector's settings in the built app: whose they are, a long list of cards,
// and the test of every connector. Run with -Script connector-find-test.js.
// Signs in to the demo's stand-in Portal and switches the connectors on.
// Confluence follows the group's default: the band above its form says so and
// its button makes the settings the member's own, and back. GitHub, HEET,
// BrowserStack and Image analysis are one sign-in each and have one Test.
// AWS has a Test on each account. With six accounts the list is a long one:
// each card is one line until opened, and the box above narrows the list.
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
  const open = async (id) => {
    one('[data-connector="tool:' + id + '"]').click();
    await until('the settings of ' + id, () => one('[data-panel="tool:' + id + '"] .conn-form'));
    await sleep(300);
  };
  const save = async () => {
    one('[data-action=connector-save]').click();
    await sleep(200);
    await until('the save', () => one('[data-action=connector-save]').disabled && !one('.conn-form .spinner'));
    await sleep(800);
  };
  const accounts = () => all('[data-rows=aws_accounts] .conn-card');
  const nameOf = (card) => card.querySelector('.conn-card-head b').textContent;
  const account = (name) => accounts().find((c) => nameOf(c) === name);
  const tested = async (card, what) => {
    card.querySelector('[data-action=connector-test]').click();
    return until('the test of ' + what, () => card.isConnected && card.querySelector('[data-test-result]'), 90000);
  };
  try {
    await until('the page', () => one('.app'));
    all('button').find((b) => /演示|示範|demo/i.test(b.textContent)).click();
    await until('the agent to connect', () => one('.pill.ready'));
    await app.PortalSignIn();
    const ids = ['image_analysis', 'github', 'heet', 'browserstack', 'aws'];
    for (const id of ids) await app.SetToolConnector(id, true);
    await until('the tools', async () => {
      const rows = (await app.ToolsStatus()).connectors;
      return ids.every((id) => rows.find((c) => c.id === id).state === 'ready');
    }, 120000);
    const how = (await app.ToolsStatus()).connectors.map((c) => c.id + '=' + c.test).join(' ');
    await report('tested: ' + how);
    expect(/github=whole/.test(how) && /aws=aws_accounts/.test(how) && /jira=jira/.test(how), 'the status says how each is tested');
    one('[data-nav=connectors]').click();
    await until('the Portal connectors', () => one('[data-connector="tool:confluence"]'));

    // Whose the settings are: the band, and its button.
    await open('confluence');
    let band = one('.conn-mode');
    let button = band.querySelector('[data-action=customize]');
    await report('follows: ' + band.dataset.mode + ' | ' + band.innerText.replace(/\n/g, ' / '));
    expect(band.dataset.mode === 'system' && button.classList.contains('primary') && button.offsetHeight >= 28, 'the band has a button to make it the member\'s own');
    expect(all('.conn-form .field input').every((i) => i.disabled), 'the group\'s settings are read-only');
    band.scrollIntoView({ block: 'start' });
    await sleep(300);
    await shot('f1-follows-the-group');
    button.click();
    await until('the member\'s own', () => one('.conn-mode')?.dataset.mode === 'custom');
    band = one('.conn-mode');
    await report('own: ' + band.innerText.replace(/\n/g, ' / '));
    expect(band.querySelector('[data-action=follow]') && all('.conn-form .field input').some((i) => !i.disabled), 'the member\'s own can be changed, and can follow again');
    band.querySelector('[data-action=follow]').click();
    await until('the group\'s again', () => one('.conn-mode')?.dataset.mode === 'system');

    // The connectors that are one sign-in: one Test under the fields.
    for (const [id, says] of [['github', /demo-member/], ['heet', /./], ['browserstack', /./], ['image_analysis', /./]]) {
      await open(id);
      const row = one('[data-panel="tool:' + id + '"] .conn-test.whole');
      expect(row && !row.querySelector('button').disabled, id + ' has a Test');
      row.querySelector('button').click();
      const result = await until('the test of ' + id, () => one('.conn-test.whole [data-test-result]'), 90000);
      await report(id + ': ' + result.dataset.testResult + ' | ' + result.textContent);
      expect(result.dataset.testResult === 'ok' && says.test(result.textContent), id + ' signs in from this computer');
    }
    one('.conn-test.whole').scrollIntoView({ block: 'center' });
    await sleep(300);
    await shot('f2-one-sign-in');

    // AWS: a short list is as it was, each account with its own Test.
    await open('aws');
    await until('the accounts', () => accounts().length === 3);
    expect(!one('.conn-find') && accounts().every((c) => c.dataset.open === 'true'), 'three accounts are laid out whole, with no box');
    let result = await tested(account('dev'), 'dev');
    await report('dev: ' + result.dataset.testResult + ' | ' + result.textContent);
    expect(result.dataset.testResult === 'ok' && /assumed-role\/ADFS-ReadOnly/.test(result.textContent), 'the account signs in and says which role');

    // Three more make it a long list.
    for (const name of ['data-dev', 'data-prod', 'payments']) {
      one('[data-action=add-aws_accounts]').click();
      await sleep(250);
      expect(document.activeElement?.dataset.field === 'name', 'the new card takes the typing');
      fill(document.activeElement, name);
      fill(accounts().at(-1).querySelector('[data-field=account_id]'), name === 'payments' ? '444444444444' : '555555555555');
      await sleep(100);
    }
    await save();
    await until('six accounts', () => accounts().length === 6 && one('.conn-find input'));
    await report('long list: ' + accounts().map((c) => nameOf(c) + (c.dataset.open === 'true' ? ' (open)' : '')).join(', '));
    expect(accounts().slice(0, 3).every((c) => c.dataset.open === 'false') && accounts().slice(3).every((c) => c.dataset.open === 'true'),
      'the stored cards are one line each; the ones just saved stay open');

    // The box narrows the list to the cards that have every word.
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'f', code: 'KeyF', ctrlKey: true, bubbles: true }));
    expect(document.activeElement === one('.conn-find input'), 'Ctrl+F goes to the box');
    fill(one('.conn-find input'), 'data 5555');
    await sleep(200);
    await report('narrowed: ' + accounts().map(nameOf).join(', ') + ' | ' + one('[data-find-count]').textContent);
    expect(accounts().map(nameOf).join() === 'data-dev,data-prod' && accounts().every((c) => c.dataset.open === 'false'), 'two accounts are left, each one line');
    expect(/ADFS|5555/.test(accounts()[0].querySelector('.conn-card-sum').textContent), 'a line says what else the card holds');
    // A card that is one line is tested from that line: the demo's aws-auth does not know this account.
    result = await tested(account('data-dev'), 'data-dev');
    await report('data-dev: ' + result.dataset.testResult + ' | ' + result.textContent);
    expect(result.dataset.testResult === 'failed' && /No AWS account is named data-dev/.test(result.textContent), 'the refusal is the tool\'s own words');
    one('.conn-find').scrollIntoView({ block: 'start' });
    await sleep(300);
    await shot('f3-narrowed');

    // Opened, a card is whole again; one in the member's hands stays in the list whatever is typed.
    account('data-prod').querySelector('.conn-card-head').click();
    await sleep(200);
    expect(account('data-prod').dataset.open === 'true' && account('data-prod').querySelector('[data-field=role]'), 'a click opens the card');
    fill(account('data-prod').querySelector('[data-field=role]'), 'ADFS-PowerUser');
    fill(one('.conn-find input'), 'nothing has this');
    await sleep(200);
    await report('in hand: ' + accounts().map(nameOf).join(', ') + ' | ' + one('[data-find-count]').textContent);
    expect(accounts().map(nameOf).join() === 'data-prod', 'the changed card stays');
    one('.conn-find input').dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
    await sleep(200);
    expect(accounts().length === 6 && one('.conn-find input').value === '', 'Escape shows them all again');
    one('.conn-find').scrollIntoView({ block: 'start' });
    await sleep(300);
    await shot('f4-all-six');

    await report('PASSED');
  } catch (e) {
    await report('FAILED ' + (e && e.stack ? e.stack : e));
  }
  await report('DONE');
})();
