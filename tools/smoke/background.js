// A start at sign-in in the built app (run.ps1 -Script background.js -AppArgs --background):
// Spark starts with no window and its icon in the notification area, and the
// icon stays through the switch to the demo mode; a schedule made in the form
// tells when it is done unless that is switched off; its run ends out of
// sight, is told of in a notification, and from then on the icon is marked
// and says what waits; a click on the icon opens Spark on the run's
// conversation and the mark is gone; hidden again, the icon is unmarked until
// two more runs end, which it counts. -Leave keeps Spark there with the mark
// on its icon, to be looked at.
(async () => {
  const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
  while (!(window.go && window.go.desktop && window.go.desktop.Smoke)) await sleep(100);
  const app = window.go.desktop.App;
  const smoke = window.go.desktop.Smoke;
  const report = (line) => smoke.Report(String(line));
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
  const name = 'Yesterday in Confluence';
  const listed = async () => (await app.ListSchedules()).schedules.find((s) => s.name === name);
  const over = (r) => r && !['running', 'waiting'].includes(r.outcome);
  const shown = async () => smoke.WindowShown();
  const said = (mark) => mark.replace(/\n/g, ' / ');
  // One run by hand, to its end: how many the schedule then has.
  const run = async (id, count) => {
    await app.RunScheduleNow(id);
    await until('run ' + count + ' to end', async () => { const s = await listed(); return s.runs.length === count && over(s.runs[0]); }, 180000);
  };
  try {
    await until('the page', () => one('.app'));
    await report('started at sign-in: ' + (await shown()));
    expect(/window=false tray=true/.test(await shown()), 'no window, and the icon');
    click(/演示|示範|demo/i);
    await until('the demo agent', () => all('.agent-name').some((e) => e.textContent === 'demo-project'));
    await until('the agent to connect', () => one('.pill.ready'));
    await report('in the demo mode: ' + (await shown()) + ', mark: "' + said(await smoke.TrayMark()) + '"');
    expect(/window=false tray=true/.test(await shown()), 'the icon stays through the switch of mode');
    expect((await smoke.TrayMark()) === '', 'no mark at first');

    // A schedule as the form makes it: it tells when it is done.
    nav('schedules');
    await until('the Scheduled view', () => one('.schedule-intro') || one('.schedule-form'));
    one('[data-action="schedule-new"]').click();
    await until('the form', () => one('.schedule-form [data-field="prompt"]'));
    fill('[data-field="name"]', name);
    fill('[data-field="prompt"]', '这个项目是做什么的？');
    await until('the save button', () => !one('[data-action="schedule-save"]').disabled);
    one('[data-action="schedule-save"]').click();
    const made = await until('the schedule', listed);
    await report('made in the form: notify=' + made.notify);
    expect(made.notify === true, 'a new schedule tells when it is done');

    // Its run ends out of sight: a notification, and the icon's mark.
    await run(made.id, 1);
    await until('the notification', async () => (await smoke.Noticed()).length === 1, 15000);
    const mark = await until('the mark', () => smoke.TrayMark(), 15000);
    await report('after the run: ' + (await shown()) + ', the icon says: ' + said(mark));
    expect(/^Spark\n.*Yesterday in Confluence\n.+/.test(mark), 'the icon says what waits');

    // Opened from the icon: on the run's conversation, and the mark is gone.
    expect(await smoke.ClickTray(), 'an icon to click');
    await until('the window', async () => /window=true tray=false/.test(await shown()), 20000);
    await until("the run's conversation", () => one('.session.open') && one('.session.open').innerText.includes(name) && one('.msg.assistant'), 30000);
    await report('opened from the icon: ' + (await shown()) + ', on: ' + one('.session.open').innerText.trim() + ', mark: "' + said(await smoke.TrayMark()) + '"');
    expect((await smoke.TrayMark()) === '', 'no mark with the window shown');
    await shot('b1-opened-on-the-run');

    // Hidden again, nothing waits; two more runs are counted.
    one('.window-controls button.close').click();
    await until('the question on closing', () => one('[data-action=close-background]'), 10000);
    one('[data-action=close-background]').click();
    await until('the icon again', async () => /window=false tray=true/.test(await shown()), 20000);
    await sleep(1000);
    expect((await smoke.TrayMark()) === '', 'the icon comes back unmarked');
    await run(made.id, 2);
    await run(made.id, 3);
    const two = await until('the count', async () => { const m = await smoke.TrayMark(); return /^Spark \(2\)\n/.test(m) && m; }, 15000);
    const told = await smoke.Noticed();
    await report('two more runs: the icon says: ' + said(two) + ' | notifications: ' + told.length);
    expect(told.length === 3, 'a notification for each run and none of going on (' + told.join(' / ') + ')');
    await report('PASSED');
  } catch (e) {
    await report('FAILED ' + (e && e.message ? e.message : e));
  }
  await report('DONE');
})();
