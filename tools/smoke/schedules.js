// Scheduled conversations in the built app (run.ps1 -Script schedules.js -Leave):
// a watch made in the form checks once, finds the build going, and is over
// at its next check; a daily schedule run by hand opens a conversation of its
// own with the schedule's name and the clock mark; schedules due a minute
// from now start by themselves, one only while the member is away and one
// only while they are here (exactly one of the two runs); the window closed
// while a schedule is on leaves Spark in the notification area, where a
// schedule still runs. -Leave keeps Spark there, to try its icon by hand.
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
  const listed = async (name) => (await app.ListSchedules()).schedules.find((s) => s.name === name);
  const lastRun = async (name) => { const s = await listed(name); return s && s.runs.length ? s.runs[0] : null; };
  const over = (r) => r && !['running', 'waiting'].includes(r.outcome);
  // A date and time in Hong Kong as the rules take it: 2026-12-07T09:30.
  const hk = (ms) => new Date(ms + 8 * 3600e3).toISOString().slice(0, 16);
  const presence = async () => { const p = await app.ComputerPresence(); return 'known=' + p.known + ' locked=' + p.locked + ' idle=' + p.idleSeconds + 's'; };
  try {
    await until('the page', () => one('.app'));
    click(/演示|示範|demo/i);
    await until('the demo agent', () => all('.agent-name').some((e) => e.textContent === 'demo-project'));
    await until('the agent to connect', () => one('.pill.ready'));
    await report('rail: ' + all('.rail-btn').map((b) => b.dataset.nav).join(','));

    // The Scheduled view, empty.
    nav('schedules');
    await until('the Scheduled view', () => one('.schedule-intro') || one('.schedule-form'));
    await report('empty view: ' + one('.main').innerText.slice(0, 160).replace(/\n/g, ' / '));

    // A watch, made in the form and started as it is saved.
    one('[data-action="schedule-new"]').click();
    await until('the form', () => one('.schedule-form [data-field="prompt"]'));
    fill('[data-field="name"]', 'release-build #483');
    fill('[data-field="prompt"]', 'Is build 483 of release-build done?');
    one('[data-rule="watch"]').click();
    await until('the watch fields', () => one('[data-field="every"]'));
    fill('[data-field="every"]', 5);
    await until('the save button', () => !one('[data-action="schedule-save"]').disabled);
    await report('watch form: ' + one('[data-action="schedule-save"]').innerText.trim());
    await shot('s1-watch-form');
    one('[data-action="schedule-save"]').click();
    const watchStarted = Date.now();
    await until('the first check', () => one('[data-watch-status]') && /40%/.test(one('[data-watch-status]').innerText));
    const first = await lastRun('release-build #483');
    await report('watch after the first check: ' + first.outcome + ', checks=' + first.checks + ', status=' + first.status
      + ', next check in ' + Math.round((new Date(first.nextCheck) - Date.now()) / 1000) + 's | row: ' + one('.run').innerText.replace(/\n/g, ' / '));
    expect(first.outcome === 'running' && first.checks === 1 && first.nextCheck, 'a watch that goes on after its first check');
    await shot('s2-watch-going');

    // A daily schedule, saved and run by hand.
    one('[data-action="schedule-new"]').click();
    await until('a new form', () => one('.nav-row[data-schedule="new"]') && one('[data-field="name"]').value === '');
    fill('[data-field="name"]', 'Morning sum-up');
    fill('[data-field="prompt"]', '这个项目是做什么的？');
    await until('the save button', () => !one('[data-action="schedule-save"]').disabled);
    one('[data-action="schedule-save"]').click();
    await until('the saved schedule', () => one('[data-panel^="schedule:"] h1') && one('[data-panel^="schedule:"] h1').innerText === 'Morning sum-up');
    await report('daily head: ' + one('[data-panel^="schedule:"]').innerText.replace(/\n/g, ' / ') + ' | pane: ' + all('.nav-row').map((e) => e.innerText.replace(/\n/g, ' ')).join(' | '));
    one('[data-action="schedule-run"]').click();
    await until('the run to end', async () => over(await lastRun('Morning sum-up')));
    const ran = await lastRun('Morning sum-up');
    expect(ran.outcome === 'done' && ran.session, 'a run by hand that is done in a conversation of its own');
    await until('its row', () => one('.run[data-outcome="done"] [data-action="run-open"]'));
    await report('run by hand: ' + one('.run').innerText.replace(/\n/g, ' / '));
    await shot('s3-daily-run');
    one('.run[data-outcome="done"] [data-action="run-open"]').click();
    await until('its conversation', () => one('.session.open') && one('.msg.assistant'));
    const row = one('.session.open');
    await report('its conversation: ' + row.innerText.trim() + ' | clock mark: ' + !!row.querySelector('[data-scheduled]')
      + ' (' + (row.querySelector('[data-scheduled]') || {}).title + ')');
    expect(/^Morning sum-up · \d\d-\d\d \d\d:\d\d/.test(row.innerText.trim()) && row.querySelector('[data-scheduled]'), 'the name and the clock mark');
    await shot('s4-run-conversation');

    // Three schedules due a minute or two from now: any time, away, here.
    const at = hk(Date.now() + 120000);
    const base = { agent: 'demo-project', prompt: '这个项目是做什么的？', rule: { kind: 'once', at }, on: true, idleMinutes: 1, missed: '', asks: '', notify: false, limitMinutes: 60 };
    for (const [name, when] of [['Due any time', ''], ['Due away', 'away'], ['Due here', 'here']]) {
      await app.SaveSchedule({ ...base, name, when });
    }
    await report('due at ' + at + ' (Hong Kong), now ' + hk(Date.now()) + ' | presence now: ' + await presence());
    nav('schedules');
    await until('the three to be dealt with', async () => (await Promise.all(['Due any time', 'Due away', 'Due here'].map(lastRun))).every((r) => r), 240000);
    const seen = await presence();
    await until('the runs to end', async () => (await Promise.all(['Due any time', 'Due away', 'Due here'].map(lastRun))).every(over), 120000);
    const [any, away, here] = await Promise.all(['Due any time', 'Due away', 'Due here'].map(lastRun));
    await report('due runs: any time=' + any.outcome + ' | away=' + away.outcome + (away.why ? ' (' + away.why + ')' : '') + ' | here=' + here.outcome
      + (here.why ? ' (' + here.why + ')' : '') + ' | presence then: ' + seen);
    expect(any.outcome === 'done' && any.due, 'the any-time schedule ran when due');
    expect([away, here].filter((r) => r.outcome === 'done').length === 1 && [away, here].some((r) => r.outcome === 'skipped' && r.why), 'one of away and here ran, the other was skipped with its reason');
    for (const name of ['Due any time', 'Due away', 'Due here']) {
      const s = await listed(name);
      await report(name + ': on=' + s.on + ' next=' + (s.next || 'none'));
    }
    all('.nav-row').find((e) => /Due here/.test(e.innerText)).click();
    await until('its runs', () => one('.run'));
    await report('due here row: ' + one('.run').innerText.replace(/\n/g, ' / '));
    await shot('s5-condition');

    // The window closed while schedules are on: Spark goes on, out of sight,
    // and runs what comes due meanwhile.
    const later = hk(Date.now() + 120000);
    await app.SaveSchedule({ ...base, name: 'Due in the background', when: '', rule: { kind: 'once', at: later } });
    await report('background schedule due at ' + later);
    one('.window-controls button.close').click();
    await until('the question on closing', () => one('[data-action=close-background]'), 10000);
    one('[data-action=close-background]').click();
    await sleep(3000);
    await report('after close: page visibility=' + document.visibilityState);
    await until('the background run to end', async () => over(await lastRun('Due in the background')), 300000);
    await report('background run: ' + (await lastRun('Due in the background')).outcome + ', page visibility=' + document.visibilityState);

    // The watch's next check finds the build over; it switches off.
    await until('the watch to end', async () => over(await lastRun('release-build #483')), 420000);
    const done = await lastRun('release-build #483');
    const watch = await listed('release-build #483');
    await report('watch ended: ' + done.outcome + ', checks=' + done.checks + ', status=' + done.status + ', on=' + watch.on
      + ', ' + Math.round((Date.now() - watchStarted) / 1000) + 's after it started');
    expect(done.outcome === 'done' && done.checks === 2 && !watch.on, 'a watch over at its second check, switched off');
    await report('PASSED');
    await report('DONE');
  } catch (e) {
    await report('FAILED ' + (e && e.message ? e.message : e));
    await shot('failed');
    await report('DONE');
  }
})();
