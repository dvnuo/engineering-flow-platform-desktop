// Third round: the permission card (frontend/src/components/chat/Chat.tsx PermissionCard, Permission.once).
// An errand's conversation offers "Allow once" and "Reject" only; a conversation the member started
// offers "Always allow" between them, with a hint. Cases, each on a page loaded anew; `node perm1.js <case…>`:
//  G1    an errand's conversation, opened from the errand-waits card: two buttons; Enter allows once; the outcome arrives.
//        Then (5) the member writes in that conversation after the errand is over: still two buttons; Escape rejects.
//  G1r   the same, Escape rejects; the errand ends and its outcome arrives
//  G2en / G2hans / G2hant   a conversation the member started, in each language: three buttons, the three answers
//  G4    the errand-waits card in the main conversation: Allow once there    G4r  Reject there
//  G6    a conversation in a window of its own (?window=): three buttons
//  B1a   the language switched while the member's own card is open      B1b  ... while an errand's card is open
//  B2    the errand's row opened before the errand has a conversation
//  B3a   two requests at once in the main conversation: the errand's (errand-waits card) and the main assistant's own
//  B3b   two requests at once of one assistant: the errand's conversation and a chat the member started with it
const { chromium, open, printLog, problems, check, summary, until, threadFn } = require('./lib');

const FIRST = 'opencode-lor-work'; // the main assistant with ?main=1
const OTHER = 'opencode-billing-service';
const box = '.composer textarea';
const OLD = ['Allow for this chat', '这次对话里都允许', '這次對話裏都允許'];
const WORDS = {
  en: { once: 'Allow once', always: 'Always allow', reject: 'Reject', open: 'Open its conversation', name: 'English' },
  'zh-Hans': { once: '允许这一次', always: '始终允许', reject: '拒绝', name: '简体中文' },
  'zh-Hant-HK': { once: '允許這一次', always: '一律允許', reject: '拒絕', name: '繁體中文' },
};
const ALWAYS = Object.values(WORDS).map((w) => w.always);
const CARD = '.thread .permission[role="alertdialog"]';

const say = async (page, text) => { await page.click(box); await page.keyboard.type(text); await page.keyboard.press('Enter'); };
const idleFn = () => !document.querySelector('.send.stop') && !document.querySelector('.working') && !document.querySelector('.msg.pending') && document.querySelectorAll('.queue-row').length === 0;
const readyFn = async () => { const s = (await import('/src/store/index.ts')).getState(); const a = s.agents.find((x) => x.name === s.agent); return !!a && a.state === 'ready'; };
const order = (thread) => thread.map((m) => (m.role === 'user' ? (m.note ? 'SPARK: ' : 'me: ') + m.text.slice(0, 40).replace(/\n/g, ' ') : 'reply')).join(' / ');
const tap = (page, method) => page.evaluate((method) => {
  const app = window.go.desktop.App;
  const real = app[method].bind(app);
  window.__calls = window.__calls || {};
  window.__calls[method] = [];
  app[method] = async (...args) => { window.__calls[method].push(args.map((a) => (typeof a === 'string' ? a.slice(0, 60) : a))); return real(...args); };
}, method);
const replies = (page) => page.evaluate(() => ((window.__calls || {}).ReplyPermission || []).map((a) => a[0] + ':' + a[2]));

