// Second round: tries to break the reworked moveDraft (frontend/src/store/chats.ts) and onMain
// (frontend/src/store/main.ts). Cases, each on a page loaded anew; run one with `node main6.js <case>`:
//  a1  made the main one keeping the open conversation, whose box holds something, while the unnamed draft holds something too
//  a2  the same with the kept conversation's box empty: undo and redo after the move
//  b1  the kept conversation holds a message of Spark's
//  b2  Spark's message is in the page's copy of the conversation before the page is told the conversation was made
//      (the stand-in's main:changed held back), while a first message is on its way and another waits  [b2 late, b2 early]
//  b3  the same in the stand-in's own order
//  d   what waits under the unnamed key moves into a conversation that has its own messages waiting
//  e   Apps > "Keep working on it" hands words to the main assistant
//  f1  Spark makes the conversation while the window shows the main assistant's empty start, nothing written
//  f2  ... while the window shows Scheduled
//  f3  ... while the window shows another assistant, with a draft (words, quote, pasted text): undo after
const { chromium, open, printLog, problems, check, summary, until, threadFn } = require('./lib');

const MAIN = 'opencode-lor-work';
const OTHER = 'opencode-billing-service';
const KEPT = 'Explain the retry middleware';
const box = '.composer textarea';
const say = async (page, text, keys = 'Enter') => { await page.click(box); await page.keyboard.type(text); await page.keyboard.press(keys); };
const idleFn = () => !document.querySelector('.send.stop') && !document.querySelector('.working') && !document.querySelector('.msg.pending') && document.querySelectorAll('.queue-row').length === 0;
const st = (page) => page.evaluate(async () => {
  const s = (await import('/src/store/index.ts')).getState();
  const main = s.agents.find((a) => a.main);
  const draftOf = (k) => (s.drafts[k] ? { text: s.drafts[k].text, quotes: s.drafts[k].quotes || [], pastes: (s.drafts[k].pastes || []).map((p) => p.name + ':' + p.content.slice(0, 3) + ':' + p.content.length) } : null);
  const chat = s.chats[s.agent + '\n' + s.session];
  return {
    view: s.view, agent: s.agent, session: s.session, main: main ? main.name : '', mainSession: main ? main.mainSession : '',
    chats: Object.keys(s.chats).map((k) => k.replace('\n', '|')), drafts: Object.fromEntries(Object.keys(s.drafts).map((k) => [k.replace('\n', '|'), draftOf(k)])),
    store: chat ? { pending: chat.pending.map((p) => p.text.slice(0, 30) + (p.error ? ' (error)' : '')), queue: chat.queue.map((q) => q.text), busy: chat.busy, live: chat.live, messages: chat.messages.length } : null,
    errands: s.errands.map((e) => ({ id: e.id, agent: e.agent, session: e.session, state: e.state })),
    pane: document.querySelector('.pane') ? document.querySelector('.pane').getAttribute('data-pane') || 'assistants' : 'none',
    box: document.querySelector('.composer textarea') ? document.querySelector('.composer textarea').value : null,
    cards: [...document.querySelectorAll('.composer .quoted-text')].map((e) => e.textContent),
    chips: [...document.querySelectorAll('.composer [data-action="paste-preview"]')].map((e) => e.textContent),
    rows: [...document.querySelectorAll('.queue-row .queue-text')].map((r) => r.textContent),
    users: [...document.querySelectorAll('.thread .msg.user')].map((m) => (m.classList.contains('pending') ? '(on its way) ' : '') + (m.querySelector('[data-note]') ? 'SPARK ' : '') + m.querySelector('.bubble').textContent.trim().slice(0, 34)),
    toasts: [...document.querySelectorAll('.toast')].map((t) => t.textContent),
    notice: document.querySelector('.thread .notice') ? document.querySelector('.thread .notice').innerText.slice(0, 60) : '',
  };
});
const order = (thread) => thread.map((m) => (m.role === 'user' ? (m.note ? 'SPARK: ' : 'me: ') + m.text.slice(0, 44).replace(/\n/g, ' ') + (m.quotes.length ? ` [quotes ${m.quotes.length}]` : '') : 'reply')).join(' / ');
const serverSaid = (page, agent, session) => page.evaluate(async ([agent, session]) => {
  const tr = await window.go.desktop.App.GetTranscript(agent, session);
  return tr.messages.filter((m) => m.role === 'user').map((m) => ({ text: m.parts.filter((p) => p.type === 'text').map((p) => p.text).join(''), note: !!m.parts.find((p) => p.type === 'note') }));
}, [agent, session]);
const tap = (page, method, delay = 0) => page.evaluate(([method, delay]) => {
  const app = window.go.desktop.App;
  const real = app[method].bind(app);
  window.__calls = window.__calls || {};
  window.__calls[method] = [];
  app[method] = async (...args) => { window.__calls[method].push(args.map((a) => (typeof a === 'string' ? a.slice(0, 60) : a))); if (delay) await new Promise((r) => setTimeout(r, delay)); return real(...args); };
}, [method, delay]);
const calls = (page) => page.evaluate(() => window.__calls);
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
  await page.mouse.move(Math.min(r.right - 1, r.left + 200), r.y, { steps: 8 });
  await page.mouse.up();
  await page.waitForSelector('[data-action="quote-selection"]', { state: 'visible', timeout: 5000 });
  return page.evaluate(() => window.getSelection().toString());
}
const makeMain = async (page, keep) => {
  await page.click('.pane .agent.selected .row-more');
  await page.click('.menu >> text=Make it the main assistant');
  await page.waitForSelector('.modal [data-action="main-confirm"]');
  const choices = await page.evaluate(() => [...document.querySelectorAll('.modal .choice')].map((c) => c.innerText.trim()));
  if (keep) await page.click('.modal .choice >> nth=1');
  await page.click('.modal [data-action="main-confirm"]');
  await page.waitForSelector('.modal', { state: 'detached' });
  return choices;
};
const leaveMain = async (page) => {
  await page.click('.pane[data-pane="main"] .main-row .row-more');
  await page.click('.menu >> text=No longer the main assistant');
  await page.click('.modal [data-action="main-leave-confirm"]');
  await page.waitForSelector('.modal', { state: 'detached' });
  await until(page, 'the Assistants view', () => !document.querySelector('.pane[data-pane="main"]'));
};
/** A quote card for a draft that has no reply to select from: given to the store as the page's Quote button gives it. */
const storeQuote = (page, words) => page.evaluate(async (words) => {
  const store = await import('/src/store/index.ts');
  const s = store.getState();
  const key = store.chatKey(s.agent, s.session);
  const d = s.drafts[key] || { text: '', files: [] };
  store.setDraft(key, { ...d, quotes: [...(d.quotes || []), words] });
}, words);
/** A long text pasted into the box, as tools/smoke/pasted-text.js pastes one. */
const paste = (page, letter) => page.evaluate((letter) => {
  const data = new DataTransfer();
  data.setData('text/plain', letter.repeat(3) + '\n' + letter.repeat(11000));
  document.querySelector('.composer textarea').dispatchEvent(new ClipboardEvent('paste', { clipboardData: data, bubbles: true, cancelable: true }));
}, letter);
const trace = (page) => page.evaluate(() => {
  window.__trace = [];
  const t0 = performance.now();
  window.__tracer = setInterval(() => {
    const users = [...document.querySelectorAll('.thread .msg.user')].map((m) => (m.classList.contains('pending') ? '(on its way) ' : '') + (m.querySelector('[data-note]') ? 'SPARK' : m.querySelector('.bubble').textContent.trim().slice(0, 22)));
    const rows = [...document.querySelectorAll('.queue-row .queue-text')].map((r) => r.textContent);
    const snap = 'thread: ' + (users.join(' | ') || '-') + '   waiting: ' + (rows.join(' | ') || '-');
    const last = window.__trace[window.__trace.length - 1];
    if (!last || last.snap !== snap) window.__trace.push({ t: Math.round((performance.now() - t0) / 100) / 10, snap });
  }, 60);
});
const traced = async (page) => (await page.evaluate(() => { clearInterval(window.__tracer); return window.__trace; })).map((x) => `      +${x.t}s  ${x.snap}`).join('\n');
/** The main assistant with no conversation and an errand of its that waits for a permission; gives the errand. */
async function mainWithoutConversationAndAWaitingErrand(page) {
  await until(page, 'the main assistant connected', () => /Connected/.test(document.body.innerText));
  await say(page, 'hand this over: push the release branch');
  await until(page, 'the errand to wait for the member', () => !!document.querySelector('.thread .errand-waits .errand-ask'), null, 40000);
  await until(page, 'the main assistant\'s turn to end', idleFn, null, 30000);
  const first = (await st(page)).mainSession;
  await leaveMain(page);
  await makeMain(page, false);
  await until(page, 'the main assistant', () => !!document.querySelector('.pane[data-pane="main"]'));
  const s = await st(page);
  if (s.mainSession !== '' || s.session !== '' || s.errands[0].state !== 'waiting') throw new Error('setup: ' + JSON.stringify({ mainSession: s.mainSession, session: s.session, errand: s.errands[0] }));
  return { errand: s.errands[0], first };
}
/** Answers the errand's permission as another window of Spark would: through the stand-in, not through this page. */
const allowElsewhere = (page, errand) => page.evaluate(async ([agent, session]) => {
  const app = window.go.desktop.App;
  const tr = await app.GetTranscript(agent, session);
  await app.ReplyPermission(agent, tr.permissions[0].id, 'once');
}, [errand.agent, errand.session]);
const mainSessionOnServer = (page) => page.evaluate(async (main) => ((await window.go.desktop.App.ListAgents()).agents.find((a) => a.name === main) || {}).mainSession || '', MAIN);

