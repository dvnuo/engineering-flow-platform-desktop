// Round 7/8: main7.js's helpers (wrap given per-call delays and failures) and round 7's own cases X1..X7; `node main8.js <case…>`.
// Fourth round: attacks on what the fixes changed (Pending.sent and echoed, moveDraft's merge as an undo step,
// joinPastes, where a failed send is marked, handTo for the main assistant, the permission card's press, who has
// the keys when a conversation opens, the errand row with no conversation). `node main7.js <case…>`:
//  A1 A2 A3   a message that joins a running turn (Ctrl+Enter; "send now" on a waiting row; two at once)
//  B1 B2      a first message of an ordinary new conversation, fast and with a slow CreateSession
//  C1..C4     a send that fails: in a conversation; in a new one (SendMessage fails; CreateSession fails); joining a turn
//  D1 D2 D3   a slash command, a skill, a command that joins a turn
//  E          two messages one right after the other; the second waits and goes at the turn's end
//  F          a message sent while the assistant is still starting
//  G1         what waited goes back into the box (pasted texts on both sides, one open in Preview); undo, redo
//  G2         the merge at "Go on in the one that is open" with a pasted text open in Preview; undo, redo
//  H1 H2 H3   the permission card: pressed while the box has text and the keys; at several widths in three languages; the keys
//  I1 I2 I3   who has the keys when a conversation opens: no card; a card and a draft; a question
//  J          the question card
//  K          an errand's row whose errand has no conversation
//  L1..L4     Apps hands words to an assistant: main with its conversation and a draft; main with no conversation; a new app; another assistant
//  M          the first message's conversation was already asked for when the assistant becomes the main one, another conversation kept
//  N          g of main6 (the first message's request fails after Spark made the conversation), then Retry
//  Q          the member leaves the new chat while its conversation is being made
const { chromium, open, printLog, problems, check, summary, until, threadFn, results } = require('./lib');

const FIRST = 'opencode-lor-work';
const OTHER = 'opencode-billing-service';
const KEPT = 'Explain the retry middleware';
const box = '.composer textarea';
const CARD = '.thread .permission[role="alertdialog"]';
const say = async (page, text, keys = 'Enter') => { await page.click(box); await page.keyboard.type(text); await page.keyboard.press(keys); };
const idleFn = () => !document.querySelector('.send.stop') && !document.querySelector('.msg.pending') && document.querySelectorAll('.queue-row').length === 0;
const quietFn = () => !document.querySelector('.send.stop');
const readyFn = async () => { const s = (await import('/src/store/index.ts')).getState(); const a = s.agents.find((x) => x.name === s.agent); return !!a && a.state === 'ready'; };
const st = (page) => page.evaluate(async () => {
  const s = (await import('/src/store/index.ts')).getState();
  const chat = s.chats[s.agent + '\n' + s.session];
  const ta = document.querySelector('.composer textarea');
  const at = document.activeElement;
  const main = s.agents.find((a) => a.main);
  return {
    view: s.view, agent: s.agent, session: s.session, mainSession: main ? main.mainSession : '',
    agentState: (s.agents.find((a) => a.name === s.agent) || {}).state,
    chats: Object.keys(s.chats).map((k) => k.replace('\n', '|')),
    store: chat ? { pending: chat.pending.map((p) => ({ text: p.text.slice(0, 40), sent: !!p.sent, error: p.error ? p.error.slice(0, 60) : '' })), queue: chat.queue.map((q) => q.text), busy: chat.busy, messages: chat.messages.length, permissions: chat.permissions.length, questions: chat.questions.length } : null,
    box: ta ? ta.value : null, caret: ta ? [ta.selectionStart, ta.selectionEnd] : null,
    focus: at ? (at.tagName + (at.className ? '.' + String(at.className).split(/\s+/).join('.') : '')).slice(0, 50) + ':' + (at.tagName === 'TEXTAREA' ? '' : (at.textContent || '').trim().slice(0, 20)) : '',
    keys: !at || at === document.body ? 'body' : at.closest('.question') ? 'question card' : at.closest('.permission') ? 'permission card' : at.closest('.composer') ? 'message box' : 'elsewhere',
    cards: [...document.querySelectorAll('.composer .quoted-text')].map((e) => e.textContent),
    chips: [...document.querySelectorAll('.composer [data-action="paste-preview"]')].map((e) => e.textContent),
    pastes: ((s.drafts[s.agent + '\n' + s.session] || {}).pastes || []).map((p) => p.name + ':' + p.content.slice(0, 3)),
    rows: [...document.querySelectorAll('.queue-row .queue-text')].map((r) => r.textContent),
    users: [...document.querySelectorAll('.thread .msg.user')].map((m) => (m.classList.contains('pending') ? (m.querySelector('.bubble.failed') ? '(failed) ' : '(on its way) ') : '') + (m.querySelector('[data-note]') ? 'SPARK ' : '') + m.querySelector('.bubble').textContent.trim().slice(0, 44)),
    stop: !!document.querySelector('.send.stop'), working: !!document.querySelector('.working'),
    toasts: [...document.querySelectorAll('.toast')].map((t) => t.textContent),
    preview: document.querySelector('.preview-head .preview-name') ? document.querySelector('.preview-head .preview-name').textContent.trim() : null,
    editor: document.querySelector('[data-action="paste-editor"]') ? document.querySelector('[data-action="paste-editor"]').value.slice(0, 3) : null,
    drafts: Object.fromEntries(Object.keys(s.drafts).map((k) => [k.replace('\n', '|'), (s.drafts[k].text || '').slice(0, 70)])),
    errands: (s.errands || []).map((e) => ({ id: e.id, session: e.session, state: e.state })), // round 9: master has no errands
    pane: document.querySelector('.pane') ? document.querySelector('.pane').getAttribute('data-pane') || 'assistants' : 'none',
  };
});
/** Samples what the thread and the waiting line show, every 40 ms, and keeps each change. */
const watch = (page) => page.evaluate(() => {
  window.__w = [];
  const t0 = performance.now();
  clearInterval(window.__wt);
  window.__wt = setInterval(() => {
    const users = [...document.querySelectorAll('.thread .msg.user')].map((m) => (m.classList.contains('pending') ? (m.querySelector('.bubble.failed') ? '(failed) ' : '(on its way) ') : '') + (m.querySelector('[data-note]') ? 'SPARK' : m.querySelector('.bubble').textContent.trim().slice(0, 30)));
    const rows = [...document.querySelectorAll('.queue-row .queue-text')].map((r) => r.textContent.slice(0, 30));
    const snap = JSON.stringify({ users, rows, stop: !!document.querySelector('.send.stop') });
    const last = window.__w[window.__w.length - 1];
    if (!last || last.snap !== snap) window.__w.push({ t: Math.round((performance.now() - t0) / 100) / 10, snap });
  }, 40);
});
const watched = async (page) => (await page.evaluate(() => { clearInterval(window.__wt); return window.__w; })).map((x) => ({ t: x.t, ...JSON.parse(x.snap) }));
/** Of a message in what was sampled: the most bubbles it had at once, whether it was gone again after it first showed, how many at the end. */
const seen = (tr, text) => { const counts = tr.map((x) => x.users.filter((u) => u.includes(text)).length); const first = counts.findIndex((c) => c > 0); return { most: Math.max(0, ...counts), goneMeanwhile: first >= 0 && counts.slice(first).some((c) => c === 0), atTheEnd: counts[counts.length - 1] || 0 }; };
const showTrace = (tr, from = 0) => tr.map((x) => `      +${x.t}s  thread: ${x.users.slice(from).join(' | ') || '-'}   waiting: ${x.rows.join(' | ') || '-'}${x.stop ? '   [a turn runs]' : ''}`).join('\n');
/** Stands before a method of the stand-in: counts its calls, and can hold it back before or after, or make it fail. */
const wrap = (page, method, opt = {}) => page.evaluate(([method, opt]) => {
  const app = window.go.desktop.App;
  window.__real = window.__real || {};
  if (!window.__real[method]) window.__real[method] = app[method].bind(app);
  const real = window.__real[method];
  window.__calls = window.__calls || {};
  window.__calls[method] = [];
  window.__opt = window.__opt || {};
  window.__opt[method] = { delay: 0, after: 0, fail: 0, ...opt };
  app[method] = async (...args) => {
    const o = window.__opt[method];
    window.__calls[method].push(args.map((a) => (typeof a === 'string' ? a.slice(0, 80) : a)));
    const own = o.byText && Object.keys(o.byText).find((k) => String(args[2]).includes(k));
    const per = own ? o.byText[own] : o;
    // Round 7: a list of calls, each with its own delay and whether it fails, taken one per call.
    const call = per.calls && per.calls.length ? per.calls.shift() : null;
    const delay = call ? call.delay : per.delays && per.delays.length ? per.delays.shift() : per.delay;
    // Round 8: a timeline of what the stand-in was asked and answered, in seconds since the watch began.
    const tl = (what) => { if (window.__t0 !== undefined) (window.__tl = window.__tl || []).push(`+${((performance.now() - window.__t0) / 1000).toFixed(1)}s ${what}`); };
    const said8 = typeof args[2] === 'string' ? args[2].slice(0, 30) : '';
    tl(`${method} called: "${said8}"`);
    if (delay) await new Promise((r) => setTimeout(r, delay));
    if (call ? call.fail : per.fail > 0) { if (!call) per.fail--; tl(`${method} answers with a failure (never taken): "${said8}"`); throw 'made to fail by the check'; }
    // The order in which the calls reach the stand-in, whatever the typing took (round 6).
    (window.__reached = window.__reached || {})[method] = [...((window.__reached || {})[method] || []), typeof args[2] === 'string' ? args[2] : ''];
    const got = await real(...args);
    tl(`${method} taken by the stand-in: "${said8}"`);
    // Round 7b: a call that the assistant took (its echo has come) and that still answers with a failure, a while later.
    if (call && call.failAfter) { await new Promise((r) => setTimeout(r, call.failAfter)); tl(`${method} answers with a failure after it was taken: "${said8}"`); throw 'made to fail by the check, after it was taken'; }
    if (call && call.answerAfter) await new Promise((r) => setTimeout(r, call.answerAfter));
    tl(`${method} answers: done: "${said8}"`);
    // What was answered is what was there when it was asked (the stand-in hands out its own lists, which go on growing).
    const out = o.after && got && typeof got === 'object' ? JSON.parse(JSON.stringify(got)) : got;
    if (o.after) await new Promise((r) => setTimeout(r, o.after));
    return out;
  };
}, [method, opt]);
const setOpt = (page, method, opt) => page.evaluate(([method, opt]) => { Object.assign(window.__opt[method], opt); }, [method, opt]);
const calls = (page, method) => page.evaluate((method) => (window.__calls || {})[method] || [], method);
const serverUsers = (page, agent, session) => page.evaluate(async ([agent, session]) => {
  const tr = await (window.__real && window.__real.GetTranscript ? window.__real.GetTranscript : window.go.desktop.App.GetTranscript.bind(window.go.desktop.App))(agent, session);
  return tr.messages.filter((m) => m.role === 'user').map((m) => (m.parts.find((p) => p.type === 'note') ? 'SPARK' : m.parts.filter((p) => p.type === 'text').map((p) => p.text).join('').slice(0, 60)));
}, [agent, session]);
const order = (thread) => thread.map((m) => (m.role === 'user' ? (m.pending ? '(pending) ' : '') + (m.note ? 'SPARK: ' : 'me: ') + m.text.slice(0, 40).replace(/\n/g, ' ') : 'reply')).join(' / ');
const openKept = async (page) => {
  await until(page, 'the assistant connected', readyFn);
  await page.click(`.pane .session >> text=${KEPT}`);
  await until(page, 'the conversation', () => document.querySelectorAll('.thread .msg.assistant').length > 0);
};
const newChat = async (page) => { await until(page, 'the assistant connected', readyFn); await page.click('.pane .side-new'); await page.waitForTimeout(100); };
const storeQuote = (page, words) => page.evaluate(async (words) => {
  const store = await import('/src/store/index.ts');
  const s = store.getState();
  const key = store.chatKey(s.agent, s.session);
  const d = s.drafts[key] || { text: '', files: [] };
  store.setDraft(key, { ...d, quotes: [...(d.quotes || []), words] });
}, words);
const paste = (page, letter) => page.evaluate((letter) => {
  const data = new DataTransfer();
  data.setData('text/plain', letter.repeat(3) + '\n' + letter.repeat(11000));
  document.querySelector('.composer textarea').dispatchEvent(new ClipboardEvent('paste', { clipboardData: data, bubbles: true, cancelable: true }));
}, letter);
/** Asks through the stand-in, as the assistant's turn would start from anywhere: the box and the keys stay as they are. */
const askThroughApp = (page, text) => page.evaluate(async (text) => { const s = (await import('/src/store/index.ts')).getState(); await window.go.desktop.App.SendMessage(s.agent, s.session, text, '', ''); }, text);
const cardButtons = (page) => page.evaluate(() => [...document.querySelectorAll('.thread .permission[role="alertdialog"] .permission-actions button')].map((b) => { const r = b.getBoundingClientRect(); return `${[...b.childNodes].filter((n) => n.nodeType === 3).map((n) => n.textContent).join('').trim()} ${Math.round(r.left)}-${Math.round(r.right)}`; }));
/** A pointer pressed and released at the middle of a button of the card, as a member's click is. */
const pressMiddle = async (page, index) => {
  const b = await page.evaluate((index) => { const el = document.querySelectorAll('.thread .permission[role="alertdialog"] .permission-actions button')[index]; el.scrollIntoView({ block: 'center' }); const r = el.getBoundingClientRect(); return { x: r.left + r.width / 2, y: r.top + r.height / 2 }; }, index);
  const before = await cardButtons(page);
  await page.mouse.move(b.x, b.y);
  await page.mouse.down();
  await page.waitForTimeout(60);
  const held = await cardButtons(page);
  await page.mouse.up();
  return { x: Math.round(b.x), before, held };
};
const lastReply = (page) => page.evaluate(() => { const all = [...document.querySelectorAll('.thread .msg.assistant')]; const m = all[all.length - 1]; return m ? m.textContent.trim() : ''; });
const replies = async (page) => (await calls(page, 'ReplyPermission')).map((a) => a[2]);

const cases = {};

// ---------- A: a message that joins a running turn ----------
const joins = (how) => async (page, T) => {
  await openKept(page);
  await wrap(page, 'SendMessage');
  const before = (await st(page)).users.length;
  await say(page, 'tell me about retries at length');
  await until(page, 'the turn to run', () => !!document.querySelector('.send.stop'));
  await page.waitForTimeout(600);
  await watch(page);
  const texts = how === 'two' ? ['join one', 'join two'] : [how === 'row' ? 'waited, then sent now' : 'joined now'];
  if (how === 'row') {
    await say(page, texts[0]);
    await page.waitForSelector('.queue-row');
    await page.click('.queue-row [data-action="queued-send"]');
  } else {
    for (const t of texts) await say(page, t, 'Control+Enter');
  }
  await page.waitForTimeout(100);
  const early = await st(page);
  await until(page, 'the turn to end', idleFn, null, 90000);
  await page.waitForTimeout(1000);
  const tr = await watched(page);
  const s = await st(page);
  console.log('   ' + T + 'right after: ' + JSON.stringify({ users: early.users.slice(before), pending: early.store.pending, rows: early.rows }) + '\n' + showTrace(tr, before));
  const sent = (await calls(page, 'SendMessage')).map((a) => a[2]);
  const server = (await serverUsers(page, FIRST, s.session)).slice(before);
  for (const t of texts) {
    const n = seen(tr, t);
    check(n.most === 1 && n.atTheEnd === 1 && !n.goneMeanwhile, T + `"${t}": one bubble from the moment it shows to the end, never two, never gone meanwhile`, JSON.stringify(n));
  }
  check(s.store.pending.length === 0 && !s.users.some((u) => u.startsWith('(on its way)')), T + 'no message is left "on its way" when its echo has come', JSON.stringify({ pending: s.store.pending, users: s.users.slice(before) }));
  check(s.store.busy === false && !s.stop, T + 'the turn ended: the conversation is not busy, no stop button', JSON.stringify({ busy: s.store.busy, stop: s.stop, footerFlourish: s.working }));
  check(JSON.stringify(server) === JSON.stringify(['tell me about retries at length', ...texts]) && texts.every((t) => sent.filter((x) => x === t).length === 1), T + 'each went once, in the order written', JSON.stringify({ server, sent }));
};
cases.A1 = joins('keys');
cases.A2 = joins('row');
cases.A3 = joins('two');

// A message that joins a turn but is slow to reach the assistant: the turn ends meanwhile; one more waits behind it.
cases.A4 = async (page, T) => {
  await openKept(page);
  await wrap(page, 'SendMessage');
  const before = (await st(page)).users.length;
  await say(page, 'tell me about retries at length');
  await until(page, 'the turn to run', () => !!document.querySelector('.send.stop'));
  await page.waitForTimeout(600);
  await watch(page);
  await setOpt(page, 'SendMessage', { delay: 9000 });
  await say(page, 'joined, slow to arrive', 'Control+Enter');
  await page.waitForTimeout(150);
  await setOpt(page, 'SendMessage', { delay: 0 });
  await say(page, 'waits behind it');
  const early = await st(page);
  await page.waitForTimeout(7000); // the first turn has ended by now, the joined one is still on its way
  const mid = await st(page);
  await until(page, 'all three with the assistant', async ([agent]) => { const g = (await import('/src/store/index.ts')).getState(); const tr = await window.go.desktop.App.GetTranscript(agent, g.session); return tr.messages.filter((m) => m.role === 'user').length >= 4; }, [FIRST], 90000);
  await until(page, 'the turns to end', idleFn, null, 90000);
  await page.waitForTimeout(1000);
  const tr = await watched(page);
  const s = await st(page);
  console.log('   ' + T + 'right after: ' + JSON.stringify({ users: early.users.slice(before), pending: early.store.pending, rows: early.rows }) + '\n   ' + T + '7 s later: ' + JSON.stringify({ users: mid.users.slice(before), pending: mid.store.pending, rows: mid.rows, busy: mid.store.busy, stop: mid.stop }) + '\n' + showTrace(tr, before));
  const n = seen(tr, 'joined, slow to arrive');
  check(n.most === 1 && n.atTheEnd === 1 && !n.goneMeanwhile, T + 'the joined message, 9 s on its way: one bubble from the moment it shows to the end, never two, never gone', JSON.stringify(n));
  check(mid.users.slice(before).includes('(on its way) joined, slow to arrive') && mid.rows.join('|') === 'waits behind it', T + 'when the turn it meant to join has ended and it is still on its way: it shows as on its way, and what waits behind it still waits', JSON.stringify({ users: mid.users.slice(before), rows: mid.rows, busy: mid.store.busy }));
  const server = (await serverUsers(page, FIRST, s.session)).slice(before);
  const sent = (await calls(page, 'SendMessage')).map((a) => a[2]);
  check(JSON.stringify(server) === JSON.stringify(['tell me about retries at length', 'joined, slow to arrive', 'waits behind it']) && sent.length === 3, T + 'all three reach the assistant once, in the order written', JSON.stringify({ server, sent }));
  check(s.store.pending.length === 0 && s.store.busy === false && !s.stop && s.rows.length === 0, T + 'at the end nothing is on its way, nothing waits, not busy', JSON.stringify({ pending: s.store.pending, busy: s.store.busy, stop: s.stop, rows: s.rows }));
};

