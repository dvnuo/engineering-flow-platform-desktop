// Profiles, windows of their own and saved sign-ins, in the built app: run with
// -Script browser-profiles.js. Serves a page that keeps an "account" in its
// own storage, opens it in the shared profile and in a named one (made by
// open --profile), acts on a tab not in use with --tab, puts both tabs in
// windows of their own side by side and back, then saves a sign-in in
// Connectors -> This computer -> Browser and has the assistant sign in with it,
// allowed once in the panel; the page sends its form with GET, so the
// password is in its address, which the assistant reads as dots. The WINDOWS
// line pictures the windows of their own too.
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
  const windows = async (name) => { await report('WINDOWS ' + name); await sleep(5000); };
  const one = (sel) => document.querySelector(sel);
  const all = (sel) => [...document.querySelectorAll(sel)];
  const click = (pattern) => { const b = all('button').find((b) => pattern.test(b.textContent) && !b.disabled); if (!b) throw new Error('no button ' + pattern); b.click(); };
  const expect = (ok, what) => { if (!ok) throw new Error('not as expected: ' + what); };
  // Types into a field React keeps, as the member does.
  const fill = (sel, text) => {
    const el = one(sel);
    if (!el) throw new Error('no field ' + sel);
    const proto = el instanceof HTMLTextAreaElement ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype;
    Object.getOwnPropertyDescriptor(proto, 'value').set.call(el, text);
    el.dispatchEvent(new Event('input', { bubbles: true }));
  };
  const page = `<!doctype html>
<html><head><meta charset="utf-8"><title>Smoke console</title>
<style>body{font:15px system-ui;margin:24px;background:#f4f7fb}form{display:grid;gap:10px;max-width:420px}#who{font-size:22px}</style>
</head><body>
<h1>Smoke console</h1>
<p id="who"></p>
<form action="/sent" method="get">
  <label>Email <input name="body" autocomplete="username"></label>
  <label>Password <input type="password" name="pw"></label>
  <button>Sign in</button>
</form>
<script>
const q = new URLSearchParams(location.search);
if (q.get('set')) localStorage.setItem('who', q.get('set'));
const who = localStorage.getItem('who') || 'none';
document.getElementById('who').textContent = 'account: ' + who;
document.title = 'Console ' + who;
</script>
</body></html>`;
  let workspace = '';
  const efp = async (...args) => {
    const out = await smoke.EfpBrowser(workspace, args);
    await report('efp browser ' + args.join(' ') + ' -> ' + out.replace(/\r?\n/g, ' | ').slice(0, 900));
    return out;
  };
  try {
    await until('the page', () => one('.app'));
    click(/演示|示範|demo/i);
    await until('the agent to connect', () => one('.pill.ready'));
    const list = await window.go.desktop.App.ListAgents();
    const agent = list.agents.find((a) => a.state === 'ready') || list.agents[0];
    workspace = agent.workspace;
    await report('assistant: ' + agent.name + ' at ' + agent.workspace);
    const url = await smoke.ServePage(page);
    await report('page at ' + url);

    // The shared profile keeps one account; a profile of its own, another.
    const shared = await efp('open', url + '?set=dev-account');
    expect(/^exit 0/.test(shared) && /Console dev-account/.test(shared), 'the shared profile has the dev account');
    await until('the Browser tab', () => one('.browser .browser-slot'));
    const prod = await efp('open', '--profile', 'AWS prod', url);
    expect(/^exit 0/.test(prod) && /Made the profile "AWS prod"/.test(prod) && /Console none/.test(prod), 'a new profile keeps nothing of the shared one');
    await efp('open', url + '?set=prod-account');
    await until('the tab strip with the profile', () => all('.browser-tab').length === 2 && one('.browser-tab.on .profile-dot'));
    await sleep(1200);
    await shot('p1-two-profiles');
    const profiles = await efp('profiles');
    expect(/AWS prod/.test(profiles) && /shared/i.test(profiles), 'efp browser profiles lists both');
    const tabs = await efp('tabs');
    expect(/\[2\][^|]*profile "AWS prod"/.test(tabs), 'efp browser tabs shows the profile');

    // --tab: read and reload a tab not in use; the one in use stays.
    const first = await efp('page', '--tab', '1');
    expect(/account: dev-account/.test(first), 'tab [1] still has the dev account');
    const both = await efp('reload', '--tab', '1,2');
    expect(/^exit 0/.test(both) && /Tab \[1\]/.test(both) && /Tab \[2\]/.test(both), 'both tabs reloaded');
    const pictured = await efp('shot', '--tab', '1');
    expect(/^exit 0/.test(pictured) && /\.png/.test(pictured), 'a picture of the tab not in use');
    const where = await efp('where');
    expect(/tab \[2\]/.test(where) && /AWS prod/.test(where), 'tab [2] is still the one in use');

    // Windows of their own, side by side, for the member's screens.
    const popped = await efp('window', '1,2', '--tile');
    expect(/^exit 0/.test(popped) && /side by side/.test(popped), 'both tabs went into windows of their own');
    await until('the popped note', () => one('[data-note=popped]'));
    await sleep(1500);
    await windows('p2-panel-and-windows');
    const read = await efp('page', '--tab', '1');
    expect(/account: dev-account/.test(read), 'a page in its window still reads');
    const back = await efp('window', '--back');
    expect(/^exit 0/.test(back) && /back in the panel/.test(back), 'window --back docked them');
    await until('the page back in the panel', () => !one('[data-note=popped]'));

    // The member saves a sign-in on this computer: Connectors -> Browser.
    one('[data-nav=connectors]').click();
    await until('the browser connector', () => one(`[data-connector="local:browser"]`));
    one(`[data-connector="local:browser"]`).click();
    await until('the browser page', () => one('[data-panel="local:browser"]') && one('[data-profile="AWS prod"]'));
    one('[data-action=login-add]').click();
    await until('the sign-in form', () => one('[data-form=login]'));
    fill('[data-field=login-name]', 'Smoke console');
    fill('[data-field=login-sites]', '127.0.0.1');
    fill('[data-field=login-user]', 'me@example.com');
    fill('[data-field=login-password]', 'not-a-real-password');
    await sleep(300);
    await shot('p4-sign-in-form');
    one('[data-action=login-save]').click();
    await until('the saved sign-in', () => one('[data-login="Smoke console"]'));
    await sleep(800);
    await shot('p5-connector-page');
    const logins = await efp('logins');
    expect(/Smoke console/.test(logins) && !/not-a-real-password/.test(logins), 'efp browser logins lists it, without the password');

    // The assistant signs in with it; the member allows it once in the panel.
    one('[data-nav=agents]').click();
    await until('the conversation with its Browser tab', () => one('.browser .browser-slot'));
    await efp('tab', '1');
    await efp('open', url);
    const signing = efp('signin');
    await until('the sign-in question', () => one('[data-note=ask-signin]'));
    await sleep(600);
    await shot('p6-signin-ask');
    one('[data-action=browser-signin-once]').click();
    const signed = await signing;
    expect(/^exit 0/.test(signed) && /Filled in the user name and the password of the saved sign-in "Smoke console"/.test(signed), 'the sign-in was filled in');
    expect(!/not-a-real-password/.test(signed), 'the assistant is never told the password');
    expect(/"Sent"/.test(signed) && /pw=••••••/.test(signed), 'the form was sent; its address shows dots for the password');
    await until('the toast', () => all('.toast').some((el) => /Smoke console/.test(el.textContent)));
    const sent = await efp('page');
    expect(/me@example\.com/.test(sent) && !/not-a-real-password/.test(sent), 'the page got the user name; the password stays dots');
    expect(one('.browser-address').value.includes('not-a-real-password'), 'the member\'s own address bar shows the address as it is');
    await sleep(600);
    await shot('p7-signed-in');

    await efp('close', '--all');
    await report('PASSED');
  } catch (e) {
    await report('FAILED ' + (e && e.stack ? e.stack : e));
  }
  await report('DONE');
})();