/** What the page shows of requests: the cards of the open conversation, the errand-waits cards, what the store holds, the old labels found anywhere. */
const look = (page) => page.evaluate(async ([OLD, ALWAYS]) => {
  const s = (await import('/src/store/index.ts')).getState();
  const words = (b) => [...b.childNodes].filter((n) => n.nodeType === 3).map((n) => n.textContent).join('').trim();
  const html = document.documentElement.outerHTML;
  const chat = s.chats[s.agent + '\n' + s.session];
  const at = document.activeElement;
  return {
    agent: s.agent, session: s.session, lang: s.lang,
    own: [...document.querySelectorAll('.thread .permission[role="alertdialog"]')].map((c) => ({
      tool: c.querySelector('.permission-tool') ? c.querySelector('.permission-tool').textContent : '',
      diff: !!c.querySelector('.permission-diff'),
      buttons: [...c.querySelectorAll('.permission-actions button')].map((b) => ({ words: words(b), key: b.querySelector('kbd') ? b.querySelector('kbd').textContent : '', title: b.getAttribute('title') || '', disabled: b.disabled })),
      keys: c.contains(at) ? words(at) : '',
    })),
    waits: [...document.querySelectorAll('.thread .permission.errand-waits')].map((c) => ({
      asks: [...c.querySelectorAll('.errand-ask')].map((a) => [...a.querySelectorAll('button')].map((b) => b.textContent.trim())),
      rest: [...c.querySelectorAll(':scope > .permission-actions button')].map((b) => b.textContent.trim()),
    })),
    stored: chat ? chat.permissions.map((p) => ({ tool: p.tool, once: p.once === undefined ? 'unset' : p.once })) : [],
    old: OLD.filter((w) => html.includes(w)),
    // The browser panel has an "Always allow" of its own (browserAllowAlways), so this looks in the conversation only.
    always: ALWAYS.filter((w) => (document.querySelector('.thread') ? document.querySelector('.thread').outerHTML : '').includes(w)),
    alwaysElsewhere: ALWAYS.filter((w) => html.includes(w) && !(document.querySelector('.thread') ? document.querySelector('.thread').outerHTML : '').includes(w)),
    hint: (await import('/src/i18n/index.ts')).translate(s.lang, 'permAlwaysHint'),
    errands: s.errands.map((e) => ({ id: e.id, agent: e.agent, session: e.session, state: e.state })),
    focus: at ? (at.tagName + (at.className ? '.' + String(at.className).replace(/\s+/g, '.') : '') + (at.getAttribute('data-nav') ? `[data-nav=${at.getAttribute('data-nav')}]` : '')).slice(0, 70) : '',
    pane: document.querySelector('.pane') ? document.querySelector('.pane').getAttribute('data-pane') || 'assistants' : 'none',
    modal: !!document.querySelector('.modal'),
    toasts: [...document.querySelectorAll('.toast')].map((t) => t.textContent),
  };
}, [OLD, ALWAYS]);
const brief = (c) => (c ? c.buttons.map((b) => b.words + (b.key ? ` [${b.key}]` : '') + (b.title ? ' (title)' : '') + (b.disabled ? ' (disabled)' : '')).join(' | ') : 'no card');
const three = (c, w, hint) => !!c && c.buttons.length === 3 && c.buttons[0].words === w.once && c.buttons[0].key === 'Enter' && c.buttons[0].title === ''
  && c.buttons[1].words === w.always && c.buttons[1].key === '' && c.buttons[1].title !== '' && c.buttons[1].title === hint
  && c.buttons[2].words === w.reject && c.buttons[2].key === 'Esc' && c.buttons[2].title === '';
const two = (c, w) => !!c && c.buttons.length === 2 && c.buttons[0].words === w.once && c.buttons[0].key === 'Enter' && c.buttons[1].words === w.reject && c.buttons[1].key === 'Esc' && c.buttons.every((b) => b.title === '');
const card = (page, timeout = 40000) => page.waitForSelector(CARD, { timeout });
const gone = (page) => page.waitForSelector(CARD, { state: 'detached', timeout: 15000 });
const lastReply = (page) => page.evaluate(() => { const all = [...document.querySelectorAll('.thread .msg.assistant')]; const m = all[all.length - 1]; return m ? m.textContent.trim() : ''; });

/** The main assistant has handed over an errand whose assistant asks before it pushes; the main assistant's own turn is over. */
async function errandWaiting(page) {
  await until(page, 'the main assistant connected', readyFn);
  await tap(page, 'ReplyPermission');
  await say(page, 'hand this over: push the release branch');
  await until(page, 'the errand to wait for the member', () => !!document.querySelector('.thread .errand-waits .errand-ask'), null, 40000);
  await until(page, 'the main assistant\'s turn to end', idleFn, null, 30000);
}
const errandState = (page, state) => until(page, 'the errand to be ' + state, async (state) => { const e = (await import('/src/store/index.ts')).getState().errands[0]; return !!e && e.state === state; }, state, 40000);
const openFromCard = async (page) => {
  await page.click('.thread .errand-waits > .permission-actions .btn');
  await until(page, 'the errand\'s conversation', async (other) => { const s = (await import('/src/store/index.ts')).getState(); return s.agent === other && s.session !== '' && s.session === (s.errands[0] || {}).session; }, OTHER);
  await card(page);
};
/** The errand is over and what came of it is in the main assistant's conversation. */
async function outcomeInMain(page, T, what, before = 'me: hand this over') {
  await errandState(page, 'done');
  await page.click('.rail [data-nav="main"]');
  await until(page, 'Spark\'s message in the main conversation', () => !!document.querySelector('.thread .msg.user [data-note]'), null, 40000);
  await until(page, 'the turn to end', idleFn, null, 60000);
  const o = order(await page.evaluate(threadFn));
  const s = await look(page);
  check(o.startsWith(before) && /SPARK: Errand [0-9a-f]{6} .* \/ reply( \/ reply)*$/.test(o) && s.waits.length === 0 && s.own.length === 0 && s.errands[0].state === 'done', T + what, o + ' | errand: ' + s.errands[0].state);
}
const pickLanguage = async (page, lang) => {
  if (!(await page.$('.modal .setting[data-setting="language"]'))) await page.click('.rail [data-nav="settings"]');
  await page.waitForSelector('.modal .setting[data-setting="language"]');
  await page.click(`.modal .setting[data-setting="language"] >> text=${WORDS[lang].name}`);
  await until(page, 'the language ' + lang, async (lang) => (await import('/src/store/index.ts')).getState().lang === lang, lang, 10000);
  await page.waitForTimeout(200);
};
const closeSettings = async (page) => { await page.click('.modal [data-action="settings-done"]'); await page.waitForSelector('.modal', { state: 'detached' }); await page.waitForTimeout(200); };

