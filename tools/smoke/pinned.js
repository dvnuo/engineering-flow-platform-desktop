// Pinned conversations, in the built app: three conversations; the oldest is
// pinned and goes to the top of the list, over the time headings. The page is
// loaded again (the script runs again, and goes on from sessionStorage): the
// pin is still there. A second one pinned goes over the first; unpinned, the
// first goes back under its heading; the second deleted takes its pin along.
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
    throw new Error('timed out waiting for ' + what + ' | page: ' + document.body.innerText.slice(0, 500).replace(/\n/g, ' / '));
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
  // The selected assistant's list as it shows: headings and rows, pinned rows marked.
  const list = () => [...(one('.agent.selected .sessions')?.children ?? [])]
    .map((e) => (e.dataset.pinned ? '* ' : e.classList.contains('session-group') ? '# ' : '') + e.innerText.replace(/\s+/g, ' ').trim());
  const rows = () => all('.agent.selected .session');
  const pinnedRows = () => all('.agent.selected .session[data-pinned]');
  // Picks the first item (pin or unpin) or another of a row's menu.
  const menu = async (row, pick) => {
    row.querySelector('.row-more').click();
    const items = await until('the row menu', () => all('.menu [role="menuitem"]').length >= 3 && all('.menu [role="menuitem"]'));
    const item = pick(items);
    const label = item.innerText.trim();
    item.click();
    await sleep(300);
    return label;
  };
  const step = sessionStorage.getItem('smoke-pinned') ?? '';

  try {
    await until('the page', () => one('.app'));
    if (!step) {
      click(/演示|示範|demo/i);
      await until('the agent to connect', () => one('.pill.ready'));
      for (const text of ['第一个对话：项目是做什么的？', '第二个对话：怎么跑测试？', '第三个对话：怎么部署？']) {
        if (one('.thread')) {
          one('.side-new').click();
          await until('a new chat', () => one('.home .composer'));
        }
        const before = rows().length;
        type(text);
        enter();
        await until('the reply to ' + text, () => all('.msg.assistant .md').length > 0 && idle() && rows().length === before + 1);
        await sleep(1200); // a moment apart: the list is by latest activity
      }
      await report('before: ' + list().join(' | '));
      // The oldest conversation, last in the list, pinned.
      const label = await menu(rows().pop(), (items) => items[0]);
      await until('the pinned group', () => pinnedRows().length === 1);
      expect(/^\*/.test(list()[1]) && /第一个对话/.test(list()[1]), 'the first conversation is on top, under the pinned heading');
      await report('pinned with "' + label + '": ' + list().join(' | '));
      await shot('pinned-1');
      sessionStorage.setItem('smoke-pinned', 'reloaded');
      location.reload();
      return;
    }

    // After the page loaded again.
    await until('the agent to connect again', () => one('.pill.ready') && rows().length === 3, 120000);
    await until('the pin kept', () => pinnedRows().length === 1);
    expect(/第一个对话/.test(pinnedRows()[0].innerText), 'the same conversation is pinned after loading again');
    await report('after loading again: ' + list().join(' | '));

    // A second pin goes over the first.
    const second = rows().find((r) => !r.dataset.pinned && /第三个对话/.test(r.innerText));
    await menu(second, (items) => items[0]);
    await until('two pinned', () => pinnedRows().length === 2);
    expect(/第三个对话/.test(pinnedRows()[0].innerText), 'the latest pinned is on top');
    await report('two pinned: ' + list().join(' | '));

    // The first unpinned goes back under its heading.
    const label = await menu(pinnedRows()[1], (items) => items[0]);
    await until('one pinned', () => pinnedRows().length === 1);
    expect(/第一个对话/.test(rows().pop().innerText), 'unpinned, the first conversation is last again');
    await report('unpinned with "' + label + '": ' + list().join(' | '));

    // The pinned one deleted takes its pin along.
    await menu(pinnedRows()[0], (items) => items[items.length - 1]);
    await until('the delete dialog', () => one('.modal .btn.danger'));
    one('.modal .btn.danger').click();
    await until('the conversation and its pin to go', () => rows().length === 2 && pinnedRows().length === 0 && !one('.modal'), 30000);
    const kept = localStorage.getItem('efp.pinned');
    expect(kept === '{}', 'no pin left on this computer: ' + kept);
    await report('deleted: ' + list().join(' | ') + ' | kept: ' + kept);
    await shot('pinned-2');
    await report('PASSED');
  } catch (e) {
    await report('FAILED ' + (e && e.stack ? e.stack : e));
    await shot('failed');
  }
  sessionStorage.removeItem('smoke-pinned');
  await report('DONE');
})();
