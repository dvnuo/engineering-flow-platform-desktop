// The thinking level is the assistant's, whichever window picks it: run with
// -WindowScript effort-window.js. The main window opens a conversation in a
// window of its own; the window picks the highest level and the main window
// must show it; the main window picks another and the window must show that;
// the window goes back to the default and the main window must show that too.
(async () => {
  const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
  while (!(window.go && window.go.desktop && window.go.desktop.Smoke)) await sleep(100);
  const report = (line) => window.go.desktop.Smoke.Report('main: ' + String(line));
  const until = async (what, test, timeout = 90000) => {
    const start = Date.now();
    while (Date.now() - start < timeout) {
      try { const v = test(); if (v) return v; } catch (e) {}
      await sleep(200);
    }
    throw new Error('timed out waiting for ' + what + ' | page: ' + document.body.innerText.slice(0, 400).replace(/\n/g, ' / '));
  };
  const shot = async (name) => { await window.go.desktop.Smoke.Report('SHOT ' + name); await sleep(4500); };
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
  // The level the model button shows, by its name; the model's default shows none.
  const level = () => one('.model-btn').dataset.effort || 'default';
  const expect = (ok, what) => { if (!ok) throw new Error('not as expected: ' + what); };
  // The level submenu's choices, the model's default first: the model button's
  // menu, then its thinking effort item.
  const levels = async () => {
    one('.model-btn').click();
    (await until('the model menu', () => one('.menu [data-item="effort"]'), 5000)).click();
    return until('the level menu', () => all('.menu.sub .menu-item').length > 1 && all('.menu.sub .menu-item'), 5000);
  };
  // The level an item of that submenu picks.
  const levelOf = (item) => item.dataset.item.replace('effort:', '');
  try {
    await until('the page', () => one('.app'));
    click(/演示|示範|demo/i);
    await until('the agent to connect', () => one('.pill.ready'));
    type('这个项目是做什么的？');
    enter();
    await until('the turn to end', () => all('.msg.assistant .md').length > 0 && idle());
    await until('the model menu', () => one('.model-btn') && !one('.model-btn').disabled);
    const first = level();
    await report('level before: ' + first);

    one('[data-action=open-window]').click();
    await until('the window to listen', () => one('.session-elsewhere'), 30000);

    // 1. The window picks the highest level.
    const fromWindow = await until('the level the window picked', () => level() !== first && level(), 60000);
    const items = await levels();
    expect(items[items.length - 1].classList.contains('checked'), 'the highest level is checked here');
    // Another level that thinks: neither the default nor the window's pick.
    const other = items.slice(1).find((item) => !item.classList.contains('checked'));
    expect(other, 'the model has a second level to pick');
    const ownPick = levelOf(other);
    await report('shows the window\'s pick: ' + fromWindow);

    // 2. This window picks another; the window waits for it.
    other.click();
    await until('the own pick', () => level() === ownPick, 5000);
    await report('picked: ' + ownPick);

    // 3. The window goes back to the default.
    const back = await until("the window's default", () => level() !== ownPick && level(), 60000);
    expect(back === first, 'back to the level shown at first, not ' + back);
    await report('shows the window\'s default: ' + back);
    await shot('effort');
    await window.go.desktop.Smoke.Report('DONE');
  } catch (e) {
    await report('FAILED ' + (e && e.message ? e.message : e));
    await shot('failed');
    await window.go.desktop.Smoke.Report('DONE');
  }
})();
