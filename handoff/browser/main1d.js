// Check 3, first part: the main assistant of the stand-in (?main=1), driven with real keys and clicks.
const { chromium, open, printLog, problems, check, summary, until, threadFn } = require('./lib');

const MAIN = 'opencode-lor-work';
const OTHER = 'opencode-billing-service';
const box = '.composer textarea';
const say = async (page, text, keys = 'Enter') => { await page.click(box); await page.keyboard.type(text); await page.keyboard.press(keys); };
const idleFn = () => !document.querySelector('.send.stop') && !document.querySelector('.working') && !document.querySelector('.msg.pending') && document.querySelectorAll('.queue-row').length === 0;
const st = (page) => page.evaluate(async () => {
  const s = (await import('/src/store/index.ts')).getState();
  const main = s.agents.find((a) => a.main);
  return {
    view: s.view, agent: s.agent, session: s.session, main: main ? main.name : '', mainSession: main ? main.mainSession : '',
    chats: Object.keys(s.chats).map((k) => k.replace('\n', '|')), drafts: Object.keys(s.drafts).map((k) => k.replace('\n', '|')),
    errands: s.errands.map((e) => ({ id: e.id, from: e.from, agent: e.agent, session: e.session, title: e.title, state: e.state })),
    pane: document.querySelector('.pane') ? document.querySelector('.pane').getAttribute('data-pane') || 'assistants' : 'none',
    rail: Object.fromEntries([...document.querySelectorAll('.rail [data-nav]')].map((b) => [b.getAttribute('data-nav'), b.getAttribute('aria-pressed')])),
  };
});
const serverSaid = (page, agent, session) => page.evaluate(async ([agent, session]) => {
  const tr = await window.go.desktop.App.GetTranscript(agent, session);
  return tr.messages.filter((m) => m.role === 'user').map((m) => ({ text: m.parts.filter((p) => p.type === 'text').map((p) => p.text).join(''), note: (m.parts.find((p) => p.type === 'note') || {}).title || '' }));
}, [agent, session]);
const order = (thread) => thread.map((m) => (m.role === 'user' ? (m.note ? 'SPARK: ' : 'me: ') + m.text.slice(0, 60).replace(/\n/g, ' ') + (m.quotes.length ? ` [quotes ${m.quotes.length}]` : '') : 'reply')).join(' / ');

/** Selects words of a reply with the pointer, as a member does: the first line of a paragraph. */
async function dragSelect(page, index) {
  const r = await page.evaluate((index) => {
    const ps = [...document.querySelectorAll('.thread .msg.assistant > .md p')];
    const p = ps[index < 0 ? ps.length + index : index];
    p.scrollIntoView({ block: 'center' });
    const node = document.createTreeWalker(p, NodeFilter.SHOW_TEXT).nextNode();
    const range = document.createRange();
    range.selectNodeContents(node);
    const line = range.getClientRects()[0];
    return { left: line.left, right: line.right, y: line.top + line.height / 2, text: p.textContent };
  }, index);
  await page.mouse.move(r.left + 1, r.y);
  await page.mouse.down();
  await page.mouse.move(Math.min(r.right - 1, r.left + 260), r.y, { steps: 8 });
  await page.mouse.up();
  // Round 9: on a miss, what was selected and where the drag went, before the error goes on.
  try { await page.waitForSelector('[data-action="quote-selection"]', { state: 'visible', timeout: 5000 }); } catch (e) {
    const seen = await page.evaluate(() => { const sel = window.getSelection(); const q = document.querySelector('[data-action="quote-selection"]'); const th = document.querySelector('.thread'); return { selected: sel.toString().slice(0, 80), anchorIn: sel.anchorNode ? (sel.anchorNode.parentElement || {}).className : null, quoteButton: q ? { shown: !!(q.offsetWidth || q.offsetHeight) } : null, scrollTop: th ? Math.round(th.scrollTop) : null, running: !!document.querySelector('.send.stop') }; });
    console.log('   round 9, the drag missed: ' + JSON.stringify({ target: r, ...seen }));
    await page.screenshot({ path: `${__dirname}/r9-main1-miss-${process.env.TAG || ''}${Date.now()}.png` });
    throw e;
  }
  return page.evaluate(() => window.getSelection().toString());
}