const cases = {};

const errandConversation = (reject) => async (page, T) => {
  await errandWaiting(page);
  let s = await look(page);
  check(s.waits.length === 1 && JSON.stringify(s.waits[0].asks) === JSON.stringify([[WORDS.en.once, WORDS.en.reject]]) && JSON.stringify(s.waits[0].rest) === JSON.stringify([WORDS.en.open]) && s.own.length === 0,
    T + '(4) the errand-waits card in the main conversation: Allow once, Reject, and the link to its conversation', JSON.stringify(s.waits));
  await openFromCard(page);
  s = await look(page);
  check(s.own.length === 1 && two(s.own[0], WORDS.en) && s.always.length === 0, T + '(1) in the errand\'s conversation the card has "Allow once" and "Reject", no third button; "Always allow" is nowhere on the page', brief(s.own[0]) + ' || "always" words found: ' + JSON.stringify(s.always));
  check(s.stored.length === 1 && s.stored[0].once === true, T + 'the request is marked once in what the page holds', JSON.stringify(s.stored));
  check(s.old.length === 0, T + 'the old label is nowhere on the page', JSON.stringify(s.old));
  check(s.own[0].keys === WORDS.en.once, T + '(3) opened from the errand-waits card, the card has the keys, on "Allow once"', JSON.stringify({ keysInCard: s.own[0].keys, focus: s.focus }));
  // Answered with the pointer here; what the keys do when they are not with the card is case K1.
  await page.click(`${CARD} .permission-actions button >> nth=${reject ? 1 : 0}`);
  await gone(page);
  await until(page, 'the errand\'s turn to end', idleFn, null, 40000);
  let r = await replies(page);
  const said = await lastReply(page);
  check(r.join(',') === `${OTHER}:${reject ? 'reject' : 'once'}` && (reject ? /没有推送/ : /已推送/).test(said), T + `a click on "${reject ? 'Reject' : 'Allow once'}": one answer, the card goes, the turn ends`, JSON.stringify({ answers: r, reply: said.slice(-40) }));
  await outcomeInMain(page, T, '(4) the errand ends and its outcome arrives in the main conversation');
  // (5) The errand is over; the member writes in its conversation themselves. The card appears before them, so the keys are tried here.
  await page.click('.pane[data-pane="main"] .session.errand');
  await until(page, 'the errand\'s conversation', async (other) => { const g = (await import('/src/store/index.ts')).getState(); return g.agent === other && g.session === g.errands[0].session; }, OTHER);
  await until(page, 'the assistant connected', readyFn);
  await say(page, 'push it again');
  await card(page);
  await page.waitForTimeout(300);
  s = await look(page);
  check(s.errands[0].state === 'done' && s.own.length === 1 && two(s.own[0], WORDS.en) && s.always.length === 0 && s.stored[0].once === true, T + '(5) the errand is over and the member writes there: the request still has no "Always allow"', brief(s.own[0]) + ' | errand: ' + s.errands[0].state + ' | stored: ' + JSON.stringify(s.stored));
  check(s.own[0].keys === WORDS.en.once, T + '(3) a card that appears while the member is in the errand\'s conversation has the keys', JSON.stringify({ keysInCard: s.own[0].keys, focus: s.focus }));
  await page.keyboard.press(reject ? 'Escape' : 'Enter');
  await gone(page);
  await until(page, 'the turn to end', idleFn, null, 40000);
  r = await replies(page);
  check(r.join(',') === `${OTHER}:${reject ? 'reject' : 'once'},${OTHER}:${reject ? 'reject' : 'once'}` && (reject ? /没有推送/ : /已推送/).test(await lastReply(page)), T + `(3) ${reject ? 'Escape rejects' : 'Enter answers with Allow once'} on the errand conversation's card: the card goes, the turn ends`, JSON.stringify({ answers: r, reply: (await lastReply(page)).slice(-40) }));
};
cases.G1 = errandConversation(false);
cases.G1r = errandConversation(true);

