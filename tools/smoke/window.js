// A conversation in a window of its own, in the built app: forked from a
// reply, opened in its own window, which hears what the main window's
// conversation does; asked for again, no second window starts. run.ps1 takes
// a picture of every window of the app, and once the script is done closes the
// main window as a person would and says what is still running.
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
    throw new Error('timed out waiting for ' + what + ' | page: ' + document.body.innerText.slice(0, 400).replace(/\n/g, ' / '));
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
  try {
    await until('the page', () => one('.app'));
    click(/演示|示範|demo/i);
    await until('the agent to connect', () => one('.pill.ready'));
    type('这个项目是做什么的？');
    enter();
    await until('the reply text', () => all('.msg.assistant .md').length > 0);
    await until('the turn to end', idle);
    await until('the title', () => one('.session.open') && !/新对话|新對話|New chat/.test(one('.session.open').innerText));

    // Fork from the reply: the copy holds the turn and is opened.
    one('[data-action=reply-fork]').click();
    await until('the fork', () => all('.session').length === 2 && /fork/.test(one('.session.open').innerText) && idle());
    await until("the fork's messages",() => all('.msg.user').length === 1 && all('.msg.assistant').length === 1, 15000);
    await report('fork: ' + one('.session.open').innerText.trim() + ', with the question and its reply');

    // In a window of its own: the list marks it once the window listens.
    one('[data-action=open-window]').click();
    const marked = await until('the window to listen', () => one('.session-elsewhere'), 30000);
    expect(marked.closest('.session').classList.contains('open'), 'the fork is the one marked');
    await report('marked: ' + marked.closest('.session').innerText.trim());

    // Asked for again, it comes forward; no second window starts.
    one('[data-action=open-window]').click();
    await sleep(1500);
    expect(all('.session-elsewhere').length === 1, 'one window');

    // What the main window's conversation does, the window shows too: see the pictures.
    type('第二个问题');
    enter();
    await until('the second reply', () => all('.msg.assistant').length >= 2 && idle());
    await shot('window');
    await report('DONE');
  } catch (e) {
    await report('FAILED ' + (e && e.message ? e.message : e));
    await shot('failed');
    await report('DONE');
  }
})();
