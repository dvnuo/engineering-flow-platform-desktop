// The window's half of take.js: a conversation in a window of its own takes
// files as the main window does. Its save dialogs are its own (run.ps1
// answers them with the run's "saved" folder), the file itself is copied in
// this window's process, and the clipboard is asked of the main window's. The
// last thing it does, copying the path of memo.docx, is what the main
// window's half waits for. A failure here ends the whole run.
(async () => {
  const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
  while (!(window.go && window.go.desktop && window.go.desktop.Smoke)) await sleep(100);
  const smoke = window.go.desktop.Smoke;
  const report = (line) => smoke.Report('window: ' + String(line));
  const until = async (what, test, timeout = 60000) => {
    const start = Date.now();
    while (Date.now() - start < timeout) {
      try { const v = await test(); if (v) return v; } catch (e) {}
      await sleep(200);
    }
    throw new Error('timed out waiting for ' + what + ' | page: ' + document.body.innerText.slice(0, 400).replace(/\n/g, ' / '));
  };
  const one = (sel) => document.querySelector(sel);
  const all = (sel) => [...document.querySelectorAll(sel)];
  const expect = (ok, what) => { if (!ok) throw new Error('not as expected: ' + what); };
  const clear = () => all('.toast .icon-btn').forEach((b) => b.click());
  const told = async (what) => {
    const toast = await until('a word about ' + what, () => one('.toast'), 20000);
    expect(!toast.classList.contains('error'), what + ' said: ' + toast.textContent);
    return toast.textContent;
  };
  const savedTo = async (what) => {
    const said = await told('saving ' + what);
    const path = (/[A-Za-z]:\\.*$/.exec(said) || [''])[0];
    const size = await smoke.FileSize(path);
    expect(size > 0, what + ' was saved: ' + said + ' (' + size + ' bytes)');
    return path.replace(/^.*\\saved\\/, 'saved\\') + ' ' + size + ' bytes';
  };
  const row = (file) => until(file + ' in the list', () => one(`.files-row[data-path="/workspace/${file}"]`));
  const openFile = async (file) => {
    one('.side-panel [data-panel="files"]').click();
    (await row(file)).click();
    const name = file.split('/').pop();
    await until('the panel to show ' + file, () => one('.preview-name') && one('.preview-name').textContent.startsWith(name) && !one('.preview-head .spinner') && one('[data-action="preview-copy"]'));
  };
  const pick = async (target, item) => {
    const box = target.getBoundingClientRect();
    target.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true, clientX: box.left + 30, clientY: box.top + Math.min(30, box.height / 2) }));
    const list = await until('the menu', () => one('.menu[data-menu="point"]'), 5000);
    clear();
    await sleep(200);
    list.querySelector(`[data-item="${item}"]`).click();
  };
  try {
    await until('the window of one conversation', () => one('.app.single'));
    await until('the reply', () => all('.msg.assistant .md').length > 0);
    (await until('the files button', () => one('[data-action="files"]'))).click();
    const folder = await until('the output folder', () => one('.files-row[data-path="/workspace/output"]'));
    if (folder.getAttribute('aria-expanded') !== 'true') folder.click();

    // A copy of a file: this window asks where, and copies it itself.
    await openFile('output/summary.md');
    clear();
    await sleep(200);
    one('[data-action="preview-save"]').click();
    await report('a copy of a file -> ' + (await savedTo('the Markdown file')));

    // The file itself, on the clipboard by the main window's process.
    await pick(one('.preview-body'), 'copy-file');
    await told('copying the file');
    await sleep(300);
    let held = await smoke.Clipboard();
    expect(/files: .*\\output\\summary\.md/.test(held), 'the clipboard holds the file: ' + held);
    await report('the file -> ' + held.replace(/files: .*\\(output\\summary\.md)/, 'files: <project>\\$1'));

    // What the page drew: the SVG picture as a PNG, saved by this window.
    await openFile('output/chart.svg');
    await pick(one('.preview-body'), 'save-picture');
    await report('a picture drawn -> ' + (await savedTo('the picture')));

    // The sign the main window waits for.
    one('.side-panel [data-panel="files"]').click();
    await pick(await row('output/memo.docx'), 'copy-path');
    await told('copying the path');
    await sleep(300);
    held = await smoke.Clipboard();
    expect(/text: .*\\output\\memo\.docx$/.test(held), 'the clipboard holds the path: ' + held);
    await report('done');
  } catch (e) {
    // The main window's half would only wait for this window until it timed
    // out: the run ends here, with a picture of every window.
    await report('FAILED ' + (e && e.message ? e.message : e));
    await smoke.Report('SHOT failed-in-window');
    await sleep(4500);
    await smoke.Report('DONE');
  }
})();