const ownConversation = (lang) => async (page, T) => {
  const w = WORDS[lang];
  await until(page, 'the assistant connected', readyFn);
  await tap(page, 'ReplyPermission');
  await page.click('.pane .side-new');
  // The push: three buttons; Enter allows once.
  await say(page, 'commit and push this');
  await card(page);
  let s = await look(page);
  check(s.lang === lang && s.own.length === 1 && three(s.own[0], w, s.hint) && !s.own[0].diff, T + `(2) the member's own conversation: three buttons, the middle one reads "${w.always}" and has a title`, brief(s.own[0]) + ' || title: ' + (s.own[0].buttons[1] || {}).title);
  check(s.stored.length === 1 && s.stored[0].once !== true, T + 'the request is not marked once', JSON.stringify(s.stored));
  check(s.old.length === 0, T + 'the old label is nowhere on the page', JSON.stringify(s.old));
  check(s.own[0].keys === w.once, T + 'the card has the keys, on the first button', JSON.stringify({ keys: s.own[0].keys, focus: s.focus }));
  await page.keyboard.press('Enter');
  await gone(page);
  await until(page, 'the turn to end', idleFn, null, 40000);
  let r = await replies(page);
  check(r.join(',') === `${FIRST}:once` && /已推送/.test(await lastReply(page)), T + '(3) Enter answers with Allow once: the card goes, the turn ends', JSON.stringify({ answers: r, reply: (await lastReply(page)).slice(-40) }));
  // The edit, with its diff: three buttons; Escape rejects.
  await say(page, 'change the port');
  await card(page);
  s = await look(page);
  check(s.own.length === 1 && three(s.own[0], w, s.hint) && s.own[0].diff && s.own[0].tool === 'edit' && s.old.length === 0, T + '(2) the edit card with a diff: three buttons, the same middle one', brief(s.own[0]) + ' | diff shown: ' + s.own[0].diff + ' | old: ' + JSON.stringify(s.old));
  await page.keyboard.press('Escape');
  await gone(page);
  await until(page, 'the turn to end', idleFn, null, 40000);
  r = await replies(page);
  check(r.join(',') === `${FIRST}:once,${FIRST}:reject` && /没有改/.test(await lastReply(page)), T + '(3) Escape rejects: the card goes, the turn ends', JSON.stringify({ answers: r, reply: (await lastReply(page)).slice(-40) }));
  // The middle button itself.
  await say(page, 'commit and push this');
  await card(page);
  await page.waitForTimeout(300);
  const spans = () => page.evaluate(() => [...document.querySelectorAll('.thread .permission[role="alertdialog"] .permission-actions button')].map((b) => { const q = b.getBoundingClientRect(); return `${b.textContent} ${Math.round(q.left)}-${Math.round(q.right)}`; }));
  const beforeClick = await spans();
  await page.click(`${CARD} .permission-actions button >> nth=1`); // at the button's middle
  await page.waitForTimeout(1200);
  r = await replies(page);
  s = await look(page);
  check(r.join(',') === `${FIRST}:once,${FIRST}:reject,${FIRST}:always` && s.own.length === 0, T + `(2) a click in the middle of "${w.always}" answers`, JSON.stringify({ answers: r, card: s.own.length ? 'still there, keys on: ' + s.own[0].keys : 'gone', buttonsBefore: beforeClick, buttonsAfter: await spans() }));
  // The same button again, pressed near its left edge (the keys are on it now, so nothing moves).
  if (s.own.length) await page.click(`${CARD} .permission-actions button >> nth=1`, { position: { x: 8, y: 10 } });
  await gone(page);
  await until(page, 'the turn to end', idleFn, null, 40000);
  r = await replies(page);
  s = await look(page);
  check(r.join(',') === `${FIRST}:once,${FIRST}:reject,${FIRST}:always` && /已推送/.test(await lastReply(page)) && s.own.length === 0 && s.old.length === 0, T + `"${w.always}" answers with always: the card goes, the turn ends`, JSON.stringify({ answers: r, reply: (await lastReply(page)).slice(-40) }));
};
cases.G2en = ownConversation('en');
cases.G2hans = ownConversation('zh-Hans');
cases.G2hant = ownConversation('zh-Hant-HK');

const waitsCard = (reject) => async (page, T) => {
  await errandWaiting(page);
  let s = await look(page);
  check(s.waits.length === 1 && JSON.stringify(s.waits[0].asks) === JSON.stringify([[WORDS.en.once, WORDS.en.reject]]) && JSON.stringify(s.waits[0].rest) === JSON.stringify([WORDS.en.open]) && s.own.length === 0 && s.always.length === 0 && s.old.length === 0,
    T + '(4) the errand-waits card: Allow once, Reject, and the link; no "Always allow" on the page', JSON.stringify(s.waits) + ' | always: ' + JSON.stringify(s.always) + ' | old: ' + JSON.stringify(s.old));
  await page.click(`.thread .errand-waits .errand-ask .btn.${reject ? 'ghost' : 'primary'}`);
  await errandState(page, 'done');
  const r = await replies(page);
  check(r.join(',') === `${OTHER}:${reject ? 'reject' : 'once'}`, T + `(4) "${reject ? 'Reject' : 'Allow once'}" on the card answers the errand's request once`, JSON.stringify(r));
  await outcomeInMain(page, T, '(4) the errand ends and its outcome arrives in the main conversation');
};
cases.G4 = waitsCard(false);
cases.G4r = waitsCard(true);

