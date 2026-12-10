// Check 3, third part: an assistant made the main one the way the page offers it (its row's menu and the
// dialog), and the main assistant's conversation made by Spark (an errand's outcome) while a message is
// being written to it.
const { chromium, open, printLog, problems, check, summary, until, threadFn } = require('./lib');

const MAIN = 'opencode-lor-work';
const OTHER = 'opencode-billing-service';
const box = '.composer textarea';
const say = async (page, text, keys = 'Enter') => { await page.click(box); await page.keyboard.type(text); await page.keyboard.press(keys); };
const idleFn = () => !document.querySelector('.send.stop') && !document.querySelector('.working') && !document.querySelector('.msg.pending') && document.querySelectorAll('.queue-row').length === 0;
const st = (page) => page.evaluate(async () => {
  const s = (await import('/src/store/index.ts')).getState();
  const main = s.agents.find((a) => a.main);
  const draftOf = (k) => (s.drafts[k] ? { text: s.drafts[k].text, quotes: s.drafts[k].quotes || [], pastes: (s.drafts[k].pastes || []).length } : null);
  return {
    view: s.view, agent: s.agent, session: s.session, main: main ? main.name : '', mainSession: main ? main.mainSession : '',
    chats: Object.keys(s.chats).map((k) => k.replace('\n', '|')), drafts: Object.fromEntries(Object.keys(s.drafts).map((k) => [k.replace('\n', '|'), draftOf(k)])),
    errands: s.errands.map((e) => ({ id: e.id, from: e.from, agent: e.agent, session: e.session, state: e.state })),
    sessions: Object.fromEntries(Object.entries(s.sessions).map(([k, v]) => [k, v.list.length])),
    pane: document.querySelector('.pane') ? document.querySelector('.pane').getAttribute('data-pane') || 'assistants' : 'none',
    rail: Object.fromEntries([...document.querySelectorAll('.rail [data-nav]')].map((b) => [b.getAttribute('data-nav'), b.getAttribute('aria-pressed')])),
    box: document.querySelector('.composer textarea') ? document.querySelector('.composer textarea').value : null,
    cards: [...document.querySelectorAll('.composer .quoted-text')].map((e) => e.textContent),
    toasts: [...document.querySelectorAll('.toast')].map((t) => t.textContent),
  };
});
const order = (thread) => thread.map((m) => (m.role === 'user' ? (m.note ? 'SPARK: ' : 'me: ') + m.text.slice(0, 60).replace(/\n/g, ' ') + (m.quotes.length ? ` [quotes ${m.quotes.length}]` : '') : 'reply')).join(' / ');
const serverSaid = (page, agent, session) => page.evaluate(async ([agent, session]) => {
  const tr = await window.go.desktop.App.GetTranscript(agent, session);
  return tr.messages.filter((m) => m.role === 'user').map((m) => m.parts.filter((p) => p.type === 'text').map((p) => p.text).join(''));
}, [agent, session]);
async function dragSelect(page, index) {
  const r = await page.evaluate((index) => {
    const ps = [...document.querySelectorAll('.thread .msg.assistant > .md p')];
    const p = ps[index < 0 ? ps.length + index : index];
    p.scrollIntoView({ block: 'center' });
    const node = document.createTreeWalker(p, NodeFilter.SHOW_TEXT).nextNode();
    const range = document.createRange();
    range.selectNodeContents(node);
    const line = range.getClientRects()[0];
    return { left: line.left, right: line.right, y: line.top + line.height / 2 };
  }, index);
  await page.mouse.move(r.left + 1, r.y);
  await page.mouse.down();
  await page.mouse.move(Math.min(r.right - 1, r.left + 260), r.y, { steps: 8 });
  await page.mouse.up();
  await page.waitForSelector('[data-action="quote-selection"]', { state: 'visible', timeout: 5000 });
  return page.evaluate(() => window.getSelection().toString());
}
const makeMain = async (page, keep) => {
  await page.click('.pane .agent.selected .row-more');
  await page.click('.menu >> text=Make it the main assistant');
  await page.waitForSelector('.modal [data-action="main-confirm"]');
  const dialog = await page.evaluate(() => ({ title: document.querySelector('.modal').getAttribute('aria-label'), choices: [...document.querySelectorAll('.modal .choice')].map((c) => c.innerText.trim() + (c.querySelector('input').checked ? ' (picked)' : '')) }));
  if (keep) await page.click('.modal .choice >> nth=1');
  await page.click('.modal [data-action="main-confirm"]');
  await page.waitForSelector('.modal', { state: 'detached' });
  return dialog;
};
const leaveMain = async (page) => {
  await page.click('.pane[data-pane="main"] .main-row .row-more');
  await page.click('.menu >> text=No longer the main assistant');
  await page.click('.modal [data-action="main-leave-confirm"]');
  await page.waitForSelector('.modal', { state: 'detached' });
};

