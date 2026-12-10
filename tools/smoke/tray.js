// Closing the window in the built app (run.ps1 -Script tray.js): Spark asks
// whether to go on in the notification area or quit, and says a reply is being
// written; Escape keeps the window. Kept running, a reply being written goes
// on there and its end comes as a notification titled with the conversation;
// so does an assistant asking for a permission; a click on the icon opens the
// window again and takes the icon away; closed again and asked again, the
// answer is kept ("Don't ask again"), and the next close asks nothing. Last,
// with asking chosen again in Settings, Quit ends Spark.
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
  const type = (text) => {
    const el = one('.composer textarea');
    Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value').set.call(el, text);
    el.dispatchEvent(new Event('input', { bubbles: true }));
  };
  const enter = () => one('.composer textarea').dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true }));
  const idle = () => !one('.send.stop') && !one('.working');
  const expect = (ok, what) => { if (!ok) throw new Error('not as expected: ' + what); };
  const shown = async () => smoke.WindowShown();
  const expectTold = async (n, what) => {
    const lines = await smoke.Noticed();
    await report('notifications so far: ' + lines.length);
    expect(lines.length === n, what + ' (' + lines.join(' / ') + ')');
    return lines;
  };
  try {
    await until('the page', () => one('.app'));
    click(/演示|示範|demo/i);
    await until('the demo agent', () => all('.agent-name').some((e) => e.textContent === 'demo-project'));
    await until('the agent to connect', () => one('.pill.ready'));
    // A first run: no schedule keeps Spark going, as before 0.38.0 one had to.
    const on = (await app.ListSchedules()).schedules.filter((s) => s.on);
    await report('schedules on: ' + on.length + ', ' + (await shown()));
    expect(on.length === 0, 'no schedule on');

    // Closed: Spark asks. Escape keeps the window, longer than Spark waits
    // for the page to show the question.
    one('.window-controls button.close').click();
    await until('the question', () => one('.close-ask'), 10000);
    expect(!one('[data-close-running]'), 'no reply named while none is written');
    document.activeElement.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
    await until('the question to go', () => !one('.close-ask'), 5000);
    // Closed again at once: the first question's wait must not hide the window under the second.
    one('.window-controls button.close').click();
    await until('the question put again', () => one('.close-ask'), 10000);
    await sleep(4000);
    expect(/window=true tray=false/.test(await shown()) && one('.close-ask'), 'the second question stays on the window');
    document.activeElement.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
    await until('the question to go again', () => !one('.close-ask'), 5000);
    await sleep(4000);
    expect(/window=true tray=false/.test(await shown()), 'the window stays after Escape');

    // A turn under way when the window is closed: asked again, and the reply named.
    type('hello from the tray smoke');
    enter();
    await until('the turn to start', () => !idle(), 20000);
    one('.window-controls button.close').click();
    const asked = await until('the question again', () => one('.close-ask'), 10000);
    await report('asked: ' + asked.innerText.replace(/\n+/g, ' / '));
    expect(one('[data-close-running]') && one('[data-close-running]').dataset.closeRunning === '1', 'the reply being written is named');
    await shot('t0-asked');
    one('[data-action=close-background]').click(); // this time only
    await until('the icon', async () => /window=false tray=true/.test(await shown()), 20000);
    await report('closed while busy: ' + (await shown()));
    await until('the turn to end out of sight', () => all('.msg.assistant .md').length > 0 && idle(), 120000);
    await report('turn ended while hidden: ' + (await shown()));
    await sleep(1500); // the notification goes out on its own goroutine
    const first = await expectTold(2, 'the notice of going on and the reply');
    expect(/ready/.test(first[1]) && !/^demo-project \|/.test(first[1]), 'the reply, titled with the conversation');

    // An assistant that asks, while hidden.
    type('commit and push this');
    enter();
    await until('the permission card', () => one('.permission'), 60000);
    await report('permission asked while hidden');
    await sleep(1500);
    one('.permission .btn.ghost').click(); // reject
    await until('the second turn to end', () => idle(), 60000);
    await sleep(1500);
    const second = await expectTold(4, 'the question and the end of its turn');
    expect(/waiting/.test(second[2]), 'the assistant waits for an answer');

    // The icon clicked: the window comes back and the icon goes.
    expect(await smoke.ClickTray(), 'an icon to click');
    await until('the window', async () => /window=true tray=false/.test(await shown()), 20000);
    await report('after the icon was clicked: ' + (await shown()));
    await shot('t1-back');

    // A turn that ends while the window is shown is not told of through the system.
    const replies = all('.msg.assistant').length;
    const told = async () => (await smoke.Noticed()).length;
    const before = await told();
    type('hello again');
    enter();
    await until('the third turn to end', () => all('.msg.assistant').length > replies && idle(), 120000);
    await sleep(1500);
    await report('notifications while shown: ' + ((await told()) - before));
    expect((await told()) === before, 'nothing told while the window was shown');

    // Asked again, as the last answer was for that time only; now it is kept.
    one('.window-controls button.close').click();
    await until('the question once more', () => one('.close-ask'), 10000);
    one('[data-field=close-remember] input').click();
    one('[data-action=close-background]').click();
    await until('the icon again', async () => /window=false tray=true/.test(await shown()), 20000);
    await report('closed again: ' + (await shown()) + ', kept: ' + (await app.Environment()).settings.onClose);
    expect((await app.Environment()).settings.onClose === 'background', 'the answer kept');
    expect(await smoke.ClickTray(), 'the icon again');
    await until('the window again', async () => /window=true tray=false/.test(await shown()), 20000);

    // Kept: the next close asks nothing.
    one('.window-controls button.close').click();
    await until('the icon a third time', async () => /window=false tray=true/.test(await shown()), 20000);
    expect(!one('.close-ask'), 'nothing asked once the answer was kept');
    expect(await smoke.ClickTray(), 'the icon a third time');
    await until('the window a third time', async () => /window=true tray=false/.test(await shown()), 20000);

    // Settings shows the answer, and asking again is chosen there.
    one('[data-nav=settings]').click();
    await until('the setting', () => one('[data-setting=on-close] [role=radio][aria-checked=true]'), 10000);
    const picked = one('[data-setting=on-close] [role=radio][aria-checked=true]').dataset.value;
    await report('Settings says: ' + picked);
    expect(picked === 'background', 'Settings shows the kept answer');
    one('[data-setting=on-close] [role=radio][data-value=""]').click();
    await until('asking again', async () => (await app.Environment()).settings.onClose === '', 10000);
    one('[data-action=settings-done]').click();
    await sleep(500);

    // Quit ends Spark. The runner then finds no icon to quit from, and no
    // Spark left: "quit from the icon's menu: False", "still running ...: 0".
    one('.window-controls button.close').click();
    await until('the question to quit from', () => one('[data-action=close-quit]'), 10000);
    await report('PASSED');
    await report('quitting from the question');
    await report('DONE');
    one('[data-action=close-quit]').click();
  } catch (e) {
    await report('FAILED ' + (e && e.message ? e.message : e));
    await shot('failed');
    await report('DONE');
  }
})();