const cases = {};

cases.a1 = async (page, T) => {
  await until(page, 'the assistant connected', () => /Connected/.test(document.body.innerText));
  await tap(page, 'SendMessage');
  await tap(page, 'CreateSession');
  // The unnamed draft (New chat): words, a quote card, a pasted text.
  await page.click(box);
  await page.keyboard.type('words of the new chat');
  await storeQuote(page, 'quote of the new chat');
  await paste(page, 'N');
  // The kept conversation's own box: words, a quote card (by the pointer), a pasted text.
  await page.click(`.pane .session >> text=${KEPT}`);
  await until(page, 'the conversation', () => document.querySelectorAll('.thread .msg.assistant').length > 0);
  await page.click(box);
  await page.keyboard.type('words of the kept one');
  const picked = (await dragSelect(page, 0)).replace(/\s+/g, ' ').trim();
  await page.click('[data-action="quote-selection"]');
  await paste(page, 'K');
  await page.waitForTimeout(200);
  let s = await st(page);
  const kept = s.session;
  console.log('   ' + T + 'before: ' + JSON.stringify(s.drafts));
  const threadBefore = order(await page.evaluate(threadFn));
  await makeMain(page, true);
  await until(page, 'the main assistant', () => !!document.querySelector('.pane[data-pane="main"]'));
  await page.waitForTimeout(300);
  s = await st(page);
  console.log('   ' + T + 'after: ' + JSON.stringify({ session: s.session, mainSession: s.mainSession, box: s.box, cards: s.cards, chips: s.chips, drafts: s.drafts, chats: s.chats }));
  check(s.session === kept && s.mainSession === kept && s.box === 'words of the kept one\n\nwords of the new chat', T + 'the box of the kept conversation holds its own words, then the unnamed draft\'s after a blank line', JSON.stringify(s.box));
  check(s.cards.length === 2 && s.cards[0] === picked && s.cards[1] === 'quote of the new chat', T + 'both quote cards are beside it, the conversation\'s own first', JSON.stringify(s.cards));
  check(s.chips.length === 2, T + 'both pasted texts are beside it', JSON.stringify(s.chips));
  const names = (s.drafts[MAIN + '|' + kept] || { pastes: [] }).pastes.map((p) => p.split(':')[0]);
  check(new Set(names).size === names.length, T + 'the two pasted texts can be told apart by their names', JSON.stringify(s.chips) + ' names in the draft: ' + JSON.stringify(names));
  check(!s.drafts[MAIN + '|'] && !s.chats.includes(MAIN + '|'), T + 'nothing is left under the unnamed key', JSON.stringify({ drafts: Object.keys(s.drafts), chats: s.chats }));
  const c0 = await calls(page);
  check(order(await page.evaluate(threadFn)) === threadBefore && c0.SendMessage.length === 0 && c0.CreateSession.length === 0, T + 'the conversation shows what it showed, and nothing was sent or made', threadBefore + ' | SendMessage ' + c0.SendMessage.length + ', CreateSession ' + c0.CreateSession.length);
  // Undo after the merge: what does one Ctrl+Z take away, and does Ctrl+Y give it back?
  await page.click(box);
  await page.keyboard.press('Control+z');
  const z1 = await st(page);
  await page.keyboard.press('Control+y');
  const y1 = await st(page);
  console.log('   ' + T + 'Ctrl+Z once: ' + JSON.stringify({ box: z1.box, cards: z1.cards, chips: z1.chips.length }) + ' | then Ctrl+Y: ' + JSON.stringify({ box: y1.box, cards: y1.cards, chips: y1.chips.length }));
  check(y1.box === s.box && y1.cards.length === 2 && y1.chips.length === 2, T + 'after Ctrl+Z and Ctrl+Y the merged draft is whole again', JSON.stringify({ box: y1.box, cards: y1.cards.length, chips: y1.chips.length }));
  // Round 4: the merge is meant to be one step. (Round 2 looked for something else here: "undoes one step of writing, and leaves what came from the unnamed draft".)
  check(z1.box === 'words of the kept one' && z1.cards.length === 1 && z1.cards[0] === picked && z1.chips.length === 1, T + 'one Ctrl+Z after the merge gives back what was in the kept conversation\'s box before it: its words, its quote card, its pasted text', JSON.stringify({ box: z1.box, cards: z1.cards, chips: z1.chips.length }));
  // Sent: all of it, once.
  await page.click(box);
  await page.keyboard.press('Enter');
  await until(page, 'the message in the thread', () => [...document.querySelectorAll('.thread .msg.user:not(.pending) .bubble')].some((b) => b.textContent.includes('words of the new chat')), null, 20000);
  await until(page, 'the turn to end', idleFn, null, 60000);
  const thread = await page.evaluate(threadFn);
  const mine = thread.filter((m) => m.role === 'user').pop();
  const chipsSent = await page.evaluate(() => { const m = [...document.querySelectorAll('.thread .msg.user')].pop(); return [...m.querySelectorAll('[data-action="paste-preview"]')].map((c) => c.textContent); });
  const said = await serverSaid(page, MAIN, kept);
  const last = said[said.length - 1].text;
  const c1 = await calls(page);
  check(mine.text === 'words of the kept one\n\nwords of the new chat' && mine.quotes.length === 2 && chipsSent.length === 2 && c1.SendMessage.length === 1 && said.length === 2
    && last.includes('> ' + picked) && last.includes('> quote of the new chat') && last.includes('K'.repeat(11000)) && last.includes('N'.repeat(11000)),
    T + 'sent, the one message has both drafts\' words, quotes and pasted texts, and went once', JSON.stringify({ text: mine.text, quotes: mine.quotes, chips: chipsSent, SendMessage: c1.SendMessage.length, serverUserMessages: said.length }));
  // The pasted texts open from the sent message, each with its own content.
  const opened = [];
  const sentChips = await page.$$('.thread .msg.user:last-of-type [data-action="paste-preview"]');
  for (const chip of await page.$$('.thread .msg.user [data-action="paste-preview"]')) {
    await chip.click();
    await page.waitForSelector('[data-action="paste-editor"]');
    opened.push(await page.evaluate(() => document.querySelector('[data-action="paste-editor"]').value.slice(0, 3)));
  }
  check(opened.sort().join(',') === 'KKK,NNN', T + 'each of the two pasted texts opens with its own content from the sent message', JSON.stringify(opened) + ' chips: ' + sentChips.length);
  // What is left of the unnamed draft's own undo history: a ghost in the next New chat?
  await leaveMain(page);
  await page.click('.pane .side-new');
  await page.waitForTimeout(300);
  const fresh = await st(page);
  await page.click(box);
  await page.keyboard.type('x');
  await page.keyboard.press('Control+z');
  const g1 = await st(page);
  await page.keyboard.press('Control+z');
  const g2 = await st(page);
  await page.keyboard.press('Control+z');
  const g3 = await st(page);
  console.log('   ' + T + 'no longer the main one, New chat: box ' + JSON.stringify(fresh.box) + '; typed x, Ctrl+Z: ' + JSON.stringify({ box: g1.box, cards: g1.cards, chips: g1.chips.length }) + '; again: ' + JSON.stringify({ box: g2.box, cards: g2.cards, chips: g2.chips.length }) + '; again: ' + JSON.stringify({ box: g3.box, cards: g3.cards, chips: g3.chips.length }));
  check(fresh.box === '' && fresh.cards.length === 0 && fresh.chips.length === 0, T + 'the next New chat of that assistant starts empty', JSON.stringify({ box: fresh.box, cards: fresh.cards, chips: fresh.chips }));
  check([g2, g3].every((g) => g.box === '' && g.cards.length === 0 && g.chips.length === 0), T + 'Ctrl+Z in that New chat brings nothing back of the draft that was moved and sent', JSON.stringify([g2, g3].map((g) => ({ box: g.box, cards: g.cards, chips: g.chips.length }))));
};

