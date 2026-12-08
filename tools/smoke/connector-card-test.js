// Testing a connector's instance cards in the built app: run with -Script connector-card-test.js.
// Signs in to the demo's stand-in Portal, switches Jira on and opens its settings.
// Each card has its own Test, run on this computer with the connector's tool and
// the saved settings: the saved card signs in; a card added and saved is tested
// at once, and one whose address is refused says so with the tool's words; an
// unsaved form, and a card switched off, are not tested.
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
  const cards = () => all('[data-rows=jira] .conn-card');
  const testOf = (card) => card.querySelector('[data-action=connector-test]');
  const resultOf = (card) => card.querySelector('.conn-test-result');
  const save = async () => {
    one('[data-action=connector-save]').click();
    await sleep(200);
    await until('the save', () => one('[data-action=connector-save]').disabled && !one('.conn-form .spinner'));
    await sleep(800);
  };
  const test = async (n) => {
    testOf(cards()[n]).click();
    return until('the test of card ' + (n + 1), () => cards()[n].querySelector('[data-test-result]'), 90000);
  };
  try {
    await until('the page', () => one('.app'));
    all('button').find((b) => /演示|示範|demo/i.test(b.textContent)).click();
    await until('the agent to connect', () => one('.pill.ready'));
    await app.PortalSignIn();
    await app.SetToolConnector('jira', true);
    await until('the Jira tool', async () => (await app.ToolsStatus()).connectors.find((c) => c.id === 'jira').state === 'ready');
    one('[data-nav=connectors]').click();
    await until('the Portal connectors', () => one('[data-connector="tool:jira"]'));
    one('[data-connector="tool:jira"]').click();
    await until('the Jira cards', () => cards().length === 1 && testOf(cards()[0]));

    // The saved card signs in from this computer.
    expect(!testOf(cards()[0]).disabled, 'the saved card can be tested');
    let result = await test(0);
    await report('main: ' + result.dataset.testResult + ' | ' + result.textContent);
    expect(result.dataset.testResult === 'ok' && /Demo Member/.test(result.textContent), 'the saved card signs in');
    cards()[0].scrollIntoView({ block: 'center' });
    await sleep(400);
    await shot('t1-main-works');

    // A card added but not saved yet: nothing is tested until it is.
    one('[data-action=add-jira]').click();
    await until('the new card', () => cards().length === 2);
    const card = cards()[1];
    fill(card.querySelector('[data-field=name]'), 'staging');
    fill(card.querySelector('[data-field=url]'), 'https://fail.jira.example');
    fill(card.querySelector('[data-field=token]'), 'made-up-staging-token');
    await sleep(200);
    await report('unsaved: ' + cards().map((c) => testOf(c).disabled + ' (' + testOf(c).title + ')').join(' | '));
    expect(cards().every((c) => testOf(c).disabled), 'nothing is tested before the save');
    await save();

    // Saved, it is tested at once, and the refusal is the tool's own words.
    result = await test(1);
    await report('staging: ' + result.dataset.testResult + ' | ' + result.textContent);
    expect(result.dataset.testResult === 'failed' && /401/.test(result.textContent), 'the refused card says why');
    cards()[1].scrollIntoView({ block: 'center' });
    await sleep(400);
    await shot('t2-staging-refused');

    // Switched off and saved: the assistant does not use it, so it is not tested.
    cards()[1].querySelector('.toggle-field [role=switch]').click();
    await sleep(200);
    await save();
    const off = cards()[1];
    await report('switched off: disabled=' + testOf(off).disabled + ' | ' + (resultOf(off)?.textContent || ''));
    expect(testOf(off).disabled && /Switched off|已关闭|已關閉/.test(resultOf(off)?.textContent || ''), 'a card switched off is not tested');
    expect(!testOf(cards()[0]).disabled, 'the other card still can be');
    off.scrollIntoView({ block: 'center' });
    await sleep(400);
    await shot('t3-switched-off');

    await report('PASSED');
  } catch (e) {
    await report('FAILED ' + (e && e.stack ? e.stack : e));
  }
  await report('DONE');
})();
