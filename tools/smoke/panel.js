// The panel beside a conversation, in the real window: run with
// -Script tools\smoke\panel.js. The demo's assistant writes a report into the
// project's output folder; the Files tab lists it and opens a file in the
// Preview tab; the Terminal tab runs the demo sandbox's shell through
// `lor exec` (the stand-in's pretend shell, spoken to as the helper in a real
// sandbox would be): what is typed goes in, the size follows the panel, the
// shell ends and starts again, and Ctrl+` closes and opens the panel.
(async () => {
  const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
  while (!(window.go && window.go.desktop && window.go.desktop.Smoke)) await sleep(100);
  const report = (line) => window.go.desktop.Smoke.Report(String(line));
  const until = async (what, test, timeout = 60000) => {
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
  const expect = (ok, what) => { if (!ok) throw new Error('not as expected: ' + what); };
  const screen = () => (one('.term-host .xterm-rows') || {}).textContent || '';
  // What a member types, as xterm.js passes it on: through the app's binding.
  const typeIn = async (text) => {
    const agent = one('.pill-name').dataset.agent; // its fixed name: the pill shows its display name
    const view = await window.go.desktop.App.TerminalOpen(agent, 80, 24);
    await window.go.desktop.App.TerminalWrite(view.id, text);
  };
  const ctrlBackquote = () => (document.activeElement || document.body).dispatchEvent(new KeyboardEvent('keydown', { key: '`', code: 'Backquote', ctrlKey: true, bubbles: true, cancelable: true }));
  try {
    await until('the page', () => one('.app'));
    click(/演示|示範|demo/i);
    await until('the agent to connect', () => one('.pill.ready'));
    type('写一份季度报告');
    enter();
    await until('the turn to end', () => all('.msg.assistant .md').length > 0 && idle());

    // Files: the project's folders, the report among them, opened in Preview.
    one('[data-action="files"]').click();
    const output = await until('the output folder', () => one('[data-path="/workspace/output"]'));
    expect(!one('[data-path="/workspace/.spark"]'), 'the app folder is not listed');
    output.click();
    const csv = await until('the csv in the tree', () => one('[data-path="/workspace/output/sales.csv"]'));
    await report('files: ' + all('.files-row').map((r) => r.dataset.path.replace('/workspace/', '')).join(', '));
    await shot('panel-files');
    csv.click();
    await until('the csv in Preview', () => one('.panel-tab.on[data-panel="preview"]') && one('.preview-table td'));
    await report('preview: ' + one('.preview-name').textContent);

    // Terminal: the sandbox's shell.
    one('[data-action="terminal"]').click();
    await until('the prompt', () => /demo@\S+:\/workspace\$/.test(screen()));
    await typeIn('ls output\r');
    await until('ls output', () => screen().includes('sales.csv'));
    const xterm = one('.term-host .xterm');
    const cols = Math.floor(one('.term-host').clientWidth / 8);
    await typeIn('stty size\r');
    const size = await until('the size', () => (screen().match(/\$ stty size\s*(\d+) (\d+)/) || null));
    expect(Number(size[2]) > 20 && Number(size[1]) > 5, 'the shell knows the size of the panel: ' + size[0]);
    await report(`terminal: ${size[1]} rows, ${size[2]} columns (panel about ${cols})`);
    expect(xterm, 'xterm is drawn');
    await shot('panel-terminal');

    // Ctrl+` closes the panel and brings the same shell back, as it was.
    ctrlBackquote();
    await until('the panel to close', () => !one('.side-panel'));
    ctrlBackquote();
    await until('the terminal again', () => one('.panel-tab.on[data-panel="terminal"]') && screen().includes('sales.csv'));
    await report('ctrl+` closes and opens it; the shell was kept');

    // The shell ends; Start again gives a new one.
    await typeIn('exit 3\r');
    const ended = await until('the end', () => one('.terminal-end'));
    expect(/3/.test(ended.textContent), 'the exit code is shown: ' + ended.textContent);
    one('[data-action="terminal-again"]').click();
    await until('a new shell', () => !one('.terminal-end') && /demo@\S+:\/workspace\$\s*$/.test(screen().trim() + ' '));
    await report('ended with 3 and started again');
    await shot('panel-terminal-again');
    await report('DONE');
  } catch (e) {
    await report('FAILED ' + (e && e.message ? e.message : e));
    await shot('failed');
    await report('DONE');
  }
})();