// Two messages that join a turn and are both on their way at once, the second slower than the first.
cases.A5 = async (page, T) => {
  await openKept(page);
  await wrap(page, 'SendMessage');
  const before = (await st(page)).users.length;
  await say(page, 'tell me about retries at length');
  await until(page, 'the turn to run', () => !!document.querySelector('.send.stop'));
  await page.waitForTimeout(400);
  await watch(page);
  await setOpt(page, 'SendMessage', { delay: 1200 });
  await say(page, 'in flight one', 'Control+Enter');
  await page.waitForTimeout(100);
  await setOpt(page, 'SendMessage', { delay: 3500 });
  await say(page, 'in flight two', 'Control+Enter');
  await page.waitForTimeout(100);
  await setOpt(page, 'SendMessage', { delay: 0 });
  await until(page, 'all three with the assistant', async ([agent]) => { const g = (await import('/src/store/index.ts')).getState(); const tr = await window.go.desktop.App.GetTranscript(agent, g.session); return tr.messages.filter((m) => m.role === 'user').length >= 4; }, [FIRST], 90000);
  await until(page, 'the turn to end', idleFn, null, 90000);
  await page.waitForTimeout(1000);
  const tr = await watched(page);
  const s = await st(page);
  console.log(showTrace(tr, before));
  const one = seen(tr, 'in flight one');
  const two = seen(tr, 'in flight two');
  check(one.most === 1 && one.atTheEnd === 1 && !one.goneMeanwhile, T + 'the first of two on their way at once: one bubble, never two, never gone', JSON.stringify(one));
  check(two.most === 1 && two.atTheEnd === 1 && !two.goneMeanwhile, T + 'the second, which arrives 2.3 s after the first: one bubble, never two, never gone', JSON.stringify(two));
  const server = (await serverUsers(page, FIRST, s.session)).slice(before);
  check(JSON.stringify(server) === JSON.stringify(['tell me about retries at length', 'in flight one', 'in flight two']) && s.store.pending.length === 0 && s.store.busy === false && !s.stop, T + 'both reach the assistant once, in order; at the end nothing is on its way and nothing is busy', JSON.stringify({ server, pending: s.store.pending, busy: s.store.busy }));
};

// ---------- S: several messages on their way at once; each echo stands for one of them (round 5) ----------
/** Samples a conversation in the store every 30 ms, shown or not: the member's messages that have come since `from`, and the ones on their way. */
const watchStore = (page, from) => page.evaluate(async (from) => {
  const store = await import('/src/store/index.ts');
  const g = store.getState();
  const key = g.agent + '\n' + g.session;
  window.__swKey = [g.agent, g.session];
  window.__sw = [];
  const t0 = performance.now();
  clearInterval(window.__swt);
  window.__swt = setInterval(() => {
    const s = store.getState();
    const c = s.chats[key];
    if (!c) return;
    const real = c.messages.filter((m) => m.role === 'user').slice(from).map((m) => (m.parts.some((p) => p.type === 'note') ? 'SPARK ' : '') + m.parts.filter((p) => p.type === 'text').map((p) => p.text).join(' ').slice(0, 400));
    const pend = c.pending.map((p) => (p.error ? '(failed) ' : p.sent ? '(on its way) ' : '(not handed over) ') + p.text.slice(0, 80));
    const snap = JSON.stringify({ real, pend, busy: c.busy, shown: s.agent + '\n' + s.session === key });
    const last = window.__sw[window.__sw.length - 1];
    if (!last || last.snap !== snap) window.__sw.push({ t: Math.round((performance.now() - t0) / 100) / 10, snap });
  }, 30);
  return from;
}, from);
const storeWatched = async (page) => (await page.evaluate(() => { clearInterval(window.__swt); return window.__sw; })).map((x) => ({ t: x.t, ...JSON.parse(x.snap) }));
const storeUsersCount = (page) => page.evaluate(async () => { const s = (await import('/src/store/index.ts')).getState(); const c = s.chats[s.agent + '\n' + s.session]; return c ? c.messages.filter((m) => m.role === 'user').length : 0; });
const short = (u) => u.replace(/^You are a code reviewer[\s\S]*Focus on: /, '[review template] ').slice(0, 46);
const showStore = (tr) => tr.map((x) => `      +${x.t}s  come: ${x.real.map(short).join(' | ') || '-'}   pending: ${x.pend.map((u) => u.slice(0, 46)).join(' | ') || '-'}${x.busy ? '   [busy]' : ''}${x.shown ? '' : '   (another conversation is shown)'}`).join('\n');
/** Of one message in the store's samples: how many bubbles it has at most (come + pending), whether it was gone after it first showed, and how it ends. */
const one = (tr, mark, n = 1) => {
  const counts = tr.map((x) => x.real.filter((u) => u.includes(mark)).length + x.pend.filter((u) => u.includes(mark)).length);
  const first = counts.findIndex((c) => c >= n);
  const end = tr[tr.length - 1];
  return { most: Math.max(0, ...counts), fewest: first >= 0 ? Math.min(...counts.slice(first)) : 0, endsAs: end.pend.some((u) => u.includes(mark) && u.startsWith('(failed)')) ? 'failed' : end.pend.some((u) => u.includes(mark)) ? 'on its way' : end.real.some((u) => u.includes(mark)) ? 'come' : 'gone' };
};
const settledFn = () => !document.querySelector('.send.stop') && [...document.querySelectorAll('.msg.pending')].every((m) => m.querySelector('.bubble.failed')) && document.querySelectorAll('.queue-row').length === 0;
const serverHas = async (page, marks) => page.evaluate(async ([marks, key]) => { const tr = await (window.__real && window.__real.GetTranscript ? window.__real.GetTranscript : window.go.desktop.App.GetTranscript.bind(window.go.desktop.App))(key[0], key[1]); const users = tr.messages.filter((m) => m.role === 'user').map((m) => m.parts.filter((p) => p.type === 'text').map((p) => p.text).join(' ')); return marks.every((k) => users.some((u) => u.includes(k))); }, [marks, await page.evaluate(() => window.__swKey)]);
const serverOrder = async (page, from, marks) => page.evaluate(async ([from, marks, key]) => { const tr = await (window.__real && window.__real.GetTranscript ? window.__real.GetTranscript : window.go.desktop.App.GetTranscript.bind(window.go.desktop.App))(key[0], key[1]); return tr.messages.filter((m) => m.role === 'user').slice(from).map((m) => { const text = m.parts.filter((p) => p.type === 'text').map((p) => p.text).join(' '); return m.parts.some((p) => p.type === 'note') ? 'SPARK' : marks.find((k) => text.includes(k)) || text.slice(0, 30); }); }, [from, marks, await page.evaluate(() => window.__swKey)]);
const loadWhole = (page) => page.evaluate(async () => { const store = await import('/src/store/index.ts'); await store.loadTranscript(window.__swKey[0], window.__swKey[1]); });

/**
 * Messages that join a running turn in the kept conversation, each held back for its own time before the stand-in
 * takes it (and echoes it): so several are on their way at once, and their echoes come in the order of the delays.
 */
const flight = (spec) => async (page, T) => {
  await openKept(page);
  const byText = {};
  for (const m of spec.msgs) byText[m.mark] = byText[m.mark] ? { ...byText[m.mark], delays: [...byText[m.mark].delays, m.delay] } : { delays: [m.delay], delay: m.delay, fail: m.fail ? 1 : 0 };
  await wrap(page, 'SendMessage', { byText });
  if (spec.slowTranscript) await wrap(page, 'GetTranscript', { after: spec.slowTranscript });
  await say(page, 'tell me about retries at length');
  await until(page, 'the turn to run', () => !!document.querySelector('.send.stop'));
  await page.waitForTimeout(400);
  const from = await storeUsersCount(page);
  await watchStore(page, from);
  await watch(page);
  for (const m of spec.msgs) { await say(page, m.text, 'Control+Enter'); await page.waitForTimeout(60); }
  if (spec.during) await spec.during(page);
  const marks = [...new Set(spec.msgs.map((m) => m.mark))];
  const good = [...new Set(spec.msgs.filter((m) => !m.fail).map((m) => m.mark))];
  const t0 = Date.now();
  while (!(await serverHas(page, good))) { if (Date.now() - t0 > 60000) throw new Error('not every message reached the assistant in 60 s'); await page.waitForTimeout(200); }
  await until(page, 'the turns to end', settledFn, null, 90000);
  await page.waitForTimeout(1200);
  if (spec.slowTranscript) await setOpt(page, 'GetTranscript', { after: 0 });
  const dom = await watched(page);
  const tr = await storeWatched(page);
  let s = await st(page);
  console.log('   ' + T + 'the conversation in the store (what has come since the turn started; what is on its way):\n' + showStore(tr));
  if (spec.showDom) console.log('   ' + T + 'the thread as shown:\n' + showTrace(dom, from - 1));
  const counted = {};
  for (const k of marks) counted[k] = spec.msgs.filter((m) => m.mark === k).length;
  for (const m of spec.msgs.filter((x, i) => spec.msgs.findIndex((y) => y.mark === x.mark) === i)) {
    const n = counted[m.mark];
    const r = one(tr, m.mark, n);
    const want = m.fail ? 'failed' : 'come';
    check(r.most === n && r.fewest === n && r.endsAs === want, T + `"${m.text}"${n > 1 ? ' (sent ' + n + ' times)' : ''}: ${n === 1 ? 'one bubble' : n + ' bubbles'} from the moment ${n === 1 ? 'it shows' : 'they show'} to the end (never ${n + 1}, never ${n - 1}), and it ends as ${want === 'come' ? 'the message that came' : 'not sent, with its error'}`, JSON.stringify(r));
  }
  const server = await serverOrder(page, from, marks);
  // The order in which they reached the stand-in, as the stand-in saw it (round 6: not worked out from the delays, which left the typing's time out).
  const reached = (await page.evaluate(() => ((window.__reached || {}).SendMessage || []))).map((text) => marks.find((k) => text.includes(k))).filter((k) => k && good.includes(k));
  const byDelay = spec.msgs.filter((m) => !m.fail).slice().sort((a, b) => a.delay - b.delay).map((m) => m.mark);
  const arrival = reached.length === byDelay.length ? reached : byDelay;
  if (JSON.stringify(arrival) !== JSON.stringify(byDelay)) console.log('   ' + T + 'note: they reached the stand-in in another order than the delays alone give (typing took its time): ' + JSON.stringify(arrival));
  const end = tr[tr.length - 1];
  check(JSON.stringify(server) === JSON.stringify(spec.server || arrival), T + 'each reached the assistant once, in the order they arrived', JSON.stringify({ server, expected: spec.server || arrival }));
  check(end.pend.every((u) => u.startsWith('(failed)')) && end.pend.length === spec.msgs.filter((m) => m.fail).length && end.busy === false && !s.stop, T + 'at the end nothing is on its way, the conversation is not busy', JSON.stringify({ pending: end.pend, busy: end.busy, stop: s.stop }));
  const shown = s.users.slice(-(spec.msgs.length));
  check(marks.every((k) => s.users.filter((u) => u.includes(k.slice(0, 20))).length === counted[k]), T + 'the thread shows each once at the end', JSON.stringify(s.users.slice(from - 1)));
  if (spec.msgs.some((m) => m.fail)) {
    const failed = spec.msgs.find((m) => m.fail);
    const bubble = await page.evaluate(() => { const b = document.querySelector('.thread .msg.user.pending'); return b ? { text: b.textContent.trim().slice(0, 90), buttons: [...b.querySelectorAll('.link-btn')].map((x) => x.textContent.trim()) } : null; });
    check(!!bubble && bubble.buttons.join('|') === 'Retry|Delete', T + 'the one that failed keeps its error, with Retry and Delete', JSON.stringify(bubble));
    await retry(page);
    const t1 = Date.now();
    while (!(await serverHas(page, [failed.mark]))) { if (Date.now() - t1 > 30000) throw new Error('the retried message did not reach the assistant'); await page.waitForTimeout(200); }
    await until(page, 'its turn to end', settledFn, null, 60000);
    await page.waitForTimeout(600);
    s = await st(page);
    const after = await serverOrder(page, from, marks);
    check(after.filter((k) => k === failed.mark).length === 1 && s.store.pending.length === 0 && s.store.busy === false && s.users.filter((u) => u.includes(failed.mark)).length === 1, T + 'Retry sends it once: one bubble, nothing on its way, not busy', JSON.stringify({ server: after, pending: s.store.pending, busy: s.store.busy }));
  }
};
cases.S1 = flight({ msgs: [{ text: 'flight one', mark: 'flight one', delay: 1000 }, { text: 'flight two', mark: 'flight two', delay: 2500 }, { text: 'flight three', mark: 'flight three', delay: 4000 }] });
cases.S2 = flight({ showDom: true, msgs: [{ text: 'alpha sent first', mark: 'alpha sent first', delay: 3500 }, { text: 'beta sent second', mark: 'beta sent second', delay: 1200 }] });
cases.S3 = flight({ showDom: true, msgs: [{ text: 'one of three', mark: 'one of three', delay: 2600 }, { text: 'two of three', mark: 'two of three', delay: 900 }, { text: 'three of three', mark: 'three of three', delay: 1800 }] });
cases.S4 = flight({ msgs: [{ text: 'fine one', mark: 'fine one', delay: 1000 }, { text: 'fails in the middle', mark: 'fails in the middle', delay: 1800, fail: true }, { text: 'fine three', mark: 'fine three', delay: 3000 }] });
cases.S5 = flight({ msgs: [{ text: 'plain one', mark: 'plain one', delay: 900 }, { text: '/review the retry loop', mark: 'the retry loop', delay: 1700 }, { text: '/explain-code src/server.go', mark: 'src/server.go', delay: 2500 }, { text: 'plain four', mark: 'plain four', delay: 3300 }] });
// The whole conversation is read from the assistant while two are on their way: before any echo, and between the two.
cases.S7 = flight({ msgs: [{ text: 'whole one', mark: 'whole one', delay: 2000 }, { text: 'whole two', mark: 'whole two', delay: 4500 }], during: async (page) => { await page.waitForTimeout(300); await loadWhole(page); await page.waitForTimeout(2300); await loadWhole(page); } });
// … and read slowly: asked before the first echo, answered (as it was then) after it has come.
cases.S7b = flight({ showDom: true, slowTranscript: 1500, msgs: [{ text: 'stale one', mark: 'stale one', delay: 2000 }, { text: 'stale two', mark: 'stale two', delay: 4500 }], during: async (page) => { await page.waitForTimeout(900); await loadWhole(page); } });
// The member goes to another conversation and comes back while two are on their way; or comes back when both have come.
const away = (backAfter) => async (page) => {
  await page.waitForTimeout(250);
  await page.click('.pane .session >> nth=2');
  await page.waitForTimeout(backAfter);
  await page.click(`.pane .session >> text=${KEPT}`);
  await page.waitForTimeout(300);
};
cases.S8 = flight({ showDom: true, msgs: [{ text: 'away one', mark: 'away one', delay: 2000 }, { text: 'away two', mark: 'away two', delay: 4500 }], during: away(2600) });
cases.S8b = flight({ showDom: true, msgs: [{ text: 'gone one', mark: 'gone one', delay: 1500 }, { text: 'gone two', mark: 'gone two', delay: 3000 }], during: away(5200) });
// A message of the member's that this window did not send (another window, another device) comes while one of this window's is on its way.
cases.S10 = flight({ showDom: true, server: ['from another window', 'mine, slow to arrive'], msgs: [{ text: 'mine, slow to arrive', mark: 'mine, slow to arrive', delay: 3200 }], during: async (page) => { await page.waitForTimeout(700); await page.evaluate(async () => { const k = window.__swKey; await window.__real.SendMessage(k[0], k[1], 'from another window', '', ''); }); } });
// The same words sent twice.
cases.S9 = flight({ msgs: [{ text: 'same words', mark: 'same words', delay: 1500 }, { text: 'same words', mark: 'same words', delay: 3500 }] });

