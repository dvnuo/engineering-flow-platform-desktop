// What 0.35.0 adds to schedules, in the built app (run.ps1 -Script
// schedules-more.js -Leave): Start Spark when I sign in switched on in
// Settings; a schedule with its own model, thinking level and an attached
// file sends them; a cron expression typed in the form shows its next times,
// refuses one too frequent, and comes due by itself; Hello Spark's scheduled
// task runs in a frame never shown, with the window open and closed; a
// schedule that wakes the computer sets the timer a minute before it is due.
// -Leave keeps Spark in the notification area, so that the Run key and the
// power plan's wake timers can be read from outside.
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
  const fill = (sel, text) => {
    const el = one(sel);
    const proto = el instanceof HTMLTextAreaElement ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype;
    Object.getOwnPropertyDescriptor(proto, 'value').set.call(el, String(text));
    el.dispatchEvent(new Event('input', { bubbles: true }));
  };
  const choose = (sel, value) => {
    const el = one(sel);
    Object.getOwnPropertyDescriptor(HTMLSelectElement.prototype, 'value').set.call(el, value);
    el.dispatchEvent(new Event('change', { bubbles: true }));
  };
  const listed = async (name) => (await app.ListSchedules()).schedules.find((s) => s.name === name);
  const lastRun = async (name) => { const s = await listed(name); return s && s.runs.length ? s.runs[0] : null; };
  const over = (r) => r && !['running', 'waiting'].includes(r.outcome);
  const hk = (ms) => new Date(ms + 8 * 3600e3).toISOString().slice(0, 16);
  const newForm = async () => {
    one('[data-action="schedule-new"]').click();
    await until('a new form', () => one('.nav-row[data-schedule="new"]') && one('[data-field="name"]') && one('[data-field="name"]').value === '');
  };
  const saved = async (name) => {
    await until('the save button', () => !one('[data-action="schedule-save"]').disabled);
    one('[data-action="schedule-save"]').click();
    await until('the saved schedule ' + name, () => one('[data-panel^="schedule:"] h1') && one('[data-panel^="schedule:"] h1').innerText === name);
  };
  try {
    await until('the page', () => one('.app'));
    click(/演示|示範|demo/i);
    await until('the demo agent', () => all('.agent-name').some((e) => e.textContent === 'demo-project'));
    await until('the agent to connect', () => one('.pill.ready'));

    // Start Spark when I sign in, switched on in Settings.
    window.dispatchEvent(new KeyboardEvent('keydown', { key: ',', ctrlKey: true }));
    await until('Settings', () => one('[data-action="sign-in-switch"]'));
    one('[data-action="sign-in-switch"]').click();
    await until('the switch to be on', () => one('[data-action="sign-in-switch"]').getAttribute('aria-checked') === 'true');
    const env = await app.Environment();
    await report('start at sign-in: offered=' + env.signIn + ' on=' + env.settings.startAtSignIn
      + ' | ' + one('[data-setting="sign-in"]').innerText.replace(/\n/g, ' / '));
    await shot('m1-settings');
    one('[data-action="settings-done"]').click();
    await until('Settings to close', () => !one('[data-action="sign-in-switch"]'));

    // A schedule with its own model and thinking level, picked in the form, and a file.
    nav('schedules');
    await until('the Scheduled view', () => one('.schedule-intro') || one('.schedule-form'));
    await newForm();
    fill('[data-field="name"]', 'Sum up with notes');
    fill('[data-field="prompt"]', '这个项目是做什么的？');
    one('.schedule-form .disclosure').click();
    await until('the model menu', () => one('[data-field="model"] option[value="github-copilot/gpt-5.5"]'));
    choose('[data-field="model"]', 'github-copilot/gpt-5.5');
    await until('its thinking levels', () => one('[data-field="effort"] option[value="high"]'));
    choose('[data-field="effort"]', 'high');
    await saved('Sum up with notes');
    const note = await app.AttachData('demo-project', 'build-owners.md', btoa('Build owners: Alice, Bob\n'));
    const s1 = await listed('Sum up with notes');
    await app.SaveSchedule({ ...s1, files: [note] });
    // The open form keeps what it was given; another one opened and this one again reads it afresh.
    await newForm();
    all('.nav-row').find((e) => /Sum up with notes/.test(e.innerText)).click();
    await until('its file in the form', () => one('[data-field="files"] .file-chip'));
    await report('model schedule: model=' + s1.model + ' effort=' + s1.effort + ' | files row: ' + one('[data-field="files"]').innerText.replace(/\n/g, ' / '));
    await shot('m2-model-files');
    one('[data-action="schedule-run"]').click();
    await until('its run to end', async () => over(await lastRun('Sum up with notes')));
    const r1 = await lastRun('Sum up with notes');
    const tr = await app.GetTranscript('demo-project', r1.session);
    const asked = tr.messages.find((m) => m.role === 'user');
    const said = asked.parts.map((p) => p.text || '').join('');
    await report('model run: ' + r1.outcome + ' | sent to ' + asked.model + ' at ' + asked.variant + ' | said: ' + JSON.stringify(said));
    expect(r1.outcome === 'done' && asked.model === 'github-copilot/gpt-5.5' && asked.variant === 'high' && said.endsWith('\n- ' + note.path), 'the run went with its model, level and file');

    // A cron expression: one too frequent is refused as it is typed; one a few minutes ahead is saved.
    await newForm();
    fill('[data-field="name"]', 'Cron soon');
    fill('[data-field="prompt"]', '这个项目是做什么的？');
    one('[data-rule="cron"]').click();
    await until('the cron field', () => one('[data-field="cron"]'));
    fill('[data-field="cron"]', '* * * * *');
    await until('the refusal', () => one('[data-times] [data-problem="cron"]'));
    await report('cron * * * * *: ' + one('[data-times]').innerText + ' | save disabled=' + one('[data-action="schedule-save"]').disabled);
    expect(one('[data-action="schedule-save"]').disabled, 'a cron too frequent cannot be saved');
    const soon = new Date(Date.now() + 8 * 3600e3 + 3 * 60000);
    const expr = soon.getUTCMinutes() + ' ' + soon.getUTCHours() + ' * * *';
    fill('[data-field="cron"]', expr);
    await until('its next times', () => !one('[data-times] [data-problem]') && one('[data-times]').querySelectorAll('span').length === 2);
    await report('cron ' + expr + ' (now ' + hk(Date.now()) + ' HK): ' + one('[data-times]').innerText);
    await shot('m3-cron');
    await saved('Cron soon');
    await report('cron head: ' + one('[data-panel^="schedule:"]').innerText.replace(/\n/g, ' / '));

    // Hello Spark's task, from the stand-in Portal, picked in the form and run by hand.
    await app.PortalSignIn();
    await app.AppList();
    await app.AppAllow('app-1');
    nav('schedules');
    await newForm();
    one('[data-what="app"]').click();
    await until('the app and its task', () => one('[data-field="app"]') && one('[data-field="app"]').value === 'app-1' && one('[data-field="task"]').value === 'write-hello');
    await report('app form: ' + one('.schedule-form').innerText.slice(0, 400).replace(/\n/g, ' / '));
    await shot('m4-app-form');
    await saved('Write hello.txt');
    one('[data-action="schedule-run"]').click();
    const frame = await until('the hidden frame', () => one('[data-app-run]'), 30000);
    const box = frame.getBoundingClientRect();
    await report('hidden frame: ' + Math.round(box.width) + 'x' + Math.round(box.height) + ' at ' + Math.round(box.left) + ',' + Math.round(box.top) + ' sandbox=' + frame.getAttribute('sandbox'));
    await until('the app run to end', async () => over(await lastRun('Write hello.txt')), 120000);
    const a1 = await lastRun('Write hello.txt');
    await report('app run (window shown): ' + a1.outcome + ' | ' + (a1.status || a1.error) + ' | frames left: ' + all('[data-app-run]').length);
    expect(a1.outcome === 'done' && /Wrote hello\.txt/.test(a1.status), 'the app did its task');
    await until('its row', () => one('.run[data-outcome="done"] .run-status'));
    await shot('m5-app-run');

    // A schedule that wakes the computer sets the timer a minute before it is due.
    const wakeAt = hk(Date.now() + 30 * 60000);
    const w = await app.SaveSchedule({
      name: 'Wake test', agent: 'demo-project', prompt: '这个项目是做什么的？', model: '', effort: '', files: [], app: '', task: '',
      rule: { kind: 'once', at: wakeAt }, on: true, wake: true, when: '', idleMinutes: 10, missed: '', asks: '', notify: false, limitMinutes: 60,
    });
    const wake = await until('the wake timer', async () => { const v = await app.ComputerWake(); return v.at ? v : null; }, 10000);
    await report('wake: ' + JSON.stringify(wake) + ' | due ' + w.next + ' | ' + hk(Date.parse(wake.at)) + ' HK');
    expect(wake.can && !wake.error && Math.abs(Date.parse(wake.at) - (Date.parse(w.next) - 60000)) < 2000, 'the timer a minute before the run');

    // The window closed: the app's task still runs in its hidden frame, and the cron comes due.
    one('.window-controls button.close').click();
    await until('the question on closing', () => one('[data-action=close-background]'), 10000);
    one('[data-action=close-background]').click();
    await sleep(3000);
    await report('after close: page visibility=' + document.visibilityState);
    const hello = await listed('Write hello.txt');
    await app.RunScheduleNow(hello.id);
    await until('the second app run to end', async () => { const r = await lastRun('Write hello.txt'); return over(r) && r.id !== a1.id; }, 150000);
    const a2 = await lastRun('Write hello.txt');
    await report('app run (window closed): ' + a2.outcome + ' | ' + (a2.status || a2.error) + ' | visibility=' + document.visibilityState);
    expect(a2.outcome === 'done', 'the app did its task with the window closed');
    await until('the cron run to end', async () => over(await lastRun('Cron soon')), 360000);
    const c1 = await lastRun('Cron soon');
    const cron = await listed('Cron soon');
    await report('cron run: ' + c1.outcome + ' due=' + c1.due + ' (' + hk(Date.parse(c1.due)) + ' HK) | next=' + cron.next);
    expect(c1.outcome === 'done' && c1.due, 'the cron schedule ran when due');
    await report('PASSED');
    await report('DONE');
  } catch (e) {
    await report('FAILED ' + (e && e.message ? e.message : e));
    await shot('failed');
    await report('DONE');
  }
})();