cases.G6 = async (page, T) => {
  await until(page, 'the assistant connected', readyFn, null, 40000);
  await tap(page, 'ReplyPermission');
  await say(page, 'commit and push this');
  await card(page);
  const s = await look(page);
  check(s.own.length === 1 && three(s.own[0], WORDS.en, s.hint) && s.old.length === 0, T + 'a conversation in a window of its own: three buttons', brief(s.own[0]) + ' | old: ' + JSON.stringify(s.old));
  await page.keyboard.press('Enter');
  await gone(page);
  await until(page, 'the turn to end', idleFn, null, 40000);
  check((await replies(page)).join(',') === `${FIRST}:once`, T + 'Enter answers with Allow once there', JSON.stringify(await replies(page)));
};

cases.B1a = async (page, T) => {
  await until(page, 'the assistant connected', readyFn);
  await tap(page, 'ReplyPermission');
  await page.click('.pane .side-new');
  await say(page, 'change the port');
  await card(page);
  let s = await look(page);
  check(three(s.own[0], WORDS.en, s.hint) && s.own[0].diff, T + 'before: the member\'s own card, in English', brief(s.own[0]));
  for (const lang of ['zh-Hans', 'zh-Hant-HK', 'en', 'zh-Hant-HK']) {
    await pickLanguage(page, lang);
    s = await look(page);
    check(s.own.length === 1 && three(s.own[0], WORDS[lang], s.hint) && s.old.length === 0 && s.always.join('|') === WORDS[lang].always,
      T + `the language switched to ${lang} with the card open: the card follows, title too; no other language's label and no old label is left`, brief(s.own[0]) + ' || title: ' + (s.own[0].buttons[1] || {}).title + ' || always-words on the page: ' + JSON.stringify(s.always) + ' | old: ' + JSON.stringify(s.old));
  }
  await closeSettings(page);
  s = await look(page);
  console.log('   ' + T + 'after Settings closed, the keys are at: ' + JSON.stringify({ focus: s.focus, inCard: s.own[0].keys }));
  if (s.own[0].keys) await page.keyboard.press('Escape');
  else await page.click(`${CARD} .permission-actions button >> nth=2`);
  await gone(page);
  await until(page, 'the turn to end', idleFn, null, 40000);
  const r = await replies(page);
  check(r.join(',') === `${FIRST}:reject` && /没有改/.test(await lastReply(page)), T + `the card still answers after the switches (${s.own[0].keys ? 'Escape' : 'a click on the third button'}): rejected, the card goes, the turn ends`, JSON.stringify(r));
};

cases.B1b = async (page, T) => {
  await errandWaiting(page);
  await openFromCard(page);
  let s = await look(page);
  check(two(s.own[0], WORDS.en), T + 'before: the errand\'s card, in English', brief(s.own[0]));
  for (const lang of ['zh-Hans', 'zh-Hant-HK']) {
    await pickLanguage(page, lang);
    s = await look(page);
    check(s.own.length === 1 && two(s.own[0], WORDS[lang]) && s.always.length === 0 && s.old.length === 0, T + `the language switched to ${lang} with the errand's card open: still two buttons, no "always" in any language on the page`, brief(s.own[0]) + ' || always-words: ' + JSON.stringify(s.always) + ' | old: ' + JSON.stringify(s.old));
  }
  await closeSettings(page);
  await page.click('.rail [data-nav="main"]');
  await page.waitForSelector('.thread .errand-waits .errand-ask');
  s = await look(page);
  check(s.waits.length === 1 && JSON.stringify(s.waits[0].asks) === JSON.stringify([[WORDS['zh-Hant-HK'].once, WORDS['zh-Hant-HK'].reject]]) && s.waits[0].rest.length === 1 && s.always.length === 0 && s.old.length === 0,
    T + 'the errand-waits card in zh-Hant-HK: two answers and the link', JSON.stringify(s.waits));
  await page.click('.thread .errand-waits .errand-ask .btn.primary');
  await outcomeInMain(page, T, 'answered there, the errand ends and its outcome arrives', 'me: hand this over');
  check((await replies(page)).join(',') === `${OTHER}:once`, T + 'one answer went, once', JSON.stringify(await replies(page)));
};