cases.a2 = async (page, T) => {
  await until(page, 'the assistant connected', () => /Connected/.test(document.body.innerText));
  await tap(page, 'SendMessage');
  // The unnamed draft, in three steps that can be undone: words, more words after a pause, a quote card.
  await page.click(box);
  await page.keyboard.type('alpha');
  await page.waitForTimeout(1000);
  await page.keyboard.type(' beta');
  await page.waitForTimeout(1000);
  await storeQuote(page, 'a quote of the new chat');
  // The kept conversation: something typed and taken out again, so that its box is empty but was written in.
  await page.click(`.pane .session >> text=${KEPT}`);
  await until(page, 'the conversation', () => document.querySelectorAll('.thread .msg.assistant').length > 0);
  await page.click(box);
  await page.keyboard.type('zzz');
  await page.waitForTimeout(1000);
  for (let i = 0; i < 3; i++) await page.keyboard.press('Backspace');
  await page.waitForTimeout(300);
  let s = await st(page);
  const kept = s.session;
  check(s.box === '' && !s.drafts[MAIN + '|' + kept] && !!s.drafts[MAIN + '|'], T + 'before: the kept conversation\'s box is empty, the unnamed draft is written', JSON.stringify(s.drafts));
  await makeMain(page, true);
  await until(page, 'the main assistant', () => !!document.querySelector('.pane[data-pane="main"]'));
  await page.waitForTimeout(300);
  s = await st(page);
  check(s.session === kept && s.box === 'alpha beta' && s.cards.join('|') === 'a quote of the new chat' && !s.drafts[MAIN + '|'], T + 'the unnamed draft is in the kept conversation\'s box', JSON.stringify({ box: s.box, cards: s.cards, drafts: Object.keys(s.drafts) }));
  await page.click(box);
  const steps = [];
  for (let i = 0; i < 5; i++) { await page.keyboard.press('Control+z'); const x = await st(page); steps.push({ box: x.box, cards: x.cards.length }); }
  console.log('   ' + T + 'Ctrl+Z five times: ' + JSON.stringify(steps));
  check(JSON.stringify(steps.slice(0, 3)) === JSON.stringify([{ box: 'alpha beta', cards: 0 }, { box: 'alpha', cards: 0 }, { box: '', cards: 0 }]), T + 'Ctrl+Z undoes the unnamed draft\'s own steps in turn: the quote, the second words, the first', JSON.stringify(steps.slice(0, 3)));
  check(steps.slice(3).every((x) => x.box === '' && x.cards === 0), T + 'further Ctrl+Z brings back nothing that was typed and taken out of the kept conversation\'s box', JSON.stringify(steps.slice(3)));
  const redo = [];
  for (let i = 0; i < 4; i++) { await page.keyboard.press('Control+y'); const x = await st(page); redo.push({ box: x.box, cards: x.cards.length }); }
  console.log('   ' + T + 'Ctrl+Y four times: ' + JSON.stringify(redo));
  check(redo[redo.length - 1].box === 'alpha beta' && redo[redo.length - 1].cards === 1, T + 'Ctrl+Y gives all of it back', JSON.stringify(redo));
  await page.keyboard.press('Enter');
  await until(page, 'the message in the thread', () => [...document.querySelectorAll('.thread .msg.user:not(.pending) .bubble')].some((b) => b.textContent.includes('alpha beta')), null, 20000);
  await until(page, 'the turn to end', idleFn, null, 60000);
  const said = await serverSaid(page, MAIN, kept);
  const c = await calls(page);
  check(c.SendMessage.length === 1 && said[said.length - 1].text === '> a quote of the new chat\n\nalpha beta', T + 'sent, it went once with its quote', JSON.stringify({ SendMessage: c.SendMessage.length, last: said[said.length - 1].text }));
};