(async () => {
  const browser = await chromium.launch();
  const { context, page, log } = await open(browser, '?main=1');
  const shot = (name) => page.screenshot({ path: `${__dirname}/${name}.png` });
  try {
    // --- the rail's entry ---
    await until(page, 'the main assistant connected', () => /Connected/.test(document.body.innerText));
    let s = await st(page);
    check(s.rail.main === 'true' && s.pane === 'main' && s.agent === MAIN && s.session === '', 'the page starts on the main assistant: the rail has its entry, pressed, and the list column is its own', JSON.stringify({ rail: s.rail, pane: s.pane, agent: s.agent, session: s.session, mainSession: s.mainSession }));
    await page.click('.rail [data-nav="agents"]');
    await until(page, 'the Assistants view', () => !document.querySelector('.pane[data-pane="main"]'));
    s = await st(page);
    const listed = await page.evaluate(() => [...document.querySelectorAll('.pane .agent .agent-name')].map((n) => n.textContent));
    check(s.agent === OTHER && s.rail.main === 'false' && s.rail.agents === 'true' && !listed.includes(MAIN), 'Assistants shows the other assistants, without the main one', JSON.stringify({ agent: s.agent, rail: s.rail, listed }));
    await page.click('.rail [data-nav="main"]');
    await until(page, 'the main assistant again', () => !!document.querySelector('.pane[data-pane="main"]'));
    s = await st(page);
    check(s.agent === MAIN && s.session === '' && s.rail.main === 'true', 'the rail\'s entry opens the main assistant (no conversation yet)', JSON.stringify({ agent: s.agent, session: s.session, rail: s.rail }));

    // --- a first message: the conversation is made ---
    await say(page, 'hello main assistant');
    await until(page, 'the conversation', async () => (await import('/src/store/index.ts')).getState().session !== '');
    await until(page, 'the turn to end', idleFn, null, 60000);
    s = await st(page);
    let thread = await page.evaluate(threadFn);
    check(s.session && s.session === s.mainSession && !s.chats.includes(MAIN + '|') && thread.filter((m) => m.role === 'user').length === 1 && thread.some((m) => m.role === 'assistant'),
      'a first message makes the main assistant\'s one conversation and is answered', JSON.stringify({ session: s.session, mainSession: s.mainSession, chats: s.chats }) + ' | ' + order(thread));
    const mainSession = s.session;
    const own = thread.find((m) => m.role === 'user');
    check(own.actions.includes('message-edit') && !own.actions.includes('message-fork'), 'the member\'s own message there can be changed, and offers no copy (fork)', 'buttons: ' + JSON.stringify(own.actionTitles) + ' actions: ' + JSON.stringify(own.actions));
    const replyActions = await page.evaluate(() => [...document.querySelectorAll('.thread [data-action="reply-fork"], .thread [data-action="regenerate"]')].map((b) => b.getAttribute('data-action')));
    console.log('   reply buttons in the main conversation: ' + JSON.stringify(replyActions));

    // --- work handed over ---
    await say(page, 'please hand this over: look at why the nightly export loses an hour');
    await until(page, 'the errand in the list', () => !!document.querySelector('.pane[data-pane="main"] .session.errand'), null, 30000);
    const seen = [];
    const errandRow = () => page.evaluate(() => { const r = document.querySelector('.pane[data-pane="main"] .session.errand'); return r ? { id: r.getAttribute('data-errand'), state: r.getAttribute('data-state'), text: r.innerText.replace(/\n/g, ' | '), title: r.getAttribute('title'), group: r.previousElementSibling ? r.previousElementSibling.textContent : '' } : null; });
    const t0 = Date.now();
    let row;
    while (Date.now() - t0 < 60000) {
      row = await errandRow();
      if (row && seen[seen.length - 1] !== row.state) seen.push(row.state);
      if (row && row.state === 'done') break;
      await page.waitForTimeout(100);
    }
    check(row && row.state === 'done' && seen.includes('working'), 'the errand shows in the list column and goes from working to done', 'states seen: ' + seen.join(' > ') + ' | row: ' + JSON.stringify(row));
    await until(page, 'Spark\'s message with the reply folded under it', () => !!document.querySelector('.thread .msg.user [data-note]'), null, 30000);
    await until(page, 'the turn to end', idleFn, null, 60000);
    thread = await page.evaluate(threadFn);
    const spark = thread.find((m) => m.note);
    check(!!spark && /^Errand [0-9a-f]{6} “.*” is done: opencode-billing-service has replied\./.test(spark.text) && /\(Sent by Spark for the assistant “opencode-billing-service”\.\)/.test(spark.text),
      'the errand\'s outcome arrives as Spark\'s message', spark ? JSON.stringify(spark.text) : 'no message with a note');
    check(spark && spark.note === 'What opencode-billing-service replied', 'it has the reply under it as a note part', 'data-note: ' + (spark && spark.note));
    const folded = await page.evaluate(() => { const n = document.querySelector('.thread .msg.user [data-note]'); return { expanded: n.querySelector('.msg-skill-head').getAttribute('aria-expanded'), text: !!n.querySelector('.msg-skill-text') }; });
    await page.click('.thread .msg.user [data-note] [data-action="message-note"]');
    const unfolded = await page.evaluate(() => { const n = document.querySelector('.thread .msg.user [data-note]'); return { expanded: n.querySelector('.msg-skill-head').getAttribute('aria-expanded'), text: n.querySelector('.msg-skill-text') ? n.querySelector('.msg-skill-text').innerText.slice(0, 120).replace(/\n/g, ' ') : '' }; });
    check(folded.expanded === 'false' && !folded.text && unfolded.expanded === 'true' && /你问的是/.test(unfolded.text), 'the note is folded, and a click unfolds what the other assistant replied', JSON.stringify({ folded, unfolded }));
    await page.click('.thread .msg.user [data-note] [data-action="message-note"]');
    check(spark && !spark.actions.includes('message-edit') && !spark.actions.includes('message-fork'), 'Spark\'s message offers no edit and no fork button', 'its buttons: ' + JSON.stringify(spark && spark.actionTitles) + ' data-actions: ' + JSON.stringify(spark && spark.actions));
    const lastReply = await page.evaluate(() => { const r = [...document.querySelectorAll('.thread .msg.assistant > .md')].pop(); return r ? r.innerText.slice(0, 80) : ''; });
    check(/opencode-billing-service/.test(lastReply), 'the main assistant then tells the member', JSON.stringify(lastReply));
    const o1 = order(thread);
    check(/^me: hello main assistant \/ reply( \/ reply)* \/ me: please hand this over.* \/ reply( \/ reply)* \/ SPARK: Errand .* \/ reply( \/ reply)*$/.test(o1), 'the thread is in order: message, reply, hand-over, reply, Spark\'s message, reply', o1);

    // --- opening the errand ---
    s = await st(page);
    const errand = s.errands[0];
    await page.click('.pane[data-pane="main"] .session.errand');
    await until(page, 'the other assistant\'s conversation', async (other) => (await import('/src/store/index.ts')).getState().agent === other, OTHER);
    await until(page, 'its messages', () => document.querySelectorAll('.thread .msg.assistant').length > 0, null, 15000);
    s = await st(page);
    const there = await page.evaluate(threadFn);
    const head = await page.evaluate(() => (document.querySelector('.chat-head, .head, header') || document.body).innerText.slice(0, 160).replace(/\n/g, ' | '));
    check(s.agent === OTHER && s.session === errand.session && s.pane === 'assistants' && s.rail.main === 'false' && s.rail.agents === 'true',
      'opening the errand goes to the other assistant\'s conversation', JSON.stringify({ agent: s.agent, session: s.session, errandSession: errand.session, pane: s.pane, rail: s.rail }) + ' | head: ' + head);
    check(there.length >= 2 && /look at why the nightly export loses an hour/.test(there[0].text) && /Sent by the member's main assistant “opencode-lor-work”/.test(there[0].text) && there.some((m) => m.role === 'assistant'),
      'that conversation has the brief and the reply', order(there));
    const openRow = await page.evaluate(() => { const r = document.querySelector('.pane .session.open'); return r ? r.innerText.replace(/\n/g, ' | ') : ''; });
    console.log('   the conversation open in the other assistant\'s list: ' + JSON.stringify(openRow));
    await page.click('.rail [data-nav="main"]');
    await until(page, 'the main assistant again', async (main) => (await import('/src/store/index.ts')).getState().agent === main, MAIN);
    await until(page, 'its thread', () => document.querySelectorAll('.thread .msg').length > 0);
    s = await st(page);
    const back = await page.evaluate(threadFn);
    check(s.session === mainSession && order(back) === o1, 'back on the main assistant its conversation is as it was', JSON.stringify({ session: s.session }) + ' | ' + order(back));

    // --- quoting a reply there (the new quote card) ---
    const picked = await dragSelect(page, 0);
    await page.click('[data-action="quote-selection"]');
    await page.waitForTimeout(150);
    let comp = await page.evaluate(() => ({ cards: [...document.querySelectorAll('.composer .quoted-text')].map((e) => e.textContent), box: document.querySelector('.composer textarea').value, focus: document.activeElement === document.querySelector('.composer textarea'), button: !!document.querySelector('[data-action="quote-selection"]') }));
    check(picked.trim().length > 0 && comp.cards.length === 1 && comp.cards[0] === picked.replace(/\s+/g, ' ').trim() && comp.box === '' && comp.focus && !comp.button,
      'words selected in a reply with the pointer are quoted as a card above the box, which stays empty and has the keys', JSON.stringify({ picked, ...comp }));
    const usersBefore = back.filter((m) => m.role === 'user').length;
    await page.keyboard.type('what does this part mean?');
    await page.keyboard.press('Enter');
    await until(page, 'the message with its quote', (n) => document.querySelectorAll('.thread .msg.user:not(.pending)').length === n + 1, usersBefore, 20000);
    thread = await page.evaluate(threadFn);
    const quoted = thread.filter((m) => m.role === 'user').pop();
    check(quoted.text === 'what does this part mean?' && quoted.quotes.length === 1 && quoted.quotes[0] === picked.replace(/\s+/g, ' ').trim(), 'the sent message shows the quotation as a card of its own beside its words', JSON.stringify({ text: quoted.text, quotes: quoted.quotes }));
    comp = await page.evaluate(() => ({ cards: document.querySelectorAll('.composer .quoted-text').length, box: document.querySelector('.composer textarea').value }));
    check(comp.cards === 0 && comp.box === '', 'the card left the box with the message', JSON.stringify(comp));
    await until(page, 'the turn to end', idleFn, null, 60000);

    // --- a message sent while a turn runs waits, then goes (the new queue) ---
    await say(page, 'tell me something more');
    await until(page, 'the turn to run', () => !!document.querySelector('.send.stop'));
    await say(page, 'queued in main one');
    const picked2 = await dragSelect(page, 0);
    await page.click('[data-action="quote-selection"]');
    await page.waitForTimeout(100);
    await page.keyboard.type('queued in main two, with a quote');
    await page.keyboard.press('Enter');
    const q = await page.evaluate(() => ({ rows: [...document.querySelectorAll('.queue-row')].map((r) => ({ text: r.querySelector('.queue-text').textContent, beside: [...r.querySelectorAll('.queue-beside')].map((b) => b.textContent + ' (' + b.getAttribute('title') + ')') })), running: !!document.querySelector('.send.stop'), box: document.querySelector('.composer textarea').value, cards: document.querySelectorAll('.composer .quoted-text').length, head: (document.querySelector('.queue-head') || {}).textContent }));
    check(q.rows.length === 2 && q.rows[0].text === 'queued in main one' && q.rows[1].text === 'queued in main two, with a quote' && q.rows[1].beside.length === 1 && q.running && q.box === '' && q.cards === 0,
      'two messages sent while the main assistant answers wait above the box, the second with its quote', JSON.stringify(q));
    thread = await page.evaluate(threadFn);
    check(!thread.some((m) => /queued in main/.test(m.text)), 'neither is in the thread while the turn runs', order(thread.slice(-4)));
    await until(page, 'the first to go', () => [...document.querySelectorAll('.thread .msg.user .bubble')].some((b) => b.textContent.includes('queued in main one')), null, 60000);
    const mid = await page.evaluate(() => [...document.querySelectorAll('.queue-row .queue-text')].map((r) => r.textContent));
    check(mid.join('|') === 'queued in main two, with a quote', 'when the turn ended the first went by itself and the second still waits', 'rows: ' + mid.join(' | '));
    await until(page, 'the second to go', () => [...document.querySelectorAll('.thread .msg.user .bubble')].some((b) => b.textContent.includes('queued in main two')), null, 60000);
    await until(page, 'all turns to end', idleFn, null, 60000);
    await page.waitForTimeout(1200);
    thread = await page.evaluate(threadFn);
    const tail = thread.slice(thread.findIndex((m) => m.text === 'tell me something more'));
    const o2 = order(tail);
    check(/^me: tell me something more \/ reply( \/ reply)* \/ me: queued in main one \/ reply( \/ reply)* \/ me: queued in main two, with a quote \[quotes 1\] \/ reply( \/ reply)*$/.test(o2), 'they went in the order they waited, each after a reply, the second with its quote card', o2);
    const two = tail.find((m) => /queued in main two/.test(m.text));
    check(two && two.quotes[0] === picked2.replace(/\s+/g, ' ').trim(), 'the quote that waited with the message is the words that were selected', JSON.stringify({ quotes: two && two.quotes, picked2 }));

    // --- an errand that waits for the member ---
    await say(page, 'hand this over: push the release branch');
    await until(page, 'the card of the errand that waits', () => !!document.querySelector('.thread .errand-waits'), null, 40000);
    const card = await page.evaluate(() => { const c = document.querySelector('.thread .errand-waits'); return { errand: c.getAttribute('data-errand'), text: c.innerText.replace(/\n+/g, ' | '), buttons: [...c.querySelectorAll('button')].map((b) => b.textContent.trim()) }; });
    await until(page, 'what it asks, on the card', () => !!document.querySelector('.thread .errand-waits .errand-ask'), null, 10000).catch(() => null);
    const card2 = await page.evaluate(() => { const c = document.querySelector('.thread .errand-waits'); return { text: c.innerText.replace(/\n+/g, ' | '), buttons: [...c.querySelectorAll('button')].map((b) => b.textContent.trim()) }; });
    s = await st(page);
    const waitingRow = await page.evaluate((id) => { const r = document.querySelector(`.pane[data-pane="main"] .session.errand[data-errand="${id}"]`); return r ? r.getAttribute('data-state') : null; }, card.errand);
    check(/opencode-billing-service waits for your answer/.test(card2.text) && /git push origin HEAD/.test(card2.text) && card2.buttons.includes('Allow once') && card2.buttons.includes('Open its conversation') && waitingRow === 'waiting',
      'an errand whose assistant asks for a permission shows a card in the main conversation, and waits in the list', JSON.stringify({ card: card2, row: waitingRow }));
    await page.click('.thread .errand-waits >> text=Open its conversation');
    await until(page, 'the other assistant\'s conversation', async (other) => (await import('/src/store/index.ts')).getState().agent === other, OTHER);
    await until(page, 'the permission asked there', () => !!document.querySelector('.thread .permission[role="alertdialog"]'), null, 10000);
    s = await st(page);
    const e2 = s.errands.find((e) => e.id === card.errand);
    check(s.agent === OTHER && s.session === e2.session, 'the card\'s button opens the errand\'s conversation, where the permission is asked', JSON.stringify({ agent: s.agent, session: s.session, errandSession: e2.session }));
    await page.click('.rail [data-nav="main"]');
    await until(page, 'the card again', () => !!document.querySelector('.thread .errand-waits .errand-ask'), null, 10000);
    await page.click('.thread .errand-waits .errand-ask .btn.primary');
    await until(page, 'the second outcome', () => document.querySelectorAll('.thread .msg.user [data-note]').length === 2, null, 60000);
    await until(page, 'all turns to end', idleFn, null, 60000);
    await page.waitForTimeout(1000);
    thread = await page.evaluate(threadFn);
    const sparks = thread.filter((m) => m.note);
    check(sparks.length === 2 && sparks.every((m) => !m.actions.includes('message-edit') && !m.actions.includes('message-fork')) && !(await page.evaluate(() => !!document.querySelector('.thread .errand-waits'))),
      'answered from the card, the errand goes on and its outcome arrives as Spark\'s second message; the card is gone', order(thread.slice(-4)) + ' | buttons: ' + JSON.stringify(sparks.map((m) => m.actions)));
    const mineHere = thread.filter((m) => m.role === 'user' && !m.note);
    check(mineHere.every((m) => m.actions.includes('message-edit') && !m.actions.includes('message-fork')), 'every message of the member in the main conversation has edit and none has fork', JSON.stringify(mineHere.map((m) => m.actions)));
    const rows = await page.evaluate(() => [...document.querySelectorAll('.pane[data-pane="main"] .session.errand')].map((r) => r.getAttribute('data-state') + ': ' + r.innerText.replace(/\n/g, ' | ')));
    console.log('   errands in the list at the end: ' + JSON.stringify(rows));

    // --- nothing lost, nothing twice ---
    const said = await serverSaid(page, MAIN, mainSession);
    const texts = said.map((m) => m.text);
    const expectMine = ['hello main assistant', 'please hand this over: look at why the nightly export loses an hour', 'what does this part mean?', 'tell me something more', 'queued in main one', 'queued in main two, with a quote', 'hand this over: push the release branch'];
    const counts = expectMine.map((w) => said.filter((m) => !m.note && m.text.includes(w)).length); // Spark's own messages name an errand by the words that were handed over
    check(counts.every((n) => n === 1) && said.filter((m) => m.note).length === 2 && said.length === 9, 'the stand-in server has each of the member\'s seven messages once and Spark\'s two', 'counts: ' + counts.join(',') + ' | total user messages: ' + said.length + ' | with a note: ' + said.filter((m) => m.note).length);
    console.log('   as sent, the message with a quote: ' + JSON.stringify(texts.find((t) => t.includes('what does this part mean?'))));
    s = await st(page);
    check(s.mainSession === mainSession && !s.chats.includes(MAIN + '|') && !s.drafts.includes(MAIN + '|'), 'the main assistant still has its one conversation, and nothing is left under the unnamed draft', JSON.stringify({ mainSession: s.mainSession, chats: s.chats, drafts: s.drafts }));
    const toasts = await page.evaluate(() => [...document.querySelectorAll('.toast')].map((t) => t.textContent));
    console.log('   toasts on the page at the end: ' + JSON.stringify(toasts));
  } catch (e) {
    check(false, 'ran to its end', String(e.stack || e.message).slice(0, 600));
    await shot('fail-main1');
    console.log('   page text: ' + (await page.evaluate(() => document.body.innerText.slice(0, 1500).replace(/\n/g, ' / '))));
  }
  check(problems(log).length === 0, 'no console error or warning', problems(log).map((l) => l.text.slice(0, 300)).join(' || '));
  printLog(log, 'main assistant, part 1');
  await context.close();
  await browser.close();
  summary();
})();