cases.B2 = async (page, T) => {
  await until(page, 'the main assistant connected', readyFn);
  await tap(page, 'ReplyPermission');
  await say(page, 'hand this over: push the release branch');
  const row = '.pane[data-pane="main"] .session.errand';
  await page.waitForSelector(row, { timeout: 20000 });
  let s = await look(page);
  const early = s.errands[0] && s.errands[0].session === '';
  console.log('   ' + T + 'the errand\'s row as it appears: ' + JSON.stringify(s.errands[0]));
  if (!early) { check(false, T + 'the row could be clicked before the errand had a conversation', 'the errand had its conversation at once: ' + JSON.stringify(s.errands[0])); return; }
  await page.click(row);
  await page.waitForTimeout(300);
  s = await look(page);
  console.log('   ' + T + 'right after the click, with no conversation yet: ' + JSON.stringify({ agent: s.agent, session: s.session, pane: s.pane, toasts: s.toasts, own: s.own.length, errand: s.errands[0] }));
  await errandState(page, 'waiting');
  await page.waitForTimeout(600);
  s = await look(page);
  const chats = await page.evaluate(async () => { const g = (await import('/src/store/index.ts')).getState(); return Object.keys(g.chats).map((k) => k.replace('\n', '|') + ' permissions:' + g.chats[k].permissions.length); });
  console.log('   ' + T + 'when the errand asks: ' + JSON.stringify({ agent: s.agent, session: s.session, pane: s.pane, own: s.own.map(brief), errand: s.errands[0], chats }));
  check(s.own.length === 0 || two(s.own[0], WORDS.en), T + 'whatever the window shows when the errand asks, no card there offers "Always allow"', JSON.stringify({ session: s.session, own: s.own.map(brief), always: s.always }));
  if (s.session !== s.errands[0].session) {
    await page.click('.pane .session:has-text("hand this over")');
    await until(page, 'the errand\'s conversation', async () => { const g = (await import('/src/store/index.ts')).getState(); return g.session === g.errands[0].session; });
  }
  await card(page);
  s = await look(page);
  check(s.own.length === 1 && two(s.own[0], WORDS.en) && s.stored[0].once === true && s.always.length === 0, T + 'in the errand\'s conversation, reached after its row was opened early: two buttons', brief(s.own[0]) + ' | stored: ' + JSON.stringify(s.stored));
  if (s.own[0].keys) await page.keyboard.press('Enter'); else await page.click(`${CARD} .btn.primary`);
  await gone(page);
  check((await replies(page)).join(',') === `${OTHER}:once`, T + 'answered once there', JSON.stringify(await replies(page)) + ' keys in the card: ' + JSON.stringify(s.own[0].keys));
  await outcomeInMain(page, T, 'the errand ends and its outcome arrives in the main conversation');
};