cases.b1 = async (page, T) => {
  await until(page, 'the main assistant connected', () => /Connected/.test(document.body.innerText));
  await say(page, 'hand this over: look at the nightly export');
  await until(page, 'Spark\'s message', () => !!document.querySelector('.thread .msg.user [data-note]'), null, 60000);
  await until(page, 'the turn to end', idleFn, null, 60000);
  let s = await st(page);
  const S = s.mainSession;
  const before = order(await page.evaluate(threadFn));
  await leaveMain(page);
  await page.click('.pane .side-new');
  await page.click(box);
  await page.keyboard.type('written in a new chat after leaving');
  await storeQuote(page, 'quote of the new chat');
  // Back to the conversation that has Spark's message, and made the main one again with it kept.
  await page.click('.pane .agent.selected .session >> text=opencode-lor-work');
  await until(page, 'the conversation', () => !!document.querySelector('.thread .msg.user [data-note]'));
  s = await st(page);
  check(s.session === S && !!s.drafts[MAIN + '|'], T + 'before: the conversation with Spark\'s message is open, and the unnamed draft is written', JSON.stringify({ session: s.session, S, drafts: s.drafts }));
  const choices = await makeMain(page, true);
  await until(page, 'the main assistant', () => !!document.querySelector('.pane[data-pane="main"]'));
  await page.waitForTimeout(400);
  s = await st(page);
  const thread = await page.evaluate(threadFn);
  const spark = thread.find((m) => m.note);
  check(s.mainSession === S && s.session === S && order(thread) === before && !!spark && spark.note === 'What opencode-billing-service replied' && !spark.actions.includes('message-edit') && !spark.actions.includes('message-fork'),
    T + 'the thread keeps Spark\'s message (reply folded under it, no edit, no fork) and everything else', choices[1] + ' | ' + order(thread));
  check(s.box === 'written in a new chat after leaving' && s.cards.join('|') === 'quote of the new chat' && !s.drafts[MAIN + '|'], T + 'the unnamed draft is in its box', JSON.stringify({ box: s.box, cards: s.cards, drafts: Object.keys(s.drafts) }));
};

