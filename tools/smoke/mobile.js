// The Mobile tab and the phones of this computer, in the built app: run with
// -Script mobile.js. Signs in to the stand-in Portal, switches BrowserStack on
// (its settings switch the phones of this computer on), checks this computer
// in the connector's card, starts and stops the demo's stand-in Appium and runs
// its check of a driver; then opens the Mobile tab, starts a recording on the
// stand-in emulator with an app already installed, and waits for the bundled
// Appium Inspector to attach to it. What the member does in the Inspector is
// an action of the recording: the script sends a tap to the address the
// Inspector was given (Spark's loopback server, which passes it on to the
// recording core), then saves the recording, compiles it, replays the script,
// finishes, and lists what the assistant's project holds under mobile/.
(async () => {
  const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
  while (!(window.go && window.go.desktop && window.go.desktop.Smoke)) await sleep(100);
  const smoke = window.go.desktop.Smoke;
  const app = window.go.desktop.App;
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
  const click = (pattern, root = document) => { const b = [...root.querySelectorAll('button')].find((b) => pattern.test(b.textContent) && !b.disabled); if (!b) throw new Error('no button ' + pattern); b.click(); };
  const expect = (ok, what) => { if (!ok) throw new Error('not as expected: ' + what); };
  const type = (el, text) => {
    const set = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set;
    set.call(el, text);
    el.dispatchEvent(new Event('input', { bubbles: true }));
  };
  const note = () => (one('.mobile-note') ? one('.mobile-note').innerText.trim() : '');
  try {
    await until('the page', () => one('.app'));
    click(/演示|示範|demo/i);
    await until('the demo agent', () => all('.agent-name').some((e) => e.textContent === 'demo-project'));
    const list = await app.ListAgents();
    const agent = list.agents.find((a) => a.name === 'demo-project') || list.agents[0];
    await report('assistant: ' + agent.name + ' at ' + agent.workspace);

    // Sign in, switch BrowserStack on.
    one('.rail [data-nav="connectors"]').click();
    await until('the connectors', () => one('[data-connector="portal"]'));
    one('[data-connector="portal"]').click();
    await until('the Portal panel', () => one('[data-action="portal-sign-in"]'));
    one('[data-action="portal-sign-in"]').click();
    await until('the sign-in', () => one('[data-action="portal-sign-out"]'));
    await until('the BrowserStack row', () => one('[data-connector="tool:browserstack"]'));
    one('[data-connector="tool:browserstack"]').click();
    await until('its panel', () => one('[data-panel="tool:browserstack"]'));
    if (one('.panel .toggle').getAttribute('aria-checked') !== 'true') one('.panel .toggle').click();
    await until('BrowserStack to be ready', () => one('[data-panel="tool:browserstack"]').dataset.state === 'ready', 180000);
    const status = await app.MobileStatus();
    await report('mobile status: ' + JSON.stringify(status));
    expect(status.connector === 'ready' && status.localDevices, 'the connector is ready with the phones of this computer');
    expect(status.inspector, 'this build holds the Inspector');

    // The check of this computer, in the card.
    await until('the local devices section', () => one('.ld'));
    click(/Check this computer/, one('.ld'));
    await until('the rows', () => all('.ld-row').length > 0, 60000);
    await report('check: ' + all('.ld-row').map((r) => r.querySelector('.ld-icon').className.replace('ld-icon', '').trim() + ' ' + r.querySelector('.ld-name').innerText.replace(/\n/g, ' ')).join(' | '));
    const enabled = (sel) => { const b = one(sel); return b && !b.disabled ? b : null; };
    const server = () => (one('.ld-server') ? one('.ld-server').innerText.replace(/\n/g, ' ') : '');
    (await until('the Start button', () => enabled('[data-action="appium-start"]'))).click();
    await until('Appium to run', () => /: running/.test(server()) && enabled('[data-action="appium-stop"]'), 60000);
    await report('appium: ' + server());
    (await until('the doctor button', () => enabled('[data-action="doctor-uiautomator2"]'))).click();
    await until('the doctor', () => one('.ld-doctor pre') && enabled('[data-action="doctor-uiautomator2"]'), 60000);
    await report('doctor: ' + one('.ld-doctor pre').innerText.split('\n')[0]);
    await shot('mobile-connector');
    (await until('the Stop button', () => enabled('[data-action="appium-stop"]'))).click();
    await until('Appium to stop', () => /: not running/.test(server()) && enabled('[data-action="appium-start"]'), 60000);
    await report('appium stopped');

    // The Mobile tab.
    one('.rail [data-nav="agents"]').click();
    await until('the conversation', () => one('[data-action="mobile"]'));
    one('[data-action="mobile"]').click();
    await until('the start form', () => one('.mobile-tab[data-mobile="start"] [data-action="mobile-start"]'));
    await until('the devices', () => one('[data-field="device"]') && one('[data-field="device"]').options.length > 0 && !one('[data-field="device"]').disabled, 60000);
    await report('devices: ' + [...one('[data-field="device"]').options].map((o) => o.text).join(' | '));
    click(/Already installed/, one('.mobile-tab'));
    await until('the app id field', () => one('[data-field="app-id"]'));
    type(one('[data-field="app-id"]'), 'com.example.demo');
    type(one('[data-field="segment"]'), 'smoke-login');
    await sleep(300);
    await shot('mobile-start');
    one('[data-action="mobile-start"]').click();
    await until('the recording to start', () => one('.mobile-run'));
    await until('the device to be ready', () => one('.mobile-tab[data-mobile="active"]'), 120000);
    await until('the Inspector', () => one('iframe.mobile-inspector'), 30000);
    await report('inspector: ' + one('iframe.mobile-inspector').src.replace(/\?.*/, '') + ' | note: ' + note());
    await sleep(8000);
    await shot('mobile-inspector');
    // The window is resized from its edges by this page: the Inspector's frame,
    // of another page, must not take the pointer there.
    const at = (x, y) => { const e = document.elementFromPoint(x, y); return e ? (e.getAttribute('class') || e.tagName) : 'none'; };
    const frame = one('iframe.mobile-inspector').getBoundingClientRect();
    const midY = frame.top + frame.height / 2;
    const midX = frame.left + frame.width / 2;
    const edges = { right: at(window.innerWidth - 2, midY), bottom: at(midX, window.innerHeight - 2), inside: at(midX, midY) };
    await report('edges beside the Inspector: ' + JSON.stringify(edges) + ' | frame ' + [frame.left, frame.top, frame.right, frame.bottom].map(Math.round).join(',') + ' in ' + window.innerWidth + 'x' + window.innerHeight);
    expect(edges.inside === 'mobile-inspector', 'the frame is under the pointer inside it');
    expect(/resize-edge right/.test(edges.right) && /resize-edge bottom/.test(edges.bottom), 'the edges stay this page\'s');

    // Nothing done yet: saving says so.
    one('[data-action="mobile-save"]').click();
    await until('the save form', () => one('[data-sheet="save"]'));
    one('[data-action="mobile-save-go"]').click();
    await until('an answer', () => note() && !/^Saved/.test(note()) && one('.mobile-note').dataset.note === 'bad', 30000).catch(() => null);
    await report('save with nothing done: ' + note());

    // A tap on the device, sent to the address the Inspector was given, as the
    // Inspector sends one (its frame is of another origin: the script cannot
    // click into it).
    const state = JSON.parse(new URL(one('iframe.mobile-inspector').src).searchParams.get('state'));
    const remote = state.server.remote;
    const tap = 'http://127.0.0.1:' + remote.port + remote.path + '/session/' + state.attachSessId + '/actions';
    const sent = await smoke.WebDriverPost(tap, JSON.stringify({ actions: [{ type: 'pointer', id: 'finger1', parameters: { pointerType: 'touch' }, actions: [
      { type: 'pointerMove', duration: 0, x: 180, y: 450 }, { type: 'pointerDown', button: 0 }, { type: 'pause', duration: 100 }, { type: 'pointerUp', button: 0 }] }] }));
    await report('tap through the address the Inspector was given: ' + sent.slice(0, 120));
    expect(/^200 /.test(sent), 'the tap was taken');
    await until('the action to show', () => /Actions: [1-9]/.test(one('.mobile-bar') ? one('.mobile-bar').innerText : ''), 60000);
    await report('recorded: ' + one('.mobile-bar').innerText.replace(/\n/g, ' '));
    if (!one('[data-sheet="save"]')) one('[data-action="mobile-save"]').click();
    await until('the save form', () => one('[data-sheet="save"]'));
    one('[data-action="mobile-save-go"]').click();
    await until('the save', () => one('[data-saved="smoke-login"]'), 60000);
    await report('saved: ' + note());
    one('[data-saved="smoke-login"] [data-action="mobile-compile"]').click();
    await until('the script', () => /grade/.test(one('[data-saved="smoke-login"]').innerText), 60000);
    await report('compiled: ' + one('[data-saved="smoke-login"]').innerText.replace(/\n/g, ' '));
    await shot('mobile-saved');
    one('[data-action="mobile-replay"]').click();
    await until('the replay form', () => one('[data-sheet="replay"] [data-action="mobile-replay-go"]'));
    await report('replay choices: ' + [...one('[data-field="replay-item"]').options].map((o) => o.text).join(' | '));
    one('[data-action="mobile-replay-go"]').click();
    await until('the replay to end', () => one('[data-replay]'), 120000);
    await report('replay: ' + one('[data-replay]').dataset.replay + ' | ' + one('[data-replay]').innerText.replace(/\n/g, ' ') + ' | note: ' + note());
    await shot('mobile-replayed');
    one('[data-action="mobile-finish"]').click();
    await until('the start form again', () => one('.mobile-tab[data-mobile="start"]'), 60000);
    const items = await app.MobileLibrary(agent.name);
    await report('library: ' + items.map((i) => i.kind + ' ' + i.path).join(' | '));
    expect(items.some((i) => i.kind === 'recording') && items.some((i) => i.kind === 'script') && items.some((i) => i.kind === 'replay'), 'a recording, a script and a replay in the project');
    await shot('mobile-library');
    await report('PASSED');
  } catch (e) {
    await report('FAILED ' + (e && e.message ? e.message : e));
  }
  await report('DONE');
})();
