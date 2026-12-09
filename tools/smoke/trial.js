// Trying an app being made, in the built app: run with -Script trial.js.
// Makes a new app in the demo assistant's project, writes a page for it as the
// assistant would, and drives it with `efp app` through the assistant's
// request folder: open, check, page, type, click, wait, logs, shot. The page is
// first written out of line (a row of controls of two heights under headings
// set by widths in pixels): `efp app check` must say so, and find nothing once
// the page is laid out with the kit's parts. Then changes the page on disk and
// checks that the next command sees the change. The picture
// `efp app shot` saves is reported by its path on this computer; compare it
// with the window's picture (t2-tried) to check the crop.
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
  const page = (title) => `<!DOCTYPE html>
<html>
<head>
  <meta charset="utf-8">
  <title>${title}</title>
  <link rel="stylesheet" href="./_spark/spark-app.css">
</head>
<body>
  <main class="page stack">
    <h1>${title}</h1>
    <section class="card stack">
      <div class="form">
        <label class="field">Version <input id="version" placeholder="2.4.0"> <small>The fix version of the issues.</small></label>
        <label class="field">Since <input id="since" type="date"></label>
        <label class="check"><input id="internal" type="checkbox"> Leave out internal issues</label>
      </div>
      <div class="row"><button id="go" class="primary">Make the notes</button> <span id="out" class="muted"></span></div>
    </section>
  </main>
  <script src="./_spark/spark-app.js"></script>
  <script>
    console.log('the page started');
    document.getElementById('go').addEventListener('click', function () {
      var v = document.getElementById('version').value;
      document.getElementById('out').textContent = 'Notes for ' + v + ' are ready';
      console.error('a made-up error after the click');
    });
  </script>
</body>
</html>
`;
  // The same page as an assistant without the kit's parts writes it: headings
  // over the controls by widths in pixels, a padding of its own on the fields.
  const crooked = `<!DOCTYPE html>
<html>
<head>
  <meta charset="utf-8">
  <title>Release notes</title>
  <link rel="stylesheet" href="./_spark/spark-app.css">
  <style>
    .heads span { display: inline-block; width: 110px; font-size: 12px; }
    #version, #since { height: auto; padding: 6px 10px; width: 120px; }
  </style>
</head>
<body>
  <main class="page stack">
    <h1>Release notes</h1>
    <section class="card stack">
      <div class="heads"><span>Version</span><span>Since</span></div>
      <div class="row"><input id="version" placeholder="2.4.0"><input id="since" placeholder="2026-12-01"><button id="go" class="primary">Make the notes</button></div>
    </section>
  </main>
  <script src="./_spark/spark-app.js"></script>
</body>
</html>
`;
  const efp = async (...args) => {
    const out = await smoke.EfpApp(workspace, args);
    await report('efp app ' + args.join(' ') + ' -> ' + out.replace(/\r?\n/g, ' | ').slice(0, 900));
    return out;
  };
  let workspace = '';
  try {
    await until('the page', () => one('.app'));
    click(/演示|示範|demo/i);
    await until('the agent to connect', () => one('.pill.ready'));
    const list = await window.go.desktop.App.ListAgents();
    const agent = list.agents.find((a) => a.state === 'ready') || list.agents[0];
    await report('assistant: ' + agent.name + ' at ' + agent.workspace);
    workspace = agent.workspace;

    const made = await window.go.desktop.App.AppNew(agent.name, 'Smoke Notes', 'Release notes, tried by the smoke run');
    await report('made: ' + made.folder + ' (' + made.path + ')');
    // Out of line first: opening it says so, the check says what and by how much.
    expect((await smoke.Write(made.folder + '\\index.html', crooked)) === '', 'the crooked page was written');
    const crookedOpen = await efp('open', made.path);
    expect(/^exit 0/.test(crookedOpen) && /of its layout (is|are) out of line: efp app check says which/.test(crookedOpen), 'efp app open counts what is out of line');
    await until('the App tab', () => one('.trial .trial-slot'));
    const found = await efp('check');
    expect(/^exit 0/.test(found) && /Controls of one row differ in height/.test(found) && /textbox "2\.4\.0" 35px/.test(found) && /button "Make the notes" 32px/.test(found),
      'the check measures the heights of the row');
    expect(/The words above a control do not start where it does/.test(found) && /"Since" starts \d+(\.\d+)?px to the left of/.test(found), 'the check measures the heading that is off its control');
    await sleep(1200);
    await shot('t0-out-of-line');

    const wrote = await smoke.Write(made.folder + '\\index.html', page('Release notes'));
    expect(wrote === '', 'the page was written: ' + wrote);
    await sleep(2500);
    const clean = await efp('check');
    expect(/^exit 0/.test(clean) && /nothing is out of line \(\d+ controls/.test(clean), 'the page laid out with the kit has nothing out of line');

    const opened = await efp('open', made.path);
    expect(/^exit 0/.test(opened) && /Loaded/.test(opened) && !/out of line/.test(opened), 'efp app open loaded the app, with nothing out of line');
    await until('the App tab', () => one('.trial .trial-slot'));
    await sleep(1500);
    await shot('t1-opened');

    const text = await efp('page');
    expect(/button "Make the notes"/.test(text), 'the page shows the button');
    const field = (text.match(/\[(\d+)\] textbox/) || [])[1];
    const button = (text.match(/\[(\d+)\] button "Make the notes"/) || [])[1];
    expect(field && button, 'the field and the button have numbers');
    await efp('type', field, '2.4.0');
    const clicked = await efp('click', button);
    expect(/a made-up error after the click/.test(clicked), 'the click shows what the page logged meanwhile');
    await efp('wait', 'Notes for 2.4.0 are ready');
    await efp('logs');
    await sleep(800);
    await shot('t2-tried');

    const pictured = await efp('shot');
    const saved = (pictured.match(/\/workspace\/(\.spark\/shots\/app-[0-9.-]+\.png)/) || [])[1];
    expect(saved, 'efp app shot saved a picture');
    await report('PICTURE ' + workspace + '\\' + saved.replace(/\//g, '\\'));
    const r = one('.trial-host iframe.app-frame').getBoundingClientRect();
    await report('window: ' + window.innerWidth + 'x' + window.innerHeight + ' at ratio ' + window.devicePixelRatio
      + ' | frame: ' + [r.left, r.top, r.width, r.height].map(Math.round).join(','));
    // The window is resized from its edges by this page: the app's frame must
    // not take the pointer there (the strips of Window.tsx lie over it).
    const at = (x, y) => { const e = document.elementFromPoint(x, y); return e ? (e.getAttribute('class') || e.tagName) : 'none'; };
    const edges = { right: at(window.innerWidth - 2, r.top + r.height / 2), bottom: at(r.left + r.width / 2, window.innerHeight - 2), inside: at(r.left + r.width / 2, r.top + r.height / 2) };
    await report('edges beside the app: ' + JSON.stringify(edges));
    expect(/app-frame/.test(edges.inside), 'the frame is under the pointer inside it');
    expect(/resize-edge right/.test(edges.right) && /resize-edge bottom/.test(edges.bottom), 'the edges stay this page\'s');
    // The marks' picture takes the same picture, into the uploads folder.
    const marks = await window.go.desktop.App.AppTrialPicture(agent.name, { x: r.left, y: r.top, width: r.width, height: r.height, scale: window.devicePixelRatio });
    await report('MARKS ' + marks.path);

    // The assistant changes the page; the next command sees the change.
    await smoke.Write(made.folder + '\\index.html', page('Release notes, second'));
    await sleep(2500);
    const again = await efp('page');
    expect(/Release notes, second/.test(again), 'the changed page was loaded again');
    await shot('t3-changed');

    // The errors bar for the member.
    await report('errors bar: ' + ((one('.trial-errors-bar') && one('.trial-errors-bar').innerText.replace(/\s+/g, ' ').trim()) || 'none'));
    await report('PASSED');
  } catch (e) {
    await report('FAILED ' + (e && e.stack ? e.stack : e));
  }
  await report('DONE');
})();
