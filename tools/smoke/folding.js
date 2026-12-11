// Folding the conversation list, in the built app: 22 conversations are
// started (empty, through the app's own method). Their heading shows 20 and a
// line for the other 2, which shows them; the heading folded hides them all,
// with their count; the assistant's row clicked again folds its whole list.
// The page is loaded again (the script runs again, and goes on from
// sessionStorage): both folds are still there, and unfolded, the heading
// shows 20 again.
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
  const expect = (ok, what) => { if (!ok) throw new Error('not as expected: ' + what); };
  // The selected assistant's list as it shows: headings (folded ones marked), rows, and the line that shows more.
  const list = () => [...(one('.agent.selected .sessions')?.children ?? [])]
    .map((e) => (e.matches('.session-group') ? '# ' + (e.getAttribute('aria-expanded') === 'false' ? '(folded) ' : '') : e.matches('.session-more') ? '+ ' : '')
      + e.innerText.replace(/\s+/g, ' ').trim());
  const brief = () => { const l = list(); return l.length > 6 ? [...l.slice(0, 3), '…', ...l.slice(-2)].join(' | ') + ` (${l.length})` : l.join(' | '); };
  const rows = () => all('.agent.selected .session');
  const more = () => one('.agent.selected .session-more');
  const heading = () => one('.agent.selected button.session-group');
  const agentRow = () => one('.agent.selected .agent-row');
  const step = sessionStorage.getItem('smoke-folding') ?? '';

  try {
    await until('the page', () => one('.app'));
    if (!step) {
      click(/演示|示範|demo/i);
      await until('the agent to connect', () => one('.pill.ready'));
      const agent = one('.agent.selected').dataset.agent; // its fixed name: the row shows its display name
      const before = rows().length;
      for (let n = 0; n < 22; n++) await window.go.desktop.App.CreateSession(agent);
      await until('22 more conversations listed', () => (rows().length >= 20 && more()) || rows().length === before + 22);
      await report('listed: ' + brief());
      expect(rows().length === 20 && /\b2\b/.test(more()?.innerText ?? ''), 'twenty shown and a line for the other two');

      more().click();
      await until('the rest shown', () => rows().length === before + 22 && !more());
      await report('the rest shown: ' + brief());

      heading().click();
      await until('the heading folded', () => heading().getAttribute('aria-expanded') === 'false' && rows().length === 0);
      expect(/\b22\b/.test(heading().innerText), 'the folded heading counts its conversations: ' + heading().innerText);
      await report('heading folded: ' + brief());

      agentRow().click();
      await until('the list folded', () => !one('.agent.selected .sessions') && agentRow().getAttribute('aria-expanded') === 'false');
      await report('list folded; kept: ' + localStorage.getItem('efp.folded'));
      await shot('folding-1');
      sessionStorage.setItem('smoke-folding', 'reloaded');
      location.reload();
      return;
    }

    // After the page loaded again.
    await until('the agent to connect again', () => one('.pill.ready'), 120000);
    await sleep(1500);
    expect(!one('.agent.selected .sessions') && agentRow().getAttribute('aria-expanded') === 'false', 'the list is still folded');
    agentRow().click();
    await until('the list unfolded', () => heading() && agentRow().getAttribute('aria-expanded') === 'true');
    expect(heading().getAttribute('aria-expanded') === 'false' && rows().length === 0, 'the heading is still folded');
    await report('after loading again: ' + brief());
    heading().click();
    await until('the heading unfolded, twenty shown', () => rows().length === 20 && more());
    await report('heading unfolded: ' + brief());
    await shot('folding-2');
    const kept = localStorage.getItem('efp.folded');
    expect(kept === '{}', 'nothing folded is kept: ' + kept);
    await report('PASSED');
  } catch (e) {
    await report('FAILED ' + (e && e.stack ? e.stack : e));
    await shot('failed');
  }
  sessionStorage.removeItem('smoke-folding');
  await report('DONE');
})();
