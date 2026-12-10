// A new assistant, in the built app: the dialog asks for the project folder's
// name, shown after the folder Lorica shares folders from (the demo mode's own
// workspace folder here), and a display name if the member likes; the
// assistant is named after the folder, made there, shown by its display name
// and connects.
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
  const put = (el, text) => {
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set.call(el, text);
    el.dispatchEvent(new Event('input', { bubbles: true }));
  };

  try {
    await until('the page', () => one('.app'));
    click(/演示|示範|demo/i);
    await until('the agent to connect', () => one('.pill.ready'));
    const env = await window.go.desktop.App.Environment();
    await report('projects folder: ' + env.workspaceRoot);

    all('.pane-head .icon-btn')[1].click(); // New assistant
    const folder = await until('the dialog', () => one('.modal [data-field=folder]'));
    const prefix = one('.modal .prefix').innerText;
    expect(prefix.startsWith(env.workspaceRoot), 'the folder is shown after the projects folder: ' + prefix);
    put(folder, 'qa-smoke');
    put(one('.modal [data-field=agent-title]'), '质检助手');
    await sleep(200);
    const name = one('.modal [data-fixed-name]')?.dataset.fixedName;
    expect(name === 'qa-smoke', 'the name follows the folder: ' + name);
    await report('dialog: ' + prefix + folder.value + ' as ' + name);
    await shot('new-agent-1');
    all('.modal button').find((b) => b.classList.contains('primary')).click();

    await until('the new assistant connected', () => !one('.modal')
      && all('.agent-name').some((e) => e.innerText.trim() === '质检助手') && one('.agent.selected .agent-name')?.innerText.trim() === '质检助手'
      && one('.pill.ready'), 120000);
    const views = (await window.go.desktop.App.ListAgents()).agents;
    const made = views.find((a) => a.name === 'qa-smoke');
    expect(made && made.title === '质检助手', 'shown by its display name: ' + (made && made.title));
    expect(made && made.workspace.replace(/[\\/]+/g, '/') === (env.workspaceRoot + '/qa-smoke').replace(/[\\/]+/g, '/'), 'made in the projects folder: ' + (made && made.workspace));
    await report('made: ' + made.name + ' (' + made.title + ') in ' + made.workspace);
    await shot('new-agent-2');
    await report('PASSED');
  } catch (e) {
    await report('FAILED ' + (e && e.stack ? e.stack : e));
    await shot('failed');
  }
  await report('DONE');
})();
