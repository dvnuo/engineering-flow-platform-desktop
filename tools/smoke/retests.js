// The deferred test evidence pieces in the built app (run.ps1 -Script retests.js -Pick <an empty folder>):
// the phones switch in Settings; Phone screenshots now asking for the model and seeing a phone of each
// kind (the demo's Android, HarmonyOS and iPhone); and Upload evidence's scheduled task, Sync defect
// retests, run by hand in its frame that is never shown. Its settings and evidence folder are given the
// way its page gives them, through the calls Spark relays; the run then goes through the real connector
// tool (the demo's stand-in) and Spark's check that every argument stays in the folders given: the
// retest's pictures are downloaded into the case folders, put on the executions, and the statuses set.
(async () => {
  const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
  while (!(window.go && window.go.desktop && window.go.desktop.Smoke)) await sleep(100);
  const app = window.go.desktop.App;
  const report = (line) => window.go.desktop.Smoke.Report(String(line));
  const until = async (what, test, timeout = 90000) => {
    const start = Date.now();
    while (Date.now() - start < timeout) {
      try { const v = await test(); if (v) return v; } catch (e) {}
      await sleep(250);
    }
    throw new Error('timed out waiting for ' + what + ' | page: ' + document.body.innerText.slice(0, 600).replace(/\n/g, ' / '));
  };
  const shot = async (name) => { await report('SHOT ' + name); await sleep(4500); };
  const one = (sel) => document.querySelector(sel);
  const all = (sel) => [...document.querySelectorAll(sel)];
  const click = (pattern) => { const b = all('button').find((b) => pattern.test(b.textContent) && !b.disabled); if (!b) throw new Error('no button ' + pattern); b.click(); };
  const nav = (id) => one('.rail [data-nav="' + id + '"]').click();
  const expect = (ok, what) => { if (!ok) throw new Error('not as expected: ' + what); };
  const choose = (sel, value) => {
    const el = one(sel);
    Object.getOwnPropertyDescriptor(HTMLSelectElement.prototype, 'value').set.call(el, value);
    el.dispatchEvent(new Event('change', { bubbles: true }));
  };
  // call runs one of an app's calls in its session, as Spark relays them from its frame.
  const call = async (session, method, params) => {
    const a = await app.AppCall(session, method, JSON.stringify(params || {}));
    if (a.error) throw new Error(method + ': ' + a.error.code + ' ' + a.error.message);
    return a.result;
  };
  const opened = async (id) => {
    let o = await app.AppOpen(id);
    if (o.ask) {
      await app.AppAllow(id);
      o = await app.AppOpen(id);
    }
    return o;
  };
  const listed = async (name) => (await app.ListSchedules()).schedules.find((s) => s.name === name);
  const lastRun = async (name) => { const s = await listed(name); return s && s.runs.length ? s.runs[0] : null; };
  const over = (r) => r && !['running', 'waiting'].includes(r.outcome);

  try {
    await until('the page', () => one('.app'));
    click(/演示|示範|demo/i);
    await until('the agent to connect', () => one('.pill.ready'));

    // The phones switch: off, then on again, as the member picks.
    window.dispatchEvent(new KeyboardEvent('keydown', { key: ',', ctrlKey: true }));
    const row = await until('the phones setting', () => one('[data-setting="phones"]'));
    await report('phones setting: ' + row.innerText.replace(/\n/g, ' / '));
    row.querySelector('[data-value="off"]').click();
    await until('phones off', async () => (await app.Environment()).settings.noPhones === true);
    await shot('r1-phones-off');
    row.querySelector('[data-value="on"]').click();
    await until('phones on', async () => (await app.Environment()).settings.noPhones === false);
    one('[data-action="settings-done"]').click();
    await until('Settings to close', () => !one('[data-setting="phones"]'));
    await report('phones switch: off then on, saved each time');

    // Phone screenshots asks for the model too, and sees a phone of each kind.
    await app.PortalSignIn();
    const list = await app.AppList();
    const card = (list.apps || []).find((a) => a.id === 'app-4');
    await report('Phone screenshots asks for: ' + JSON.stringify(card && card.permissions));
    expect(card && card.permissions.includes('model'), 'Phone screenshots asks for the model');
    const phone = await opened('app-4');
    const phones = (await call(phone.session, 'spark.device.phones')).phones;
    await report('phones: ' + phones.map((p) => p.serial + ' ' + p.platform + ' shot=' + p.canScreenshot + ' remove=' + p.canRemove).join(' | '));
    expect(phones.map((p) => p.platform).join(',') === 'android,harmony,ios', 'a phone of each kind');
    const iphone = await app.AppCall(phone.session, 'spark.device.screenshot', JSON.stringify({ serial: 'demo-iphone', folder: 'app', path: 'i.png' }));
    await report('an iPhone screenshot: ' + JSON.stringify(iphone.error));
    expect(iphone.error, 'an iPhone takes no screenshot');
    await app.AppClose(phone.session);

    // The Jira connector switched on, as the member does under Connectors: its tool is fetched.
    await app.SetToolConnector('jira', true);
    await until('the Jira tool', async () => ((await app.ToolsStatus()).connectors.find((c) => c.id === 'jira') || {}).state === 'ready', 60000);

    // Upload evidence: the folder and the cycle given as its page gives them.
    const upload = await opened('app-6');
    const folder = (await call(upload.session, 'spark.files.pickFolder', { title: 'Evidence' })).folder;
    await report('evidence folder: ' + folder.path);
    await call(upload.session, 'spark.files.mkdir', { folder: folder.id, path: 'Inbox' });
    await call(upload.session, 'spark.storage.set', { key: 'settings', value: {
      rootId: folder.id, target: 'zephyr', review: true, attachIssue: false,
      zephyr: { project: 'DEMO', versionId: '10100', cycleId: '301' }, confluence: { url: '' }, pages: {}, retestStatuses: 'Closed, Verified',
    } });
    await app.AppClose(upload.session);

    // Its task, picked in the schedule form and run by hand.
    nav('schedules');
    (await until('the new schedule button', () => one('[data-action="schedule-new"]'))).click();
    await until('a new form', () => one('[data-what="app"]'));
    one('[data-what="app"]').click();
    await until('the apps', () => one('[data-field="app"]') && [...one('[data-field="app"]').options].some((o) => o.value === 'app-6'));
    choose('[data-field="app"]', 'app-6');
    await until('its task', () => one('[data-field="task"]').value === 'retest');
    await report('app form: ' + one('.schedule-form').innerText.slice(0, 500).replace(/\n/g, ' / '));
    await shot('r2-form');
    await until('the save button', () => !one('[data-action="schedule-save"]').disabled);
    one('[data-action="schedule-save"]').click();
    await until('the saved schedule', () => one('[data-panel^="schedule:"] h1') && one('[data-panel^="schedule:"] h1').innerText === 'Sync defect retests');
    one('[data-action="schedule-run"]').click();
    await until('the run to end', async () => over(await lastRun('Sync defect retests')), 150000);
    const run = await lastRun('Sync defect retests');
    await report('retest run: ' + run.outcome + ' | ' + (run.status || run.error));
    expect(run.outcome === 'done' && /DEMO-203 → PASS/.test(run.status) && /DEMO-204 → UNEXECUTED/.test(run.status), 'both retests synced');
    await until('its row', () => one('.run[data-outcome="done"] .run-status'));
    await shot('r3-run');

    // What it kept: the retest's pictures in the case folders, named for their case.
    const look = await opened('app-6');
    const top = (await call(look.session, 'spark.files.list', { folder: folder.id, path: '' })).entries.map((e) => e.name);
    await report('folders: ' + top.join(' | '));
    const kept = [];
    for (const name of top.filter((n) => /^DEMO-20[34] /.test(n))) {
      for (const e of (await call(look.session, 'spark.files.list', { folder: folder.id, path: name })).entries) kept.push(name + '/' + e.name + ' ' + e.size);
    }
    await report('kept: ' + kept.join(' | '));
    expect(kept.length === 3 && kept.every((k) => / retest 700\d\d /.test(k)), 'the three retest pictures (the failure screenshots left out)');
    await app.AppClose(look.session);

    // And the app itself, opened as the member opens it: it reads the cycle again.
    nav('apps');
    const appCard = await until('the Upload evidence card', () => one('.card[data-panel="app:app-6"]'));
    appCard.querySelector('[data-action="app-open"]').click();
    await until('its frame', () => one('iframe.app-frame'));
    await sleep(6000);
    await shot('r4-upload-open');
    await report('PASSED');
  } catch (e) {
    await report('FAILED ' + (e && e.stack ? e.stack : e));
  }
  await sleep(1500);
  await report('DONE');
})();
