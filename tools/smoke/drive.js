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
  const type = (text) => {
    const el = one('.composer textarea');
    Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value').set.call(el, text);
    el.dispatchEvent(new Event('input', { bubbles: true }));
  };
  const enter = () => one('.composer textarea').dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true }));
  const idle = () => !one('.send.stop') && !one('.working');
  const nav = (id) => one('.rail [data-nav="' + id + '"]').click();
  const box = () => one('.composer textarea').value;
  // What a step is there to prove: a run that shows something else has failed.
  const expect = (ok, what) => { if (!ok) throw new Error('not as expected: ' + what); };
  try {
    await until('the page', () => one('.app'));
    await report('bound methods: ' + Object.keys(window.go.desktop.App).length);
    await report('first screen: ' + one('.main').innerText.slice(0, 80).replace(/\n/g, ' / '));
    await report('columns: ' + getComputedStyle(one('.app')).gridTemplateColumns + ' | rail: ' + all('.rail-btn').map((b) => b.dataset.nav).join(','));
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
    // Steps of a turn are folded into one line once it ends.
    await report('steps: ' + all('.msg.assistant .work-title, .msg.assistant .tool-name').map((e) => e.textContent).join(','));
    // Below the box: the model, and how full the context window is after the reply.
    await until('the context gauge', () => one('.composer-foot .context-btn'));
    await report('context gauge: ' + one('.context-btn').dataset.percent + '% | ' + one('.context-btn').title + ' | + menu: ' + !!one('.composer-bar .plus-btn'));
    await until('the title', () => one('.session.open') && !/新对话|新對話|New chat/.test(one('.session.open').innerText));
    await report('session title: ' + one('.session.open').innerText.trim());
    await shot('3-reply');

    type('please commit and push');
    enter();
    await until('the permission card', () => one('.permission'));
    await report('permission asks for: ' + one('.permission-detail').innerText);
    // The question just sent is moved to the top; the card comes right after its step, with the keys.
    await sleep(1200);
    const asked = all('.msg.user').pop().getBoundingClientRect().top - one('.thread').getBoundingClientRect().top;
    await report('new question at the top: ' + Math.round(asked) + 'px | card in the thread: ' + !!one('.thread .permission')
      + ' | keys on: ' + (document.activeElement ? document.activeElement.textContent : ''));
    await shot('4-permission');
    click(/允许这一次|允許這一次|Allow once/);
    await until('the push turn to end', () => idle() && !one('.permission'));
    await report('after allow: ' + /Pushed the current branch/.test(all('.msg.assistant').pop().innerText));

    // A question from the agent, answered by a click on one of its options.
    type('开始之前先问我');
    enter();
    await until('the question card', () => one('.question .question-option'));
    const options = all('.question-label').map((e) => e.textContent);
    await report('question: ' + one('.question-text').innerText.replace(/\s+/g, ' ') + ' | options: ' + options.join(','));
    expect(options.length === 2 && one('[data-action="question-dismiss"]'), 'a question with its two options and a way to dismiss it');
    await shot('4b-question');
    all('.question-option')[1].click();
    await until('the answered turn to end', () => idle() && !one('.question'));
    const answered = all('.msg.assistant').pop().innerText.includes(options[1]);
    await report('after the answer: ' + answered);
    expect(answered, 'the agent goes on with the option that was picked');

    // A turn that is stopped while it asks takes its question along; the
    // server says nothing of that, the app notices by itself.
    type('再问我一次');
    enter();
    await until('a second question', () => one('.question .question-option') && one('.send.stop'));
    one('.send.stop').click();
    await until('the question to go with the stopped turn', () => idle() && !one('.question'), 30000);
    await report('question of a stopped turn: gone');

    type('/');
    await until('the slash menu', () => all('.slash-item').length > 0);
    await report('slash groups: ' + all('.slash-title').map((e) => e.textContent).join(' | '));
    await report('slash menu: ' + all('.slash-name').map((e) => e.textContent).join(' '));
    type('/summarize-ticket DEMO-128');
    enter();
    await until('the skill turn to start', () => one('.send.stop'));
    await until('the skill turn to end', idle);
    await report('skill reply: ' + /summarize-ticket/.test(all('.msg.assistant').pop().innerText));

    const answersBefore = all('.msg.assistant').length;
    type('write a long answer');
    enter();
    await until('the answer to start', () => all('.msg.assistant').length > answersBefore && one('.send.stop'));
    // What is written while a turn runs waits for its end (queue.js goes through
    // that); sent now, it joins the turn at once, and the turn goes on.
    type('added while busy');
    enter();
    await until('the message to wait above the box', () => box() === '' && one('.queue-row'));
    expect(!all('.msg.user').some((m) => /added while busy/.test(m.innerText)), 'a message sent mid-turn waits for the turn to end');
    one('[data-action="queued-send"]').click();
    await until('the message sent mid-turn', () => !one('.queue-row') && all('.msg.user').some((m) => /added while busy/.test(m.innerText)));
    await report('sent while busy: in the thread, turn still running = ' + !!one('.send.stop'));
    expect(!!one('.send.stop'), 'a message sent mid-turn leaves the turn running');
    await sleep(600);
    one('.composer textarea').dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true }));
    await until('the stopped turn to end', idle);
    await report('stopped marker: ' + !!one('.stopped'));
    await report('mark at the end of the thread: ' + !!one('.presence .mark'));

    // The commands the app carries out itself. Enter on the menu's first match runs one.
    const shownBefore = all('.msg').length;
    type('/undo');
    enter();
    await until('the undone message to leave', () => all('.msg').length < shownBefore && box() === 'added while busy');
    await report('undo: ' + shownBefore + ' -> ' + all('.msg').length + ' messages, text back in the box, redo offered: ' + !!one('.notice .link-btn'));
    await shot('5a-undone');
    type('/redo');
    enter();
    await until('the message to come back', () => all('.msg').length === shownBefore && !one('.notice .link-btn'));
    await report('redo: ' + all('.msg').length + ' messages');

    type('/compact');
    enter();
    await until('the summary', () => idle() && /So far|到目前为止|到目前為止/.test(all('.msg.assistant').pop().innerText));
    await report('compact: summary written');

    const chatsBefore = all('.session').length;
    const activeTitle = () => one('.session.open .session-title')?.textContent.trim();
    const originalTitle = activeTitle();
    expect(originalTitle, 'the original conversation has a title');
    type('/fork');
    enter();
    // The session event can list the copy before the fork call returns and opens it.
    await until('the copy to open', () => all('.session').length === chatsBefore + 1 &&
      activeTitle() === originalTitle + ' (fork)' && all('.msg').length > 0 && idle());
    await report('fork: ' + chatsBefore + ' -> ' + all('.session').length + ' conversations, ' + all('.msg').length + ' messages in the copy');

    type('/rename Smoke check');
    enter();
    await until('the new title', () => activeTitle() === 'Smoke check');
    expect(all('.session:not(.open) .session-title').some((el) => el.textContent.trim() === originalTitle),
      'renaming the copy leaves the original title alone');
    await report('rename: ' + one('.session.open').innerText.trim());

    // Ctrl+K finds a conversation by its title; Escape brings the whole list back.
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'k', ctrlKey: true, bubbles: true, cancelable: true }));
    const search = await until('the search box', () => one('[data-search]'));
    await sleep(300);
    const searchKeys = document.activeElement === search;
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set.call(search, 'smoke');
    search.dispatchEvent(new Event('input', { bubbles: true }));
    // While there are words in the box, the list shows what was found in place of the conversations.
    const found = () => !one('.session') && all('.hit').length === 1 && /Smoke check/.test(one('.hit-title').textContent);
    await until('the matching conversation', found);
    // The titles are matched at once; what was said is searched on the Go side
    // once every conversation can be read there. That search must agree.
    let said = null;
    for (const start = Date.now(); !said; await sleep(300)) {
      const r = await window.go.desktop.App.SearchChats('demo-project', 'smoke');
      if (!r.fetching && r.pending === 0) said = r;
      else if (Date.now() - start > 30000) throw new Error('timed out waiting for the search of what was said');
    }
    expect(said.hits.length === 1 && said.hits[0].title === 'Smoke check', 'the search of what was said finds the renamed conversation alone');
    await sleep(600);
    expect(found(), 'the list still shows that one conversation');
    await report('search: keys=' + searchKeys + ' | found: ' + all('.hit-title').map((e) => e.textContent).join(',')
      + ' | what was said: ' + said.hits.map((h) => h.title + ' (' + h.matches + ' messages)').join(','));
    search.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true }));
    await until('the whole list again', () => all('.session').length > 1 && search.value === '');

    // A message of the user, changed and sent again, takes back what followed it.
    const usersBefore = all('.msg.user').length;
    all('.msg.user [data-action="message-edit"]').pop().click();
    const editing = await until('the edit box', () => one('.edit-box textarea'));
    Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value').set.call(editing, 'edited: 这个项目是做什么的？');
    editing.dispatchEvent(new Event('input', { bubbles: true }));
    await until('the edit to be sendable', () => !one('[data-action="edit-send"]').disabled);
    one('[data-action="edit-send"]').click();
    const edited = () => !one('.edit-box') && idle() && all('.msg.user').length === usersBefore
      && /^edited:/.test(all('.msg.user').pop().innerText.trim()) && !!one('[data-action="regenerate"]');
    await until('the edited message to be answered', edited);
    await report('edit: ' + usersBefore + ' -> ' + all('.msg.user').length + ' messages of the user, last: ' + all('.msg.user').pop().innerText.trim());
    await shot('5h-edited');
    const repliesBefore = all('.msg.assistant').length;
    one('[data-action="regenerate"]').click();
    await until('the answer to start again', () => one('.send.stop'));
    await until('another answer', () => edited() && all('.msg.assistant').length === repliesBefore);
    await report('regenerate: ' + all('.msg.user').length + ' messages of the user, ' + all('.msg.assistant').length + ' replies');

    // A screenshot pasted into the box is saved in the workspace and attached.
    const canvas = document.createElement('canvas');
    canvas.width = 8;
    canvas.height = 8;
    const png = await new Promise((r) => canvas.toBlob(r, 'image/png'));
    const clip = new DataTransfer();
    clip.items.add(new File([png], 'image.png', { type: 'image/png' }));
    one('.composer textarea').dispatchEvent(new ClipboardEvent('paste', { clipboardData: clip, bubbles: true, cancelable: true }));
    const pasted = await until('the pasted screenshot', () => all('.composer .file-chip').find((c) => /^screenshot-[\d-]+\.png$/.test(c.innerText.trim())));
    await report('paste: ' + pasted.title + ', preview=' + !!pasted.querySelector('img'));
    pasted.querySelector('.chip-x').click();
    await until('the chip to go', () => !one('.composer .file-chip'));
    await window.go.desktop.App.Attention();
    await report('attention: asked');

    // Tools that run on this PC. Before anything is switched on, the agent's
    // call is refused in words it can pass on.
    const lastAnswer = () => all('.msg.assistant').pop().innerText;
    type('用本机的工具查一下 Jira');
    enter();
    await until('the refusal', () => idle() && /jira 工具没有运行/.test(lastAnswer()));
    const refusal = all('.msg.assistant').pop().querySelector('blockquote');
    await report('host tool while signed out: ' + (refusal ? refusal.innerText.trim().replace(/\s+/g, ' ').slice(0, 110) : '?'));

    // Connectors. Nobody has signed in: the agent's MCP servers come first and
    // one of them is open, and the rail has no Apps and no Tasks.
    nav('connectors');
    await until('the connectors', () => one('[data-connector="portal"]') && one('.panel'));
    const railOut = all('.rail-btn').map((b) => b.dataset.nav);
    await report('connectors, signed out: open = ' + one('.panel').dataset.panel + ' | rail: ' + railOut.join(','));
    expect(/^mcp:/.test(one('.panel').dataset.panel || ''), 'one of the agent\'s MCP servers is open before anyone signs in');
    expect(!railOut.includes('apps'), 'no Apps before anyone signs in');

    // Sign in to the Portal (the demo's stand-in), switch Jira on, which
    // downloads its tool, and ask the agent again.
    one('[data-connector="portal"]').click();
    await until('the Portal panel', () => one('[data-panel="portal"]'));
    await report('portal: ' + one('.panel-sub').innerText.trim() + ' | rows: ' + all('.nav-row').map((e) => e.innerText.trim()).join(','));
    one('[data-action="portal-sign-in"]').click();
    await until('the member\'s connectors', () => one('[data-connector="tool:jira"]') && one('[data-action="portal-sign-out"]'));
    await report('signed in: ' + one('.panel-sub').innerText.trim() + ' | rows: ' + all('.nav-row').map((e) => e.innerText.trim()).join(','));
    one('[data-connector="tool:nexus"]').click();
    await until('the Nexus panel', () => one('[data-panel="tool:nexus"]'));
    await report('nexus: ' + one('[data-panel="tool:nexus"]').dataset.state + ', switch disabled=' + one('.panel .toggle').disabled);
    one('[data-connector="tool:jira"]').click();
    const jira = () => one('[data-panel="tool:jira"]');
    await until('the Jira panel', jira);
    await report('jira before: ' + jira().dataset.state + ' | ' + all('.facts dd').map((e) => e.innerText.trim()).join(' / '));
    one('.panel .toggle').click();
    let bar = false;
    await until('the download', () => { bar = bar || !!one('.progress'); return jira().dataset.state === 'ready'; });
    await report('jira switched on: ' + jira().dataset.state + ', progress bar seen=' + bar + ', source: ' + one('.panel-sub .tag').innerText);
    await shot('5c-tools');
    const status = await window.go.desktop.App.ToolsStatus();
    await report('tools status: ' + status.connectors.map((c) => c.id + '=' + c.state).join(' '));

    // What the sign-in adds besides connectors: the member's apps on the Portal.
    await report('rail, signed in: ' + all('.rail-btn').map((b) => b.dataset.nav).join(','));
    nav('apps');
    await until('the apps', () => one('[data-app]') && one('.card[data-panel^="app:"]'));
    await report('apps: ' + all('[data-app]').map((e) => e.innerText.trim()).join(',') + ' | cards: ' + all('.card h1').map((e) => e.innerText).join(',')
      + ' | first: ' + one('.card .panel-sub').innerText.replace(/\s+/g, ' ').trim() + ' | can be opened: ' + !one('[data-action="app-open"]').disabled);
    await shot('5e-apps');
    expect(!all('.rail-btn').some((b) => b.dataset.nav === 'tasks'), 'no Tasks view');
    nav('connectors');
    await until('the connectors again', () => one('[data-connector^="mcp:"]'));

    // The MCP servers of the agent, each with a switch.
    one('[data-connector^="mcp:"]').click();
    await until('the MCP panel', () => one('[data-panel^="mcp:"] .toggle'));
    await report('connectors: ' + all('.nav-row').map((e) => e.innerText.trim()).join(',') + ' | open: ' + one('.panel h1').innerText + ' ' + one('.panel-sub').innerText.replace(/\n/g, ' '));
    one('.panel .toggle').click();
    await until('the switch to go off', () => one('.panel .toggle').getAttribute('aria-checked') === 'false' && !one('.panel .toggle').disabled);
    await report('switched off: ' + (await window.go.desktop.App.McpStatus('demo-project')).map((m) => m.name + '=' + m.status).join(' '));
    await shot('5b-connectors');
    one('.panel .toggle').click();
    await until('the switch to go on', () => one('.panel .toggle').getAttribute('aria-checked') === 'true' && !one('.panel .toggle').disabled);
    // Help (the commands and the keys) is opened from the settings.
    nav('settings');
    await until('the help link in the settings', () => one('.modal [data-action="help"]'));
    one('.modal [data-action="help"]').click();
    await until('the help dialog', () => one('.modal .help'));
    await report('help lists: ' + all('.modal .help:not(.keys) dt code:first-child').map((e) => e.textContent).join(' '));
    click(/关闭|關閉|Close/);
    nav('agents');
    await until('the conversation again', () => one('.thread') && !one('.modal'));

    // Instructions and skills from one of the Portal's assistant types: the
    // agent's server starts again with them, and its skills are in the slash menu.
    one('.agent.selected .row-more').click();
    await until('the agent\'s menu', () => all('.menu [role="menuitem"]').length >= 4);
    all('.menu [role="menuitem"]')[2].click();
    const source = await until('the dialog for instructions and skills', () => one('.modal [data-field="kit"]'));
    await until('what the agent has now', () => one('.modal [data-kit]'));
    await report('kit sources: ' + [...source.options].map((o) => o.value || 'none').join(','));
    Object.getOwnPropertyDescriptor(HTMLSelectElement.prototype, 'value').set.call(source, 'type:type-developer');
    source.dispatchEvent(new Event('change', { bubbles: true }));
    const apply = () => one('[data-action="kit-apply"]');
    await until('the save button', () => !apply().disabled);
    apply().click();
    await until('the agent to start with them', () => all('.kit-skills li').length > 0 && one('.pill.ready') && !apply().disabled, 180000);
    await report('kit: ' + one('.kit .facts').innerText.replace(/\s+/g, ' ').slice(0, 220));
    await shot('5g-kit');
    click(/关闭|關閉|Close/);
    await until('the dialog to close', () => !one('.modal'));
    type('/');
    await until('the skills in the slash menu', () => all('.slash-name').some((e) => /review-pull-request/.test(e.textContent)));
    await report('slash menu with them: ' + all('.slash-name').map((e) => e.textContent).join(' '));
    type('');
    await until('the slash menu to close', () => all('.slash-item').length === 0);

    // Now the tool runs: on this PC, started by the app, with the answer shown in the conversation.
    type('再用本机的工具查一下 Jira');
    enter();
    await until('the tool\'s answer', () => idle() && /DEMO-131/.test(lastAnswer()) && /你的电脑/.test(lastAnswer()));
    await report('host tool after switching on: answered from this PC = ' + /DEMO-128/.test(lastAnswer())
      + ' | steps shown: ' + all('.msg.assistant').pop().querySelectorAll('.work-title, .tool-name').length);
    await shot('5d-host-tool');

    const env = await window.go.desktop.App.Environment();
    await report('environment: demo=' + env.settings.demo + ' lor=' + env.lorVersion + ' root ok=' + /demo.workspace/.test(env.workspaceRoot));
    const mcp = await window.go.desktop.App.McpStatus('demo-project');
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

    // Traditional Chinese, picked in Settings, takes effect at once; the demo answers in it too.
    nav('settings');
    const traditional = await until('the settings dialog', () => one('[data-setting="language"] [data-value="zh-Hant-HK"]'));
    traditional.click();
    await until('the Traditional interface', () => document.documentElement.lang === 'zh-Hant-HK');
    one('[data-action="settings-done"]').click();
    await until('the settings to close', () => !one('.modal'));
    await report('traditional: ' + one('.side-new').innerText.trim() + ' / ' + all('.rail-btn').map((b) => b.title).join(' '));
    click(/新對話/);
    await until('the home screen', () => one('.home h1'));
    await report('greeting: ' + one('.home h1').innerText);
    type('看看這個項目是做甚麼的');
    enter();
    await until('the Traditional reply', () => all('.msg.assistant .md').length > 0 && idle());
    await report('reply in Traditional: ' + /我做了甚麼/.test(one('.msg.assistant').innerText));
    await shot('7-traditional');
    await report('PASSED');
    await report('DONE');
  } catch (e) {
    await report('FAILED ' + (e && e.message ? e.message : e));
    await shot('failed');
    await report('DONE');
  }
})();