(async () => {
  const browser = await chromium.launch();
  const only = process.argv[2] || '';

  // --- M3: made the main one from its row's menu, keeping the open conversation; then left; then made again with a new one ---
  if (!only || only === 'M3') {
    const { context, page, log } = await open(browser, '');
    try {
      await until(page, 'the assistant connected', () => /Connected/.test(document.body.innerText));
      let s = await st(page);
      check(!('main' in s.rail), 'M3: with no main assistant the rail has no entry for one', JSON.stringify(s.rail));
      await page.click('.pane .session >> text=Explain the retry middleware');
      await until(page, 'the conversation', () => document.querySelectorAll('.thread .msg.assistant').length > 0);
      s = await st(page);
      const kept = s.session;
      const listedBefore = s.sessions[MAIN];
      const forkBefore = await page.evaluate(() => ({ message: !!document.querySelector('.thread [data-action="message-fork"]'), reply: !!document.querySelector('.thread [data-action="reply-fork"]') }));
      const dialog = await makeMain(page, true);
      await until(page, 'the main assistant', () => !!document.querySelector('.pane[data-pane="main"]'));
      s = await st(page);
      let thread = await page.evaluate(threadFn);
      check(/Make opencode-lor-work the main assistant\?/.test(dialog.title) && dialog.choices.length === 2 && /Explain the retry middleware/.test(dialog.choices[1]), 'M3: the row\'s menu opens the dialog, which offers a new conversation or the open one', JSON.stringify(dialog));
      check(s.main === MAIN && s.mainSession === kept && s.session === kept && s.rail.main === 'true' && s.pane === 'main' && thread.length === 2 && s.toasts.some((t) => /is your main assistant now/.test(t)),
        'M3: confirmed with the open conversation kept, it is the main assistant: rail entry, its own list column, the kept conversation shown', JSON.stringify({ main: s.main, mainSession: s.mainSession, session: s.session, kept, rail: s.rail, pane: s.pane, toasts: s.toasts }) + ' | ' + order(thread));
      const forkAfter = await page.evaluate(() => ({ message: !!document.querySelector('.thread [data-action="message-fork"]'), reply: !!document.querySelector('.thread [data-action="reply-fork"]'), edit: !!document.querySelector('.thread [data-action="message-edit"]') }));
      check(forkBefore.message && forkBefore.reply && !forkAfter.message && !forkAfter.reply && forkAfter.edit, 'M3: the conversation offered copies (fork) before, and offers none as the main assistant\'s; edit stays', JSON.stringify({ before: forkBefore, after: forkAfter }));
      // Quote a reply that was there before, send, and queue one behind it.
      const picked = await dragSelect(page, 0);
      await page.click('[data-action="quote-selection"]');
      await page.waitForTimeout(120);
      await page.keyboard.type('why three times?');
      await page.keyboard.press('Enter');
      await until(page, 'the turn to run', () => !!document.querySelector('.send.stop'));
      await say(page, 'queued behind the quote');
      const rows = await page.evaluate(() => [...document.querySelectorAll('.queue-row .queue-text')].map((r) => r.textContent));
      await until(page, 'all turns to end', idleFn, null, 90000);
      await page.waitForTimeout(1200);
      thread = await page.evaluate(threadFn);
      const tail = thread.slice(2);
      check(rows.join('|') === 'queued behind the quote' && /^me: why three times\? \[quotes 1\] \/ reply( \/ reply)* \/ me: queued behind the quote \/ reply( \/ reply)*$/.test(order(tail)) && tail[0].quotes[0] === picked.replace(/\s+/g, ' ').trim(),
        'M3: in the kept conversation a reply is quoted (card, sent with the message) and a message sent meanwhile waits and then goes', 'picked: ' + JSON.stringify(picked) + ' | rows: ' + rows.join('|') + ' | ' + order(tail));
      // /new says why there is no second conversation.
      await say(page, '/new');
      await page.waitForTimeout(300);
      s = await st(page);
      check(s.session === kept && s.toasts.some((t) => /one conversation/.test(t)), 'M3: /new starts no second conversation and says why', JSON.stringify({ session: s.session, toasts: s.toasts }));
      // Leave.
      await leaveMain(page);
      await until(page, 'the Assistants view', () => !document.querySelector('.pane[data-pane="main"]'));
      await page.waitForTimeout(400);
      s = await st(page);
      const listed = await page.evaluate(() => [...document.querySelectorAll('.pane .agent.selected .session .session-title')].map((n) => n.textContent));
      check(s.main === '' && !('main' in s.rail) && s.pane === 'assistants' && s.agent === MAIN && s.session === kept && listed.length === listedBefore && listed.includes('Explain the retry middleware'),
        'M3: no longer the main one, it is an assistant like the others again, with all its conversations listed and the same one open', JSON.stringify({ main: s.main, rail: s.rail, pane: s.pane, session: s.session, listed, listedBefore, toasts: s.toasts }));
      // Again, with a new conversation.
      const dialog2 = await makeMain(page, false);
      await until(page, 'the main assistant', () => !!document.querySelector('.pane[data-pane="main"]'));
      s = await st(page);
      check(dialog2.choices[0].endsWith('(picked)') && s.main === MAIN && s.mainSession === '' && s.session === '' && s.rail.main === 'true', 'M3: made the main one again with a new conversation: the window shows the empty start, not the old conversation', JSON.stringify({ dialog: dialog2.choices, main: s.main, mainSession: s.mainSession, session: s.session }));
      await say(page, 'a first message in the new one');
      await until(page, 'the conversation', async () => (await import('/src/store/index.ts')).getState().session !== '');
      await until(page, 'the turn to end', idleFn, null, 60000);
      s = await st(page);
      thread = await page.evaluate(threadFn);
      const said = await serverSaid(page, MAIN, s.session);
      const old = await serverSaid(page, MAIN, kept);
      check(s.session !== kept && s.session === s.mainSession && order(thread).startsWith('me: a first message in the new one / reply') && said.join('|') === 'a first message in the new one' && !old.includes('a first message in the new one'),
        'M3: the message made a new conversation for the main assistant and went into it once, not into the old one', JSON.stringify({ session: s.session, kept, server: said, oldHas: old.length }) + ' | ' + order(thread));
    } catch (e) {
      check(false, 'M3: ran to its end', String(e.stack || e.message).slice(0, 600));
      await page.screenshot({ path: __dirname + '/fail-main3-M3.png' });
      console.log('   state: ' + JSON.stringify(await st(page).catch((x) => String(x))));
    }
    check(problems(log).length === 0, 'M3: no console error or warning', problems(log).map((l) => l.text.slice(0, 300)).join(' || '));
    printLog(log, 'main assistant, part 3 M3');
    await context.close();
  }

  // --- M4: Spark makes the main assistant's conversation (an errand's outcome) while a message is being written ---
  // a: the window shows the main assistant then; b: it shows another assistant then.
  for (const flavour of ['a', 'b']) {
    if (only && only !== 'M4' + flavour) continue;
    const { context, page, log } = await open(browser, '?main=1');
    const T = 'M4' + flavour + ': ';
    try {
      await until(page, 'the main assistant connected', () => /Connected/.test(document.body.innerText));
      await say(page, 'hand this over: push the release branch');
      await until(page, 'the errand to wait for the member', () => !!document.querySelector('.thread .errand-waits .errand-ask'), null, 40000);
      await until(page, 'the main assistant\'s turn to end', idleFn, null, 30000);
      let s = await st(page);
      const first = s.mainSession;
      const errand = s.errands[0];
      // The main assistant is left and made the main one again with a new conversation: it has none now, and an errand of its still runs.
      await leaveMain(page);
      await until(page, 'the Assistants view', () => !document.querySelector('.pane[data-pane="main"]'));
      await makeMain(page, false);
      await until(page, 'the main assistant', () => !!document.querySelector('.pane[data-pane="main"]'));
      s = await st(page);
      const cardThere = await page.evaluate(() => !!document.querySelector('.errand-waits'));
      check(s.main === MAIN && s.mainSession === '' && s.session === '' && s.errands[0].state === 'waiting', T + 'the main assistant has no conversation now, and its errand still waits', JSON.stringify({ mainSession: s.mainSession, session: s.session, errand: s.errands[0], cardShown: cardThere }));
      // A message is being written to it: words, and a quote card (given to the store as the Quote button gives it; there is no reply to select yet).
      await page.click(box);
      await page.keyboard.type('being written when Spark makes the conversation');
      await page.evaluate(async () => {
        const store = await import('/src/store/index.ts');
        const g = store.getState();
        const key = store.chatKey(g.agent, g.session);
        store.setDraft(key, { ...(g.drafts[key] || { text: '', files: [] }), quotes: ['a quote beside the draft'] });
      });
      s = await st(page);
      check(s.box === 'being written when Spark makes the conversation' && s.cards.join('|') === 'a quote beside the draft' && !!s.drafts[MAIN + '|'], T + 'the draft is written under the assistant\'s unnamed key', JSON.stringify({ box: s.box, cards: s.cards, drafts: s.drafts }));
      // The errand's assistant is answered in its own conversation, and the errand ends.
      await page.click('.pane[data-pane="main"] .session.errand');
      await until(page, 'the permission asked there', () => !!document.querySelector('.thread .permission[role="alertdialog"]'), null, 15000);
      await page.click('.thread .permission[role="alertdialog"] .btn.primary');
      if (flavour === 'a') await page.click('.rail [data-nav="main"]'); // back on the main assistant before the errand ends
      const back = await st(page);
      console.log('   ' + T + 'right after the answer: ' + JSON.stringify({ agent: back.agent, session: back.session, mainSession: back.mainSession, errand: back.errands[0].state, box: back.box, cards: back.cards }));
      await until(page, 'the errand to end and Spark to make the conversation', async () => { const g = (await import('/src/store/index.ts')).getState(); const m = g.agents.find((a) => a.main); return !!m && m.mainSession !== ''; }, null, 40000);
      const made = await st(page);
      console.log('   ' + T + 'right after Spark made the conversation: ' + JSON.stringify({ agent: made.agent, session: made.session, mainSession: made.mainSession, drafts: made.drafts, chats: made.chats, box: made.box, cards: made.cards }));
      if (flavour === 'a') {
        check(made.agent === MAIN && made.session === made.mainSession && made.mainSession !== first, T + 'the window, on the main assistant, shows the conversation Spark made (a new one)', JSON.stringify({ session: made.session, mainSession: made.mainSession, first }));
        check(made.box === 'being written when Spark makes the conversation' && made.cards.join('|') === 'a quote beside the draft' && !made.drafts[MAIN + '|'] && !!made.drafts[MAIN + '|' + made.mainSession],
          T + 'what was being written followed into it: words and quote card, nothing left under the unnamed key', JSON.stringify({ box: made.box, cards: made.cards, drafts: made.drafts }));
      } else {
        check(made.agent === OTHER, T + 'the window shows the other assistant while Spark makes the conversation', JSON.stringify({ agent: made.agent, session: made.session }));
        await page.waitForTimeout(500);
        await page.click('.rail [data-nav="main"]');
        await until(page, 'the main assistant', async (main) => (await import('/src/store/index.ts')).getState().agent === main, MAIN);
        await page.waitForTimeout(400);
        s = await st(page);
        check(s.session === s.mainSession && s.box === 'being written when Spark makes the conversation' && s.cards.join('|') === 'a quote beside the draft',
          T + 'back on the main assistant, what was being written to it is still in its box', JSON.stringify({ session: s.session, mainSession: s.mainSession, box: s.box, cards: s.cards, drafts: s.drafts }));
      }
      await until(page, 'Spark\'s message', () => !!document.querySelector('.thread .msg.user [data-note]'), null, 30000);
      await until(page, 'the turn to end', idleFn, null, 60000);
      await page.waitForTimeout(800);
      s = await st(page);
      const thread = await page.evaluate(threadFn);
      check(/^SPARK: Errand [0-9a-f]{6} .* \/ reply( \/ reply)*$/.test(order(thread)) && thread[0].note === 'What opencode-billing-service replied' && !thread[0].actions.includes('message-edit') && !thread[0].actions.includes('message-fork'),
        T + 'the new conversation begins with Spark\'s message (reply folded under it, no edit, no fork) and the main assistant\'s reply', order(thread) + ' | buttons: ' + JSON.stringify(thread[0] && thread[0].actionTitles));
      if (flavour === 'b') {
        // Where the draft went: is it anywhere the member can get to?
        await leaveMain(page);
        await until(page, 'the Assistants view', () => !document.querySelector('.pane[data-pane="main"]'));
        await page.click('.pane .side-new');
        await page.waitForTimeout(400);
        const found = await st(page);
        console.log('   ' + T + 'after the assistant is no longer the main one, on its New chat: ' + JSON.stringify({ agent: found.agent, session: found.session, box: found.box, cards: found.cards }));
      }
      if (flavour === 'a') {
        check(s.box === 'being written when Spark makes the conversation' && s.cards.join('|') === 'a quote beside the draft', T + 'the draft is still in the box after that turn', JSON.stringify({ box: s.box, cards: s.cards }));
        await page.click(box);
        await page.keyboard.press('Enter');
        await until(page, 'the draft sent', () => [...document.querySelectorAll('.thread .msg.user:not(.pending) .bubble')].some((b) => b.textContent.includes('being written when Spark')), null, 20000);
        await until(page, 'the turn to end', idleFn, null, 60000);
        const said = await serverSaid(page, MAIN, s.mainSession);
        check(said.length === 2 && said[1] === '> a quote beside the draft\n\nbeing written when Spark makes the conversation', T + 'sent, it goes into that conversation once, with its quote', JSON.stringify(said.map((t) => t.slice(0, 90))));
      }
    } catch (e) {
      check(false, T + 'ran to its end', String(e.stack || e.message).slice(0, 600));
      await page.screenshot({ path: __dirname + '/fail-main3-M4' + flavour + '.png' });
      console.log('   state: ' + JSON.stringify(await st(page).catch((x) => String(x))));
    }
    check(problems(log).length === 0, T + 'no console error or warning', problems(log).map((l) => l.text.slice(0, 300)).join(' || '));
    printLog(log, 'main assistant, part 3 M4' + flavour);
    await context.close();
  }

  await browser.close();
  summary();
})();