const b23 = (hold, when) => async (page, T) => {
  const { errand, first } = await mainWithoutConversationAndAWaitingErrand(page);
  await tap(page, 'CreateSession', 9000);
  await tap(page, 'SendMessage');
  await say(page, 'first, in flight');
  await say(page, 'second, queued');
  await page.click(box);
  await page.keyboard.type('third, a draft');
  let s = await st(page);
  check(s.session === '' && s.users.join('|') === '(on its way) first, in flight' && s.rows.join('|') === 'second, queued' && s.box === 'third, a draft', T + 'before: no conversation; the first on its way, the second waiting, the third in the box', JSON.stringify({ users: s.users, rows: s.rows, box: s.box }));
  if (hold) await page.evaluate(async () => { const core = await import('/src/mock/core.ts'); const set = core.handlers.get('main:changed'); window.__heldMain = [...set]; set.clear(); });
  await trace(page);
  await allowElsewhere(page, errand);
  // Spark makes the conversation and sends the errand's outcome into it.
  const sparkIn = async (ended) => until(page, 'Spark\'s message in the page\'s copy' + (ended ? ', its turn ended' : ''), async ([main, first, ended]) => {
    const g = (await import('/src/store/index.ts')).getState();
    const key = Object.keys(g.chats).find((k) => k.startsWith(main + '\n') && k !== main + '\n' && k !== main + '\n' + first && g.chats[k].messages.some((m) => m.parts.some((p) => p.type === 'note')));
    return key && (!ended || (!g.chats[key].busy && g.chats[key].messages.length >= 2)) ? key.split('\n')[1] : '';
  }, [MAIN, first, ended], 40000);
  if (hold) {
    const S2 = await sparkIn(when === 'late');
    const heldState = await st(page);
    console.log('   ' + T + 'the page was not told yet; its copy of ' + S2 + ' has Spark\'s message; the window: ' + JSON.stringify({ session: heldState.session, users: heldState.users, rows: heldState.rows, chats: heldState.chats }));
    const told = await mainSessionOnServer(page);
    await page.evaluate(async ([name, session]) => { const core = await import('/src/mock/core.ts'); const set = core.handlers.get('main:changed'); window.__heldMain.forEach((h) => set.add(h)); core.emit('main:changed', { name, session }); }, [MAIN, told]);
    s = await st(page);
    console.log('   ' + T + 'right after the page was told: ' + JSON.stringify({ session: s.session, users: s.users, rows: s.rows, box: s.box, store: s.store, chats: s.chats }));
    check(s.session === told && s.users.some((u) => u.startsWith('SPARK')), T + 'the window shows the conversation, and the thread keeps Spark\'s message', JSON.stringify({ session: s.session, users: s.users }));
    check(s.users.some((u) => u.includes('first, in flight')), T + 'the first message, still on its way, shows in it', JSON.stringify(s.users));
    check(s.rows.join('|') === 'second, queued' && s.box === 'third, a draft' && !s.chats.includes(MAIN + '|') && !s.drafts[MAIN + '|'], T + 'the second still waits there, the third is in its box, nothing is left under the unnamed key', JSON.stringify({ rows: s.rows, box: s.box, chats: s.chats }));
  } else {
    await sparkIn(false);
    s = await st(page);
    console.log('   ' + T + 'when Spark\'s message had arrived: ' + JSON.stringify({ session: s.session, users: s.users, rows: s.rows, box: s.box, store: s.store }));
    check(s.session === s.mainSession && s.users.some((u) => u.startsWith('SPARK')) && s.box === 'third, a draft', T + 'the window shows the conversation with Spark\'s message, the third in its box', JSON.stringify({ users: s.users, box: s.box }));
  }
  await until(page, 'both messages sent and the turns ended', () => !document.querySelector('.send.stop') && !document.querySelector('.working') && !document.querySelector('.msg.pending') && document.querySelectorAll('.queue-row').length === 0
    && ['first, in flight', 'second, queued'].every((w) => [...document.querySelectorAll('.thread .msg.user:not(.pending) .bubble')].some((b) => b.textContent.trim() === w)), null, 90000);
  await page.waitForTimeout(1500);
  console.log('   ' + T + 'what the thread and the line of waiting messages showed, from the answer on:\n' + await traced(page));
  s = await st(page);
  const thread = await page.evaluate(threadFn);
  const said = await serverSaid(page, MAIN, s.mainSession);
  const c = await calls(page);
  const mine = said.filter((m) => !m.note).map((m) => m.text);
  check(mine.slice().sort().join('|') === 'first, in flight|second, queued' && said.filter((m) => m.note).length === 1 && c.CreateSession.length === 1 && c.SendMessage.filter((a) => a[2] === 'first, in flight').length === 1 && c.SendMessage.filter((a) => a[2] === 'second, queued').length === 1,
    T + 'each of the two went once into the one conversation, beside Spark\'s message', JSON.stringify({ server: said.map((m) => (m.note ? 'SPARK' : m.text)), CreateSession: c.CreateSession.length, sent: c.SendMessage.map((a) => a[2]) }));
  check(mine.join('|') === 'first, in flight|second, queued', T + 'the first was sent before the one that waited behind it', 'sent in this order: ' + c.SendMessage.map((a) => a[2]).join(' | ') + ' || thread: ' + order(thread));
  check(s.box === 'third, a draft' && !s.chats.includes(MAIN + '|') && !s.drafts[MAIN + '|'], T + 'the third is still in the box at the end, nothing under the unnamed key', JSON.stringify({ box: s.box, chats: s.chats, drafts: Object.keys(s.drafts) }));
};
cases['b2late'] = b23(true, 'late');
cases['b2early'] = b23(true, 'early');
cases.b3 = b23(false, '');

