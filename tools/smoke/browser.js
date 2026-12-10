// The browser beside a conversation, in the built app: run with -Script browser.js.
// Serves a page on this computer, opens the Browser tab, and drives the page
// with `efp browser` through the demo assistant's request folder: open, page,
// type, a click that sends (answered with the tab's "Allow once"), shot, then
// tabs: one opened with open --new, one the member picks in the strip, one a
// link to a new window opens. The pictures show the page laid over the tab,
// hidden under a dialog of Spark's, taken over by the member, and each tab.
(async () => {
  const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
  while (!(window.go && window.go.desktop && window.go.desktop.Smoke)) await sleep(100);
  const smoke = window.go.desktop.Smoke;
  const report = (line) => smoke.Report(String(line));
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
  const expect = (ok, what) => { if (!ok) throw new Error('not as expected: ' + what); };
  const page = `<!doctype html>
<html><head><meta charset="utf-8"><title>Smoke mail</title>
<style>body{font:15px system-ui;margin:24px;background:#f4f7fb}form{display:grid;gap:10px;max-width:420px}textarea{height:90px}</style>
</head><body>
<h1>Smoke mail</h1>
<form action="/sent" method="get">
  <label>To <input name="to" value="team@example.com"></label>
  <textarea name="body" aria-label="Message"></textarea>
  <button id="send">Send</button>
</form>
<label>Password <input type="password" id="pw"></label>
<a id="pop" href="/sent?body=popup" target="_blank">Open popup</a>
<p style="height:1200px">A long page.</p>
</body></html>`;
  let workspace = '';
  const efp = async (...args) => {
    const out = await smoke.EfpBrowser(workspace, args);
    await report('efp browser ' + args.join(' ') + ' -> ' + out.replace(/\r?\n/g, ' | ').slice(0, 900));
    return out;
  };
  const placed = async (label) => {
    const r = one('.browser-slot').getBoundingClientRect();
    const flags = (window.wails && window.wails.flags) || {};
    await report(label + ': window ' + window.innerWidth + 'x' + window.innerHeight + ' (outer ' + window.outerWidth + 'x' + window.outerHeight
      + ') at ratio ' + window.devicePixelRatio + ' | slot ' + [r.left, r.top, r.width, r.height].map(Math.round).join(',')
      + ' | edge resizing ' + flags.enableResize + ', border ' + flags.borderThickness);
    // The window is resized by this page from a strip along its edges: the
    // browser's page, a window of its own, must leave that strip to Spark's.
    const at = async (what, x, y) => {
      const who = await smoke.WindowAt(x, y, window.devicePixelRatio || 1);
      await report(label + ': ' + what + ' (' + Math.round(x) + ',' + Math.round(y) + ') -> ' + who);
      // Nothing of Spark's can be told from there: leave Spark's window uncovered.
      expect(!/^other /.test(who), 'another program\'s window lies over Spark (' + who + ')');
      return who;
    };
    const midY = r.top + r.height / 2;
    const midX = r.left + r.width / 2;
    // The page is shown a moment after the tab comes back.
    for (let tries = 0; tries < 25 && !/^page /.test(await smoke.WindowAt(midX, midY, window.devicePixelRatio || 1)); tries++) await sleep(200);
    expect(/^page /.test(await at('the page', midX, midY)), 'the page lies over the slot');
    expect(/^spark /.test(await at('right edge', window.innerWidth - 2, midY)), 'the right edge is Spark\'s');
    expect(/^spark /.test(await at('bottom edge', midX, window.innerHeight - 2)), 'the bottom edge is Spark\'s');
    expect(/^spark /.test(await at('bottom right corner', window.innerWidth - 2, window.innerHeight - 2)), 'the corner is Spark\'s');
    expect(/^spark /.test(await at('inside the strip', window.innerWidth - (flags.borderThickness || 6) + 1, midY)), 'the whole strip is Spark\'s');
  };
  try {
    await until('the page', () => one('.app'));
    click(/演示|示範|demo/i);
    await until('the agent to connect', () => one('.pill.ready'));
    const list = await window.go.desktop.App.ListAgents();
    const agent = list.agents.find((a) => a.state === 'ready') || list.agents[0];
    workspace = agent.workspace;
    await report('assistant: ' + agent.name + ' at ' + agent.workspace);
    const env = await window.go.desktop.App.Environment();
    expect(env.browser, 'this computer has the browser engine');

    const url = await smoke.ServePage(page);
    expect(/^http:/.test(url), 'the test page is served: ' + url);
    await report('page at ' + url);

    // The assistant opens a page: the tab comes forward by itself.
    const opened = await efp('open', url);
    expect(/^exit 0/.test(opened) && /Smoke mail/.test(opened), 'efp browser open opened the page');
    await until('the Browser tab', () => one('.browser .browser-slot'));
    await until('the address in the bar', () => one('.browser-address').value.startsWith(url));
    await sleep(1200);
    await placed('opened');
    await shot('b1-opened');

    const text = await efp('page');
    expect(/textbox "Message"/.test(text) && /button "Send"/.test(text), 'the page shows the form');
    expect(/secret/.test(text), 'the password field is marked secret');
    const refused = await efp('type', '#pw', 'some words');
    expect(/^exit 1/.test(refused) && /password/i.test(refused), 'a password is never typed');
    await efp('type', 'textarea', 'Hello from the smoke run');

    // Sending waits for the member: the ask bar, answered with "Allow once".
    const sending = efp('click', '#send');
    await until('the ask bar', () => one('[data-note=ask]'));
    await sleep(600);
    await shot('b2-ask');
    one('[data-action=browser-allow-once]').click();
    const sent = await sending;
    expect(/^exit 0/.test(sent) && /"Sent"/.test(sent), 'the click went through once allowed');

    // A dialog of Spark's hides the page while it is open.
    one('[data-nav=settings]').click();
    await until('the settings', () => one('[data-setting=language]'));
    await sleep(800);
    await shot('b3-settings-over-page');
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
    await until('the settings to close', () => !one('[data-setting=language]'));

    // The member takes it over; the assistant waits.
    await efp('back');
    one('[data-action=browser-hold]').click();
    await until('the held note', () => one('[data-note=held]'));
    const held = await efp('click', '#send');
    expect(/^exit 1/.test(held) && /took the browser over/.test(held), 'the assistant waits while the member has it');
    await sleep(600);
    await shot('b4-held');
    one('[data-action=browser-give-back]').click();
    await until('the browser given back', () => !one('[data-note=held]'));

    const pictured = await efp('shot');
    const saved = (pictured.match(/\/workspace\/(\.spark\/shots\/browser-[0-9.-]+\.png)/) || [])[1];
    expect(saved, 'efp browser shot saved a picture');
    await report('PICTURE ' + workspace + '\\' + saved.replace(/\//g, '\\'));

    // Another tab of the panel hides the page; the Browser tab shows it again.
    one('[data-panel=files]').click();
    await sleep(1000);
    await shot('b5-files-tab');
    one('[data-panel=browser]').click();
    await sleep(1000);
    await placed('back');
    await shot('b6-browser-again');

    // Maximised, the window is not resized from its edges: the page fills them.
    window.runtime.WindowToggleMaximise();
    await until('the window maximised', () => window.innerWidth > 1300);
    await sleep(1500);
    const filled = await smoke.WindowAt(window.innerWidth - 2, one('.browser-slot').getBoundingClientRect().top + 100, window.devicePixelRatio || 1);
    await report('maximised: window ' + window.innerWidth + 'x' + window.innerHeight + ' | right edge -> ' + filled);
    expect(/^page /.test(filled), 'the page reaches the edge of a maximised window');
    window.runtime.WindowToggleMaximise();
    await until('the window restored', () => window.innerWidth < 1300);
    await sleep(1500);
    await placed('restored');

    // Tabs: a page in a new tab comes into use; the strip shows both, and the
    // page shown is always the tab in use, the one the commands act on.
    const second = await efp('open', url + 'sent?body=second%20tab', '--new');
    expect(/^exit 0/.test(second) && /"Sent"/.test(second) && /tab \[2\]; 2 tabs are open/.test(second), 'open --new opened a second tab');
    await until('the tab strip', () => all('.browser-tab').length === 2 && one('.browser-tab.on').dataset.tab === '2');
    await sleep(1000);
    await placed('second tab');
    await shot('b7-second-tab');
    const listed = await efp('tabs');
    expect(/ \[1\] "Smoke mail"/.test(listed) && /\*\[2\] "Sent"/.test(listed), 'efp browser tabs lists both');
    one('.browser-tab[data-tab="1"] .browser-tab-pick').click();
    await until('tab 1 in use', () => one('.browser-tab.on').dataset.tab === '1');
    const where = await efp('where');
    expect(/Smoke mail/.test(where) && /tab \[1\]/.test(where), 'the commands act on the tab the member picked');
    expect(/The member switched to tab \[1\]/.test(where), 'the next command tells the assistant of the switch');
    await sleep(1000);
    await placed('first tab again');
    await shot('b8-first-tab-again');
    const closed = await efp('close', '2');
    expect(/^exit 0/.test(closed) && /Closed tab \[2\]/.test(closed), 'efp browser close 2 closed the second tab');
    await until('the strip gone', () => !one('.browser-tabs'));

    // A link to a new window opens a tab beside its page, which comes into use.
    const popped = await efp('click', '#pop');
    expect(/^exit 0/.test(popped) && /opened a new tab, \[\d+\], which is now the one in use/.test(popped), 'a link to a new window opened a tab');
    await until('the new tab in use', () => all('.browser-tab').length === 2 && one('.browser-address').value.includes('popup'));
    await sleep(1000);
    await placed('opened by the page');
    await shot('b9-tab-the-page-opened');

    await efp('close', '--all');
    await report('PASSED');
  } catch (e) {
    await report('FAILED ' + (e && e.stack ? e.stack : e));
  }
  await report('DONE');
})();