// Spark's own message (an errand's outcome) arrives while two of the member's are on their way, in the main assistant's conversation.
const noteAmong = (d1, d2, where, split = 0) => async (page, T) => {
  await until(page, 'the main assistant connected', readyFn);
  await wrap(page, 'ReplyPermission');
  await say(page, 'hand this over: push the release branch');
  await until(page, 'the errand to wait for the member', () => !!document.querySelector('.thread .errand-waits .errand-ask'), null, 40000);
  await until(page, 'the main assistant\'s turn to end', idleFn, null, 30000);
  const errand = (await st(page)).errands[0];
  await wrap(page, 'SendMessage', { byText: { 'main one': { delay: d1 }, 'main two': { delay: d2 } } });
  // As the app's hub may deliver it (internal/chat/hub.go flush: "header and the parts that changed", every 60 ms):
  // Spark's message first without the part that says it is Spark's, and whole a moment later.
  if (split) await page.evaluate(async (ms) => {
    const core = await import('/src/mock/core.ts');
    const set = core.handlers.get('chat:message');
    for (const h of [...set]) {
      set.delete(h);
      set.add((u) => {
        const note = u.message && u.message.parts.find((p) => p.type === 'note');
        if (!note) return h(u);
        h({ ...u, message: { ...u.message, parts: u.message.parts.filter((p) => p.type !== 'note') }, order: u.order.filter((id) => id !== note.id) });
        setTimeout(() => h(u), ms);
        return undefined;
      });
    }
  }, split);
  const from = await storeUsersCount(page);
  await watchStore(page, from);
  await watch(page);
  await say(page, 'main one');
  await say(page, 'main two', 'Control+Enter');
  // The errand is allowed (through the stand-in, so the keys stay): its outcome comes as a message of Spark's own.
  await page.evaluate(async ([agent, session]) => { const app = window.go.desktop.App; const tr = await app.GetTranscript(agent, session); await window.__real.ReplyPermission(agent, tr.permissions[0].id, 'once'); }, [OTHER, errand.session]);
  const marks = ['main one', 'main two'];
  const t0 = Date.now();
  while (!((await serverHas(page, marks)) && (await serverOrder(page, from, marks)).includes('SPARK'))) { if (Date.now() - t0 > 60000) throw new Error('not everything reached the main conversation in 60 s: ' + JSON.stringify(await serverOrder(page, from, marks))); await page.waitForTimeout(200); }
  await until(page, 'the turns to end', settledFn, null, 90000);
  await page.waitForTimeout(1200);
  const dom = await watched(page);
  const tr = await storeWatched(page);
  const s = await st(page);
  console.log('   ' + T + 'the main conversation in the store:\n' + showStore(tr));
  const server = await serverOrder(page, from, marks);
  console.log('   ' + T + 'as the assistant has them: ' + JSON.stringify(server));
  check(where === 'between' ? JSON.stringify(server) === JSON.stringify(['main one', 'SPARK', 'main two']) : JSON.stringify(server) === JSON.stringify(['SPARK', 'main one', 'main two']), T + `Spark's message came ${where === 'between' ? 'between the two echoes' : 'before both echoes'} (the check's own timing)`, JSON.stringify(server));
  for (const k of marks) {
    const r = one(tr, k);
    check(r.most === 1 && r.fewest === 1 && r.endsAs === 'come', T + `"${k}": one bubble from the moment it shows to the end, and Spark's message does not stand for it`, JSON.stringify(r));
  }
  const spark = tr.map((x) => x.real.filter((u) => u.startsWith('SPARK')).length);
  const end = tr[tr.length - 1];
  check(Math.max(...spark) === 1 && end.pend.length === 0 && end.busy === false && !s.stop, T + 'Spark\'s message shows once; at the end nothing is on its way and nothing is busy', JSON.stringify({ sparkAtMost: Math.max(...spark), pending: end.pend, busy: end.busy, stop: s.stop }));
  check(s.users.filter((u) => u.includes('main one')).length === 1 && s.users.filter((u) => u.includes('main two')).length === 1, T + 'the thread shows each once at the end', JSON.stringify(s.users.slice(-4)));
};
cases.S6a = noteAmong(300, 7000, 'between');
cases.S6b = noteAmong(4500, 7500, 'before');
// … and Spark's message delivered in two updates, 150 ms apart: first its header and words, then the part that marks it as Spark's.
cases.S6c = noteAmong(300, 7000, 'between', 150);
cases.S6d = noteAmong(4500, 7500, 'before', 150);

// ---------- B: a first message of an ordinary new conversation ----------
const firstOfNew = (delay) => async (page, T) => {
  await newChat(page);
  await wrap(page, 'CreateSession', { delay });
  await wrap(page, 'SendMessage');
  await watch(page);
  await say(page, 'first of a new chat');
  await say(page, 'second right after');
  await page.click(box);
  await page.keyboard.type('third stays in the box');
  const early = await st(page);
  check(early.session === '' && early.users.join('|') === '(on its way) first of a new chat' && early.rows.join('|') === 'second right after' && early.store.pending[0].sent === false,
    T + 'before the conversation exists: the first on its way (not yet handed over), the second waiting', JSON.stringify({ session: early.session, users: early.users, rows: early.rows, pending: early.store.pending }));
  if (delay) {
    await page.waitForTimeout(delay / 2);
    const mid = await st(page);
    check(mid.users.join('|') === '(on its way) first of a new chat' && mid.rows.join('|') === 'second right after' && mid.store.busy === true, T + `half way through the ${delay / 1000} s the conversation takes to be made: still so, and busy`, JSON.stringify({ users: mid.users, rows: mid.rows, busy: mid.store.busy }));
  }
  await until(page, 'both sent and the turns ended', () => !document.querySelector('.send.stop') && !document.querySelector('.working') && !document.querySelector('.msg.pending') && document.querySelectorAll('.queue-row').length === 0 && document.querySelectorAll('.thread .msg.user').length === 2, null, 90000);
  await page.waitForTimeout(800);
  const tr = await watched(page);
  const s = await st(page);
  console.log(showTrace(tr));
  const a = seen(tr, 'first of a new chat');
  const b = seen(tr, 'second right after');
  check(a.most === 1 && a.atTheEnd === 1 && !a.goneMeanwhile && b.most === 1 && b.atTheEnd === 1, T + 'each has one bubble, never two, and the first is never gone meanwhile', JSON.stringify({ first: a, second: b }));
  const server = await serverUsers(page, FIRST, s.session);
  check(JSON.stringify(server) === JSON.stringify(['first of a new chat', 'second right after']) && (await calls(page, 'CreateSession')).length === 1 && (await calls(page, 'SendMessage')).length === 2, T + 'one conversation was made; each went once, the first before the second', JSON.stringify({ server, CreateSession: (await calls(page, 'CreateSession')).length, SendMessage: (await calls(page, 'SendMessage')).map((x) => x[2]) }));
  check(s.store.busy === false && !s.stop && s.store.pending.length === 0 && s.box === 'third stays in the box' && !s.chats.includes(FIRST + '|'), T + 'at the end: not busy, nothing on its way, the third still in the box, nothing under the unnamed key', JSON.stringify({ busy: s.store.busy, pending: s.store.pending, box: s.box, chats: s.chats }));
};
cases.B1 = firstOfNew(0);
cases.B2 = firstOfNew(5000);

// ---------- C: a send that fails ----------
const failedBubble = (page) => page.evaluate(() => { const m = document.querySelector('.thread .msg.user.pending'); return m ? { failed: !!m.querySelector('.bubble.failed'), text: m.textContent.trim().slice(0, 140), buttons: [...m.querySelectorAll('.link-btn')].map((b) => b.textContent) } : null; });
const retry = (page) => page.click('.thread .msg.user.pending .link-btn >> nth=0');

cases.C1 = async (page, T) => {
  await openKept(page);
  await wrap(page, 'SendMessage', { fail: 1 });
  const before = (await st(page)).users.length;
  await say(page, 'this one fails');
  await page.waitForSelector('.thread .msg.user.pending .bubble.failed', { timeout: 10000 });
  await page.waitForTimeout(300);
  let s = await st(page);
  const f = await failedBubble(page);
  check(f.failed && /made to fail by the check/.test(f.text) && f.buttons.length === 2, T + 'the error shows on the bubble, with Retry and Delete', JSON.stringify(f));
  check(s.store.busy === false && !s.stop, T + 'nothing stays busy', JSON.stringify({ busy: s.store.busy, stop: s.stop, footerMark: await page.evaluate(() => document.querySelector('footer.presence') ? document.querySelector('footer.presence').className : '') }));
  await watch(page);
  await retry(page);
  await until(page, 'the message sent and its turn ended', (n) => !document.querySelector('.send.stop') && !document.querySelector('.working') && !document.querySelector('.msg.pending') && document.querySelectorAll('.thread .msg.user').length === n + 1, before, 60000);
  await page.waitForTimeout(600);
  const tr = await watched(page);
  s = await st(page);
  const n = seen(tr, 'this one fails');
  const server = (await serverUsers(page, FIRST, s.session)).slice(before);
  check(n.most === 1 && n.atTheEnd === 1 && JSON.stringify(server) === JSON.stringify(['this one fails']) && s.store.busy === false && s.store.pending.length === 0, T + 'Retry sends it: one bubble, once on the assistant\'s side, not busy after', JSON.stringify({ bubbles: n, server, busy: s.store.busy, sendCalls: (await calls(page, 'SendMessage')).length }));
};

cases.C2 = async (page, T) => {
  await newChat(page);
  await wrap(page, 'CreateSession', { delay: 1500 });
  await wrap(page, 'SendMessage', { fail: 1 });
  await watch(page);
  await say(page, 'fails in a new chat');
  await say(page, 'second waits behind it');
  const early = await st(page);
  check(early.rows.join('|') === 'second waits behind it' && early.users.join('|') === '(on its way) fails in a new chat', T + 'before: the first on its way, the second waiting behind it', JSON.stringify({ users: early.users, rows: early.rows }));
  await page.waitForSelector('.thread .msg.user.pending .bubble.failed', { timeout: 10000 });
  await page.waitForTimeout(1200);
  let s = await st(page);
  const f = await failedBubble(page);
  console.log(showTrace(await watched(page)));
  console.log('   ' + T + 'sent to the assistant: ' + JSON.stringify((await calls(page, 'SendMessage')).map((a) => a[2])));
  console.log('   ' + T + 'after the failure: ' + JSON.stringify({ session: s.session, users: s.users, rows: s.rows, box: s.box, store: s.store, chats: s.chats }));
  check(s.session !== '' && f.failed && /made to fail by the check/.test(f.text) && !s.chats.includes(FIRST + '|'), T + 'the conversation was made; the error shows on the bubble there; nothing under the unnamed key', JSON.stringify({ session: s.session, bubble: f, chats: s.chats }));
  check(s.store.busy === false && !s.stop, T + 'nothing stays busy', JSON.stringify({ busy: s.store.busy, stop: s.stop }));
  check(s.rows.length === 0 && s.box === 'second waits behind it' && !s.users.some((u) => u.includes('second waits')), T + 'what waited behind it is back in the box, not sent ahead of the message that failed', JSON.stringify({ rows: s.rows, box: s.box, users: s.users }));
  await until(page, 'any turn to end', quietFn, null, 60000);
  await retry(page);
  await until(page, 'the message sent and its turn ended', () => !document.querySelector('.send.stop') && !document.querySelector('.msg.pending') && [...document.querySelectorAll('.thread .msg.user:not(.pending) .bubble')].some((b) => b.textContent.includes('fails in a new chat')), null, 60000);
  await page.waitForTimeout(500);
  s = await st(page);
  const server = await serverUsers(page, FIRST, s.session);
  check(server.filter((x) => x === 'fails in a new chat').length === 1 && server[0] === 'fails in a new chat' && s.store.busy === false && (await calls(page, 'CreateSession')).length === 1, T + 'Retry sends it once into that conversation, and it is the first message there', JSON.stringify({ server, busy: s.store.busy, box: s.box, CreateSession: (await calls(page, 'CreateSession')).length }));
};

cases.C3 = async (page, T) => {
  await newChat(page);
  await wrap(page, 'CreateSession', { delay: 1500, fail: 1 });
  await wrap(page, 'SendMessage');
  await watch(page);
  await say(page, 'no conversation can be made');
  await say(page, 'second waits behind it');
  const early = await st(page);
  check(early.rows.join('|') === 'second waits behind it' && early.users.join('|') === '(on its way) no conversation can be made', T + 'before: the first on its way, the second waiting behind it', JSON.stringify({ users: early.users, rows: early.rows }));
  await page.waitForSelector('.thread .msg.user.pending .bubble.failed', { timeout: 10000 });
  await page.waitForTimeout(1200);
  let s = await st(page);
  const f = await failedBubble(page);
  console.log(showTrace(await watched(page)));
  console.log('   ' + T + 'sent to the assistant: ' + JSON.stringify((await calls(page, 'SendMessage')).map((a) => a[2])));
  console.log('   ' + T + 'after the failure: ' + JSON.stringify({ session: s.session, users: s.users, rows: s.rows, box: s.box, store: s.store, chats: s.chats }));
  check(s.session === '' && f.failed && /made to fail by the check/.test(f.text), T + 'no conversation; the error shows on the bubble in the new chat', JSON.stringify({ session: s.session, bubble: f }));
  check(s.store.busy === false && !s.stop && s.rows.length === 0 && s.box === 'second waits behind it', T + 'nothing stays busy; what waited is back in the box', JSON.stringify({ busy: s.store.busy, stop: s.stop, rows: s.rows, box: s.box }));
  await retry(page);
  await until(page, 'the message sent and its turn ended', () => !document.querySelector('.send.stop') && !document.querySelector('.msg.pending') && document.querySelectorAll('.thread .msg.user').length === 1, null, 60000);
  await page.waitForTimeout(500);
  s = await st(page);
  const server = await serverUsers(page, FIRST, s.session);
  check(s.session !== '' && JSON.stringify(server) === JSON.stringify(['no conversation can be made']) && s.store.busy === false && s.box === 'second waits behind it' && !s.chats.includes(FIRST + '|'), T + 'Retry makes the conversation and sends it once; the second is still in the box', JSON.stringify({ session: s.session, server, busy: s.store.busy, box: s.box, chats: s.chats }));
};

cases.C4 = async (page, T) => {
  await openKept(page);
  await wrap(page, 'SendMessage');
  const before = (await st(page)).users.length;
  await say(page, 'a long one, please');
  await until(page, 'the turn to run', () => !!document.querySelector('.send.stop'));
  await setOpt(page, 'SendMessage', { fail: 1 });
  await say(page, 'join fails', 'Control+Enter');
  await page.waitForSelector('.thread .msg.user.pending .bubble.failed', { timeout: 10000 });
  let s = await st(page);
  check(s.stop && s.store.busy === true && s.store.pending.length === 1 && s.store.pending[0].error !== '', T + 'the error shows on the bubble and the turn that runs goes on', JSON.stringify({ stop: s.stop, busy: s.store.busy, pending: s.store.pending }));
  await until(page, 'the turn to end', quietFn, null, 60000);
  await page.waitForTimeout(500);
  s = await st(page);
  check(s.store.busy === false && s.store.pending.length === 1 && s.users[s.users.length - 1].startsWith('(failed) join fails'), T + 'when the turn has ended nothing is busy and the failed message is still there to send again', JSON.stringify({ busy: s.store.busy, users: s.users.slice(before) }));
  await retry(page);
  await until(page, 'the message sent and its turn ended', idleFn, null, 60000);
  await page.waitForTimeout(500);
  s = await st(page);
  const server = (await serverUsers(page, FIRST, s.session)).slice(before);
  check(JSON.stringify(server) === JSON.stringify(['a long one, please', 'join fails']) && s.store.busy === false && s.store.pending.length === 0 && s.users.filter((u) => u.includes('join fails')).length === 1, T + 'Retry sends it once: one bubble, not busy after', JSON.stringify({ server, busy: s.store.busy, users: s.users.slice(before) }));
};

cases.C5 = async (page, T) => {
  await newChat(page);
  await wrap(page, 'CreateSession');
  await wrap(page, 'SendMessage', { fail: 1 });
  await wrap(page, 'Attention');
  await watch(page);
  await say(page, 'fails alone in a new chat');
  await until(page, 'the error on the bubble', () => !!document.querySelector('.msg.user.pending .bubble.failed'), null, 20000);
  await page.waitForTimeout(1500);
  const tr = await watched(page);
  let s = await st(page);
  console.log(showTrace(tr));
  const unread = await page.evaluate(async () => Object.keys((await import('/src/store/index.ts')).getState().unread || {}).length);
  console.log('   ' + T + 'after the failure: ' + JSON.stringify({ users: s.users, store: s.store, stop: s.stop, session: s.session ? 'made' : '', Attention: (await calls(page, 'Attention')).length, unread }));
  check(s.users.join('|') === '(failed) fails alone in a new chat' && s.store.busy === false && !s.stop && s.store.pending.length === 1 && s.store.pending[0].error !== '', T + 'the error shows on the bubble in the conversation that was made; nothing stays busy', JSON.stringify({ users: s.users, busy: s.store.busy, stop: s.stop, pending: s.store.pending }));
  await retry(page);
  await until(page, 'sent and its turn ended', idleFn, null, 60000);
  await page.waitForTimeout(600);
  s = await st(page);
  const server = await serverUsers(page, FIRST, s.session);
  check(JSON.stringify(server) === JSON.stringify(['fails alone in a new chat']) && s.store.busy === false && s.store.pending.length === 0 && (await calls(page, 'CreateSession')).length === 1, T + 'Retry sends it once into that conversation; not busy after', JSON.stringify({ server, busy: s.store.busy, CreateSession: (await calls(page, 'CreateSession')).length }));
};

// ---------- D: commands and skills (the echo's text is not what was typed) ----------
const command = (text, join) => async (page, T) => {
  await openKept(page);
  await wrap(page, 'SendMessage');
  const before = (await st(page)).users.length;
  if (join) { await say(page, 'a long one, please'); await until(page, 'the turn to run', () => !!document.querySelector('.send.stop')); await page.waitForTimeout(500); }
  await watch(page);
  await page.click(box);
  await page.keyboard.type(text);
  await page.keyboard.press('Escape'); // closes the list of commands if it is open; the words stay
  await page.waitForTimeout(100);
  const typed = (await st(page)).box;
  await page.keyboard.press(join ? 'Control+Enter' : 'Enter');
  await page.waitForTimeout(200);
  const early = await st(page);
  await until(page, 'the turn to end', idleFn, null, 90000);
  await page.waitForTimeout(800);
  const tr = await watched(page);
  const s = await st(page);
  console.log('   ' + T + 'typed: ' + JSON.stringify(typed) + ' right after: ' + JSON.stringify({ users: early.users.slice(before), pending: early.store.pending }) + '\n' + showTrace(tr, before));
  const server = (await serverUsers(page, FIRST, s.session)).slice(before);
  const mine = s.users.slice(before);
  const most = Math.max(...tr.map((x) => x.users.length)) - before;
  check(s.store.pending.length === 0 && !mine.some((u) => u.startsWith('(on its way)')) && mine.length === (join ? 2 : 1) && most === (join ? 2 : 1), T + 'the message settles when its echo comes: one bubble for it, at no time a second one, none left on its way', JSON.stringify({ shown: mine, mostAtOnce: most, pending: s.store.pending }));
  check(s.store.busy === false && !s.stop && server.length === (join ? 2 : 1) && (await calls(page, 'SendMessage')).filter((a) => a[2] === text).length === 1, T + 'it went once and nothing stays busy', JSON.stringify({ server, busy: s.store.busy, sent: (await calls(page, 'SendMessage')).map((a) => a[2]) }));
};
cases.D1 = command('/review the retry loop', false);
cases.D2 = command('/explain-code src/server.go', false);
cases.D3 = command('/review the retry loop again', true);