// The keys when a conversation is opened whose request already waits.
cases.K1 = async (page, T) => {
  await errandWaiting(page);
  await openFromCard(page);
  await page.waitForTimeout(800);
  let s = await look(page);
  check(s.own.length === 1 && s.own[0].keys === WORDS.en.once, T + '(3) the errand\'s conversation opened from the errand-waits card: the card has the keys', JSON.stringify({ keysInCard: s.own[0].keys, focus: s.focus }));
  await page.keyboard.press('Enter');
  await page.waitForTimeout(800);
  s = await look(page);
  let r = await replies(page);
  check(r.join(',') === `${OTHER}:once` && s.own.length === 0, T + '(3) Enter answers with Allow once there', JSON.stringify({ answers: r, card: s.own.length ? 'still there' : 'gone', focus: s.focus, errand: s.errands[0].state }));
  if (s.own.length === 0) return;
  await page.keyboard.press('Escape');
  await page.waitForTimeout(2500);
  s = await look(page);
  r = await replies(page);
  const said = await lastReply(page);
  check(r.join(',') === `${OTHER}:reject` && s.errands[0].state !== 'stopped', T + '(3) Escape rejects there (the request is answered "reject", the errand goes on to its end)', JSON.stringify({ answers: r, card: s.own.length ? 'still there' : 'gone', errand: s.errands[0].state, reply: said.slice(-50) }));
  await page.click('.rail [data-nav="main"]');
  await until(page, 'Spark\'s message in the main conversation', () => !!document.querySelector('.thread .msg.user [data-note], .thread .msg.user + .msg, .thread .msg.user:nth-of-type(2)'), null, 20000).catch(() => null);
  await page.waitForTimeout(6000);
  console.log('   ' + T + 'the main conversation then: ' + JSON.stringify(await page.evaluate(() => [...document.querySelectorAll('.thread .msg.user')].map((m) => m.querySelector('.bubble').textContent.trim().slice(0, 120)))));
};
// The same opening, Escape: the request is rejected and the errand goes on to its end (it is not stopped).
cases.K1r = async (page, T) => {
  await errandWaiting(page);
  await openFromCard(page);
  await page.waitForTimeout(800);
  let s = await look(page);
  check(s.own.length === 1 && s.own[0].keys === WORDS.en.once, T + '(3) the errand\'s conversation opened from the errand-waits card: the card has the keys', JSON.stringify({ keysInCard: s.own[0].keys, focus: s.focus }));
  await page.keyboard.press('Escape');
  await page.waitForTimeout(2500);
  s = await look(page);
  const r = await replies(page);
  const said = await lastReply(page);
  check(r.join(',') === `${OTHER}:reject` && s.own.length === 0 && s.errands[0].state !== 'stopped' && /没有推送/.test(said), T + '(3) Escape rejects there: the request is answered "reject", the turn is not stopped', JSON.stringify({ answers: r, card: s.own.length ? 'still there' : 'gone', errand: s.errands[0].state, reply: said.slice(-50) }));
  await outcomeInMain(page, T, 'the errand ends as done and its outcome arrives in the main conversation');
  const told = await page.evaluate(() => [...document.querySelectorAll('.thread .msg.user')].map((m) => m.querySelector('.bubble').textContent.trim().slice(0, 110)).pop());
  check(/is done/.test(told) && !/was stopped/.test(told), T + 'Spark tells the main assistant it is done, not that it was stopped', JSON.stringify(told));
};
cases.K2 = async (page, T) => {
  await until(page, 'the assistant connected', readyFn);
  await tap(page, 'ReplyPermission');
  await page.click('.pane .side-new');
  await say(page, 'commit and push this');
  await card(page);
  await page.waitForTimeout(300);
  let s = await look(page);
  const mine = s.session;
  check(s.own[0].keys === WORDS.en.once, T + 'the card appears while the member is there: it has the keys', JSON.stringify({ keysInCard: s.own[0].keys, focus: s.focus }));
  await page.click('.pane .session >> text=Explain the retry middleware');
  await until(page, 'the other conversation', async (mine) => (await import('/src/store/index.ts')).getState().session !== mine, mine);
  await page.waitForTimeout(500);
  await page.click('.pane .session >> nth=0'); // the newest conversation: the one whose request waits
  await until(page, 'the conversation whose request waits', async (mine) => (await import('/src/store/index.ts')).getState().session === mine, mine);
  await card(page);
  await page.waitForTimeout(800);
  s = await look(page);
  check(s.own.length === 1 && s.own[0].keys === WORDS.en.once, T + '(3) the member\'s own conversation, left and opened again while its request waits: the card has the keys', JSON.stringify({ keysInCard: s.own[0].keys, focus: s.focus }));
  await page.keyboard.press('Enter');
  await page.waitForTimeout(800);
  s = await look(page);
  let r = await replies(page);
  check(r.join(',') === `${FIRST}:once` && s.own.length === 0, T + '(3) Enter answers with Allow once there', JSON.stringify({ answers: r, card: s.own.length ? 'still there' : 'gone', focus: s.focus }));
  if (s.own.length === 0) return;
  await page.keyboard.press('Escape');
  await page.waitForTimeout(2000);
  s = await look(page);
  r = await replies(page);
  check(r.join(',') === `${FIRST}:reject`, T + '(3) Escape rejects there (the request is answered "reject")', JSON.stringify({ answers: r, card: s.own.length ? 'still there' : 'gone', reply: (await lastReply(page)).slice(-50) }));
};

cases.B3a = async (page, T) => {
  await errandWaiting(page);
  await say(page, 'commit and push this');
  await card(page);
  let s = await look(page);
  check(s.agent === FIRST && s.own.length === 1 && three(s.own[0], WORDS.en, s.hint) && s.stored.length === 1 && s.stored[0].once !== true, T + '(2) the main assistant\'s own request, in its own conversation: three buttons', brief(s.own[0]) + ' | stored: ' + JSON.stringify(s.stored));
  check(s.waits.length === 1 && JSON.stringify(s.waits[0].asks) === JSON.stringify([[WORDS.en.once, WORDS.en.reject]]) && s.errands[0].state === 'waiting', T + 'beside it the errand-waits card still has its two answers', JSON.stringify(s.waits) + ' | errand: ' + s.errands[0].state);
  check(s.own[0].keys === WORDS.en.once, T + 'the keys are with the main assistant\'s own card', JSON.stringify({ keys: s.own[0].keys, focus: s.focus }));
  await page.keyboard.press('Enter');
  await gone(page);
  await until(page, 'the main assistant\'s turn to end', () => !document.querySelector('.send.stop') && !document.querySelector('.working'), null, 40000);
  s = await look(page);
  let r = await replies(page);
  check(r.join(',') === `${FIRST}:once` && s.waits.length === 1 && s.waits[0].asks.length === 1 && s.errands[0].state === 'waiting', T + 'Enter answers the main assistant\'s own request alone; the errand still waits', JSON.stringify({ answers: r, waits: s.waits, errand: s.errands[0].state }));
  await page.click('.thread .errand-waits .errand-ask .btn.primary');
  await outcomeInMain(page, T, 'then answered on its card, the errand ends and its outcome arrives');
  r = await replies(page);
  check(r.join(',') === `${FIRST}:once,${OTHER}:once`, T + 'each request was answered once, by its own answer', JSON.stringify(r));
};

