// Check 3, second part: the main assistant's conversation does not exist yet when the first message is
// sent. What is written, quoted, pasted and queued meanwhile must follow the draft into the conversation
// that is made (moveDraft, asked by onMain and again by sendTo), with nothing lost or sent twice.
const { chromium, open, printLog, problems, check, summary, until, threadFn } = require('./lib');

const MAIN = 'opencode-lor-work';
const box = '.composer textarea';
const say = async (page, text, keys = 'Enter') => { await page.click(box); await page.keyboard.type(text); await page.keyboard.press(keys); };
const idleFn = () => !document.querySelector('.send.stop') && !document.querySelector('.working') && !document.querySelector('.msg.pending') && document.querySelectorAll('.queue-row').length === 0;
const snap = (page) => page.evaluate(async () => {
  const s = (await import('/src/store/index.ts')).getState();
  const main = s.agents.find((a) => a.main);
  const key = s.agent + '\n' + s.session;
  const chat = s.chats[key];
  const draft = s.drafts[key];
  const editor = document.querySelector('[data-action="paste-editor"]');
  return {
    agent: s.agent, session: s.session, mainSession: main ? main.mainSession : '',
    chats: Object.keys(s.chats).map((k) => k.replace('\n', '|')), drafts: Object.keys(s.drafts).map((k) => k.replace('\n', '|')),
    store: { pending: chat ? chat.pending.map((p) => p.text.slice(0, 50)) : [], queue: chat ? chat.queue.map((q) => q.text) : [], busy: chat ? chat.busy : null,
      draft: draft ? { text: draft.text, quotes: draft.quotes || [], pastes: (draft.pastes || []).map((p) => p.name + ':' + p.content.length), files: draft.files.length } : null },
    page: {
      box: document.querySelector('.composer textarea').value,
      cards: [...document.querySelectorAll('.composer .quoted-text')].map((e) => e.textContent),
      chips: [...document.querySelectorAll('.composer [data-action="paste-preview"]')].map((e) => e.textContent),
      rows: [...document.querySelectorAll('.queue-row')].map((r) => r.querySelector('.queue-text').textContent + ([...r.querySelectorAll('.queue-beside')].length ? ' [+' + [...r.querySelectorAll('.queue-beside')].map((b) => b.textContent).join(',') + ']' : '')),
      users: [...document.querySelectorAll('.thread .msg.user')].map((m) => (m.classList.contains('pending') ? '(on its way) ' : '') + m.querySelector('.bubble').textContent.trim().slice(0, 60)),
      editor: editor ? { readOnly: editor.readOnly, length: editor.value.length } : null,
      previewSource: s.preview && s.preview.source ? { kind: s.preview.source.kind, draftKey: (s.preview.source.draftKey || '').replace('\n', '|') } : null,
    },
  };
});
const serverSaid = (page, agent, session) => page.evaluate(async ([agent, session]) => {
  const tr = await window.go.desktop.App.GetTranscript(agent, session);
  return tr.messages.filter((m) => m.role === 'user').map((m) => m.parts.filter((p) => p.type === 'text').map((p) => p.text).join(''));
}, [agent, session]);
const order = (thread) => thread.map((m) => (m.role === 'user' ? (m.note ? 'SPARK: ' : 'me: ') + m.text.slice(0, 60).replace(/\n/g, ' ') + (m.quotes.length ? ` [quotes ${m.quotes.length}]` : '') : 'reply')).join(' / ');
/** Counts the calls of a method of the stand-in, and can hold each back. */
const tap = (page, method, delay = 0) => page.evaluate(([method, delay]) => {
  const app = window.go.desktop.App;
  const real = app[method].bind(app);
  window.__calls = window.__calls || {};
  window.__calls[method] = [];
  app[method] = async (...args) => { window.__calls[method].push(args.map((a) => (typeof a === 'string' ? a.slice(0, 80) : a))); if (delay) await new Promise((r) => setTimeout(r, delay)); return real(...args); };
}, [method, delay]);
const calls = (page) => page.evaluate(() => window.__calls);