// g: the first message's own request for a conversation fails after Spark has made the conversation.
cases.g = async (page, T) => {
  const { errand } = await mainWithoutConversationAndAWaitingErrand(page);
  await page.evaluate(() => {
    const app = window.go.desktop.App;
    window.__calls = window.__calls || {};
    window.__calls.CreateSession = [];
    app.CreateSession = async (...a) => { window.__calls.CreateSession.push(a); await new Promise((r) => setTimeout(r, 7000)); throw 'the assistant could not make a conversation (made to fail by the check)'; };
  });
  await tap(page, 'SendMessage');
  await say(page, 'first, in flight');
  await say(page, 'second, queued');
  let s = await st(page);
  check(s.session === '' && s.users.join('|') === '(on its way) first, in flight' && s.rows.join('|') === 'second, queued', T + 'before: no conversation; the first on its way, the second waiting', JSON.stringify({ users: s.users, rows: s.rows }));
  await trace(page);
  await allowElsewhere(page, errand);
  await until(page, 'the conversation made by Spark', async () => { const g = (await import('/src/store/index.ts')).getState(); const m = g.agents.find((a) => a.main); return !!m && m.mainSession !== ''; }, null, 40000);
  await page.waitForTimeout(16000);
  console.log('   ' + T + 'what the thread and the line of waiting messages showed:\n' + await traced(page));
  s = await st(page);
  const c = await calls(page);
  const said = await serverSaid(page, MAIN, s.mainSession);
  const marks = await page.evaluate(() => [...document.querySelectorAll('.thread .msg.user')].map((m) => m.className + ' :: ' + m.textContent.trim().slice(0, 60)));
  console.log('   ' + T + 'at the end: ' + JSON.stringify({ session: s.session, users: s.users, rows: s.rows, box: s.box, store: s.store, chats: s.chats, toasts: s.toasts, sent: c.SendMessage.map((a) => a[2]), server: said.map((m) => (m.note ? 'SPARK' : m.text)), marks }));
  const firstSomewhere = s.users.some((u) => u.includes('first, in flight')) || (s.box || '').includes('first, in flight') || s.rows.some((r) => r.includes('first, in flight'));
  check(firstSomewhere, T + 'the first message, which could not be sent, is still somewhere the member sees it (the thread with its error, the waiting line or the box)', JSON.stringify({ users: s.users, rows: s.rows, box: s.box, pending: s.store && s.store.pending }));
  check(!s.chats.includes(MAIN + '|'), T + 'nothing is left under the unnamed key', JSON.stringify(s.chats));
};

