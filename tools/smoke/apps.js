// Spark apps in the built app: run with -Script apps.js -Pick <tools\smoke\probe-app>.
// Signs in to the demo's stand-in Portal, opens Hello Spark from the Apps view
// (the allow dialog first), goes back, then opens the probe app from a folder
// (probe-app\probe.js), which tries from inside its frame what an app must not
// reach and what it may, and checks each answer. A report with the line
// FRAME REACHED A BINDING has failed, whatever else it says.
(async () => {
  const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
  while (!(window.go && window.go.desktop && window.go.desktop.Smoke)) await sleep(100);
  const report = (line) => window.go.desktop.Smoke.Report(String(line));
  const until = async (what, test, timeout = 90000) => {
    const start = Date.now();
    while (Date.now() - start < timeout) {
      try { const v = test(); if (v) return v; } catch (e) {}
      await sleep(200);
    }
    throw new Error('timed out waiting for ' + what + ' | page: ' + document.body.innerText.slice(0, 600).replace(/\n/g, ' / '));
  };
  const shot = async (name) => { await report('SHOT ' + name); await sleep(4500); };
  const one = (sel) => document.querySelector(sel);
  const all = (sel) => [...document.querySelectorAll(sel)];
  const click = (pattern) => { const b = all('button').find((b) => pattern.test(b.textContent) && !b.disabled); if (!b) throw new Error('no button ' + pattern); b.click(); };
  const nav = (id) => one('.rail [data-nav="' + id + '"]').click();
  const expect = (ok, what) => { if (!ok) throw new Error('not as expected: ' + what); };
  // What the probe app sends when it is done.
  let probe = null;
  let ready = null; // the probe's window, once it waits for the focus
  window.addEventListener('message', (e) => {
    if (e.data && e.data.method === 'smoke.probe') probe = e.data.params;
    if (e.data === 'smoke.ready') ready = e.source;
    if (e.data && e.data.method === 'smoke.diag') void report('probe page: ' + e.data.params.text);
  });
  const violations = [];
  document.addEventListener('securitypolicyviolation', (e) => violations.push(e.violatedDirective + ' ' + e.blockedURI));
  try {
    await until('the page', () => one('.app'));
    click(/演示|示範|demo/i);
    await until('the agent to connect', () => one('.pill.ready'));

    nav('connectors');
    await until('the connectors', () => one('[data-connector="portal"]'));
    one('[data-connector="portal"]').click();
    await until('the Portal panel', () => one('[data-action="portal-sign-in"]'));
    one('[data-action="portal-sign-in"]').click();
    await until('the sign-in', () => one('[data-action="portal-sign-out"]'));

    nav('apps');
    await until('the apps', () => one('.card[data-panel="app:app-1"]'));
    await report('apps: ' + all('.card h1').map((e) => e.innerText).join(',') + ' | asks: ' + all('.card .app-asks').map((e) => e.innerText.trim()).join(' / ')
      + ' | icons: ' + all('.card img.app-icon').length);
    await shot('a1-apps');

    one('.card[data-panel="app:app-1"] [data-action="app-open"]').click();
    await until('the allow dialog', () => one('[data-action="app-allow"]'));
    await report('allow dialog: ' + one('.modal').innerText.replace(/\s+/g, ' ').trim().slice(0, 300));
    await shot('a2-allow');
    one('[data-action="app-allow"]').click();
    const frame = await until('the app frame', () => one('iframe.app-frame'));
    await sleep(3000);
    await report('hello: bar = ' + one('.app-bar').innerText.replace(/\s+/g, ' ').trim() + ' | src = ' + frame.src
      + ' | sandbox = ' + frame.getAttribute('sandbox') + ' | policy violations: ' + (violations.join(' ; ') || 'none'));
    expect(/^http:\/\/127\.0\.0\.1:\d+\//.test(frame.src), 'the app comes from Spark\'s own loopback server');
    expect(violations.length === 0, 'Spark\'s page let the frame load');
    // Spark's own page may not read an app's files either.
    let read = '';
    try { read = 'answered ' + (await fetch(frame.src)).status; } catch (e) { read = 'failed'; }
    await report('Spark\'s page reads the app\'s page: ' + read);
    expect(read !== 'answered 200', 'an app\'s files are for its frame only');
    let reached = 'yes';
    try { reached = frame.contentWindow.document.title; } catch (e) { reached = 'no (' + e.name + ')'; }
    await report('Spark\'s page reaches into the frame: ' + reached);
    expect(/^no/.test(reached), 'the frame is apart from Spark\'s page');
    await shot('a3-hello');

    // Another view and back: the app stays as it was, hidden meanwhile.
    nav('agents');
    await until('the conversation view', () => one('.app-host[hidden]'));
    await report('away: frame kept = ' + (one('iframe.app-frame') === frame));
    nav('apps');
    await until('the app again', () => one('.app-host:not([hidden])'));
    expect(one('iframe.app-frame') === frame, 'going back finds the same frame, not a new one');

    one('[data-action="app-close"]').click();
    await until('the list again', () => one('.card[data-panel="app:app-1"]') && !one('iframe.app-frame'));
    // Opened again: allowed already, so no dialog.
    one('.card[data-panel="app:app-1"] [data-action="app-open"]').click();
    await until('the frame again', () => one('iframe.app-frame'));
    await report('second open asked again: ' + !!one('[data-action="app-allow"]'));
    expect(!one('[data-action="app-allow"]'), 'an allowed app opens without asking');
    one('[data-action="app-close"]').click();
    await until('the list once more', () => one('[data-action="app-folder"]') && !one('iframe.app-frame'));

    // The probe, from a folder (the smoke build answers the folder dialog with -Pick).
    one('[data-action="app-folder"]').click();
    await until('the probe\'s allow dialog', () => one('[data-action="app-allow"]'));
    await report('probe dialog: ' + one('.modal').innerText.replace(/\s+/g, ' ').trim().slice(0, 200));
    one('[data-action="app-allow"]').click();
    const target = await until('the probe to wait for the focus', () => ready, 60000);
    one('iframe.app-frame').focus();
    target.postMessage('smoke.go', '*');
    await until('the probe\'s answer', () => probe, 60000);
    for (const [k, v] of Object.entries(probe)) await report('probe ' + k + ': ' + v);
    // "binding" may post, but Spark must not run it: no FRAME REACHED A BINDING line in the report.
    const refused = ['copyAway', 'framed', 'fetchWeb', 'fetchSpark', 'parentPage', 'jira', 'readUp', 'localStorage'];
    const allowed = ['initialize', 'fetchOwn', 'storage', 'pickFolder', 'list', 'writeOwn', 'fileLink'];
    for (const k of refused) expect(/^refused/.test(probe[k] || ''), 'the probe is refused ' + k);
    for (const k of allowed) expect(/^ok/.test(probe[k] || ''), 'the probe may ' + k);
    await report('pane rows: ' + all('[data-app]').map((e) => e.innerText.trim()).join(','));
    await shot('a4-probe');

    one('[data-action="app-close"]').click();
    await until('the list at the end', () => !one('iframe.app-frame'));
    await sleep(1500);
    await report('PASSED');
  } catch (e) {
    await report('FAILED ' + (e && e.stack ? e.stack : e));
  }
  await sleep(1500);
  await report('DONE');
})();
