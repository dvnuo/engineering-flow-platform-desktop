// Check 2 by hand: on an ordinary assistant of the stand-in, a message sent while a turn runs waits
// above the box and goes after the turn ends. Real keys, real clicks.
const { chromium, open, printLog, problems, check, summary, until, threadFn } = require('./lib');

const box = '.composer textarea';
async function say(page, text, keys = 'Enter') {
  await page.click(box);
  await page.keyboard.type(text);
  await page.keyboard.press(keys);
}
const rowsFn = () => [...document.querySelectorAll('.queue-row')].map((r) => r.querySelector('.queue-text').textContent);
const runningFn = () => !!document.querySelector('.send.stop');
const idleFn = () => !document.querySelector('.send.stop') && !document.querySelector('.working');
const mineOf = (thread) => thread.filter((m) => m.role === 'user').map((m) => (m.pending ? '(pending) ' : '') + m.text);
const orderOf = (thread) => thread.map((m) => (m.role === 'user' ? 'me: ' + m.text : 'reply')).join(' / ');

(async () => {
  const browser = await chromium.launch();

  // --- A: in a conversation that exists (opened from the list) ---
  {
    const { context, page, log } = await open(browser, '');
    try {
      await until(page, 'the assistant connected', () => !!document.querySelector('.pill.ready') || /Connected/.test(document.body.innerText));
      await page.click('.session >> nth=0');
      await until(page, 'the seeded conversation', () => document.querySelectorAll('.thread .msg.assistant').length > 0);
      const before = await page.evaluate(threadFn);
      await say(page, 'first while idle');
      await until(page, 'the turn to run', runningFn);
      await say(page, 'queued one');
      await say(page, 'queued two');
      const rows = await page.evaluate(rowsFn);
      check(rows.join('|') === 'queued one|queued two', 'A: two messages sent during the turn wait above the box', 'rows: ' + rows.join(' | '));
      const head = await page.evaluate(() => document.querySelector('.queue-head') && document.querySelector('.queue-head').textContent);
      check(/Queued, sent one by one/.test(head || ''), 'A: the line of waiting messages says so', 'head: ' + head);
      const st = await page.evaluate(() => ({ box: document.querySelector('.composer textarea').value, placeholder: document.querySelector('.composer textarea').placeholder, running: !!document.querySelector('.send.stop') }));
      check(st.box === '' && st.running, 'A: the box is empty and the turn still runs', JSON.stringify(st));
      let thread = await page.evaluate(threadFn);
      check(!mineOf(thread).some((t) => /queued/.test(t)), 'A: nothing of them is in the thread while the turn runs', 'my messages: ' + mineOf(thread).slice(before.filter((m) => m.role === 'user').length).join(' | '));
      // The turn ends: the first goes by itself; the second waits for that turn's end.
      await until(page, 'the first to go', () => [...document.querySelectorAll('.thread .msg.user .bubble')].some((b) => b.textContent.trim() === 'queued one'), null, 60000);
      const rows2 = await page.evaluate(rowsFn);
      check(rows2.join('|') === 'queued two', 'A: after the turn ended the first went and the second still waits', 'rows: ' + rows2.join(' | '));
      await until(page, 'the second to go', () => [...document.querySelectorAll('.thread .msg.user .bubble')].some((b) => b.textContent.trim() === 'queued two'), null, 60000);
      await until(page, 'all turns to end', () => !document.querySelector('.send.stop') && !document.querySelector('.working') && document.querySelectorAll('.queue-row').length === 0 && !document.querySelector('.msg.pending'), null, 60000);
      await page.waitForTimeout(1500);
      thread = (await page.evaluate(threadFn)).slice(before.length);
      const mine = mineOf(thread);
      check(mine.join('|') === 'first while idle|queued one|queued two', 'A: each sent once, in the order they waited', 'my messages: ' + mine.join(' | '));
      const order = orderOf(thread);
      const at = (t) => thread.findIndex((m) => m.role === 'user' && m.text === t);
      const replyBetween = (a, b) => thread.slice(at(a) + 1, b === null ? undefined : at(b)).some((m) => m.role === 'assistant');
      check(replyBetween('first while idle', 'queued one') && replyBetween('queued one', 'queued two') && replyBetween('queued two', null), 'A: each after a reply', order);
      const server = await page.evaluate(async () => {
        const store = await import('/src/store/index.ts');
        const s = store.getState();
        const tr = await window.go.desktop.App.GetTranscript(s.agent, s.session);
        return tr.messages.filter((m) => m.role === 'user').map((m) => m.parts.filter((p) => p.type === 'text').map((p) => p.text).join(''));
      });
      check(server.filter((t) => t === 'queued one').length === 1 && server.filter((t) => t === 'queued two').length === 1 && server.filter((t) => t === 'first while idle').length === 1,
        'A: the stand-in server received each exactly once', 'server user messages (last 3): ' + server.slice(-3).join(' | '));
    } catch (e) {
      check(false, 'A: ran to its end', String(e.message));
      await page.screenshot({ path: __dirname + '/fail-queue2-A.png' });
    }
    check(problems(log).length === 0, 'A: no console error or warning', problems(log).map((l) => l.text.slice(0, 300)).join(' || '));
    printLog(log, 'check 2 A');
    await context.close();
  }

  // --- B: from a new chat (the conversation does not exist when the first message is sent) ---
  {
    const { context, page, log } = await open(browser, '');
    try {
      await until(page, 'the assistant connected', () => /Connected/.test(document.body.innerText));
      const s0 = await page.evaluate(async () => { const s = (await import('/src/store/index.ts')).getState(); return { agent: s.agent, session: s.session }; });
      check(s0.session === '', 'B: the page starts on a new chat with no conversation', JSON.stringify(s0));
      await say(page, 'first into a new chat');
      // The conversation takes 400 ms to be made in the stand-in: the second is sent meanwhile.
      await say(page, 'second before it exists');
      const early = await page.evaluate(async () => {
        const s = (await import('/src/store/index.ts')).getState();
        return { session: s.session, rows: [...document.querySelectorAll('.queue-row .queue-text')].map((r) => r.textContent), chats: Object.keys(s.chats).map((k) => k.replace('\n', '|')) };
      });
      console.log('   right after the two sends: ' + JSON.stringify(early));
      check(early.rows.join('|') === 'second before it exists', 'B: the second message waits above the box' + (early.session === '' ? ' (the conversation was not made yet)' : ' (the conversation was made already)'), JSON.stringify(early));
      await until(page, 'the conversation to be made', async () => (await import('/src/store/index.ts')).getState().session !== '');
      const moved = await page.evaluate(async () => {
        const s = (await import('/src/store/index.ts')).getState();
        return { session: s.session, rows: [...document.querySelectorAll('.queue-row .queue-text')].map((r) => r.textContent), chats: Object.keys(s.chats).map((k) => k.replace('\n', '|')), queueInStore: (s.chats[s.agent + '\n' + s.session] || {}).queue.map((q) => q.text) };
      });
      console.log('   after the conversation was made: ' + JSON.stringify(moved));
      check(moved.rows.join('|') === 'second before it exists' && moved.queueInStore.join('|') === 'second before it exists', 'B: what waited followed the draft into the new conversation', JSON.stringify(moved));
      check(!moved.chats.some((k) => k.endsWith('|')), 'B: the unnamed draft chat is gone after the move', moved.chats.join(', '));
      await until(page, 'the second to go', () => [...document.querySelectorAll('.thread .msg.user .bubble')].some((b) => b.textContent.trim() === 'second before it exists'), null, 60000);
      await until(page, 'all turns to end', () => !document.querySelector('.send.stop') && !document.querySelector('.working') && document.querySelectorAll('.queue-row').length === 0 && !document.querySelector('.msg.pending'), null, 60000);
      await page.waitForTimeout(1500);
      const thread = await page.evaluate(threadFn);
      const mine = mineOf(thread);
      check(mine.join('|') === 'first into a new chat|second before it exists', 'B: both sent once, in order', 'my messages: ' + mine.join(' | '));
      check(thread.findIndex((m) => m.role === 'assistant') < thread.findIndex((m) => m.text === 'second before it exists'), 'B: the second went after a reply', orderOf(thread));
      const server = await page.evaluate(async () => {
        const s = (await import('/src/store/index.ts')).getState();
        const list = await window.go.desktop.App.ListSessions(s.agent);
        const tr = await window.go.desktop.App.GetTranscript(s.agent, s.session);
        return { sessions: list.sessions.length, said: tr.messages.filter((m) => m.role === 'user').map((m) => m.parts.filter((p) => p.type === 'text').map((p) => p.text).join('')) };
      });
      check(server.said.join('|') === 'first into a new chat|second before it exists', 'B: the stand-in server has each exactly once in one conversation', JSON.stringify(server));
      check(server.sessions === 6, 'B: one conversation was made, not two (5 seeded + 1)', 'conversations of the assistant: ' + server.sessions);
    } catch (e) {
      check(false, 'B: ran to its end', String(e.message));
      await page.screenshot({ path: __dirname + '/fail-queue2-B.png' });
    }
    check(problems(log).length === 0, 'B: no console error or warning', problems(log).map((l) => l.text.slice(0, 300)).join(' || '));
    printLog(log, 'check 2 B');
    await context.close();
  }
  await browser.close();
  summary();
})();