cases.d = async (page, T) => {
  await until(page, 'the assistant connected', () => /Connected/.test(document.body.innerText));
  await tap(page, 'CreateSession', 9000);
  await tap(page, 'SendMessage');
  await page.click(`.pane .session >> text=${KEPT}`);
  await until(page, 'the conversation', () => document.querySelectorAll('.thread .msg.assistant').length > 0);
  const kept = (await st(page)).session;
  await say(page, 'long one in the kept conversation');
  await until(page, 'the turn to run', () => !!document.querySelector('.send.stop'));
  await say(page, 'kept-queued 1');
  await say(page, 'kept-queued 2');
  await say(page, 'kept-queued 3');
  // A new chat of the same assistant: a first message on its way (its conversation takes 9 s to be made), and one waiting behind it.
  await page.click('.pane .side-new');
  await say(page, 'first in the new chat');
  await say(page, 'new-queued');
  let s = await st(page);
  check(s.session === '' && s.users.join('|') === '(on its way) first in the new chat' && s.rows.join('|') === 'new-queued', T + 'before: under the unnamed key, a first message on its way and one waiting', JSON.stringify({ users: s.users, rows: s.rows, store: s.store }));
  await page.click(`.pane .session >> text=${KEPT}`);
  await until(page, 'the kept conversation', async (kept) => (await import('/src/store/index.ts')).getState().session === kept, kept);
  s = await st(page);
  const own = s.rows.slice();
  check(own.length >= 2 && own.every((r) => r.startsWith('kept-queued')), T + 'before: the kept conversation has its own messages waiting', JSON.stringify(own));
  await trace(page);
  await makeMain(page, true);
  await until(page, 'the main assistant', () => !!document.querySelector('.pane[data-pane="main"]'));
  s = await st(page);
  console.log('   ' + T + 'right after it was made the main one: ' + JSON.stringify({ session: s.session, rows: s.rows, users: s.users.slice(2), store: s.store, chats: s.chats }));
  const stillOwn = s.rows.filter((r) => r.startsWith('kept-queued'));
  check(s.session === kept && s.rows[s.rows.length - 1] === 'new-queued' && stillOwn.length >= 1 && s.rows.length === stillOwn.length + 1 && !s.chats.includes(MAIN + '|'),
    T + 'what waited under the unnamed key waits in the kept conversation now, behind that conversation\'s own', JSON.stringify(s.rows));
  check(s.users.some((u) => u.includes('first in the new chat')), T + 'the first message of the new chat, still on its way, shows in the kept conversation', JSON.stringify(s.users.slice(2)));
  const all = ['long one in the kept conversation', 'kept-queued 1', 'kept-queued 2', 'kept-queued 3', 'first in the new chat', 'new-queued'];
  await until(page, 'all of them sent and the turns ended', (all) => !document.querySelector('.send.stop') && !document.querySelector('.working') && !document.querySelector('.msg.pending') && document.querySelectorAll('.queue-row').length === 0
    && all.every((w) => [...document.querySelectorAll('.thread .msg.user:not(.pending) .bubble')].some((b) => b.textContent.trim() === w)), all, 120000);
  await page.waitForTimeout(1500);
  console.log('   ' + T + 'what the thread and the line of waiting messages showed, from then on:\n' + await traced(page));
  const said = (await serverSaid(page, MAIN, kept)).map((m) => m.text).slice(1);
  const c = await calls(page);
  const hits = await page.evaluate(async (main) => (await window.go.desktop.App.SearchChats(main, 'first in the new chat')).hits.map((h) => h.title + ' x' + h.matches), MAIN);
  check(all.every((w) => said.filter((t) => t === w).length === 1) && said.length === all.length && c.CreateSession.length === 1 && all.every((w) => c.SendMessage.filter((a) => a[2] === w).length === 1),
    T + 'every message went once, all into the kept conversation', JSON.stringify({ server: said, CreateSession: c.CreateSession.length, sentTo: [...new Set(c.SendMessage.map((a) => a[1]))].length + ' conversation(s)', found: hits }));
  const at = (w) => said.indexOf(w);
  check(at('kept-queued 1') < at('kept-queued 2') && at('kept-queued 2') < at('kept-queued 3') && at('kept-queued 3') < at('new-queued') && at('first in the new chat') < at('new-queued'),
    T + 'in order: the kept conversation\'s own, then the new chat\'s; the new chat\'s first before the one that waited behind it', said.join(' | '));
};

cases.e = async (page, T) => {
  await until(page, 'the main assistant connected', () => /Connected/.test(document.body.innerText));
  const hand = async () => {
    await page.click('.rail [data-nav="apps"]');
    await page.waitForSelector('.card[data-draft="draft-2"] [data-action="draft-menu"]');
    await page.click('.card[data-draft="draft-2"] [data-action="draft-menu"]');
    await page.click('.menu >> text=Keep working on it');
    await page.waitForTimeout(500);
    return st(page);
  };
  // With no conversation yet.
  let s = await hand();
  check(s.view === 'agents' && s.agent === MAIN && /^In the Spark app in \/workspace\/apps\/release-notes \(Release notes\): $/.test(s.box || ''), T + 'with no conversation yet, "Keep working on it" opens the main assistant with the words in its box', JSON.stringify({ view: s.view, session: s.session, box: s.box, drafts: Object.keys(s.drafts) }));
  await page.click(box);
  await page.keyboard.type('add a title');
  await page.keyboard.press('Enter');
  await until(page, 'the conversation', async () => (await import('/src/store/index.ts')).getState().session !== '');
  await until(page, 'the turn to end', idleFn, null, 60000);
  // With its conversation.
  s = await hand();
  check(s.view === 'agents' && s.agent === MAIN && s.session === s.mainSession && /^In the Spark app in \/workspace\/apps\/release-notes \(Release notes\): $/.test(s.box || ''), T + 'with its conversation, "Keep working on it" opens the main assistant with the words in its box',
    JSON.stringify({ view: s.view, session: s.session, mainSession: s.mainSession, box: s.box, drafts: s.drafts }));
};

cases.f1 = async (page, T) => {
  const { errand, first } = await mainWithoutConversationAndAWaitingErrand(page);
  await allowElsewhere(page, errand);
  await until(page, 'Spark\'s message in the window', () => !!document.querySelector('.thread .msg.user [data-note]'), null, 40000);
  await until(page, 'the turn to end', idleFn, null, 60000);
  const s = await st(page);
  const thread = await page.evaluate(threadFn);
  check(s.session === s.mainSession && s.session !== first && /^SPARK: Errand .* \/ reply( \/ reply)*$/.test(order(thread)) && !s.chats.includes(MAIN + '|') && s.box === '',
    T + 'the window, on the main assistant\'s empty start with nothing written, goes to the conversation Spark made and shows its message and the reply', JSON.stringify({ session: s.session, mainSession: s.mainSession, chats: s.chats }) + ' | ' + order(thread));
};

