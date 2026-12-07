// Rich replies and the preview panel, in the real window: run with
// -Script tools\smoke\preview.js. The scripted agent writes a report and files
// of each kind into the project's output folder and answers with a diagram,
// math, a table of values and links to them; each is opened in the panel.
// Pictures: the reply, the report page (its script runs, the network does
// not: the page says "Network: blocked"), the PDF in WebView2's own viewer,
// the workbook, the document, and a page of the reply.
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
  const open = async (file) => {
    const ref = await until('a reference to ' + file, () => one(`.thread [data-file="/workspace/${file}"]`));
    ref.click();
    return until('the panel to show ' + file, () => one('.preview-name') && one('.preview-name').textContent.startsWith(file.split('/').pop()) && !one('.preview-head .spinner') && one('.preview-body'));
  };
  try {
    await until('the page', () => one('.app'));
    click(/演示|示範|demo/i);
    await until('the agent to connect', () => one('.pill.ready'));
    type('写一份季度报告');
    enter();
    await until('the turn to end', () => all('.msg.assistant .md').length > 0 && idle());

    // In the reply: math, a diagram drawn, a table of values, prices left as text.
    await until('the math', () => one('.msg.assistant .katex'));
    const diagram = await until('the diagram', () => one('.msg.assistant .diagram.drawn svg text') || one('.msg.assistant .diagram.failed'));
    expect(!diagram.closest('.failed'), 'the diagram is drawn: ' + (one('.diagram.failed') || {}).title);
    expect(one('.msg.assistant .code.sheet tbody tr'), 'the csv block is a table');
    expect(/\$5 and \$10/.test(one('.msg.assistant').innerText), 'prices stay text');
    await report('reply: math, diagram, table');
    await shot('preview-reply');

    // The report page: its style sheet and picture load from its folder.
    one('.thread a[data-file="/workspace/output/report.html"]').click();
    const frame = await until('the page frame', () => one('.preview-frame'));
    expect(frame.getAttribute('sandbox') === 'allow-scripts', 'the page is sandboxed');
    await sleep(1500);
    await report('page: ' + frame.src.replace(/\/[^/]{20,}\/preview\/[^/]+\//, '/<token>/preview/<id>/'));
    await shot('preview-page');

    // The PDF, in WebView2's own viewer.
    await open('output/brief.pdf');
    expect(one('.preview-frame') && !one('.preview-frame').hasAttribute('sandbox'), 'the PDF frame has no sandbox');
    await sleep(2000);
    await shot('preview-pdf');

    // The workbook, read in Go.
    await open('output/sales.xlsx');
    const cells = await until('the sheet', () => all('.preview-table tbody td').map((td) => td.textContent).join(','));
    expect(cells.includes('42') && cells.includes('Q4'), 'the sheet has its cells: ' + cells);
    await report('sheet: ' + cells);
    await shot('preview-sheet');

    // The document, through mammoth.
    await open('output/memo.docx');
    await until('the document', () => one('.preview-doc.docx h1'));
    await report('document: ' + one('.preview-doc.docx').innerText.replace(/\n+/g, ' / '));
    await shot('preview-docx');

    // Markdown with math, and a diagram file.
    await open('output/summary.md');
    await until('the markdown', () => one('.preview-doc .katex'));
    await open('output/flow.mmd');
    await until('the diagram file', () => one('.preview-diagram svg text'));
    await report('markdown and diagram files');

    // The csv the agent writes anew is shown anew, without a click.
    await open('output/sales.csv');
    await until('the new version of the csv', () => all('.preview-table tbody tr').length === 5, 30000);
    await report('csv shown anew: 5 rows');

    // A page of the reply.
    one('.thread [data-preview="html"]').click();
    await until('the reply page', () => one('.preview-frame') && /page\.html$/.test(one('.preview-frame').src));
    await sleep(1500);
    await shot('preview-block');

    one('[data-action="panel-close"]').click();
    await until('the panel to close', () => !one('.side-panel'), 5000);
    await report('closed');
    await window.go.desktop.Smoke.Report('DONE');
  } catch (e) {
    await report('FAILED ' + (e && e.message ? e.message : e));
    await shot('failed');
    await window.go.desktop.Smoke.Report('DONE');
  }
})();
