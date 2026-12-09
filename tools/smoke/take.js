// Taking what the panel shows to this computer, in the real window: run with
// -Script tools\smoke\take.js -WindowScript tools\smoke\take-window.js. The
// scripted agent writes its report's files;
// each kind is opened in the Preview tab and copied with the Copy button, and
// the clipboard is read back through Go (a page cannot read it): the text of
// a Markdown file, a sheet as cells, a picture and a diagram as pixels, a PDF
// as the file itself. Download saves a copy into the run's "saved" folder
// (run.ps1 answers the save dialog with it), a diagram is saved as a PNG from
// the right-click menu, a page of the reply as page.html, and a file's path
// is copied from the Files tab's menu. The report says for each copy whether
// the page put it on the clipboard itself or Go did. Then the conversation is
// opened in a window of its own, whose half (take-window.js) saves and copies
// there; this half waits for the last thing that one copies.
// This overwrites what is on the clipboard of the computer it runs on.
(async () => {
  const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
  while (!(window.go && window.go.desktop && window.go.desktop.Smoke)) await sleep(100);
  const smoke = window.go.desktop.Smoke;
  const report = (line) => smoke.Report(String(line));
  const until = async (what, test, timeout = 60000) => {
    const start = Date.now();
    while (Date.now() - start < timeout) {
      try { const v = await test(); if (v) return v; } catch (e) {}
      await sleep(200);
    }
    throw new Error('timed out waiting for ' + what + ' | page: ' + document.body.innerText.slice(0, 400).replace(/\n/g, ' / '));
  };
  const shot = async (name) => { await smoke.Report('SHOT ' + name); await sleep(4500); };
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

  // Which way each copy went: the page's own clipboard, or Go's.
  let pageWrote = '';
  const write = navigator.clipboard.write.bind(navigator.clipboard);
  navigator.clipboard.write = async (items) => {
    try {
      const done = await write(items);
      pageWrote = 'the page wrote ' + items.map((i) => i.types.join('+')).join(',');
      return done;
    } catch (e) {
      pageWrote = 'the page could not (' + (e && e.name) + ')';
      throw e;
    }
  };
  const writeText = navigator.clipboard.writeText.bind(navigator.clipboard);
  navigator.clipboard.writeText = async (text) => {
    try {
      const done = await writeText(text);
      pageWrote += (pageWrote ? ', then ' : '') + 'the page wrote text';
      return done;
    } catch (e) {
      pageWrote += (pageWrote ? ', then ' : '') + 'the page could not write text (' + (e && e.name) + ')';
      throw e;
    }
  };

  const openFile = async (file) => {
    one('.side-panel [data-panel="files"]').click();
    const folder = await until('the output folder', () => one('.files-row[data-path="/workspace/output"]'));
    if (folder.getAttribute('aria-expanded') !== 'true') folder.click();
    (await until(file + ' in the list', () => one(`.files-row[data-path="/workspace/${file}"]`))).click();
    const name = file.split('/').pop();
    await until('the panel to show ' + file, () => one('.preview-name') && one('.preview-name').textContent.startsWith(name) && !one('.preview-head .spinner') && one('[data-action="preview-copy"]'));
  };
  // A toast that is no error, after an action; the toasts before it are dismissed first.
  const clear = () => all('.toast .icon-btn').forEach((b) => b.click());
  const told = async (what) => {
    const toast = await until('a word about ' + what, () => one('.toast'), 20000);
    expect(!toast.classList.contains('error'), what + ' said: ' + toast.textContent);
    return toast.textContent;
  };
  const copy = async (way, what) => {
    clear();
    pageWrote = '';
    await sleep(200);
    const button = one('[data-action="preview-copy"]');
    expect(button.dataset.way === way, 'Copy of ' + what + ' is ' + button.dataset.way + ', not ' + way);
    button.click();
    await told('copying ' + what);
    await sleep(300);
    return smoke.Clipboard();
  };
  const menu = async (target, item) => {
    const box = target.getBoundingClientRect();
    target.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true, clientX: box.left + 30, clientY: box.top + Math.min(30, box.height / 2) }));
    const list = await until('the menu', () => one('.menu[data-menu="point"]'), 5000);
    const items = [...list.querySelectorAll('.menu-item')].map((i) => i.dataset.item);
    if (item) {
      clear();
      await sleep(200);
      list.querySelector(`[data-item="${item}"]`).click();
    }
    return items;
  };
  // Where a save went, from what the toast says: the path is the last thing in it.
  const savedTo = async (what) => {
    const said = await told('saving ' + what);
    const path = (/[A-Za-z]:\\.*$/.exec(said) || [''])[0];
    const size = await smoke.FileSize(path);
    expect(size > 0, what + ' was saved: ' + said + ' (' + size + ' bytes)');
    return path.replace(/^.*\\saved\\/, 'saved\\') + ' ' + size + ' bytes';
  };

  try {
    await until('the page', () => one('.app'));
    click(/演示|示範|demo/i);
    await until('the agent to connect', () => one('.pill.ready'));
    type('写一份季度报告');
    enter();
    await until('the turn to end', () => all('.msg.assistant .md').length > 0 && idle());
    await until('a file of the reply', () => one('.thread [data-file="/workspace/output/report.html"]')).then((ref) => ref.click());
    await until('the panel', () => one('.side-panel [data-panel="files"]'));

    // Text: the Markdown file's own words.
    await openFile('output/summary.md');
    let held = await copy('copy-text', 'the Markdown file');
    expect(/text: # Summary/.test(held), 'the clipboard holds the text: ' + held);
    await report('markdown -> ' + JSON.stringify(held) + ' | ' + pageWrote);

    // A sheet: its cells apart by tabs, and as a table where the page may write formatted text.
    await openFile('output/sales.xlsx');
    held = await copy('copy-table', 'the sheet');
    expect(/text: .*\t/.test(held), 'the clipboard holds cells apart by tabs: ' + JSON.stringify(held));
    await report('sheet -> ' + JSON.stringify(held) + ' | ' + pageWrote);

    // A picture: an SVG file as pixels, five times its own 240 by 120.
    await openFile('output/chart.svg');
    held = await copy('copy-picture', 'the picture');
    expect(/picture: 1200x600/.test(held), 'the clipboard holds the picture: ' + held);
    await report('picture -> ' + held + ' | ' + pageWrote);

    // A diagram, drawn as a picture.
    await openFile('output/flow.mmd');
    await until('the diagram', () => one('.preview-diagram svg text'));
    held = await copy('copy-picture', 'the diagram');
    const drawn = /picture: (\d+)x(\d+)/.exec(held);
    expect(drawn && Number(drawn[1]) >= 1200 && Number(drawn[2]) > 50, 'the clipboard holds the diagram: ' + held);
    await report('diagram -> ' + held + ' | ' + pageWrote);

    // Its menu: every way there is; the diagram saved as a PNG picture.
    const ways = await menu(one('.preview-body'), '');
    expect(['copy-picture', 'copy-source', 'copy-file', 'copy-path', 'save', 'save-picture', 'reveal'].every((w) => ways.includes(w)), 'the menu offers ' + ways);
    await shot('take-menu');
    one('.menu [data-item="save-picture"]').click();
    await report('diagram as a picture -> ' + (await savedTo('the diagram as a picture')));
    expect(!one('.menu[data-menu="point"]'), 'the menu closes once an item is picked');

    // A PDF has nothing to copy but itself; Download saves a copy of it.
    await openFile('output/brief.pdf');
    held = await copy('copy-file', 'the PDF');
    expect(/files: .*\\output\\brief\.pdf/.test(held), 'the clipboard holds the file: ' + held);
    await report('pdf -> ' + held.replace(/files: .*\\(output\\brief\.pdf)/, 'files: <project>\\$1'));
    clear();
    await sleep(200);
    one('[data-action="preview-save"]').click();
    await report('pdf saved -> ' + (await savedTo('the PDF')));
    await shot('take-saved');

    // The Files tab's menu: a file's place on this computer.
    one('.side-panel [data-panel="files"]').click();
    const row = await until('the csv in the list', () => one('.files-row[data-path="/workspace/output/sales.csv"]'));
    const offered = await menu(row, 'copy-path');
    expect(['preview', 'copy-file', 'copy-path', 'save', 'reveal'].every((w) => offered.includes(w)), 'the file menu offers ' + offered);
    await told('copying the path');
    await sleep(300);
    held = await smoke.Clipboard();
    expect(/text: [A-Za-z]:\\.*\\output\\sales\.csv$/.test(held), 'the clipboard holds the path: ' + held);
    await report('path -> ' + held.replace(/text: .*\\(output\\sales\.csv)/, 'text: <project>\\$1'));

    // A page of the reply, saved as a file.
    one('.thread [data-preview="html"]').click();
    await until('the reply page', () => one('.preview-frame') && /page\.html$/.test(one('.preview-frame').src));
    await until('its Download', () => one('[data-action="preview-save"]'));
    clear();
    await sleep(200);
    one('[data-action="preview-save"]').click();
    await report('page of the reply -> ' + (await savedTo('the page of the reply')));

    // Go's own way for a picture, whichever way the copies above went: two by two pixels.
    await window.go.desktop.App.CopyPicture('iVBORw0KGgoAAAANSUhEUgAAAAIAAAACCAYAAABytg0kAAAAFElEQVR4nGM4YaPxX6Pizn8GGAMATwQJTeCsJIYAAAAASUVORK5CYII=');
    held = await smoke.Clipboard();
    expect(/picture: 2x2/.test(held), 'Go puts a picture on the clipboard: ' + held);
    await report('by Go -> ' + held);

    // The same from a window of its own: its half ends by copying memo.docx's path.
    one('[data-action=open-window]').click();
    await until('the window to listen', () => one('.session-elsewhere'), 30000);
    await until("the window's half", async () => /text: .*\\output\\memo\.docx$/.test(await smoke.Clipboard()), 120000);
    await shot('take-window');

    await smoke.Report('DONE');
  } catch (e) {
    await report('FAILED ' + (e && e.message ? e.message : e));
    await shot('failed');
    await smoke.Report('DONE');
  }
})();