cases.B3b = async (page, T) => {
  await errandWaiting(page);
  await openFromCard(page);
  let s = await look(page);
  const errandSession = s.session;
  check(two(s.own[0], WORDS.en), T + 'the errand\'s conversation: two buttons', brief(s.own[0]));
  // A chat the member starts with the same assistant, while the errand's request still waits.
  await page.click('.pane .side-new');
  await say(page, 'commit and push this');
  await until(page, 'the new conversation', async (was) => { const g = (await import('/src/store/index.ts')).getState(); return g.session !== '' && g.session !== was; }, errandSession);
  await card(page);
  s = await look(page);
  check(s.agent === OTHER && s.session !== errandSession && s.own.length === 1 && three(s.own[0], WORDS.en, s.hint) && s.stored[0].once !== true && s.errands[0].state === 'waiting',
    T + 'a chat the member started with the same assistant, while the errand waits: three buttons', brief(s.own[0]) + ' | stored: ' + JSON.stringify(s.stored) + ' | errand: ' + s.errands[0].state);
  await page.click(`${CARD} .permission-actions button >> nth=1`, { position: { x: 8, y: 10 } }); // near its left edge: see G2 for its middle
  await gone(page);
  await until(page, 'that turn to end', () => !document.querySelector('.send.stop') && !document.querySelector('.working'), null, 40000);
  let r = await replies(page);
  check(r.join(',') === `${OTHER}:always`, T + '"Always allow" there answers that request with always', JSON.stringify(r));
  await page.click('.pane .session:has-text("hand this over")');
  await until(page, 'the errand\'s conversation', async (id) => (await import('/src/store/index.ts')).getState().session === id, errandSession);
  await card(page);
  s = await look(page);
  check(s.own.length === 1 && two(s.own[0], WORDS.en) && s.stored[0].once === true && s.always.length === 0, T + 'back in the errand\'s conversation its request still waits, with two buttons (the stand-in does not answer it by the other\'s "always")', brief(s.own[0]) + ' | stored: ' + JSON.stringify(s.stored));
  await page.click(`${CARD} .btn.primary`);
  await gone(page);
  await outcomeInMain(page, T, 'answered once, the errand ends and its outcome arrives');
  r = await replies(page);
  check(r.join(',') === `${OTHER}:always,${OTHER}:once`, T + 'two answers went: always for the member\'s own, once for the errand\'s', JSON.stringify(r));
};

(async () => {
  const browser = await chromium.launch();
  const only = process.argv.slice(2);
  const urls = { G1: '?main=1', G1r: '?main=1', G2en: '', G2hans: '?lang=zh-Hans', G2hant: '?lang=zh-Hant-HK', G4: '?main=1', G4r: '?main=1', G6: '?window=opencode-lor-work&title=Explain%20the%20retry%20middleware', B1a: '', B1b: '?main=1', B2: '?main=1', B3a: '?main=1', B3b: '?main=1', K1: '?main=1', K1r: '?main=1', K2: '' };
  const tally = {};
  let before = 0;
  const { results } = require('./lib');
  for (const name of Object.keys(cases)) {
    if (only.length && !only.includes(name)) continue;
    const { context, page, log } = await open(browser, urls[name] || '');
    const T = name + ': ';
    try {
      await cases[name](page, T);
    } catch (e) {
      check(false, T + 'ran to its end', String(e.stack || e.message).slice(0, 700));
      await page.screenshot({ path: `${__dirname}/fail-perm1-${name}.png` }).catch(() => null);
      console.log('   state: ' + JSON.stringify(await look(page).catch((x) => String(x))));
    }
    check(problems(log).length === 0, T + 'no console error or warning', problems(log).map((l) => l.text.slice(0, 400)).join(' || '));
    printLog(log, name);
    const mine = results.slice(before);
    before = results.length;
    tally[name] = `${mine.filter((x) => x.ok).length} passed, ${mine.filter((x) => !x.ok).length} failed`;
    await context.close();
  }
  await browser.close();
  console.log('\nper case: ' + Object.entries(tally).map(([k, v]) => `${k}: ${v}`).join(' ; '));
  summary();
})();
