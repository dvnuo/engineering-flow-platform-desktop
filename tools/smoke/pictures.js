// Pictures and GitHub Copilot in the built app (run.ps1 -Script pictures.js):
// Gemini on Google Vertex, the demo's default, reads a screenshot and sees
// it; switched to a GitHub Copilot model, the next message still goes, as
// Spark takes the picture out of the conversation first (the demo's Copilot
// turns down any request that holds one, as the company's does); a Copilot
// model reading a picture itself is told it cannot see it, as the server's
// configuration names the Copilot models as taking text only.
(async () => {
  const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
  while (!(window.go && window.go.desktop && window.go.desktop.Smoke)) await sleep(100);
  const app = window.go.desktop.App;
  const smoke = window.go.desktop.Smoke;
  const report = (line) => smoke.Report(String(line));
  const until = async (what, test, timeout = 90000) => {
    const start = Date.now();
    while (Date.now() - start < timeout) {
      try { const v = await test(); if (v) return v; } catch (e) {}
      await sleep(250);
    }
    throw new Error('timed out waiting for ' + what + ' | page: ' + document.body.innerText.slice(0, 600).replace(/\n/g, ' / '));
  };
  const shot = async (name) => { await report('SHOT ' + name); await sleep(4500); };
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
  const agent = 'demo-project';
  let session = '';
  const last = async () => {
    const tr = await app.GetTranscript(agent, session);
    return tr.messages[tr.messages.length - 1];
  };
  const words = (m) => m.parts.filter((p) => p.type === 'text').map((p) => p.text).join('');
  const turn = async (text, what) => {
    const before = session ? (await app.GetTranscript(agent, session)).messages.length : 0;
    type(text);
    enter();
    await until(what + ' to start', () => !idle(), 20000);
    await until(what + ' to end', idle, 60000);
    if (!session) {
      const list = (await app.ListSessions(agent)).sessions;
      session = list.find((s) => s.title.includes(text)).id;
    }
    await until(what + ' in the conversation', async () => (await app.GetTranscript(agent, session)).messages.length >= before + 2, 20000);
    const m = await last();
    await report(what + ': ' + (m.error ? 'ERROR ' + m.error : words(m).slice(0, 120)) + ' [' + m.model + ']');
    return m;
  };
  try {
    await until('the page', () => one('.app'));
    click(/演示|示範|demo/i);
    await until('the demo agent', () => all('.agent-name').some((e) => e.textContent === agent));
    await until('the agent to connect', () => one('.pill.ready'));
    await app.SetAgentModel(agent, '');

    // The default, Gemini on Google Vertex, sees the picture.
    let m = await turn('看看这张截图', 'Gemini');
    expect(!m.error && words(m).includes('登录页'), 'Gemini sees the screenshot');

    // GitHub Copilot next: the picture is taken out first, and the turn goes.
    await app.SetAgentModel(agent, 'github-copilot/gpt-5.5');
    await until('the model to show', () => all('button').some((b) => /GPT-5\.5/.test(b.textContent)), 10000);
    m = await turn('继续', 'Copilot');
    expect(!m.error && m.model === 'github-copilot/gpt-5.5', 'Copilot answers after a picture');
    const tr = await app.GetTranscript(agent, session);
    const notes = tr.messages.flatMap((x) => x.parts).filter((p) => (p.output || '').includes('Spark removed the picture'));
    await report('notes where pictures were: ' + notes.length);
    expect(notes.length === 1, 'the picture is taken out and said so');

    // Copilot reading a picture itself is told it cannot see it.
    m = await turn('再看一张截图', 'Copilot reading a picture');
    expect(!m.error && words(m).includes('看不到图片'), 'the configuration says Copilot takes text only');
    expect(!one('[data-hint="no-pictures"]'), 'no refusal to explain');
    await shot('p1-copilot');

    await app.SetAgentModel(agent, '');
    await report('PASSED');
  } catch (e) {
    await report('FAILED ' + (e && e.message ? e.message : e));
    await shot('failed');
  }
  await report('DONE');
})();
