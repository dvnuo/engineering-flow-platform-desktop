// ASG refresh check (examples/apps/asg-refresh-check) in the built app: run with
// -Script asg.js -Leave. Signs in to the demo's stand-in Portal, switches the AWS
// and Confluence connectors on, opens the app from the Apps view and allows what
// it asks for (the allow dialog names AWS, Confluence, the browser and the
// assistants), and leaves it open: the app's frame is apart from Spark's page, so
// a person (or computer use) tries it from there on. The demo's aws-auth names
// three accounts and its aws command line a group, web-asg, whose refresh stays
// at 50%: a stall after the minutes the app is set to.
(async () => {
  const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
  while (!(window.go && window.go.desktop && window.go.desktop.Smoke)) await sleep(100);
  const report = (line) => window.go.desktop.Smoke.Report(String(line));
  const app = window.go.desktop.App;
  const until = async (what, test, timeout = 90000) => {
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
  const violations = [];
  document.addEventListener('securitypolicyviolation', (e) => violations.push(e.violatedDirective + ' ' + e.blockedURI));
  try {
    await until('the page', () => one('.app'));
    all('button').find((b) => /演示|示範|demo/i.test(b.textContent)).click();
    await until('the agent to connect', () => one('.pill.ready'));
    await app.PortalSignIn();
    for (const id of ['aws', 'confluence']) {
      await app.SetToolConnector(id, true);
      await until('the ' + id + ' tools', async () => (await app.ToolsStatus()).connectors.find((c) => c.id === id).state === 'ready');
    }
    one('.rail [data-nav="apps"]').click();
    const card = await until('the app card', () => one('.card[data-panel="app:app-7"]'));
    await report('card: ' + card.innerText.replace(/\s+/g, ' ').trim().slice(0, 300));
    card.querySelector('[data-action="app-open"]').click();
    await until('the allow dialog', () => one('[data-action="app-allow"]'));
    const asked = one('.modal').innerText.replace(/\s+/g, ' ').trim();
    await report('allow dialog: ' + asked.slice(0, 900));
    expect(/AWS/.test(asked) && /Confluence/.test(asked) && /(browser|浏览器|瀏覽器)/i.test(asked) && /(assistant|助手)/i.test(asked), 'the dialog names AWS, Confluence, the browser and the assistants');
    await shot('a1-allow');
    one('[data-action="app-allow"]').click();
    await until('the frame', () => one('iframe.app-frame'));
    await sleep(5000);
    await report('policy violations: ' + (violations.join(' ; ') || 'none'));
    expect(violations.length === 0, 'the frame loaded with no policy violation');
    await shot('a2-open');
    await report('PASSED');
  } catch (e) {
    await report('FAILED ' + (e && e.stack ? e.stack : e));
  }
  await sleep(1500);
  await report('DONE');
})();