(async () => {
  const browser = await chromium.launch();

  // --- i: the stand-in's own timing (the conversation takes 400 ms to be made) ---
  {
    const { context, page, log } = await open(browser, '?main=1');
    try {
      await until(page, 'the main assistant connected', () => /Connected/.test(document.body.innerText));
      await tap(page, 'CreateSession');
      await tap(page, 'SendMessage');
      const ta = Date.now();
      await say(page, 'first to main');
      const tb = Date.now();
      await say(page, 'second, sent before the conversation exists');
      const early = await snap(page);
      console.log(`   i, timing (round 7): typing the second message and looking took ${Date.now() - tb} ms after the first was sent (the stand-in makes the conversation in 400 ms); the first took ${tb - ta} ms`);
      console.log('   i, right after the two sends: ' + JSON.stringify({ session: early.session, chats: early.chats, store: early.store, rows: early.page.rows, users: early.page.users }));
      check(early.session === '' && early.page.rows.join('|') === 'second, sent before the conversation exists' && early.page.users.join('|') === '(on its way) first to main',
        'i: with no conversation yet, the first message is on its way and the second waits above the box', JSON.stringify({ session: early.session, rows: early.page.rows, users: early.page.users }));
      await until(page, 'the conversation', async () => (await import('/src/store/index.ts')).getState().session !== '');
      const moved = await snap(page);
      console.log('   i, after the conversation was made: ' + JSON.stringify({ session: moved.session, mainSession: moved.mainSession, chats: moved.chats, drafts: moved.drafts, store: moved.store, rows: moved.page.rows, users: moved.page.users }));
      check(moved.session === moved.mainSession && moved.page.rows.join('|') === 'second, sent before the conversation exists' && moved.store.queue.length === 1 && moved.page.users.length === 1 && /first to main/.test(moved.page.users[0]) && !moved.chats.includes(MAIN + '|'),
        'i: the message and what waited followed the draft into the conversation that was made', JSON.stringify({ rows: moved.page.rows, users: moved.page.users, chats: moved.chats }));
      await until(page, 'the second to go', () => [...document.querySelectorAll('.thread .msg.user:not(.pending) .bubble')].some((b) => b.textContent.includes('second, sent before')), null, 60000);
      await until(page, 'all turns to end', idleFn, null, 60000);
      await page.waitForTimeout(1200);
      const thread = await page.evaluate(threadFn);
      check(/^me: first to main \/ reply( \/ reply)* \/ me: second, sent before the conversation exists \/ reply( \/ reply)*$/.test(order(thread)), 'i: first, its reply, then the second and its reply: each once', order(thread));
      const c = await calls(page);
      const end = await snap(page);
      const said = await serverSaid(page, MAIN, end.session);
      check(c.CreateSession.length === 1 && c.SendMessage.length === 2 && said.join('|') === 'first to main|second, sent before the conversation exists',
        'i: one conversation was asked for, two messages were sent, and the stand-in server has each once', JSON.stringify({ CreateSession: c.CreateSession.length, SendMessage: c.SendMessage.map((a) => a[2]), server: said }));
      check(!end.chats.includes(MAIN + '|') && !end.drafts.includes(MAIN + '|') && end.session === end.mainSession, 'i: nothing is left under the unnamed draft', JSON.stringify({ chats: end.chats, drafts: end.drafts }));
    } catch (e) {
      check(false, 'i: ran to its end', String(e.stack || e.message).slice(0, 500));
      await page.screenshot({ path: __dirname + '/fail-main2-i.png' });
    }
    check(problems(log).length === 0, 'i: no console error or warning', problems(log).map((l) => l.text.slice(0, 300)).join(' || '));
    printLog(log, 'main assistant, part 2 i');
    await context.close();
  }

  // --- ii: the conversation takes 3 s to be made (CreateSession held back; everything else is the stand-in's) ---
  {
    const { context, page, log } = await open(browser, '?main=1');
    try {
      await until(page, 'the main assistant connected', () => /Connected/.test(document.body.innerText));
      await tap(page, 'CreateSession', 3000);
      await tap(page, 'SendMessage');
      await say(page, 'first to main');
      // A quote card: no reply can be selected before the conversation exists, so the store is given one,
      // as the page's own Quote button gives it (setDraft with quotes).
      await page.evaluate(async () => {
        const store = await import('/src/store/index.ts');
        const s = store.getState();
        const key = store.chatKey(s.agent, s.session);
        store.setDraft(key, { ...(s.drafts[key] || { text: '', files: [] }), quotes: ['words quoted for the second message'] });
      });
      await say(page, 'second, queued with a quote');
      // For the third message, still being written when the conversation is made: a quote, a long pasted text open beside the conversation, and words.
      await page.evaluate(async () => {
        const store = await import('/src/store/index.ts');
        const s = store.getState();
        const key = store.chatKey(s.agent, s.session);
        store.setDraft(key, { ...(s.drafts[key] || { text: '', files: [] }), quotes: ['words quoted for the third message'] });
        const data = new DataTransfer();
        data.setData('text/plain', 'line one\n' + 'x'.repeat(12000) + '\nEND_OF_PASTE');
        document.querySelector('.composer textarea').dispatchEvent(new ClipboardEvent('paste', { clipboardData: data, bubbles: true, cancelable: true }));
      });
      await page.click('.composer [data-action="paste-preview"]');
      await page.waitForSelector('[data-action="paste-editor"]');
      await page.click(box);
      await page.keyboard.type('third, still being written');
      const before = await snap(page);
      console.log('   ii, before the conversation exists: ' + JSON.stringify(before));
      check(before.session === '' && before.page.rows.join('|') === 'second, queued with a quote [+1]' && before.page.cards.join('|') === 'words quoted for the third message' && before.page.chips.length === 1
        && before.page.box === 'third, still being written' && before.page.editor && !before.page.editor.readOnly && before.page.previewSource.draftKey === MAIN + '|',
        'ii: before the conversation exists: one message on its way, one waiting with its quote, and a third being written with a quote card, a pasted text open beside it, and words', JSON.stringify(before.page));

      await until(page, 'the conversation', async () => (await import('/src/store/index.ts')).getState().session !== '', null, 15000);
      const after = await snap(page);
      console.log('   ii, right after the conversation was made: ' + JSON.stringify(after));
      check(after.session === after.mainSession && !after.chats.includes(MAIN + '|') && !after.drafts.includes(MAIN + '|'), 'ii: the window shows the conversation that was made; no chat and no draft is left under the unnamed key', JSON.stringify({ session: after.session, mainSession: after.mainSession, chats: after.chats, drafts: after.drafts }));
      check(after.page.users.length === 1 && /first to main/.test(after.page.users[0]), 'ii: the first message followed (shown once)', JSON.stringify(after.page.users));
      check(after.page.rows.join('|') === 'second, queued with a quote [+1]' && after.store.queue.length === 1, 'ii: what waited followed, with its quote', JSON.stringify({ rows: after.page.rows, queue: after.store.queue }));
      check(after.page.box === 'third, still being written' && after.page.cards.join('|') === 'words quoted for the third message' && after.page.chips.length === 1, 'ii: what was being written followed: its words, its quote card and its pasted text', JSON.stringify({ box: after.page.box, cards: after.page.cards, chips: after.page.chips }));
      check(after.page.editor && !after.page.editor.readOnly && after.page.editor.length === before.page.editor.length && after.page.previewSource.draftKey === MAIN + '|' + after.session,
        'ii: the pasted text open beside the conversation followed the draft and can still be changed', JSON.stringify({ editor: after.page.editor, source: after.page.previewSource }));
      // Changing it there changes the draft of the conversation.
      await page.click('[data-action="paste-editor"]');
      await page.keyboard.press('Control+End');
      await page.keyboard.type(' CHANGED_AFTER_THE_MOVE');
      const edited = await page.evaluate(async () => { const s = (await import('/src/store/index.ts')).getState(); const d = s.drafts[s.agent + '\n' + s.session]; return d && d.pastes && d.pastes[0] ? d.pastes[0].content.slice(-36) : null; });
      check(typeof edited === 'string' && edited.endsWith('END_OF_PASTE CHANGED_AFTER_THE_MOVE'), 'ii: a change made in the open pasted text is kept in the conversation\'s draft', JSON.stringify(edited));
      // The steps written before the move can still be undone (the draft's history followed it).
      await page.click(box);
      await page.keyboard.press('Control+z');
      const undone1 = await snap(page);
      await page.keyboard.press('Control+z');
      const undone2 = await snap(page);
      await page.keyboard.press('Control+y');
      await page.keyboard.press('Control+y');
      const redone = await snap(page);
      console.log('   ii, Ctrl+Z once: ' + JSON.stringify(undone1.store.draft) + ' | twice: ' + JSON.stringify(undone2.store.draft) + ' | Ctrl+Y twice: ' + JSON.stringify(redone.store.draft));
      check(undone2.page.box === '' && undone2.store.draft && undone2.store.draft.pastes[0].endsWith(':12022') && redone.page.box === 'third, still being written' && redone.store.draft.pastes[0].endsWith(':12045'),
        'ii: Ctrl+Z undoes the change in the pasted text and the words typed before the move, and Ctrl+Y gives both back', JSON.stringify({ afterTwoUndos: undone2.store.draft, afterTwoRedos: redone.store.draft }));

      // The turns: first, then the one that waited; the third stays in the box all the while.
      await until(page, 'the second to go', () => [...document.querySelectorAll('.thread .msg.user:not(.pending) .bubble')].some((b) => b.textContent.includes('second, queued with a quote')), null, 60000);
      await until(page, 'all turns to end', () => !document.querySelector('.send.stop') && !document.querySelector('.working') && !document.querySelector('.msg.pending') && document.querySelectorAll('.queue-row').length === 0, null, 60000);
      await page.waitForTimeout(1200);
      const kept = await snap(page);
      check(kept.page.box === 'third, still being written' && kept.page.cards.join('|') === 'words quoted for the third message' && kept.page.chips.length === 1, 'ii: after both turns the third message is still in the box with its card and its pasted text', JSON.stringify({ box: kept.page.box, cards: kept.page.cards, chips: kept.page.chips }));
      let thread = await page.evaluate(threadFn);
      check(/^me: first to main \/ reply( \/ reply)* \/ me: second, queued with a quote \[quotes 1\] \/ reply( \/ reply)*$/.test(order(thread)), 'ii: first, reply, second with its quote card, reply', order(thread));
      await page.click(box);
      await page.keyboard.press('Enter');
      await until(page, 'the third in the thread', () => [...document.querySelectorAll('.thread .msg.user:not(.pending) .bubble')].some((b) => b.textContent.includes('third, still being written')), null, 20000);
      await until(page, 'the last turn to end', idleFn, null, 60000);
      await page.waitForTimeout(1000);
      thread = await page.evaluate(threadFn);
      const third = thread.filter((m) => m.role === 'user').pop();
      const chip = await page.evaluate(() => { const m = [...document.querySelectorAll('.thread .msg.user')].pop(); return [...m.querySelectorAll('[data-action="paste-preview"]')].map((c) => c.textContent); });
      check(third.text === 'third, still being written' && third.quotes.join('|') === 'words quoted for the third message' && chip.length === 1, 'ii: sent, the third message shows its words, its quote card and its pasted text', JSON.stringify({ text: third.text, quotes: third.quotes, chip }));
      const c = await calls(page);
      const end = await snap(page);
      const said = await serverSaid(page, MAIN, end.session);
      check(c.CreateSession.length === 1 && c.SendMessage.length === 3 && said.length === 3 && said[0] === 'first to main' && /^> words quoted for the second message\n\nsecond, queued with a quote$/.test(said[1])
        && said[2].includes('third, still being written') && said[2].includes('> words quoted for the third message') && said[2].includes('END_OF_PASTE CHANGED_AFTER_THE_MOVE'),
        'ii: one conversation asked for, three messages sent, and the stand-in server has each once, with what was beside it', JSON.stringify({ CreateSession: c.CreateSession.length, SendMessage: c.SendMessage.map((a) => a[2]), server: said.map((t) => t.length > 120 ? t.slice(0, 70) + ' … ' + t.slice(-45) : t) }));
      check(!end.chats.includes(MAIN + '|') && !end.drafts.includes(MAIN + '|') && end.page.box === '' && end.page.cards.length === 0 && end.page.chips.length === 0, 'ii: the box is empty and nothing is left under the unnamed draft', JSON.stringify({ chats: end.chats, drafts: end.drafts, box: end.page.box }));
    } catch (e) {
      check(false, 'ii: ran to its end', String(e.stack || e.message).slice(0, 500));
      await page.screenshot({ path: __dirname + '/fail-main2-ii.png' });
      console.log('   state: ' + JSON.stringify(await snap(page).catch((x) => String(x))));
    }
    check(problems(log).length === 0, 'ii: no console error or warning', problems(log).map((l) => l.text.slice(0, 300)).join(' || '));
    printLog(log, 'main assistant, part 2 ii');
    await context.close();
  }

  // --- iii: a second message sent at once (Ctrl+Enter) while the conversation is being made ---
  {
    const { context, page, log } = await open(browser, '?main=1');
    try {
      await until(page, 'the main assistant connected', () => /Connected/.test(document.body.innerText));
      await tap(page, 'CreateSession', 1500);
      await tap(page, 'SendMessage');
      await say(page, 'first to main');
      await say(page, 'second, sent at once', 'Control+Enter');
      const early = await snap(page);
      check(early.session === '' && early.page.rows.length === 0 && early.page.users.length === 2 && early.page.users.every((u) => u.startsWith('(on its way)')), 'iii: with Ctrl+Enter the second does not wait: both are on their way before the conversation exists', JSON.stringify({ session: early.session, rows: early.page.rows, users: early.page.users }));
      await until(page, 'the conversation', async () => (await import('/src/store/index.ts')).getState().session !== '', null, 15000);
      await until(page, 'all turns to end', idleFn, null, 60000);
      await page.waitForTimeout(1200);
      const thread = await page.evaluate(threadFn);
      const mine = thread.filter((m) => m.role === 'user').map((m) => m.text);
      const c = await calls(page);
      const end = await snap(page);
      const said = await serverSaid(page, MAIN, end.session);
      check(c.CreateSession.length === 1 && c.SendMessage.length === 2 && said.slice().sort().join('|') === 'first to main|second, sent at once' && mine.slice().sort().join('|') === 'first to main|second, sent at once' && new Set(c.SendMessage.map((a) => a[1])).size === 1,
        'iii: one conversation was asked for and both messages went into it, each once', JSON.stringify({ CreateSession: c.CreateSession.length, SendMessage: c.SendMessage.map((a) => a[1] + ': ' + a[2]), server: said, thread: order(thread) }));
      check(!end.chats.includes(MAIN + '|') && !end.drafts.includes(MAIN + '|') && end.session === end.mainSession, 'iii: nothing is left under the unnamed draft', JSON.stringify({ chats: end.chats, drafts: end.drafts }));
    } catch (e) {
      check(false, 'iii: ran to its end', String(e.stack || e.message).slice(0, 500));
      await page.screenshot({ path: __dirname + '/fail-main2-iii.png' });
    }
    check(problems(log).length === 0, 'iii: no console error or warning', problems(log).map((l) => l.text.slice(0, 300)).join(' || '));
    printLog(log, 'main assistant, part 2 iii');
    await context.close();
  }

  await browser.close();
  summary();
})();