cases.f2 = async (page, T) => {
  const { errand } = await mainWithoutConversationAndAWaitingErrand(page);
  await page.click('.rail [data-nav="schedules"]');
  await page.waitForTimeout(400);
  await allowElsewhere(page, errand);
  await until(page, 'the conversation made', async () => { const g = (await import('/src/store/index.ts')).getState(); const m = g.agents.find((a) => a.main); return !!m && m.mainSession !== ''; }, null, 40000);
  await page.waitForTimeout(2500);
  let s = await st(page);
  check(s.view === 'schedules' && s.agent === MAIN && s.session === s.mainSession, T + 'on Scheduled the view stays, and the main assistant\'s conversation is the one selected behind it', JSON.stringify({ view: s.view, agent: s.agent, session: s.session, mainSession: s.mainSession }));
  await page.click('.rail [data-nav="main"]');
  await until(page, 'Spark\'s message in the window', () => !!document.querySelector('.thread .msg.user [data-note]'), null, 20000);
  await until(page, 'the turn to end', idleFn, null, 60000);
  s = await st(page);
  check(s.view === 'agents' && s.session === s.mainSession && /^SPARK: Errand .* \/ reply( \/ reply)*$/.test(order(await page.evaluate(threadFn))), T + 'the rail\'s entry then shows the conversation with Spark\'s message and the reply', order(await page.evaluate(threadFn)));
};

cases.f3 = async (page, T) => {
  const { errand } = await mainWithoutConversationAndAWaitingErrand(page);
  await page.click(box);
  await page.keyboard.type('draft one');
  await page.waitForTimeout(1000);
  await page.keyboard.type(' and two');
  await page.waitForTimeout(1000);
  await storeQuote(page, 'a quote beside the draft');
  await paste(page, 'P');
  await page.click('.pane[data-pane="main"] .session.errand');
  await until(page, 'the permission asked there', () => !!document.querySelector('.thread .permission[role="alertdialog"]'), null, 15000);
  await page.click('.thread .permission[role="alertdialog"] .btn.primary');
  await until(page, 'the conversation made', async () => { const g = (await import('/src/store/index.ts')).getState(); const m = g.agents.find((a) => a.main); return !!m && m.mainSession !== ''; }, null, 40000);
  let s = await st(page);
  check(s.agent === OTHER && !s.drafts[MAIN + '|'] && !!s.drafts[MAIN + '|' + s.mainSession], T + 'with the window on the other assistant, the draft moved under the conversation Spark made', JSON.stringify({ agent: s.agent, drafts: s.drafts }));
  await page.click('.rail [data-nav="main"]');
  await until(page, 'Spark\'s message in the window', () => !!document.querySelector('.thread .msg.user [data-note]'), null, 20000);
  await until(page, 'the turn to end', idleFn, null, 60000);
  s = await st(page);
  check(s.session === s.mainSession && s.box === 'draft one and two' && s.cards.join('|') === 'a quote beside the draft' && s.chips.length === 1, T + 'back on the main assistant, the draft is in its box: words, quote card, pasted text', JSON.stringify({ box: s.box, cards: s.cards, chips: s.chips }));
  // The pasted text opens and can be changed; the steps written before the move can be undone.
  await page.click('.composer [data-action="paste-preview"]');
  await page.waitForSelector('[data-action="paste-editor"]');
  const editor = await page.evaluate(() => ({ readOnly: document.querySelector('[data-action="paste-editor"]').readOnly, head: document.querySelector('[data-action="paste-editor"]').value.slice(0, 3) }));
  await page.click(box);
  const steps = [];
  for (let i = 0; i < 4; i++) { await page.keyboard.press('Control+z'); const x = await st(page); steps.push({ box: x.box, cards: x.cards.length, chips: x.chips.length }); }
  for (let i = 0; i < 4; i++) await page.keyboard.press('Control+y');
  const again = await st(page);
  console.log('   ' + T + 'Ctrl+Z four times: ' + JSON.stringify(steps));
  check(!editor.readOnly && editor.head === 'PPP' && JSON.stringify(steps) === JSON.stringify([{ box: 'draft one and two', cards: 1, chips: 0 }, { box: 'draft one and two', cards: 0, chips: 0 }, { box: 'draft one', cards: 0, chips: 0 }, { box: '', cards: 0, chips: 0 }])
    && again.box === 'draft one and two' && again.cards.length === 1 && again.chips.length === 1, T + 'its pasted text opens to be changed, Ctrl+Z undoes its steps in turn, Ctrl+Y gives them back', JSON.stringify({ editor, steps, again: { box: again.box, cards: again.cards.length, chips: again.chips.length } }));
  // The up arrow on an empty box (F2), here where Spark's message is the only one of the conversation.
  await page.evaluate(async () => { const store = await import('/src/store/index.ts'); const g = store.getState(); store.clearDraft(store.chatKey(g.agent, g.session)); });
  await page.click(box);
  await page.keyboard.press('ArrowUp');
  await page.waitForTimeout(200);
  s = await st(page);
  check(s.box === '', T + 'the up arrow on the empty box gives nothing back when Spark\'s message is the only one', JSON.stringify(s.box));
};

(async () => {
  const browser = await chromium.launch();
  const only = process.argv.slice(2);
  const urls = { g: '?main=1', b1: '?main=1', b2late: '?main=1', b2early: '?main=1', b3: '?main=1', e: '?main=1&portal=in', f1: '?main=1', f2: '?main=1', f3: '?main=1' };
  for (const name of Object.keys(cases)) {
    if (only.length && !only.includes(name)) continue;
    const { context, page, log } = await open(browser, urls[name] || '');
    const T = name + ': ';
    try {
      await cases[name](page, T);
    } catch (e) {
      check(false, T + 'ran to its end', String(e.stack || e.message).slice(0, 700));
      await page.screenshot({ path: `${__dirname}/fail-main6-${name}.png` }).catch(() => null);
      console.log('   state: ' + JSON.stringify(await st(page).catch((x) => String(x))));
    }
    check(problems(log).length === 0, T + 'no console error or warning', problems(log).map((l) => l.text.slice(0, 400)).join(' || '));
    printLog(log, name);
    await context.close();
  }
  await browser.close();
  summary();
})();
