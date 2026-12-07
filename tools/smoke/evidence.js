// The Test evidence example app in the built app: run with -Script evidence.js -Pick <an empty folder>.
// Signs in to the demo's stand-in Portal, opens Test evidence from the Apps view (the allow
// dialog first, which names the phone and the model), and checks that the frame loads with no
// policy violation. Then it keeps the app open for a few minutes, taking a picture every half
// minute, for a person (or computer use) to try the app inside its frame: the frame is apart
// from Spark's page, so this script cannot click in it.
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

    nav('apps');
    const card = await until('Test evidence', () => one('.card[data-panel="app:app-4"]'));
    await report('card: ' + card.innerText.replace(/\s+/g, ' ').trim().slice(0, 300));
    card.querySelector('[data-action="app-open"]').click();
    await until('the allow dialog', () => one('[data-action="app-allow"]'));
    const asks = one('.modal').innerText.replace(/\s+/g, ' ').trim();
    await report('allow dialog: ' + asks.slice(0, 600));
    await shot('e1-allow');
    one('[data-action="app-allow"]').click();
    const frame = await until('the app frame', () => one('iframe.app-frame'));
    await sleep(4000);
    await report('frame: src = ' + frame.src + ' | sandbox = ' + frame.getAttribute('sandbox') + ' | policy violations: ' + (violations.join(' ; ') || 'none'));
    expect(violations.length === 0, 'Spark\'s page let the frame load');
    // The app compresses recordings with WebCodecs; this WebView2 is the frame's engine too.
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
    expect(codecs.some((c) => /^(avc1|vp09|av01)[^=]*=true$/.test(c)), 'a video encoder the app can use');
    await shot('e2-open');
    for (let i = 1; i <= 16; i++) {
      await sleep(30000);
      await shot('e3-try-' + String(i).padStart(2, '0'));
    }
    await report('policy violations at the end: ' + (violations.join(' ; ') || 'none'));
    await report('PASSED');
  } catch (e) {
    await report('FAILED ' + (e && e.stack ? e.stack : e));
  }
  await sleep(1500);
  await report('DONE');
})();