// ---------- E: two messages one right after the other ----------
cases.E = async (page, T) => {
  await openKept(page);
  await wrap(page, 'SendMessage');
  const before = (await st(page)).users.length;
  await watch(page);
  await say(page, 'quick one');
  await say(page, 'quick two');
  const early = await st(page);
  check(early.rows.join('|') === 'quick two' && early.users.slice(before).join('|').includes('quick one'), T + 'the first is sent, the second waits', JSON.stringify({ users: early.users.slice(before), rows: early.rows }));
  await until(page, 'both sent and the turns ended', (n) => !document.querySelector('.send.stop') && !document.querySelector('.working') && !document.querySelector('.msg.pending') && document.querySelectorAll('.queue-row').length === 0 && document.querySelectorAll('.thread .msg.user').length === n + 2, before, 90000);
  await page.waitForTimeout(800);
  const tr = await watched(page);
  const s = await st(page);
  console.log(showTrace(tr, before));
  const a = seen(tr, 'quick one');
  const b = seen(tr, 'quick two');
  const server = (await serverUsers(page, FIRST, s.session)).slice(before);
  check(a.most === 1 && !a.goneMeanwhile && b.most === 1 && !b.goneMeanwhile && JSON.stringify(server) === JSON.stringify(['quick one', 'quick two']) && s.store.busy === false && s.store.pending.length === 0, T + 'at the first turn\'s end the second goes: one bubble each, in order, once each, not busy after', JSON.stringify({ first: a, second: b, server, busy: s.store.busy }));
};

// ---------- F: a message sent while the assistant is still starting ----------
cases.F = async (page, T) => {
  await until(page, 'the first assistant connected', readyFn);
  await page.click(`.pane .agent:has-text("${OTHER}")`);
  await until(page, 'the other assistant selected', async (other) => (await import('/src/store/index.ts')).getState().agent === other, OTHER);
  await page.click('.pane .side-new');
  await wrap(page, 'SendMessage');
  await wrap(page, 'CreateSession');
  await watch(page);
  await say(page, 'sent while it starts');
  await say(page, 'second while it starts');
  const early = await st(page);
  check(early.agentState !== 'ready' && early.users.join('|') === '(on its way) sent while it starts' && early.rows.join('|') === 'second while it starts' && early.store.pending[0].sent === false && (await calls(page, 'SendMessage')).length === 0,
    T + 'the assistant is not connected yet: the first is on its way (not handed over), the second waits, nothing was sent', JSON.stringify({ assistant: early.agentState, users: early.users, rows: early.rows, pending: early.store.pending }));
  await until(page, 'both sent and the turns ended', () => !document.querySelector('.send.stop') && !document.querySelector('.working') && !document.querySelector('.msg.pending') && document.querySelectorAll('.queue-row').length === 0 && document.querySelectorAll('.thread .msg.user').length === 2, null, 90000);
  await page.waitForTimeout(800);
  const tr = await watched(page);
  const s = await st(page);
  console.log(showTrace(tr));
  const a = seen(tr, 'sent while it starts');
  const server = await serverUsers(page, OTHER, s.session);
  check(a.most === 1 && !a.goneMeanwhile && JSON.stringify(server) === JSON.stringify(['sent while it starts', 'second while it starts']) && s.store.busy === false && s.store.pending.length === 0 && (await calls(page, 'CreateSession')).length === 1,
    T + 'once it is connected both go, in order, once each; the first bubble was never gone; not busy after', JSON.stringify({ first: a, server, busy: s.store.busy, assistant: s.agentState }));
};

// ---------- G: pasted texts of two sides, Preview, undo ----------
cases.G1 = async (page, T) => {
  await openKept(page);
  await wrap(page, 'SendMessage');
  await say(page, 'a long one, please');
  await until(page, 'the turn to run', () => !!document.querySelector('.send.stop'));
  // A message that waits, with a pasted text of its own.
  await page.click(box);
  await paste(page, 'Q');
  await page.waitForTimeout(250); // the page puts the caret back one frame after a paste
  await page.keyboard.type('queued with a paste');
  await page.keyboard.press('Enter');
  await page.waitForSelector('.queue-row');
  // What is being written, with a pasted text too, open in Preview.
  await page.click(box);
  await page.keyboard.type('draft words');
  await page.waitForTimeout(1100);
  await paste(page, 'D');
  await page.waitForTimeout(200);
  await page.click('.composer [data-action="paste-preview"]');
  await page.waitForSelector('[data-action="paste-editor"]');
  let s = await st(page);
  console.log('   ' + T + 'before: ' + JSON.stringify({ rows: s.rows, box: s.box, pastes: s.pastes, chips: s.chips, preview: s.preview, editor: s.editor }));
  check(s.rows.length === 1 && s.box === 'draft words' && s.pastes.join('|') === 'Pasted text #1:DDD' && s.editor === 'DDD', T + 'before: one message waits with its pasted text; the box has words and a pasted text of its own, open in Preview', JSON.stringify({ rows: s.rows, box: s.box, pastes: s.pastes, preview: s.preview }));
  const previewBefore = s.preview;
  // The turn is stopped: what waited goes back into the box.
  await page.click('.send.stop');
  await until(page, 'the waiting message back in the box', () => document.querySelectorAll('.queue-row').length === 0 && document.querySelector('.composer textarea').value.includes('queued with a paste'), null, 15000);
  await page.waitForTimeout(400);
  s = await st(page);
  console.log('   ' + T + 'after the stop: ' + JSON.stringify({ box: s.box, pastes: s.pastes, chips: s.chips, preview: s.preview, editor: s.editor }));
  const names = s.pastes.map((p) => p.split(':')[0]);
  check(s.box === 'queued with a paste\n\ndraft words' && s.pastes.length === 2 && new Set(names).size === 2, T + 'the box has both words and both pasted texts, under two names', JSON.stringify({ box: s.box, pastes: s.pastes, chips: s.chips }));
  const dNow = (s.pastes.find((p) => p.endsWith(':DDD')) || '').split(':')[0];
  check(s.editor !== 'DDD' || (s.preview || '').includes(dNow.replace('Pasted text ', '')) , T + 'the pasted text open in Preview is shown under the name it has in the box now', JSON.stringify({ previewNameBefore: previewBefore, previewNameNow: s.preview, showing: s.editor, nameInTheBox: dNow, chips: s.chips }));
  await page.click(box);
  await page.keyboard.press('Control+z');
  const z = await st(page);
  await page.keyboard.press('Control+y');
  const y = await st(page);
  check(z.box === 'draft words' && z.pastes.join('|') === 'Pasted text #1:DDD' && y.box === s.box && y.pastes.join('|') === s.pastes.join('|'), T + 'Ctrl+Z gives back the box as it was before the message came back; Ctrl+Y gives the joined one again', JSON.stringify({ undo: { box: z.box, pastes: z.pastes }, redo: { box: y.box, pastes: y.pastes } }));
  await page.keyboard.press('Enter');
  await until(page, 'the message sent and its turn ended', idleFn, null, 60000);
  const sent = (await calls(page, 'SendMessage')).map((a) => a[2]);
  const full = await page.evaluate(async () => { const g = (await import('/src/store/index.ts')).getState(); const tr = await window.go.desktop.App.GetTranscript(g.agent, g.session); const u = tr.messages.filter((m) => m.role === 'user').pop(); return u.parts.filter((p) => p.type === 'text').map((p) => p.text).join(''); });
  check(sent.length === 2 && full.includes('Q'.repeat(11000)) && full.includes('D'.repeat(11000)) && full.includes('queued with a paste') && full.includes('draft words'), T + 'sent, the one message has both words and both pasted texts, once', JSON.stringify({ sendCalls: sent.length, length: full.length }));
};

