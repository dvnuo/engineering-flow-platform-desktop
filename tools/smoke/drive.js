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

    click(/演示|示範|demo/i);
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
    await until('the title', () => one('.session.open') && !/新对话|新對話|New chat/.test(one('.session.open').innerText));
    await report('session title: ' + one('.session.open').innerText.trim());
    await shot('3-reply');

    type('please commit and push');
    enter();
    await until('the permission card', () => one('.permission'));
    await report('permission asks for: ' + one('.permission-detail').innerText);
    await shot('4-permission');
    click(/允许这一次|允許這一次|Allow once/);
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

    // The window has no title bar of its own: the page's buttons drive it.
    const buttons = all('.window-controls button');
    await report('window buttons: ' + buttons.length + ', top row is the handle: '
      + (getComputedStyle(one('.topbar')).getPropertyValue('--wails-draggable').trim() === 'drag'));
    buttons[1].click();
    await until('the window to maximise', () => window.outerWidth >= screen.availWidth - 20, 8000);
    await report('maximised: ' + (await window.runtime.WindowIsMaximised()));
    await shot('6-maximised');
    one('.window-controls button:nth-child(2)').click();
    await until('the window to come back', () => window.outerWidth < screen.availWidth - 20, 8000);
    await report('restored: ' + !(await window.runtime.WindowIsMaximised()));

    // Traditional Chinese, chosen in Settings; the demo answers in it too.
    click(/设置|設定|Settings/);
    const language = await until('the settings dialog', () => one('.modal select'));
    Object.getOwnPropertyDescriptor(HTMLSelectElement.prototype, 'value').set.call(language, 'zh-Hant-HK');
    language.dispatchEvent(new Event('change', { bubbles: true }));
    click(/保存|儲存|Save/);
    await until('the Traditional interface', () => document.documentElement.lang === 'zh-Hant-HK' && !one('.modal'));
    await report('traditional: ' + one('.side-new').innerText.trim() + ' / ' + one('.side-foot').innerText.replace(/\n/g, ' '));
    click(/新對話/);
    await until('the home screen', () => one('.home h1'));
    await report('greeting: ' + one('.home h1').innerText);
    type('看看這個項目是做甚麼的');
    enter();
    await until('the Traditional reply', () => all('.msg.assistant .md').length > 0 && idle());
    await report('reply in Traditional: ' + /我做了甚麼/.test(one('.msg.assistant').innerText));
    await shot('7-traditional');
    await report('DONE');
  } catch (e) {
    await report('FAILED ' + (e && e.message ? e.message : e));
    await shot('failed');
    await report('DONE');
  }
})();
