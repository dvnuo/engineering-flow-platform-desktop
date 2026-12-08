// The three test evidence example apps in the built app: run with -Script evidence.js -Pick <an empty folder>.
// Signs in to the demo's stand-in Portal and opens Phone screenshots, Stitch and compress and Upload
// evidence from the Apps view in turn: the allow dialog first (which names what each asks for), then
// a check that the frame loads with no policy violation, and for Stitch and compress that this
// WebView2 has a video encoder. Then it opens Phone screenshots again and keeps it open for a few
// minutes, taking a picture every half minute, for a person (or computer use) to try the apps inside
// their frames: a frame is apart from Spark's page, so this script cannot click in it.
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
    throw new Error('timed out waiting for ' + what + ' | page: ' + document.body.innerText.slice(0, 600).replace(/\n/g, ' / '));
  };
  const shot = async (name) => { await report('SHOT ' + name); await sleep(4500); };
  const one = (sel) => document.querySelector(sel);
  const all = (sel) => [...document.querySelectorAll(sel)];
  const click = (pattern) => { const b = all('button').find((b) => pattern.test(b.textContent) && !b.disabled); if (!b) throw new Error('no button ' + pattern); b.click(); };
  const nav = (id) => one('.rail [data-nav="' + id + '"]').click();
  const expect = (ok, what) => { if (!ok) throw new Error('not as expected: ' + what); };
  const violations = [];
  document.addEventListener('securitypolicyviolation', (e) => violations.push(e.violatedDirective + ' ' + e.blockedURI));

  // open opens an app from the Apps view, allowing it when Spark asks.
  const open = async (id, name, shotName) => {
    if (one('[data-action="app-close"]')) {
      one('[data-action="app-close"]').click();
      await until('the app to close', () => !one('iframe.app-frame'));
    }
    nav('apps');
    const card = await until(name, () => one('.card[data-panel="app:' + id + '"]'));
    await report(name + ' card: ' + card.innerText.replace(/\s+/g, ' ').trim().slice(0, 300));
    card.querySelector('[data-action="app-open"]').click();
    await until(name + ' to open or ask', () => one('[data-action="app-allow"]') || one('iframe.app-frame'));
    if (one('[data-action="app-allow"]')) {
      await report(name + ' allow dialog: ' + one('.modal').innerText.replace(/\s+/g, ' ').trim().slice(0, 600));
      if (shotName) await shot(shotName + '-allow');
      one('[data-action="app-allow"]').click();
    }
    const frame = await until(name + ' frame', () => one('iframe.app-frame'));
    await sleep(4000);
    await report(name + ' frame: src = ' + frame.src + ' | sandbox = ' + frame.getAttribute('sandbox') + ' | policy violations: ' + (violations.join(' ; ') || 'none'));
    expect(violations.length === 0, 'Spark\'s page let the ' + name + ' frame load');
    if (shotName) await shot(shotName + '-open');
    return frame;
  };

  try {
    await until('the page', () => one('.app'));
    click(/演示|示範|demo/i);
    await until('the agent to connect', () => one('.pill.ready'));

    nav('connectors');
    await until('the connectors', () => one('[data-connector="portal"]'));
    one('[data-connector="portal"]').click();
    await until('the Portal panel', () => one('[data-action="portal-sign-in"]'));
    one('[data-action="portal-sign-in"]').click();
    await until('the sign-in', () => one('[data-action="portal-sign-out"]'));

    await open('app-4', 'Phone screenshots', 'e1-phone');
    await open('app-5', 'Stitch and compress', 'e2-stitch');
    // Stitch and compress compresses recordings with WebCodecs; this WebView2 is the frame's engine too.
    const codecs = [];
    for (const [kind, codec] of [['video', 'avc1.640028'], ['video', 'hvc1.1.6.L120.B0'], ['video', 'vp09.00.40.08'], ['video', 'av01.0.08M.08'], ['audio', 'mp4a.40.2'], ['audio', 'opus']]) {
      let ok = false;
      try {
        ok = kind === 'video'
          ? (await VideoEncoder.isConfigSupported({ codec, width: 1080, height: 1920, bitrate: 4000000, framerate: 30 })).supported
          : (await AudioEncoder.isConfigSupported({ codec, sampleRate: 48000, numberOfChannels: 2, bitrate: 128000 })).supported;
      } catch (e) { ok = 'error ' + e.message; }
      codecs.push(codec + '=' + ok);
    }
    await report('WebCodecs encoders: ' + codecs.join(' '));
    expect(codecs.some((c) => /^(avc1|vp09|av01)[^=]*=true$/.test(c)), 'a video encoder Stitch and compress can use');
    await open('app-6', 'Upload evidence', 'e3-upload');

    // Back to the first, already allowed, for a person to try the three in turn.
    await open('app-4', 'Phone screenshots', '');
    await shot('e4-try-00');
    for (let i = 1; i <= 12; i++) { // run.ps1 gives a script ten minutes
      await sleep(30000);
      await shot('e4-try-' + String(i).padStart(2, '0'));
    }
    await report('policy violations at the end: ' + (violations.join(' ; ') || 'none'));
    await report('PASSED');
  } catch (e) {
    await report('FAILED ' + (e && e.stack ? e.stack : e));
  }
  await sleep(1500);
  await report('DONE');
})();