cases.G2 = async (page, T) => {
  await until(page, 'the assistant connected', readyFn);
  // The unnamed draft: words and a pasted text, open in Preview.
  await page.click('.pane .side-new');
  await page.click(box);
  await page.keyboard.type('words of the new chat');
  await page.waitForTimeout(1100);
  await paste(page, 'N');
  await page.waitForTimeout(200);
  await page.click('.composer [data-action="paste-preview"]');
  await page.waitForSelector('[data-action="paste-editor"]');
  let s = await st(page);
  const opened = { preview: s.preview, editor: s.editor };
  // The kept conversation's own box: words and a pasted text.
  await page.click(`.pane .session >> text=${KEPT}`);
  await until(page, 'the conversation', () => document.querySelectorAll('.thread .msg.assistant').length > 0);
  s = await st(page);
  console.log('   ' + T + 'the new chat\'s pasted text was open in Preview: ' + JSON.stringify(opened) + '; after going to the other conversation Preview shows: ' + JSON.stringify({ preview: s.preview, editor: s.editor }));
  const stillOpen = s.editor === 'NNN';
  await page.click(box);
  await page.keyboard.type('words of the kept one');
  await page.waitForTimeout(1100);
  await paste(page, 'K');
  await page.waitForTimeout(300);
  s = await st(page);
  const kept = s.session;
  const beforeMerge = { box: s.box, pastes: s.pastes };
  await page.click('.pane .agent.selected .row-more');
  await page.click('.menu >> text=Make it the main assistant');
  await page.waitForSelector('.modal [data-action="main-confirm"]');
  await page.click('.modal .choice >> nth=1');
  await page.click('.modal [data-action="main-confirm"]');
  await page.waitForSelector('.modal', { state: 'detached' });
  await until(page, 'the main assistant', () => !!document.querySelector('.pane[data-pane="main"]'));
  await page.waitForTimeout(400);
  s = await st(page);
  console.log('   ' + T + 'after the merge: ' + JSON.stringify({ session: s.session === kept ? 'the kept one' : s.session, box: s.box, pastes: s.pastes, chips: s.chips, preview: s.preview, editor: s.editor, drafts: s.drafts }));
  check(s.box === 'words of the kept one\n\nwords of the new chat' && s.pastes.join('|') === 'Pasted text #1:KKK|Pasted text #2:NNN', T + 'merged: the kept one\'s words and pasted text first; the new chat\'s pasted text takes the next number', JSON.stringify({ box: s.box, pastes: s.pastes, chips: s.chips }));
  if (stillOpen || s.editor === 'NNN') check(s.editor === 'NNN' && /#2/.test(s.preview || ''), T + 'the new chat\'s pasted text, open in Preview when its draft moved, is shown under its new name', JSON.stringify({ preview: s.preview, editor: s.editor }));
  else console.log('   ' + T + 'Preview no longer showed the new chat\'s pasted text when the draft moved (it shows: ' + JSON.stringify({ preview: s.preview, editor: s.editor }) + '), so the name in Preview could not be looked at this way');
  await page.click(box);
  const steps = [];
  for (let i = 0; i < 3; i++) { await page.keyboard.press('Control+z'); const x = await st(page); steps.push({ box: x.box, pastes: x.pastes }); }
  console.log('   ' + T + 'Ctrl+Z three times: ' + JSON.stringify(steps));
  check(steps[0].box === beforeMerge.box && steps[0].pastes.join('|') === beforeMerge.pastes.join('|'), T + 'one Ctrl+Z gives back what was in the box before the merge, all of it', JSON.stringify({ wasBefore: beforeMerge, afterOneUndo: steps[0] }));
  check(!steps.slice(1).some((x) => x.box.includes('words of the new chat')), T + 'further Ctrl+Z undoes the kept conversation\'s own writing, and brings nothing of the new chat back', JSON.stringify(steps.slice(1)));
  for (let i = 0; i < 3; i++) await page.keyboard.press('Control+y');
  const again = await st(page);
  check(again.box === s.box && again.pastes.join('|') === s.pastes.join('|'), T + 'Ctrl+Y gives the merged text and both pasted texts again', JSON.stringify({ box: again.box, pastes: again.pastes }));
  if (again.editor === 'NNN' || stillOpen) console.log('   ' + T + 'Preview after undo and redo: ' + JSON.stringify({ preview: again.preview, editor: again.editor, chips: again.chips }));
};

// ---------- H: the permission card under the pointer and the keys ----------
cases.H1 = async (page, T) => {
  await newChat(page);
  await wrap(page, 'ReplyPermission');
  await say(page, 'hello there');
  await until(page, 'the first turn to end', idleFn, null, 60000);
  await page.click(box);
  await page.keyboard.type('half written');
  await page.keyboard.press('Home');
  for (let i = 0; i < 4; i++) await page.keyboard.press('ArrowRight');
  const answers = ['once', 'always', 'reject'];
  for (let i = 0; i < 3; i++) {
    await askThroughApp(page, 'commit and push this');
    await page.waitForSelector(CARD, { timeout: 40000 });
    await page.waitForTimeout(300);
    const before = await st(page);
    const p = await pressMiddle(page, i);
    await page.waitForSelector(CARD, { state: 'detached', timeout: 5000 }).catch(() => null);
    const after = await st(page);
    const r = await replies(page);
    check(before.keys === 'message box' && r.length === i + 1 && r[i] === answers[i] && after.store.permissions === 0, T + `with the keys and words in the box, a press at the middle of button ${i + 1} answers "${answers[i]}"`, JSON.stringify({ keysBefore: before.keys, answers: r, buttons: p.before, whileHeld: p.held }));
    check(after.box === 'half written' && after.caret[0] === 4 && after.caret[1] === 4 && after.keys === 'message box', T + `… and the box keeps its words, its caret and the keys`, JSON.stringify({ box: after.box, caret: after.caret, keys: after.keys, focus: after.focus }));
    await until(page, 'the turn to end', quietFn, null, 40000);
  }
};

const widths = (lang) => async (page, T) => {
  const always = { en: 'Always allow', 'zh-Hans': '始终允许', 'zh-Hant-HK': '一律允許' }[lang];
  await newChat(page);
  await wrap(page, 'ReplyPermission');
  await say(page, 'hello there');
  await until(page, 'the first turn to end', idleFn, null, 60000);
  let n = 0;
  for (const width of [1500, 1100, 860, 620, 420]) {
    await page.setViewportSize({ width, height: 950 });
    await page.waitForTimeout(250);
    await page.evaluate(() => { if (document.activeElement && document.activeElement.blur) document.activeElement.blur(); });
    await askThroughApp(page, 'commit and push this');
    await page.waitForSelector(CARD, { timeout: 40000 });
    await page.waitForTimeout(350);
    const before = await st(page);
    const p = await pressMiddle(page, 1);
    await page.waitForSelector(CARD, { state: 'detached', timeout: 4000 }).catch(() => null);
    const r = await replies(page);
    n++;
    check(p.before[1].startsWith(always) && r.length === n && r[n - 1] === 'always', T + `${width}px wide: a press at the middle of "${always}" answers`, JSON.stringify({ keysWere: before.keys + ' ' + before.focus, pressedAt: p.x, buttons: p.before, whileHeld: p.held, answers: r.slice(-1), card: (await page.$(CARD)) ? 'still there' : 'gone' }));
    if (await page.$(CARD)) { await page.evaluate(() => document.querySelector('.thread .permission[role="alertdialog"] .btn.ghost').click()); n++; }
    await until(page, 'the turn to end', quietFn, null, 40000);
  }
};
cases.H2en = widths('en');
cases.H2hans = widths('zh-Hans');
cases.H2hant = widths('zh-Hant-HK');

cases.H3 = async (page, T) => {
  await newChat(page);
  await wrap(page, 'ReplyPermission');
  const ask = async (first) => { if (first) await say(page, 'commit and push this'); else await askThroughApp(page, 'commit and push this'); await page.waitForSelector(CARD, { timeout: 40000 }); await page.waitForTimeout(300); };
  const done = async () => { await page.waitForSelector(CARD, { state: 'detached', timeout: 5000 }).catch(() => null); await until(page, 'the turn to end', quietFn, null, 40000); };
  // Enter on the button that has the keys.
  await ask(true);
  let s = await st(page);
  check(s.keys === 'permission card' && /Allow once/.test(s.focus), T + 'the card appears and takes the keys, on "Allow once"', JSON.stringify({ keys: s.keys, focus: s.focus }));
  await page.keyboard.press('Enter');
  await done();
  check((await replies(page)).join(',') === 'once', T + 'Enter answers once', JSON.stringify(await replies(page)));
  // Tab to the middle button, Enter.
  await ask(false);
  await page.keyboard.press('Tab');
  s = await st(page);
  await page.keyboard.press('Enter');
  await done();
  check(/Always allow/.test(s.focus) && (await replies(page)).join(',') === 'once,always', T + 'Tab moves the keys to "Always allow" and Enter there answers always', JSON.stringify({ focusAfterTab: s.focus, answers: await replies(page) }));
  // Tab twice to Reject, Enter.
  await ask(false);
  await page.keyboard.press('Tab');
  await page.keyboard.press('Tab');
  s = await st(page);
  await page.keyboard.press('Enter');
  await done();
  check(/Reject/.test(s.focus) && (await replies(page)).join(',') === 'once,always,reject', T + 'Tab twice moves them to "Reject" and Enter there rejects', JSON.stringify({ focusAfterTabs: s.focus, answers: await replies(page) }));
  // Escape.
  await ask(false);
  await page.keyboard.press('Escape');
  await done();
  s = await st(page);
  check((await replies(page)).join(',') === 'once,always,reject,reject' && /没有推送/.test(await lastReply(page)), T + 'Escape rejects (the turn is not stopped: the assistant answers that it did not push)', JSON.stringify({ answers: await replies(page), reply: (await lastReply(page)).slice(-40) }));
  // Typing goes to the box; the card stays; a click then answers and the words stay.
  await ask(false);
  await page.keyboard.type('xy');
  s = await st(page);
  check(s.box === 'xy' && s.keys === 'message box' && s.store.permissions === 1, T + 'typing goes to the box, and the card still waits', JSON.stringify({ box: s.box, keys: s.keys, waiting: s.store.permissions }));
  const p = await pressMiddle(page, 0);
  await done();
  s = await st(page);
  check((await replies(page)).join(',') === 'once,always,reject,reject,once' && s.box === 'xy' && s.keys === 'message box', T + 'a press on "Allow once" then answers once; the words and the keys stay in the box', JSON.stringify({ answers: await replies(page), box: s.box, keys: s.keys, buttons: p.before, whileHeld: p.held }));
  // After a press on a button of a card that has the keys, the keys are still on the card's first button: Enter and Escape as before.
  await page.evaluate(async () => { const store = await import('/src/store/index.ts'); const g = store.getState(); store.clearDraft(store.chatKey(g.agent, g.session)); });
  await page.evaluate(() => document.activeElement && document.activeElement.blur());
  await ask(false);
  s = await st(page);
  const held = await page.evaluate(() => { const el = document.querySelectorAll('.thread .permission[role="alertdialog"] .permission-actions button')[1]; const r = el.getBoundingClientRect(); return { x: r.left + r.width / 2, y: r.top + r.height / 2 }; });
  await page.mouse.move(held.x, held.y);
  await page.mouse.down();
  const during = await st(page);
  await page.mouse.move(held.x, held.y - 120); // dragged off the button before the release: no click
  await page.mouse.up();
  await page.waitForTimeout(200);
  const afterDrag = await st(page);
  check(s.keys === 'permission card' && during.keys === 'permission card' && /Allow once/.test(during.focus) && afterDrag.store.permissions === 1 && (await replies(page)).length === 5, T + 'a press on "Always allow" that is dragged off before the release answers nothing, and the keys stay on "Allow once"', JSON.stringify({ keysWhileHeld: during.focus, stillWaiting: afterDrag.store.permissions, answers: (await replies(page)).length }));
  await page.keyboard.press('Enter');
  await done();
  check((await replies(page)).join(',') === 'once,always,reject,reject,once,once', T + 'Enter then still answers once', JSON.stringify(await replies(page)));
};

// ---------- I: who has the keys when a conversation opens ----------
cases.I1 = async (page, T) => {
  await until(page, 'the assistant connected', readyFn);
  await page.waitForTimeout(300);
  const seenAt = [];
  let s = await st(page);
  seenAt.push(['the page as it starts (new chat)', s.keys]);
  await page.click(`.pane .session >> text=${KEPT}`);
  await until(page, 'the conversation', () => document.querySelectorAll('.thread .msg.assistant').length > 0);
  await page.waitForTimeout(300);
  seenAt.push(['a conversation with no card', (await st(page)).keys]);
  await page.click('.pane .session >> nth=2');
  await page.waitForTimeout(500);
  seenAt.push(['another conversation', (await st(page)).keys]);
  await page.click('.pane .side-new');
  await page.waitForTimeout(300);
  seenAt.push(['New chat', (await st(page)).keys]);
  await page.click(`.pane .agent:has-text("${OTHER}")`);
  await page.waitForTimeout(500);
  seenAt.push(['another assistant', (await st(page)).keys]);
  check(seenAt.every(([, k]) => k === 'message box'), T + 'a conversation that opens with no card gives the box the keys', JSON.stringify(seenAt));
};

cases.I2 = async (page, T) => {
  await newChat(page);
  await wrap(page, 'ReplyPermission');
  await say(page, 'commit and push this');
  await page.waitForSelector(CARD, { timeout: 40000 });
  await page.waitForTimeout(300);
  await page.keyboard.type('abc'); // goes to the box
  let s = await st(page);
  const mine = s.session;
  check(s.box === 'abc' && s.keys === 'message box', T + 'before: words typed while the card waits are in the box', JSON.stringify({ box: s.box, keys: s.keys }));
  await page.click(`.pane .session >> text=${KEPT}`);
  await until(page, 'the other conversation', async (mine) => (await import('/src/store/index.ts')).getState().session !== mine, mine);
  await page.waitForTimeout(400);
  await page.click('.pane .session >> nth=0');
  await until(page, 'the conversation whose request waits', async (mine) => (await import('/src/store/index.ts')).getState().session === mine, mine);
  await page.waitForSelector(CARD);
  await page.waitForTimeout(600);
  s = await st(page);
  console.log('   ' + T + 'opened again, with words in its box and its request waiting: ' + JSON.stringify({ keys: s.keys, focus: s.focus, box: s.box, caret: s.caret }));
  check(s.keys === 'permission card' && s.box === 'abc', T + 'opened again with its request waiting and words in its box: the card has the keys, the words are there', JSON.stringify({ keys: s.keys, focus: s.focus, box: s.box }));
  await page.keyboard.type('x');
  s = await st(page);
  check(s.box === 'abcx' && s.keys === 'message box', T + 'a letter typed then lands in the box after the words that are there', JSON.stringify({ box: s.box, caret: s.caret, keys: s.keys }));
  await page.evaluate(async () => { const store = await import('/src/store/index.ts'); const g = store.getState(); store.clearDraft(store.chatKey(g.agent, g.session)); });
  await page.click(`.pane .session >> text=${KEPT}`);
  await until(page, 'the other conversation', async (mine) => (await import('/src/store/index.ts')).getState().session !== mine, mine);
  await page.waitForTimeout(400);
  await page.click('.pane .session >> nth=0');
  await page.waitForSelector(CARD);
  await page.waitForTimeout(600);
  s = await st(page);
  await page.keyboard.press('Escape');
  await page.waitForSelector(CARD, { state: 'detached', timeout: 5000 }).catch(() => null);
  await until(page, 'the turn to end', quietFn, null, 40000);
  check(s.keys === 'permission card' && (await replies(page)).join(',') === 'reject' && /没有推送/.test(await lastReply(page)), T + 'opened once more with an empty box: Escape rejects, and the turn goes on to its end', JSON.stringify({ keys: s.keys, answers: await replies(page), reply: (await lastReply(page)).slice(-40) }));
};

cases.I4 = async (page, T) => {
  await newChat(page);
  await wrap(page, 'ReplyQuestion');
  await say(page, 'ask me before you write');
  await page.waitForSelector('.thread .question', { timeout: 40000 });
  await page.waitForTimeout(300);
  await page.keyboard.type('abc'); // goes to the box
  let s = await st(page);
  const mine = s.session;
  check(s.box === 'abc' && s.keys === 'message box', T + 'before: words typed while the question waits are in the box', JSON.stringify({ box: s.box, keys: s.keys }));
  await page.click(`.pane .session >> text=${KEPT}`);
  await until(page, 'the other conversation', async (mine) => (await import('/src/store/index.ts')).getState().session !== mine, mine);
  await page.waitForTimeout(400);
  await page.click('.pane .session >> nth=0');
  await page.waitForSelector('.thread .question');
  await page.waitForTimeout(600);
  s = await st(page);
  console.log('   ' + T + 'opened again, with words in its box and its question waiting: ' + JSON.stringify({ keys: s.keys, focus: s.focus, box: s.box, caret: s.caret }));
  await page.keyboard.type('x');
  const after = await st(page);
  check(after.box === 'abcx', T + 'opened again with its question waiting and words in its box: a letter typed then lands after the words that are there', JSON.stringify({ keysWhenOpened: s.keys, box: after.box, caret: after.caret, keys: after.keys }));
};

cases.I3 = async (page, T) => {
  await newChat(page);
  await wrap(page, 'ReplyQuestion');
  await wrap(page, 'RejectQuestion');
  await wrap(page, 'Abort');
  await say(page, 'ask me before you write');
  await page.waitForSelector('.thread .question', { timeout: 40000 });
  await page.waitForTimeout(300);
  let s = await st(page);
  const mine = s.session;
  check(s.keys === 'question card', T + 'the question appears and takes the keys', JSON.stringify({ keys: s.keys, focus: s.focus }));
  await page.click(`.pane .session >> text=${KEPT}`);
  await until(page, 'the other conversation', async (mine) => (await import('/src/store/index.ts')).getState().session !== mine, mine);
  await page.waitForTimeout(400);
  await page.click('.pane .session >> nth=0');
  await page.waitForSelector('.thread .question');
  await page.waitForTimeout(600);
  s = await st(page);
  check(s.keys === 'question card', T + 'left and opened again while the question waits: the card has the keys', JSON.stringify({ keys: s.keys, focus: s.focus }));
  await page.keyboard.press('Escape');
  await page.waitForTimeout(600);
  s = await st(page);
  check(s.store.questions === 1 && s.stop && (await calls(page, 'Abort')).length === 0 && (await calls(page, 'RejectQuestion')).length === 0, T + 'Escape there leaves the question waiting and does not stop the turn', JSON.stringify({ waiting: s.store.questions, turnRuns: s.stop, keys: s.keys, Abort: (await calls(page, 'Abort')).length }));
  await page.click('.thread .question .question-option >> nth=1');
  if (await page.$('.thread .question [data-action="question-answer"]')) await page.click('.thread .question [data-action="question-answer"]');
  await page.waitForSelector('.thread .question', { state: 'detached', timeout: 5000 });
  await until(page, 'the turn to end', idleFn, null, 40000);
  check((await calls(page, 'ReplyQuestion')).length === 1 && /Production/.test(await lastReply(page)), T + 'then answered with the pointer: the answer goes and the turn ends', JSON.stringify({ answers: (await calls(page, 'ReplyQuestion')).map((a) => a[2]), reply: (await lastReply(page)).slice(-50) }));
};

// ---------- J: the question card ----------
cases.J = async (page, T) => {
  await newChat(page);
  await wrap(page, 'ReplyQuestion');
  await wrap(page, 'RejectQuestion');
  const shape = () => page.evaluate(() => { const c = document.querySelector('.thread .question'); return c ? { items: c.querySelectorAll('.question-item').length, options: [...c.querySelectorAll('.question-option')].map((o) => o.querySelector('.question-label').textContent + (o.classList.contains('on') ? ' (on)' : '')), own: !!c.querySelector('.question-own'), buttons: [...c.querySelectorAll('.permission-actions button')].map((b) => b.textContent.trim() + (b.disabled ? ' (disabled)' : '')) } : null; });
  // One question, answered by an option and the button.
  await say(page, 'ask me before you write');
  await page.waitForSelector('.thread .question', { timeout: 40000 });
  await page.waitForTimeout(300);
  let s = await st(page);
  let q = await shape();
  check(q.items === 1 && q.options.join('|') === 'Staging|Production' && s.keys === 'question card', T + 'one question with its two options; the card has the keys', JSON.stringify({ card: q, keys: s.keys, focus: s.focus }));
  await page.click('.thread .question .question-option >> nth=1');
  q = await shape();
  if (await page.$('.thread .question')) {
    const b = await page.$('.thread .question [data-action="question-answer"]');
    if (b) await b.click();
  }
  await page.waitForSelector('.thread .question', { state: 'detached', timeout: 5000 });
  await until(page, 'the turn to end', idleFn, null, 40000);
  check(JSON.stringify((await calls(page, 'ReplyQuestion')).map((a) => a[2])) === JSON.stringify([[['Production']]]) && /Production/.test(await lastReply(page)), T + 'an option picked and answered: the answer goes, the turn ends', JSON.stringify({ afterPick: q, answers: (await calls(page, 'ReplyQuestion')).map((a) => a[2]), reply: (await lastReply(page)).slice(-40) }));
  // Two questions, one of them with several answers.
  await say(page, 'ask me several things');
  await page.waitForSelector('.thread .question', { timeout: 40000 });
  await page.waitForTimeout(300);
  q = await shape();
  await page.click('.thread .question .question-item >> nth=0 >> .question-option >> nth=0');
  await page.click('.thread .question .question-item >> nth=1 >> .question-option >> nth=0');
  await page.click('.thread .question .question-item >> nth=1 >> .question-option >> nth=1');
  const picked = await shape();
  await page.click('.thread .question [data-action="question-answer"]');
  await page.waitForSelector('.thread .question', { state: 'detached', timeout: 5000 });
  await until(page, 'the turn to end', idleFn, null, 40000);
  const second = (await calls(page, 'ReplyQuestion'))[1];
  check(q.items === 2 && JSON.stringify(second && second[2]) === JSON.stringify([['Staging'], ['New features', 'Fixes']]) && /Staging/.test(await lastReply(page)), T + 'two questions, one with several answers: all picked answers go, the turn ends', JSON.stringify({ card: q, picked: picked.options, answers: second && second[2], reply: (await lastReply(page)).slice(-50) }));
  // An answer of the member's own, sent with Enter.
  await say(page, 'ask me again');
  await page.waitForSelector('.thread .question', { timeout: 40000 });
  await page.waitForTimeout(300);
  await page.click('.thread .question .question-own');
  await page.keyboard.type('Canary');
  await page.keyboard.press('Enter');
  await page.waitForSelector('.thread .question', { state: 'detached', timeout: 5000 });
  await until(page, 'the turn to end', idleFn, null, 40000);
  const third = (await calls(page, 'ReplyQuestion'))[2];
  check(JSON.stringify(third && third[2]) === JSON.stringify([['Canary']]) && /Canary/.test(await lastReply(page)), T + 'an answer of the member\'s own, sent with Enter: it goes, the turn ends', JSON.stringify({ answers: third && third[2], reply: (await lastReply(page)).slice(-40) }));
  // Dismissed.
  await say(page, 'ask me once more');
  await page.waitForSelector('.thread .question', { timeout: 40000 });
  await page.waitForTimeout(300);
  await page.click('.thread .question [data-action="question-dismiss"]');
  await page.waitForSelector('.thread .question', { state: 'detached', timeout: 5000 });
  await until(page, 'the turn to end', idleFn, null, 40000);
  s = await st(page);
  check((await calls(page, 'RejectQuestion')).length === 1 && (await calls(page, 'ReplyQuestion')).length === 3 && s.store.busy === false, T + 'dismissed: the question is turned down, the turn ends, nothing stays busy', JSON.stringify({ RejectQuestion: (await calls(page, 'RejectQuestion')).length, busy: s.store.busy, reply: (await lastReply(page)).slice(-40) }));
};

// ---------- K: an errand's row whose errand has no conversation ----------
cases.K = async (page, T) => {
  await until(page, 'the main assistant connected', readyFn);
  await say(page, 'hand this over: look at the nightly export');
  const row = '.pane[data-pane="main"] .session.errand';
  await page.waitForSelector(row, { timeout: 20000 });
  let s = await st(page);
  const early = s.errands[0];
  await page.click(row);
  await page.waitForTimeout(300);
  s = await st(page);
  check(early.session === '' && early.state === 'starting' && s.agent === FIRST && s.pane === 'main' && s.toasts.join('|') === `${OTHER} has not started on it yet.`, T + 'the row of an errand that has no conversation yet: a toast says so, and the window stays on the main assistant', JSON.stringify({ errand: early, agent: s.agent, pane: s.pane, toasts: s.toasts }));
  await until(page, 'the errand to have its conversation', async () => { const e = (await import('/src/store/index.ts')).getState().errands[0]; return !!e && e.session !== ''; }, null, 30000);
  await page.click(row);
  await until(page, 'the errand\'s conversation', async (other) => { const g = (await import('/src/store/index.ts')).getState(); return g.agent === other && g.session === g.errands[0].session; }, OTHER, 10000);
  s = await st(page);
  check(s.agent === OTHER && s.session === s.errands[0].session, T + 'once it has its conversation the row opens it', JSON.stringify({ agent: s.agent, session: s.session, errand: s.errands[0] }));
  // An errand that never started: put into the page's list as the stand-in would report it.
  await page.click('.rail [data-nav="main"]');
  await page.waitForSelector('.pane[data-pane="main"]');
  await page.waitForTimeout(3500); // the earlier toast goes
  await page.evaluate(async ([main, other]) => {
    const core = await import('/src/mock/core.ts');
    const g = (await import('/src/store/index.ts')).getState();
    const now = new Date().toISOString();
    core.emit('errands:changed', [{ id: 'abc123', from: main, agent: other, session: '', title: 'never started', started: now, sent: now, turns: 1, state: 'failed', error: other + ' could not be started', ended: now, told: true }, ...g.errands]);
  }, [FIRST, OTHER]);
  await page.waitForSelector(`${row}[data-errand="abc123"]`, { timeout: 5000 });
  await page.click(`${row}[data-errand="abc123"]`);
  await page.waitForTimeout(300);
  s = await st(page);
  check(s.agent === FIRST && s.pane === 'main' && s.toasts.includes(`${OTHER} did not start on it, so there is no conversation to open.`), T + 'the row of an errand that never started (put into the list by the check): the other toast, and the window stays', JSON.stringify({ agent: s.agent, pane: s.pane, toasts: s.toasts }));
};

// ---------- L: Apps hands words to an assistant ----------
const WORDS = 'In the Spark app in /workspace/apps/release-notes (Release notes): ';
const keepWorking = async (page) => {
  await page.click('.rail [data-nav="apps"]');
  await page.waitForSelector('.card[data-draft="draft-2"] [data-action="draft-menu"]');
  await page.click('.card[data-draft="draft-2"] [data-action="draft-menu"]');
  await page.click('.menu >> text=Keep working on it');
  await page.waitForTimeout(500);
  return st(page);
};
cases.L1 = async (page, T) => {
  await until(page, 'the main assistant connected', readyFn);
  await say(page, 'hello main assistant');
  await until(page, 'the conversation and its turn\'s end', async () => (await import('/src/store/index.ts')).getState().session !== '' && !document.querySelector('.send.stop') && !document.querySelector('.msg.pending'), null, 60000);
  await page.click(box);
  await page.keyboard.type('being written here');
  await page.waitForTimeout(1100);
  await storeQuote(page, 'a quote kept');
  await paste(page, 'P');
  await page.waitForTimeout(200);
  let s = await keepWorking(page);
  check(s.view === 'agents' && s.agent === FIRST && s.session === s.mainSession && s.box === 'being written here\n\n' + WORDS && s.cards.join('|') === 'a quote kept' && s.pastes.join('|') === 'Pasted text #1:PPP' && !(FIRST + '|' in s.drafts),
    T + '"Keep working on it" for the main assistant: its words come after what is being written in its one conversation; quote and pasted text kept; nothing under the unnamed key', JSON.stringify({ session: s.session === s.mainSession ? 'the main one' : s.session, box: s.box, cards: s.cards, pastes: s.pastes, drafts: Object.keys(s.drafts) }));
  check(s.keys === 'message box' && s.caret[0] === s.box.length, T + 'the box has the keys, the caret after the words', JSON.stringify({ keys: s.keys, caret: s.caret, length: s.box.length }));
  await page.keyboard.press('Control+z');
  const z = await st(page);
  await page.keyboard.press('Control+y');
  const y = await st(page);
  check(z.box === 'being written here' && z.cards.length === 1 && z.pastes.length === 1 && y.box === s.box, T + 'Ctrl+Z takes the handed words away and leaves what was written; Ctrl+Y gives them back', JSON.stringify({ undo: { box: z.box, cards: z.cards, pastes: z.pastes }, redo: y.box }));
  // A second hand-over on top.
  s = await keepWorking(page);
  check(s.box === 'being written here\n\n' + WORDS.trimEnd() + '\n\n' + WORDS, T + 'handed a second time: the words come once more after what is there (nothing lost)', JSON.stringify(s.box));
};
cases.L2 = async (page, T) => {
  await until(page, 'the main assistant connected', readyFn);
  await page.click(box);
  await page.keyboard.type('unsent thoughts');
  await page.waitForTimeout(1100);
  await storeQuote(page, 'a quote kept');
  let s = await keepWorking(page);
  console.log('   ' + T + 'the main assistant with no conversation yet, words and a quote in its box, then "Keep working on it": ' + JSON.stringify({ session: s.session, box: s.box, cards: s.cards, drafts: s.drafts }));
  check(s.box.includes('unsent thoughts') && s.box.endsWith(WORDS) && s.cards.join('|') === 'a quote kept', T + 'with no conversation yet, the handed words also come after what is being written (the main assistant\'s start is its one place to write)', JSON.stringify({ box: s.box, cards: s.cards }));
  await page.keyboard.press('Control+z');
  const z = await st(page);
  console.log('   ' + T + 'Ctrl+Z then: ' + JSON.stringify({ box: z.box, cards: z.cards }));
};
cases.L3 = async (page, T) => {
  await until(page, 'the main assistant connected', readyFn);
  await say(page, 'hello main assistant');
  await until(page, 'the conversation and its turn\'s end', async () => (await import('/src/store/index.ts')).getState().session !== '' && !document.querySelector('.send.stop') && !document.querySelector('.msg.pending'), null, 60000);
  await page.click(box);
  await page.keyboard.type('being written here');
  await page.click('.rail [data-nav="apps"]');
  await page.click('[data-action="app-new-pane"]');
  await page.fill('[data-field="app-name"]', 'Tiny tool');
  await page.fill('[data-field="app-what"]', 'shows a list');
  await page.selectOption('[data-field="app-agent"]', FIRST);
  await page.click('[data-action="app-new-create"]');
  await until(page, 'the assistant\'s view', async () => (await import('/src/store/index.ts')).getState().view === 'agents', null, 15000);
  await page.waitForTimeout(400);
  const s = await st(page);
  check(s.agent === FIRST && s.session === s.mainSession && s.box.startsWith('being written here\n\n') && s.box.length > 'being written here\n\n'.length + 20 && /shows a list/.test(s.box) && !(FIRST + '|' in s.drafts), T + 'a new app made with the main assistant: its words come after what is being written in the one conversation', JSON.stringify({ session: s.session === s.mainSession ? 'the main one' : s.session, box: s.box, drafts: Object.keys(s.drafts), toasts: s.toasts }));
};
cases.L4 = async (page, T) => {
  await until(page, 'the assistant connected', readyFn);
  await page.click(`.pane .session >> text=${KEPT}`);
  await until(page, 'the conversation', () => document.querySelectorAll('.thread .msg.assistant').length > 0);
  await page.click(box);
  await page.keyboard.type('written in a conversation');
  const s = await keepWorking(page);
  check(s.view === 'agents' && s.session === '' && s.box === WORDS, T + 'an assistant that is not the main one, as before: a new conversation of it with the words in its box', JSON.stringify({ agent: s.agent, session: s.session, box: s.box, drafts: s.drafts }));
  check(Object.values(s.drafts).includes('written in a conversation'), T + '… and what was being written in its other conversation is still there', JSON.stringify(s.drafts));
};

// ---------- M: the first message's conversation was asked for before the assistant became the main one ----------
cases.M = async (page, T) => {
  await until(page, 'the assistant connected', readyFn);
  await wrap(page, 'CreateSession', { after: 6000 }); // made at once on the assistant's side; the answer takes 6 s to come
  await wrap(page, 'SendMessage');
  await page.click('.pane .side-new');
  await say(page, 'first in the new chat');
  await page.click(`.pane .session >> text=${KEPT}`);
  await until(page, 'the conversation', () => document.querySelectorAll('.thread .msg.assistant').length > 0);
  const kept = (await st(page)).session;
  const before = (await st(page)).users.length;
  await watch(page);
  await page.click('.pane .agent.selected .row-more');
  await page.click('.menu >> text=Make it the main assistant');
  await page.waitForSelector('.modal [data-action="main-confirm"]');
  await page.click('.modal .choice >> nth=1');
  await page.click('.modal [data-action="main-confirm"]');
  await page.waitForSelector('.modal', { state: 'detached' });
  await until(page, 'the main assistant', () => !!document.querySelector('.pane[data-pane="main"]'));
  await page.waitForTimeout(400);
  let s = await st(page);
  console.log('   ' + T + 'right after it became the main one, the kept conversation open: ' + JSON.stringify({ users: s.users.slice(before), store: s.store, chats: s.chats }));
  await page.waitForTimeout(16000);
  const tr = await watched(page);
  s = await st(page);
  const sent = (await calls(page, 'SendMessage')).map((a) => `${a[1] === kept ? 'the kept conversation' : a[1]}: ${a[2]}`);
  const inKept = (await serverUsers(page, FIRST, kept)).slice(before);
  const all = await page.evaluate(async (agent) => { const l = await window.go.desktop.App.ListSessions(agent); const list = Array.isArray(l) ? l : (l.sessions || []); return list.map((x) => (x.title || '(no title)') + ' ' + x.id.slice(-4)); }, FIRST).catch((e) => 'ListSessions: ' + e);
  console.log(showTrace(tr, before));
  console.log('   ' + T + 'at the end: ' + JSON.stringify({ users: s.users.slice(before), store: s.store, chats: s.chats, sent, inKeptOnTheAssistantsSide: inKept, conversations: all }));
  check(inKept.join('|') === 'first in the new chat' && sent.length === 1 && sent[0].startsWith('the kept conversation'), T + 'the message went once, into the main assistant\'s one conversation', JSON.stringify({ sent, inKept }));
  check(s.store.pending.length === 0 && s.store.busy === false && s.users.slice(before).join('|') === 'first in the new chat', T + 'its bubble settled there, and nothing stays on its way or busy', JSON.stringify({ users: s.users.slice(before), pending: s.store.pending, busy: s.store.busy }));
  // The conversation that was made on the assistant's side before it became the main one: does the page show it anywhere?
  const made = (await calls(page, 'CreateSession')).length;
  const look = () => page.evaluate(async ([agent, kept]) => {
    const g = (await import('/src/store/index.ts')).getState();
    const list = ((g.sessions[agent] || {}).list || []).map((x) => (x.title || '(no title)') + ' …' + x.id.slice(-4));
    const other = Object.keys(g.chats).filter((k) => k.startsWith(agent + '\n') && !k.endsWith(kept)).map((k) => { const c = g.chats[k]; return '…' + k.slice(-4) + ': ' + c.messages.length + ' messages, ' + c.pending.length + ' on their way, busy ' + c.busy; });
    return { pane: document.querySelector('.pane') ? document.querySelector('.pane').getAttribute('data-pane') || 'assistants' : 'none', rows: [...document.querySelectorAll('.pane .session')].map((r) => r.textContent.trim().slice(0, 40)), storeList: list, otherChatsInTheStore: other, unread: Object.keys(g.unread || {}).length };
  }, [FIRST, kept]);
  const onMain = await look();
  const side = await page.evaluate(async (agent) => { const l = await window.go.desktop.App.ListSessions(agent); return (Array.isArray(l) ? l : l.sessions || []).map((x) => (x.title || '(no title)') + ' …' + x.id.slice(-4)); }, FIRST);
  console.log('   ' + T + 'CreateSession calls: ' + made + '; on the main assistant\'s page: ' + JSON.stringify(onMain) + '; the assistant lists: ' + JSON.stringify(side));
  if (!s.store.busy && s.store.pending.length === 0) {
    await page.click('.pane[data-pane="main"] .main-row .row-more');
    await page.click('.menu >> text=No longer the main assistant');
    await page.click('.modal [data-action="main-leave-confirm"]');
    await page.waitForSelector('.modal', { state: 'detached' });
    await until(page, 'the Assistants view', () => !document.querySelector('.pane[data-pane="main"]'));
    await page.waitForTimeout(800);
    const after = await look();
    const sideAfter = await page.evaluate(async (agent) => { const l = await window.go.desktop.App.ListSessions(agent); return (Array.isArray(l) ? l : l.sessions || []).map((x) => (x.title || '(no title)') + ' …' + x.id.slice(-4)); }, FIRST);
    console.log('   ' + T + 'after "No longer the main assistant": ' + JSON.stringify(after) + '; the assistant lists: ' + JSON.stringify(sideAfter));
  }
  if (s.store.busy) {
    // What the member can do from there.
    await say(page, 'written after it');
    await page.waitForTimeout(8000);
    let n = await st(page);
    console.log('   ' + T + 'a message written then (Enter), 8 s later: ' + JSON.stringify({ users: n.users.slice(before), rows: n.rows, busy: n.store.busy, stop: n.stop, sent: (await calls(page, 'SendMessage')).length }));
    const acts = await page.evaluate(() => [...document.querySelectorAll('.msg.user.pending button, .msg.user.pending .link-btn')].map((b) => b.textContent.trim()));
    console.log('   ' + T + 'what the bubble on its way offers: ' + JSON.stringify(acts));
    if (n.stop) {
      await page.click('.send.stop');
      await page.waitForTimeout(6000);
      n = await st(page);
      console.log('   ' + T + 'after Stop, 6 s later: ' + JSON.stringify({ users: n.users.slice(before), rows: n.rows, box: n.box, busy: n.store.busy, pending: n.store.pending, stop: n.stop, sent: (await calls(page, 'SendMessage')).map((a) => a[2]) }));
    }
  }
};

// As M, but the assistant becomes the main one with a new conversation (none kept) while the first message's conversation is being made.
cases.M3 = async (page, T) => {
  await until(page, 'the assistant connected', readyFn);
  await wrap(page, 'CreateSession', { after: 6000 });
  await wrap(page, 'SendMessage');
  await page.click('.pane .side-new');
  await say(page, 'first in the new chat');
  await page.click(`.pane .session >> text=${KEPT}`);
  await until(page, 'the conversation', () => document.querySelectorAll('.thread .msg.assistant').length > 0);
  await watch(page);
  await page.click('.pane .agent.selected .row-more');
  await page.click('.menu >> text=Make it the main assistant');
  await page.waitForSelector('.modal [data-action="main-confirm"]');
  const choices = await page.evaluate(() => [...document.querySelectorAll('.modal .choice')].map((c) => c.textContent.trim().slice(0, 60)));
  await page.click('.modal .choice >> nth=0');
  await page.click('.modal [data-action="main-confirm"]');
  await page.waitForSelector('.modal', { state: 'detached' });
  await until(page, 'the main assistant', () => !!document.querySelector('.pane[data-pane="main"]'));
  await page.waitForTimeout(400);
  let s = await st(page);
  console.log('   ' + T + 'the choices were ' + JSON.stringify(choices) + '; right after it became the main one: ' + JSON.stringify({ session: s.session, mainSession: s.mainSession, users: s.users, store: s.store, chats: s.chats }));
  await page.waitForTimeout(16000);
  const tr = await watched(page);
  s = await st(page);
  const sent = (await calls(page, 'SendMessage')).map((a) => `…${String(a[1]).slice(-4)}: ${a[2]}`);
  const everywhere = await page.evaluate(async (agent) => {
    const g = (await import('/src/store/index.ts')).getState();
    return Object.keys(g.chats).filter((k) => k.startsWith(agent + '\n')).map((k) => { const c = g.chats[k]; return '…' + (k.slice(-4) || '(new)') + ': ' + c.messages.filter((m) => m.role === 'user').length + ' of the member\'s, ' + c.pending.length + ' on their way, busy ' + c.busy; });
  }, FIRST);
  console.log(showTrace(tr));
  console.log('   ' + T + 'at the end: ' + JSON.stringify({ shown: '…' + s.session.slice(-4), mainSession: '…' + s.mainSession.slice(-4), users: s.users, store: s.store, sent, chatsOfTheAssistant: everywhere }));
  check(sent.length === 1, T + 'the message was sent once', JSON.stringify(sent));
  const stuck = everywhere.filter((x) => !x.includes('0 on their way') || x.includes('busy true'));
  check(stuck.length === 0, T + 'no conversation of the assistant is left with a message on its way or busy', JSON.stringify(everywhere));
  check(s.users.filter((u) => u.includes('first in the new chat')).length === 1 && !s.users.some((u) => u.startsWith('(on its way)')), T + 'the conversation the main assistant\'s page shows has the message, once, settled', JSON.stringify({ shown: '…' + s.session.slice(-4), mainSession: '…' + s.mainSession.slice(-4), users: s.users }));
};

cases.M2 = async (page, T) => {
  await until(page, 'the assistant connected', readyFn);
  await wrap(page, 'CreateSession', { delay: 6000 }); // reaches the assistant's side only 6 s later, when it is the main one already
  await wrap(page, 'SendMessage');
  await page.click('.pane .side-new');
  await say(page, 'first in the new chat');
  await page.click(`.pane .session >> text=${KEPT}`);
  await until(page, 'the conversation', () => document.querySelectorAll('.thread .msg.assistant').length > 0);
  const kept = (await st(page)).session;
  const before = (await st(page)).users.length;
  await watch(page);
  await page.click('.pane .agent.selected .row-more');
  await page.click('.menu >> text=Make it the main assistant');
  await page.waitForSelector('.modal [data-action="main-confirm"]');
  await page.click('.modal .choice >> nth=1');
  await page.click('.modal [data-action="main-confirm"]');
  await page.waitForSelector('.modal', { state: 'detached' });
  await until(page, 'the main assistant', () => !!document.querySelector('.pane[data-pane="main"]'));
  await page.waitForTimeout(400);
  let s = await st(page);
  console.log('   ' + T + 'right after it became the main one, the kept conversation open: ' + JSON.stringify({ users: s.users.slice(before), store: s.store, chats: s.chats }));
  await page.waitForTimeout(16000);
  const tr = await watched(page);
  s = await st(page);
  const sent = (await calls(page, 'SendMessage')).map((a) => `${a[1] === kept ? 'the kept conversation' : a[1]}: ${a[2]}`);
  const inKept = (await serverUsers(page, FIRST, kept)).slice(before);
  const all = await page.evaluate(async (agent) => { const l = await window.go.desktop.App.ListSessions(agent); const list = Array.isArray(l) ? l : (l.sessions || []); return list.map((x) => (x.title || '(no title)') + ' ' + x.id.slice(-4)); }, FIRST).catch((e) => 'ListSessions: ' + e);
  console.log(showTrace(tr, before));
  console.log('   ' + T + 'at the end: ' + JSON.stringify({ users: s.users.slice(before), store: s.store, chats: s.chats, sent, inKeptOnTheAssistantsSide: inKept, conversations: all }));
  check(inKept.join('|') === 'first in the new chat' && sent.length === 1 && sent[0].startsWith('the kept conversation'), T + 'the message went once, into the main assistant\'s one conversation', JSON.stringify({ sent, inKept }));
  check(s.store.pending.length === 0 && s.store.busy === false && s.users.slice(before).join('|') === 'first in the new chat', T + 'its bubble settled there, and nothing stays on its way or busy', JSON.stringify({ users: s.users.slice(before), pending: s.store.pending, busy: s.store.busy }));
};


// ---------- N: g of main6, then Retry ----------
cases.N = async (page, T) => {
  await until(page, 'the main assistant connected', readyFn);
  await wrap(page, 'ReplyPermission');
  await say(page, 'hand this over: push the release branch');
  await until(page, 'the errand to wait for the member', () => !!document.querySelector('.thread .errand-waits .errand-ask'), null, 40000);
  await until(page, 'the main assistant\'s turn to end', idleFn, null, 30000);
  // Leave being the main one and become it again with a new conversation: no conversation, and an errand that waits.
  await page.click('.pane[data-pane="main"] .main-row .row-more');
  await page.click('.menu >> text=No longer the main assistant');
  await page.click('.modal [data-action="main-leave-confirm"]');
  await page.waitForSelector('.modal', { state: 'detached' });
  await until(page, 'the Assistants view', () => !document.querySelector('.pane[data-pane="main"]'));
  await page.click('.pane .agent.selected .row-more');
  await page.click('.menu >> text=Make it the main assistant');
  await page.waitForSelector('.modal [data-action="main-confirm"]');
  await page.click('.modal [data-action="main-confirm"]');
  await page.waitForSelector('.modal', { state: 'detached' });
  await until(page, 'the main assistant', () => !!document.querySelector('.pane[data-pane="main"]'));
  let s = await st(page);
  if (s.mainSession !== '' || s.session !== '' || s.errands[0].state !== 'waiting') throw new Error('setup: ' + JSON.stringify({ mainSession: s.mainSession, session: s.session, errand: s.errands[0] }));
  const errand = s.errands[0];
  await wrap(page, 'CreateSession', { delay: 7000, fail: 1 });
  await wrap(page, 'SendMessage');
  await say(page, 'first, in flight');
  await say(page, 'second, queued');
  await watch(page);
  await page.evaluate(async ([agent, session]) => { const app = window.go.desktop.App; const tr = await app.GetTranscript(agent, session); await window.__real.ReplyPermission(agent, tr.permissions[0].id, 'once'); }, [OTHER, errand.session]);
  await until(page, 'the conversation made by Spark', async () => { const g = (await import('/src/store/index.ts')).getState(); const m = g.agents.find((a) => a.main); return !!m && m.mainSession !== ''; }, null, 40000);
  await page.waitForTimeout(16000);
  const tr = await watched(page);
  s = await st(page);
  console.log(showTrace(tr));
  console.log('   ' + T + 'after the failure: ' + JSON.stringify({ users: s.users, rows: s.rows, box: s.box, store: s.store, chats: s.chats, sent: (await calls(page, 'SendMessage')).map((a) => a[2].slice(0, 30)) }));
  const a = seen(tr, 'first, in flight');
  check(!a.goneMeanwhile && s.users.some((u) => u.startsWith('(failed) first, in flight')) && s.store.pending.length === 1 && s.store.pending[0].error !== '', T + 'the first message was never gone, and shows its error in the conversation Spark made', JSON.stringify({ bubbles: a, users: s.users, pending: s.store.pending }));
  check(!s.chats.includes(FIRST + '|') && s.store.busy === false && !s.stop, T + 'nothing is left under the unnamed key, and nothing stays busy once Spark\'s own turn has ended', JSON.stringify({ chats: s.chats, busy: s.store.busy, stop: s.stop }));
  const secondAt = s.rows.includes('second, queued') ? 'waiting' : (s.box || '').includes('second, queued') ? 'the box' : s.users.some((u) => u.includes('second, queued')) ? 'sent' : 'nowhere';
  check(secondAt === 'the box' || secondAt === 'waiting', T + 'the second, which waited behind it, was not sent ahead of it: it is back in the box (or still waits)', JSON.stringify({ second: secondAt, rows: s.rows, box: s.box, users: s.users }));
  await retry(page);
  await until(page, 'the first sent and its turn ended', () => !document.querySelector('.send.stop') && !document.querySelector('.working') && !document.querySelector('.msg.pending'), null, 60000);
  await page.waitForTimeout(600);
  s = await st(page);
  const server = await serverUsers(page, FIRST, s.mainSession);
  check(server.filter((x) => x === 'first, in flight').length === 1 && s.store.pending.length === 0 && s.store.busy === false && s.users.filter((u) => u.includes('first, in flight')).length === 1, T + 'Retry sends it once into that conversation: one bubble, not busy after', JSON.stringify({ server, users: s.users, busy: s.store.busy }));
};

cases.N2 = async (page, T) => {
  await until(page, 'the main assistant connected', readyFn);
  await wrap(page, 'ReplyPermission');
  await say(page, 'hand this over: push the release branch');
  await until(page, 'the errand to wait for the member', () => !!document.querySelector('.thread .errand-waits .errand-ask'), null, 40000);
  await until(page, 'the main assistant\'s turn to end', idleFn, null, 30000);
  // Leave being the main one and become it again with a new conversation: no conversation, and an errand that waits.
  await page.click('.pane[data-pane="main"] .main-row .row-more');
  await page.click('.menu >> text=No longer the main assistant');
  await page.click('.modal [data-action="main-leave-confirm"]');
  await page.waitForSelector('.modal', { state: 'detached' });
  await until(page, 'the Assistants view', () => !document.querySelector('.pane[data-pane="main"]'));
  await page.click('.pane .agent.selected .row-more');
  await page.click('.menu >> text=Make it the main assistant');
  await page.waitForSelector('.modal [data-action="main-confirm"]');
  await page.click('.modal [data-action="main-confirm"]');
  await page.waitForSelector('.modal', { state: 'detached' });
  await until(page, 'the main assistant', () => !!document.querySelector('.pane[data-pane="main"]'));
  let s = await st(page);
  if (s.mainSession !== '' || s.session !== '' || s.errands[0].state !== 'waiting') throw new Error('setup: ' + JSON.stringify({ mainSession: s.mainSession, session: s.session, errand: s.errands[0] }));
  const errand = s.errands[0];
  await wrap(page, 'CreateSession', { delay: Number(process.env.N2_DELAY || 2300), fail: 1 }); // fails while Spark's own turn still runs
  await wrap(page, 'SendMessage');
  await say(page, 'first, in flight');
  await say(page, 'second, queued');
  await watch(page);
  await page.evaluate(async ([agent, session]) => { const app = window.go.desktop.App; const tr = await app.GetTranscript(agent, session); await window.__real.ReplyPermission(agent, tr.permissions[0].id, 'once'); }, [OTHER, errand.session]);
  await until(page, 'the conversation made by Spark', async () => { const g = (await import('/src/store/index.ts')).getState(); const m = g.agents.find((a) => a.main); return !!m && m.mainSession !== ''; }, null, 40000);
  await page.waitForTimeout(16000);
  const tr = await watched(page);
  s = await st(page);
  console.log(showTrace(tr));
  console.log('   ' + T + 'after the failure: ' + JSON.stringify({ users: s.users, rows: s.rows, box: s.box, store: s.store, chats: s.chats, sent: (await calls(page, 'SendMessage')).map((a) => a[2].slice(0, 30)) }));
  const a = seen(tr, 'first, in flight');
  check(!a.goneMeanwhile && s.users.some((u) => u.startsWith('(failed) first, in flight')) && s.store.pending.length === 1 && s.store.pending[0].error !== '', T + 'the first message was never gone, and shows its error in the conversation Spark made', JSON.stringify({ bubbles: a, users: s.users, pending: s.store.pending }));
  check(!s.chats.includes(FIRST + '|') && s.store.busy === false && !s.stop, T + 'nothing is left under the unnamed key, and nothing stays busy once Spark\'s own turn has ended', JSON.stringify({ chats: s.chats, busy: s.store.busy, stop: s.stop }));
  const secondAt = s.rows.includes('second, queued') ? 'waiting' : (s.box || '').includes('second, queued') ? 'the box' : s.users.some((u) => u.includes('second, queued')) ? 'sent' : 'nowhere';
  // Round 5, as intended: with a turn of Spark's still running when the first fails, what waited goes at that turn's end, as it does after a failed join.
  const sentNow = (await calls(page, 'SendMessage')).map((a) => a[2].slice(0, 30));
  const bubble = await page.evaluate(() => { const b = document.querySelector('.thread .msg.user.pending'); return b ? { failed: !!b.querySelector('.bubble.failed'), buttons: [...b.querySelectorAll('.link-btn')].map((x) => x.textContent.trim()) } : null; });
  check(secondAt === 'sent' && sentNow.filter((x) => x === 'second, queued').length === 1 && !sentNow.includes('first, in flight') && s.users.filter((u) => u.includes('second, queued')).length === 1 && s.rows.length === 0 && s.box === '' && !!bubble && bubble.failed && bubble.buttons.join('|') === 'Retry|Delete',
    T + 'with Spark\'s turn still running when the first fails, what waited goes once at that turn\'s end; the failed bubble keeps its error, Retry and Delete; nothing is left waiting', JSON.stringify({ second: secondAt, sent: sentNow, rows: s.rows, box: s.box, bubble, users: s.users }));
  await retry(page);
  await until(page, 'the first sent and its turn ended', () => !document.querySelector('.send.stop') && !document.querySelector('.working') && !document.querySelector('.msg.pending'), null, 60000);
  await page.waitForTimeout(600);
  s = await st(page);
  const server = await serverUsers(page, FIRST, s.mainSession);
  check(server.filter((x) => x === 'first, in flight').length === 1 && s.store.pending.length === 0 && s.store.busy === false && s.users.filter((u) => u.includes('first, in flight')).length === 1, T + 'Retry sends it once into that conversation: one bubble, not busy after', JSON.stringify({ server, users: s.users, busy: s.store.busy }));
};


// ---------- R: an errand's row says on hover when its model is being retried (round 5) ----------
// The page's stand-in has no "simulate retry" (that is the Go demo's, internal/demo/fakeopencode/script.go): the
// retried state is produced here by sending the page the status event the app would send (chat:status with retry).
cases.R1 = async (page, T) => {
  await until(page, 'the main assistant connected', readyFn);
  const rowTitle = (id) => page.evaluate((id) => { const r = document.querySelector(`.pane[data-pane="main"] .session.errand[data-errand="${id}"]`); return r ? { title: r.getAttribute('title'), state: r.getAttribute('data-state') } : null; }, id);
  const status = (agent, sessionId, retry) => page.evaluate(async ([agent, sessionId, retry]) => { (await import('/src/mock/core.ts')).emit('chat:status', retry === null ? { agent, sessionId, busy: true } : { agent, sessionId, busy: true, retry }); }, [agent, sessionId, retry]);
  await say(page, 'hand this over: summarize the failed builds of last week');
  await until(page, 'the errand in the list', () => !!document.querySelector('.pane[data-pane="main"] .session.errand'), null, 30000);
  let e = (await st(page)).errands[0];
  const starting = await rowTitle(e.id);
  await until(page, 'the errand to be worked on', async () => { const g = (await import('/src/store/index.ts')).getState(); return g.errands[0] && g.errands[0].state === 'working' && !!g.errands[0].session; }, null, 30000);
  e = (await st(page)).errands[0];
  const working = await rowTitle(e.id);
  check(!!working && working.state === 'working' && working.title.split('\n')[1] === `${OTHER} · Being worked on`, T + 'while it is worked on, the row\'s hover text says so', JSON.stringify({ starting, working }));
  const reason = 'Too many requests, the next try is in 12 s (try 2)';
  await status(OTHER, e.session, reason);
  await page.waitForTimeout(200);
  const retried = await rowTitle(e.id);
  check(!!retried && retried.state === 'working' && retried.title === `${working.title.split('\n')[0]}\n${OTHER} · The model service is busy, retrying: ${reason}`, T + 'while its model is being retried, the hover text says so, with the reason', JSON.stringify(retried));
  // The same words as its conversation shows.
  const inChat = await page.evaluate(async ([agent, session]) => { const g = (await import('/src/store/index.ts')).getState(); return (g.chats[agent + '\n' + session] || {}).retry; }, [OTHER, e.session]);
  await status(OTHER, e.session, null);
  await page.waitForTimeout(200);
  const again = await rowTitle(e.id);
  check(inChat === reason && !!again && again.title === working.title, T + 'when the model answers again (a status with no retry), the hover text is "Being worked on" again', JSON.stringify({ conversationHad: inChat, again }));
  await status(OTHER, e.session, reason);
  await page.waitForTimeout(150);
  // Its conversation, opened from the row, says the same in its own line.
  await page.click(`.pane[data-pane="main"] .session.errand[data-errand="${e.id}"]`);
  await page.waitForTimeout(500);
  const footer = await page.evaluate(() => { const f = document.querySelector('footer.presence'); return f ? f.textContent.trim() : null; });
  const opened = await st(page);
  check(opened.agent === OTHER && opened.session === e.session && !!footer && footer.includes('The model service is busy, retrying: ' + reason), T + 'the errand\'s conversation, opened from the row, shows the same words in its own line', JSON.stringify({ agent: opened.agent, footer }));
  // When the errand is done, the row says Done even though the last status had a retry.
  await until(page, 'the errand to end', async () => { const g = (await import('/src/store/index.ts')).getState(); return g.errands[0] && g.errands[0].state !== 'working' && g.errands[0].state !== 'starting'; }, null, 60000);
  await page.click('.rail [data-nav="main"]');
  await page.waitForSelector('.pane[data-pane="main"] .session.errand');
  await page.waitForTimeout(300);
  const done = await rowTitle(e.id);
  check(!!done && done.state === 'done' && done.title.split('\n')[1] === `${OTHER} · Done`, T + 'when it is done the hover text says Done', JSON.stringify(done));
};
// An errand that waits for the member's answer: a retry heard of then does not replace "Waits for your answer".
cases.R2 = async (page, T) => {
  await until(page, 'the main assistant connected', readyFn);
  const rowTitle = (id) => page.evaluate((id) => { const r = document.querySelector(`.pane[data-pane="main"] .session.errand[data-errand="${id}"]`); return r ? { title: r.getAttribute('title'), state: r.getAttribute('data-state') } : null; }, id);
  await say(page, 'hand this over: push the release branch');
  await until(page, 'the errand to wait for the member', () => !!document.querySelector('.thread .errand-waits .errand-ask'), null, 40000);
  const e = (await st(page)).errands[0];
  const waiting = await rowTitle(e.id);
  await page.evaluate(async ([agent, sessionId]) => { (await import('/src/mock/core.ts')).emit('chat:status', { agent, sessionId, busy: true, retry: 'Too many requests' }); }, [OTHER, e.session]);
  await page.waitForTimeout(200);
  const after = await rowTitle(e.id);
  const card = await page.evaluate(() => !!document.querySelector('.thread .errand-waits .errand-ask'));
  check(!!waiting && waiting.state === 'waiting' && waiting.title.split('\n')[1] === `${OTHER} · Waits for your answer` && after.title === waiting.title && card, T + 'an errand that waits for the member: the hover text stays "Waits for your answer" when a retry is heard of, and its card stays', JSON.stringify({ waiting, after, card }));
};

// ---------- Q: the member leaves the new chat while its conversation is being made ----------
cases.Q = async (page, T) => {
  await newChat(page);
  await wrap(page, 'CreateSession', { delay: 3000 });
  await wrap(page, 'SendMessage');
  await say(page, 'sent, then the member went elsewhere');
  await page.click(`.pane .session >> text=${KEPT}`);
  await until(page, 'the other conversation', () => document.querySelectorAll('.thread .msg.assistant').length > 0);
  await page.click(box);
  await page.keyboard.type('written elsewhere meanwhile');
  await page.waitForTimeout(4500);
  let s = await st(page);
  const keptSession = s.session;
  check(s.box === 'written elsewhere meanwhile' && !s.users.some((u) => u.includes('sent, then the member')) && !s.chats.includes(FIRST + '|'), T + 'the window stays where the member went, with what is written there; nothing is left under the unnamed key', JSON.stringify({ box: s.box, chats: s.chats }));
  await page.click('.pane .session >> nth=0');
  await until(page, 'the new conversation', async (kept) => { const g = (await import('/src/store/index.ts')).getState(); return g.session !== '' && g.session !== kept; }, keptSession);
  await until(page, 'its turn to end', idleFn, null, 60000);
  s = await st(page);
  const server = await serverUsers(page, FIRST, s.session);
  check(JSON.stringify(server) === JSON.stringify(['sent, then the member went elsewhere']) && s.users.length === 1 && !s.users[0].startsWith('(') && s.store.busy === false && s.store.pending.length === 0, T + 'the message went once into the conversation that was made; opened, it shows one settled bubble, not busy', JSON.stringify({ server, users: s.users, busy: s.store.busy, pending: s.store.pending }));
};

// =====================================================================================================
// Round 7: own cases for settle() matching each pending by its words (frontend/src/store/chats.ts).
//  X1  a slash command and a skill among plain messages, echoes out of order
//  X1b a command whose echo comes last, after two plain ones sent after it
//  X1c two slash commands, echoes out of order (the order fallback's own limit)
//  X1d a command and a skill, the skill's echo first
//  X2  a message with an attachment, one with a pasted-text chip, one with a quote card, one plain; out of order
//  X2b one message with all three, overtaken by a plain one
//  X3  the same words twice, echoes out of order
//  X3b the same words twice with other words between, out of order
//  X4  an echo that comes first with no text part and then with it, overtaking the one sent before it
//  X4b the same while a slash command is on its way
//  X4c a slash command's own echo comes first with no text part
//  X5  a pending that fails between two that succeed, out of order; then Retry
//  X5b the same words twice: the first fails after the second's echo has come
//  X5c the same words twice: the second fails at once, the first's echo comes later
//  X6  main assistant: Spark's message (split, note part 150 ms later) comes while a slash command is on its way
//  X7  a message from another window comes while a slash command is on its way
// =====================================================================================================
const flat = (u) => u.replace(/\n/g, '⏎');
const showStore2 = (tr) => tr.map((x) => `      +${x.t}s  come: ${x.real.map((u) => flat(short(u))).join(' | ') || '-'}   pending: ${x.pend.map((u) => flat(u.slice(0, 46))).join(' | ') || '-'}${x.busy ? '   [busy]' : ''}${x.shown ? '' : '   (another conversation is shown)'}`).join('\n');
const attachFile = (path) => (page) => page.evaluate(async (path) => {
  const store = await import('/src/store/index.ts');
  const s = store.getState();
  const key = store.chatKey(s.agent, s.session);
  const d = s.drafts[key] || { text: '', files: [] };
  store.setDraft(key, { ...d, files: [...(d.files || []), { name: path.split('/').pop(), path }] });
}, path);
const pasteChip = (letter) => async (page) => { await paste(page, letter); await page.waitForTimeout(150); };
const quoteCard = (words) => async (page) => { await storeQuote(page, words); await page.waitForTimeout(80); };
const all = (...fns) => async (page) => { for (const f of fns) await f(page); };

/** Keeps every pending text the page held (whole), and every text that reached the stand-in (whole). */
const watchPendFull = (page) => page.evaluate(async () => {
  const store = await import('/src/store/index.ts');
  const key = window.__swKey[0] + '\n' + window.__swKey[1];
  window.__pf = [];
  clearInterval(window.__pft);
  window.__pft = setInterval(() => { const c = store.getState().chats[key]; if (!c) return; for (const p of c.pending) if (!window.__pf.includes(p.text)) window.__pf.push(p.text); }, 20);
});
/** The member's messages as the assistant has them, after `from`: what their text parts say, joined and trimmed, as settle() reads them. */
const echoWords = async (page, from) => page.evaluate(async ([from, key]) => {
  const tr = await (window.__real && window.__real.GetTranscript ? window.__real.GetTranscript : window.go.desktop.App.GetTranscript.bind(window.go.desktop.App))(key[0], key[1]);
  return tr.messages.filter((m) => m.role === 'user').slice(from).map((m) => ({ said: m.parts.filter((p) => p.type === 'text').map((p) => p.text || '').join('').trim(), kinds: m.parts.map((p) => p.type) }));
}, [from, await page.evaluate(() => window.__swKey)]);
/** Delivers a member's message whose words hold one of `marks` first without its text parts, and whole `ms` later. */
const splitText = (page, splits) => page.evaluate(async (splits) => {
  const core = await import('/src/mock/core.ts');
  const set = core.handlers.get('chat:message');
  window.__splitSeen = [];
  for (const h of [...set]) {
    set.delete(h);
    set.add((u) => {
      const m = u.message;
      if (!m || m.role !== 'user') return h(u);
      const text = m.parts.filter((p) => p.type === 'text').map((p) => p.text).join('');
      const mark = Object.keys(splits).find((k) => text.includes(k));
      if (!mark) return h(u);
      window.__splitSeen.push(mark);
      const textIds = m.parts.filter((p) => p.type === 'text').map((p) => p.id);
      h({ ...u, message: { ...m, parts: m.parts.filter((p) => p.type !== 'text') }, order: u.order.filter((id) => !textIds.includes(id)) });
      setTimeout(() => h(u), splits[mark]);
      return undefined;
    });
  }
}, splits);

/**
 * As flight, with: a step before a message is typed (a file, a pasted text, a quote card), per call a delay and whether
 * it fails, an echo delivered without its words first, and a check that what reached the stand-in is the pending's text
 * as the page held it and the echo's words.
 */
const flight2 = (spec) => async (page, T) => {
  await openKept(page);
  const byText = {};
  for (const m of spec.msgs) { const k = m.key || m.mark || m.text; (byText[k] = byText[k] || { calls: [] }).calls.push({ delay: m.delay, fail: !!m.fail, failAfter: m.failAfter || 0, answerAfter: m.answerAfter || 0 }); }
  await wrap(page, 'SendMessage', { byText });
  await say(page, 'tell me about retries at length');
  await until(page, 'the turn to run', () => !!document.querySelector('.send.stop'));
  await page.waitForTimeout(400);
  const from = await storeUsersCount(page);
  await watchStore(page, from);
  await watch(page);
  await watchPendFull(page);
  // Round 8: the timeline starts here; the turn's status as the page hears it goes into it too.
  await page.evaluate(async () => {
    window.__t0 = performance.now();
    window.__tl = [];
    const core = await import('/src/mock/core.ts');
    const set = core.handlers.get('chat:status');
    for (const h of [...(set || [])]) {
      set.delete(h);
      set.add((u) => { if (window.__swKey && u.sessionId === window.__swKey[1]) window.__tl.push(`+${((performance.now() - window.__t0) / 1000).toFixed(1)}s status: ${u.busy ? 'a turn runs' : 'the turn has ended'}`); return h(u); });
    }
  });
  if (spec.split) await splitText(page, spec.split);
  for (const m of spec.msgs) { if (m.before) await m.before(page); await say(page, m.text, 'Control+Enter'); await page.waitForTimeout(60); }
  if (spec.during) await spec.during(page);
  const markOf = (m) => m.mark || m.text;
  const marks = [...new Set(spec.msgs.map(markOf))];
  const good = [...new Set(spec.msgs.filter((m) => !m.fail).map(markOf))];
  const t0 = Date.now();
  while (!(await serverHas(page, good))) { if (Date.now() - t0 > 60000) throw new Error('not every message reached the assistant in 60 s'); await page.waitForTimeout(200); }
  // Round 7: a case that may never settle says so, and its traces are still shown.
  try { await until(page, 'the turns to end', settledFn, null, spec.settleWithin || 90000); } catch (e) { check(false, T + `everything settles within ${(spec.settleWithin || 90000) / 1000} s (no turn runs, nothing left on its way but what failed)`, e.message); }
  await page.waitForTimeout(1500);
  const dom = await watched(page);
  const tr = await storeWatched(page);
  const pendFull = await page.evaluate(() => { clearInterval(window.__pft); return window.__pf; });
  let s = await st(page);
  console.log('   ' + T + 'the conversation in the store (what has come since the turn started; what is on its way):\n' + showStore2(tr));
  console.log('   ' + T + 'the thread as shown:\n' + showTrace(dom, from - 1));
  console.log('   ' + T + 'timeline (the stand-in\'s calls and answers, the turn\'s status):\n' + (await page.evaluate(() => window.__tl || [])).map((x) => '      ' + x).join('\n'));
  if (spec.split) console.log('   ' + T + 'echoes delivered without their words first: ' + JSON.stringify(await page.evaluate(() => window.__splitSeen)));
  for (const k of marks) {
    const sent = spec.msgs.filter((m) => markOf(m) === k);
    const n = sent.length;
    const f = sent.filter((m) => m.fail).length;
    const counts = tr.map((x) => x.real.filter((u) => u.includes(k)).length + x.pend.filter((u) => u.includes(k)).length);
    const first = counts.findIndex((c) => c >= n);
    const end = tr[tr.length - 1];
    const r = { most: Math.max(0, ...counts), fewest: first >= 0 ? Math.min(...counts.slice(first)) : 0, come: end.real.filter((u) => u.includes(k)).length, failed: end.pend.filter((u) => u.includes(k) && u.startsWith('(failed)')).length, onItsWay: end.pend.filter((u) => u.includes(k) && !u.startsWith('(failed)')).length };
    check(r.most === n && r.fewest === n && r.come === n - f && r.failed === f && r.onItsWay === 0, T + `"${sent[0].text.slice(0, 40)}"${n > 1 ? ' (sent ' + n + ' times)' : ''}: ${n} bubble${n > 1 ? 's' : ''} from the moment ${n > 1 ? 'they show' : 'it shows'} to the end (never ${n + 1}, never ${n - 1}); at the end ${n - f} come${f ? ', ' + f + ' failed' : ''}, none on its way`, JSON.stringify(r));
  }
  const server = await serverOrder(page, from, marks);
  const reachedFull = await page.evaluate(() => ((window.__reached || {}).SendMessage || []));
  const reached = reachedFull.map((text) => marks.find((k) => text.includes(k))).filter((k) => k && good.includes(k));
  check(JSON.stringify(server) === JSON.stringify(spec.server || reached), T + 'each reached the assistant once, in the order they arrived', JSON.stringify({ server, expected: spec.server || reached }));
  // The words: what reached the stand-in is a pending's text as the page held it, and the echo says it (commands of OpenCode's own words aside).
  const echoes = await echoWords(page, from);
  const words = reachedFull.filter((text) => text !== 'tell me about retries at length').map((text) => {
    const command = /^\/(review|init)\b/.test(text.trim());
    return { sent: text.length > 70 ? text.slice(0, 50).replace(/\n/g, '\\n') + `… (${text.length} chars)` : text.replace(/\n/g, '\\n'), command, heldAsPending: pendFull.includes(text), echoSaysIt: echoes.some((e) => e.said === text.trim()) };
  });
  console.log('   ' + T + 'what reached the stand-in, whether the page held it as a pending\'s text, and whether an echo says it: ' + JSON.stringify(words));
  check(words.every((w) => w.heldAsPending && (w.command || w.echoSaysIt)), T + 'what reached the stand-in is a pending\'s text exactly, and (but for a command of OpenCode\'s own words) its echo says it, trimmed', JSON.stringify(words.filter((w) => !(w.heldAsPending && (w.command || w.echoSaysIt)))));
  const end = tr[tr.length - 1];
  const failedN = spec.msgs.filter((m) => m.fail).length;
  check(end.pend.every((u) => u.startsWith('(failed)')) && end.pend.length === failedN && end.busy === false && !s.stop, T + 'at the end nothing is on its way, the conversation is not busy', JSON.stringify({ pending: end.pend, busy: end.busy, stop: s.stop }));
  const emptyBubbles = dom.filter((x) => x.users.some((u) => u === '' || u === '(on its way) ')).map((x) => `+${x.t}s ${JSON.stringify(x.users.slice(from - 1))}`);
  if (spec.split) check(emptyBubbles.length === 0, T + 'no empty bubble of the member\'s is shown at any time (while an echo has no words yet)', emptyBubbles.join(' || '));
  check(marks.every((k) => s.users.filter((u) => u.includes(k.slice(0, 20))).length === spec.msgs.filter((m) => markOf(m) === k).length), T + 'the thread shows each as often as it was sent at the end', JSON.stringify(s.users.slice(from - 1)));
  if (failedN) {
    const bubble = await page.evaluate(() => { const b = document.querySelector('.thread .msg.user.pending'); return b ? { text: b.textContent.trim().slice(0, 90), buttons: [...b.querySelectorAll('.link-btn')].map((x) => x.textContent.trim()) } : null; });
    check(!!bubble && bubble.buttons.join('|') === 'Retry|Delete', T + 'the one that failed keeps its error, with Retry and Delete', JSON.stringify(bubble));
    if (bubble) {
      const failed = spec.msgs.find((m) => m.fail);
      const k = markOf(failed);
      const before = (await serverOrder(page, from, marks)).filter((x) => x === k).length;
      await retry(page);
      const t1 = Date.now();
      while ((await serverOrder(page, from, marks)).filter((x) => x === k).length <= before) { if (Date.now() - t1 > 30000) throw new Error('the retried message did not reach the assistant'); await page.waitForTimeout(200); }
      await until(page, 'its turn to end', settledFn, null, 60000);
      await page.waitForTimeout(800);
      s = await st(page);
      const after = await serverOrder(page, from, marks);
      const n = spec.msgs.filter((m) => markOf(m) === k).length;
      check(after.filter((x) => x === k).length === n && s.store.pending.length === 0 && s.store.busy === false && s.users.filter((u) => u.includes(k.slice(0, 20))).length === n, T + 'Retry sends it once: nothing on its way, not busy, the thread shows it as often as the assistant has it', JSON.stringify({ server: after, pending: s.store.pending, busy: s.store.busy, users: s.users.slice(from - 1) }));
    }
  }
};

cases.X1 = flight2({ msgs: [
  { text: 'plain opener', delay: 3400 },
  { text: '/review the queue code', mark: 'the queue code', delay: 900 },
  { text: '/explain-code src/queue.go', mark: 'src/queue.go', delay: 2600 },
  { text: 'plain closer', delay: 1700 },
] });
cases.X1b = flight2({ msgs: [
  { text: '/review the cache layer', mark: 'the cache layer', delay: 3600 },
  { text: 'plain after the command', delay: 800 },
  { text: 'second plain after it', delay: 1900 },
] });
cases.X1c = flight2({ msgs: [
  { text: '/review alpha part', mark: 'alpha part', delay: 2800 },
  { text: '/review beta part', mark: 'beta part', delay: 900 },
] });
cases.X1d = flight2({ msgs: [
  { text: '/review the skill order', mark: 'the skill order', delay: 2600 },
  { text: '/write-tests src/retry.go', mark: 'src/retry.go', delay: 900 },
] });
cases.X2 = flight2({ msgs: [
  { text: 'with a file attached', before: attachFile('/workspace/README.md'), delay: 3300 },
  { text: 'with a pasted text', before: pasteChip('q'), delay: 2300 },
  { text: 'with a quote card', before: quoteCard('retry budget'), delay: 1300 },
  { text: 'plain after the three', delay: 500 },
] });
cases.X2b = flight2({ msgs: [
  { text: 'all three at once', before: all(attachFile('/workspace/go.mod'), pasteChip('z'), quoteCard('the backoff')), delay: 2700 },
  { text: 'plain overtakes it', delay: 700 },
] });
cases.X3 = flight2({ msgs: [
  { text: 'twice the same', delay: 3000 },
  { text: 'twice the same', delay: 900 },
] });
cases.X3b = flight2({ msgs: [
  { text: 'echo me', delay: 2900 },
  { text: 'something else between', delay: 1900 },
  { text: 'echo me', delay: 700 },
] });
cases.X4 = flight2({ split: { 'split second sent': 700 }, msgs: [
  { text: 'split first sent', delay: 2600 },
  { text: 'split second sent', delay: 800 },
] });
cases.X4b = flight2({ split: { 'split while a command waits': 700 }, msgs: [
  { text: '/review the split case', mark: 'the split case', delay: 2600 },
  { text: 'split while a command waits', delay: 800 },
] });
cases.X4c = flight2({ split: { 'header first': 700 }, msgs: [
  { text: '/review header first', mark: 'header first', delay: 900 },
  { text: 'plain behind the header', delay: 2600 },
] });
cases.X5 = flight2({ msgs: [
  { text: 'ok sent first', delay: 3000 },
  { text: 'fails between them', delay: 1800, fail: true },
  { text: 'ok sent third', delay: 700 },
] });
cases.X5b = flight2({ settleWithin: 20000, msgs: [
  { text: 'twin words', delay: 2600, fail: true },
  { text: 'twin words', delay: 800 },
] });
cases.X5c = flight2({ msgs: [
  { text: 'twin again', delay: 2200 },
  { text: 'twin again', delay: 500, fail: true },
] });
// Round 7b: the same words twice; the first is taken by the assistant (its own echo comes) and its send still answers
// with a failure 1.5 s later, while the second is on its way. Expected: both come, neither failed.
cases.X5d = flight2({ msgs: [
  { text: 'taken then refused', delay: 200, failAfter: 1500 },
  { text: 'taken then refused', delay: 3200 },
] });
// Round 8: as X5b, but the first send's failure comes after the turn (in which the second's echo came) has ended.
cases.X5e = flight2({ settleWithin: 40000, msgs: [
  { text: 'twin late failure', delay: 13000, fail: true },
  { text: 'twin late failure', delay: 800 },
] });
// Round 8: as X5d, but the second send reaches the assistant (and answers, with success) only after the turn has ended.
cases.X5f = flight2({ settleWithin: 40000, msgs: [
  { text: 'taken refused then late', delay: 200, failAfter: 1500 },
  { text: 'taken refused then late', delay: 11000 },
] });
// Round 8: as X5f, but the second reaches the assistant in the turn (after the first's failure) and its send answers only after the turn has ended.
cases.X5f2 = flight2({ settleWithin: 40000, during: async (page) => { await page.waitForTimeout(12500); }, msgs: [
  { text: 'taken refused answer late', delay: 200, failAfter: 1500 },
  { text: 'taken refused answer late', delay: 2600, answerAfter: 9000 },
] });
// A message the member sent from another window comes while a slash command of this window's is on its way.
cases.X7 = flight2({ server: ['from the other window', 'the window case'], msgs: [{ text: '/review the window case', mark: 'the window case', delay: 3200 }], during: async (page) => { await page.waitForTimeout(700); await page.evaluate(async () => { const k = window.__swKey; await window.__real.SendMessage(k[0], k[1], 'from the other window', '', ''); }); } });

// The main assistant: Spark's message comes in two updates (its note part 150 ms later) before the echo of a slash command.
cases.X6 = async (page, T) => {
  await until(page, 'the main assistant connected', readyFn);
  await wrap(page, 'ReplyPermission');
  await say(page, 'hand this over: push the release branch');
  await until(page, 'the errand to wait for the member', () => !!document.querySelector('.thread .errand-waits .errand-ask'), null, 40000);
  await until(page, 'the main assistant\'s turn to end', idleFn, null, 30000);
  const errand = (await st(page)).errands[0];
  await wrap(page, 'SendMessage', { byText: { 'main one': { delay: 4500 }, 'main two': { delay: 7500 } } });
  await page.evaluate(async (ms) => {
    const core = await import('/src/mock/core.ts');
    const set = core.handlers.get('chat:message');
    for (const h of [...set]) {
      set.delete(h);
      set.add((u) => {
        const note = u.message && u.message.parts.find((p) => p.type === 'note');
        if (!note) return h(u);
        h({ ...u, message: { ...u.message, parts: u.message.parts.filter((p) => p.type !== 'note') }, order: u.order.filter((id) => id !== note.id) });
        setTimeout(() => h(u), ms);
        return undefined;
      });
    }
  }, 150);
  const from = await storeUsersCount(page);
  await watchStore(page, from);
  await watch(page);
  await page.click(box);
  await page.keyboard.type('/review main one');
  await page.keyboard.press('Escape');
  await page.waitForTimeout(100);
  await page.keyboard.press('Enter');
  await page.waitForTimeout(100);
  await say(page, 'main two', 'Control+Enter');
  await page.evaluate(async ([agent, session]) => { const app = window.go.desktop.App; const tr = await app.GetTranscript(agent, session); await window.__real.ReplyPermission(agent, tr.permissions[0].id, 'once'); }, [OTHER, errand.session]);
  const marks = ['main one', 'main two'];
  const t0 = Date.now();
  while (!((await serverHas(page, marks)) && (await serverOrder(page, from, marks)).includes('SPARK'))) { if (Date.now() - t0 > 60000) throw new Error('not everything reached the main conversation in 60 s: ' + JSON.stringify(await serverOrder(page, from, marks))); await page.waitForTimeout(200); }
  await until(page, 'the turns to end', settledFn, null, 90000);
  await page.waitForTimeout(1200);
  const dom = await watched(page);
  const tr = await storeWatched(page);
  const s = await st(page);
  console.log('   ' + T + 'the main conversation in the store:\n' + showStore2(tr));
  console.log('   ' + T + 'the thread as shown:\n' + showTrace(dom));
  const server = await serverOrder(page, from, marks);
  console.log('   ' + T + 'as the assistant has them: ' + JSON.stringify(server));
  check(JSON.stringify(server) === JSON.stringify(['SPARK', 'main one', 'main two']), T + 'Spark\'s message came before both echoes (the check\'s own timing)', JSON.stringify(server));
  for (const k of marks) {
    const r = one(tr, k);
    check(r.most === 1 && r.fewest === 1 && r.endsAs === 'come', T + `"${k === 'main one' ? '/review main one' : k}": one bubble from the moment it shows to the end, and Spark's message does not stand for it`, JSON.stringify(r));
  }
  const spark = tr.map((x) => x.real.filter((u) => u.startsWith('SPARK')).length);
  const end = tr[tr.length - 1];
  check(end.pend.length === 0 && end.busy === false && !s.stop, T + 'at the end nothing is on its way and nothing is busy', JSON.stringify({ sparkAtMost: Math.max(...spark), pending: end.pend, busy: end.busy, stop: s.stop }));
  check(s.users.filter((u) => u.includes('main one')).length === 1 && s.users.filter((u) => u.includes('main two')).length === 1, T + 'the thread shows each once at the end', JSON.stringify(s.users.slice(-4)));
};

(async () => {
  const browser = await chromium.launch();
  const only = process.argv.slice(2);
  const urls = { H2hans: '?lang=zh-Hans', H2hant: '?lang=zh-Hant-HK', K: '?main=1', L1: '?main=1&portal=in', L2: '?main=1&portal=in', L3: '?main=1&portal=in', L4: '?portal=in', N: '?main=1', N2: '?main=1', S6a: '?main=1', S6b: '?main=1', S6c: '?main=1', S6d: '?main=1', R1: '?main=1', R2: '?main=1', X6: '?main=1' };
  const tally = {};
  let before = 0;
  for (const name of Object.keys(cases)) {
    if (only.length && !only.includes(name)) continue;
    const { context, page, log } = await open(browser, urls[name] || '');
    const T = name + ': ';
    try {
      await cases[name](page, T);
    } catch (e) {
      check(false, T + 'ran to its end', String(e.stack || e.message).slice(0, 600));
      await page.screenshot({ path: `${__dirname}/fail-main8-${process.env.TAG || ''}${name}.png` }).catch(() => null);
      console.log('   state: ' + JSON.stringify(await st(page).catch((x) => String(x))).slice(0, 1800));
    }
    check(problems(log).length === 0, T + 'no console error or warning', problems(log).map((l) => l.text.slice(0, 400)).join(' || '));
    printLog(log, name);
    const mine = results.slice(before);
    before = results.length;
    tally[name] = `${mine.filter((x) => x.ok).length}/${mine.filter((x) => !x.ok).length}`;
    await context.close();
  }
  await browser.close();
  console.log('\nper case (passed/failed): ' + Object.entries(tally).map(([k, v]) => `${k} ${v}`).join(' ; '));
  summary();
})();
