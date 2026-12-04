(async () => {
  const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
  while (!(window.go && window.go.main && window.go.main.Smoke)) await sleep(100);
  const report = (line) => window.go.main.Smoke.Report(String(line));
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
  const type = (text) => {
    const el = one('.composer textarea');
    Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value').set.call(el, text);
    el.dispatchEvent(new Event('input', { bubbles: true }));
  };
  const enter = () => one('.composer textarea').dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true }));
  const idle = () => !one('.send.stop') && !one('.working');
  try {
    await until('the page', () => one('.app'));
    await report('bound methods: ' + Object.keys(window.go.main.App).length);
    await report('first screen: ' + one('.main').innerText.slice(0, 80).replace(/\n/g, ' / '));
    await shot('1-first-run');

    click(/演示|demo/i);
    await until('the demo agent', () => all('.agent-name').some((e) => e.textContent === 'demo-project'));
    await until('the agent to connect', () => one('.pill.ready'));
    await report('agent pill: ' + one('.pill').innerText.replace(/\n/g, ' '));
    await until('the model menu', () => !one('.model-btn').disabled);
    await report('model button: ' + one('.model-btn').innerText.trim());
    await shot('2-connected');

    type('这个项目是做什么的？');
    enter();
    await until('the reply text', () => all('.msg.assistant .md').length > 0);
    await report('streaming: stop button shown = ' + !!one('.send.stop'));
    await until('the turn to end', idle);
    const reply = one('.msg.assistant').innerText;
    await report('reply has heading/code/list: ' + [/我做了什么/.test(reply), /func Health/.test(reply), /模拟错误/.test(reply)].join(' '));
    await report('tools: ' + all('.tool-name').map((e) => e.textContent).join(','));
    await until('the title', () => one('.session.open') && !/新对话|New chat/.test(one('.session.open').innerText));
    await report('session title: ' + one('.session.open').innerText.trim());
    await shot('3-reply');

    type('please commit and push');
    enter();
    await until('the permission card', () => one('.permission'));
    await report('permission asks for: ' + one('.permission-detail').innerText);
    await shot('4-permission');
    click(/允许这一次|Allow once/);
    await until('the push turn to end', () => idle() && !one('.permission'));
    await report('after allow: ' + /Pushed the current branch/.test(all('.msg.assistant').pop().innerText));

    type('/');
    await until('the skill menu', () => all('.slash-item').length > 0);
    await report('skills: ' + all('.slash-name').map((e) => e.textContent).join(' '));
    type('/summarize-ticket DEMO-128');
    enter();
    await until('the skill turn to start', () => one('.send.stop'));
    await until('the skill turn to end', idle);
    await report('skill reply: ' + /summarize-ticket/.test(all('.msg.assistant').pop().innerText));

    type('write a long answer');
    enter();
    await until('the answer to start', () => all('.msg.assistant').length >= 4 && one('.send.stop'));
    await sleep(600);
    one('.send.stop').click();
    await until('the stopped turn to end', idle);
    await report('stopped marker: ' + !!one('.stopped'));

    const env = await window.go.main.App.Environment();
    await report('environment: demo=' + env.settings.demo + ' lor=' + env.lorVersion + ' root ok=' + /demo.workspace/.test(env.workspaceRoot));
    const mcp = await window.go.main.App.McpStatus('demo-project');
    await report('mcp: ' + mcp.map((m) => m.name + '=' + m.status).join(' '));
    await report('messages on screen: ' + all('.msg').length);
    await shot('5-final');
    await report('DONE');
  } catch (e) {
    await report('FAILED ' + (e && e.message ? e.message : e));
    await shot('failed');
    await report('DONE');
  }
})();
