// The window's half of effort.js: picks the highest thinking level, waits for
// the main window to pick another, shows it, and goes back to the default. A
// failure here ends the whole run.
(async () => {
  const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
  while (!(window.go && window.go.main && window.go.main.Smoke)) await sleep(100);
  const report = (line) => window.go.main.Smoke.Report('window: ' + String(line));
  const until = async (what, test, timeout = 90000) => {
    const start = Date.now();
    while (Date.now() - start < timeout) {
      try { const v = test(); if (v) return v; } catch (e) {}
      await sleep(200);
    }
    throw new Error('timed out waiting for ' + what + ' | page: ' + document.body.innerText.slice(0, 400).replace(/\n/g, ' / '));
  };
  const one = (sel) => document.querySelector(sel);
  const all = (sel) => [...document.querySelectorAll(sel)];
  const level = () => one('.effort-btn').textContent.trim();
  const levels = async () => {
    one('.effort-btn').click();
    return until('the level menu', () => all('.menu .menu-item').length > 1 && all('.menu .menu-item'), 5000);
  };
  try {
    await until('the window of one conversation', () => one('.app.single'));
    await until('the level button', () => one('.effort-btn'));
    await sleep(1000);
    const first = level();

    // 1. The highest level.
    let items = await levels();
    const high = items[items.length - 1].querySelector('.menu-label').textContent;
    items[items.length - 1].click();
    await until('the pick', () => level() === high, 5000);
    await report('picked: ' + high + ' (was ' + first + ')');

    // 2. What the main window picks.
    const fromMain = await until("the main window's pick", () => level() !== high && level(), 60000);
    await report("shows the main window's pick: " + fromMain);

    // 3. Back to the default.
    items = await levels();
    items[0].click();
    await until('the default', () => level() === first, 5000);
    await report('back to the default: ' + first);
  } catch (e) {
    // The main window's half would only wait for this window until it timed
    // out: the run ends here, with a picture of every window.
    await report('FAILED ' + (e && e.message ? e.message : e));
    await window.go.main.Smoke.Report('SHOT failed-in-window');
    await sleep(4500);
    await window.go.main.Smoke.Report('DONE');
  }
})();
