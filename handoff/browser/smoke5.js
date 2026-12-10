// Round 5: one pass over the page after master's 0.53.0 was merged in: the conversation, the rail, Settings,
// the dialogs, and the new question on closing the window (components/frame/CloseAsk.tsx, store/closing.ts).
// `node smoke5.js [case…]`: P1 (the page as it starts), P2 (?main=1), P3 (?portal=in), P4a P4b (the other two languages).
const { chromium, open, printLog, problems, check, summary, until, results } = require('./lib');

const FIRST = 'opencode-lor-work';
const KEPT = 'Explain the retry middleware';
const box = '.composer textarea';
const readyFn = async () => { const s = (await import('/src/store/index.ts')).getState(); const a = s.agents.find((x) => x.name === s.agent); return !!a && a.state === 'ready'; };
const idleFn = () => !document.querySelector('.send.stop') && !document.querySelector('.msg.pending') && document.querySelectorAll('.queue-row').length === 0;
const say = async (page, text, keys = 'Enter') => { await page.click(box); await page.keyboard.type(text); await page.keyboard.press(keys); };
const infos = (log) => log.filter((l) => l.type === 'info' && l.text.startsWith('[mock] closing the window')).map((l) => l.text);
const wrap = (page, method) => page.evaluate((method) => {
  const app = window.go.desktop.App;
  window.__real = window.__real || {};
  if (!window.__real[method]) window.__real[method] = app[method].bind(app);
  window.__calls = window.__calls || {};
  window.__calls[method] = [];
  app[method] = async (...args) => { window.__calls[method].push(args); return window.__real[method](...args); };
}, method);
const calls = (page, method) => page.evaluate((method) => ((window.__calls || {})[method] || []).length, method);
const look = (page) => page.evaluate(async () => {
  const s = (await import('/src/store/index.ts')).getState();
  const at = document.activeElement;
  const ask = document.querySelector('.modal.close-ask');
  return {
    view: s.view, dialog: s.dialog ? s.dialog.kind : null, closeAsk: s.closeAsk, onClose: s.env && s.env.settings ? s.env.settings.onClose : undefined,
    modals: [...document.querySelectorAll('.modal')].map((m) => (m.classList.contains('close-ask') ? 'close-ask: ' : '') + (m.querySelector('h2') ? m.querySelector('h2').textContent : '')),
    ask: ask ? { title: ask.querySelector('h2').textContent, body: [...ask.querySelectorAll('.modal-body p')].map((p) => p.textContent), running: ask.querySelector('[data-close-running]') ? ask.querySelector('[data-close-running]').getAttribute('data-close-running') : null, buttons: [...ask.querySelectorAll('.modal-foot button')].map((b) => b.textContent.trim()), remember: ask.querySelector('[data-field="close-remember"]') ? ask.querySelector('[data-field="close-remember"]').textContent.trim() : null } : null,
    focus: !at || at === document.body ? 'body' : at.closest('.close-ask') ? 'close question: ' + (at.textContent || '').trim().slice(0, 20) : at.closest('.modal') ? 'dialog: ' + (at.textContent || at.tagName).trim().slice(0, 20) : at.closest('.question') ? 'question card' : at.closest('.permission') ? 'permission card' : at.closest('.composer') ? 'message box' : at.tagName,
    busy: Object.values(s.chats).filter((c) => c.busy).length, stop: !!document.querySelector('.send.stop'),
    users: [...document.querySelectorAll('.thread .msg.user')].map((m) => m.querySelector('.bubble').textContent.trim().slice(0, 30)),
    replies: document.querySelectorAll('.thread .msg.assistant').length,
    permissions: document.querySelectorAll('.thread .permission[role="alertdialog"]').length,
    broken: /something went wrong|error boundary/i.test(document.body.textContent) || !document.querySelector('.app'),
  };
});
const quit = (page) => page.evaluate(() => window.runtime.Quit());
const rawKeys = (texts) => texts.filter((t) => /^(closeAsk|onClose)[A-Z]\w*$/.test(String(t).trim()));

const cases = {};

/** The close question in the language of the page: asked, with its words (no key shown raw), and kept with Escape. */
const closeQuestion = async (page, T, log, writing = false) => {
  await quit(page);
  await page.waitForSelector('.modal.close-ask', { timeout: 5000 });
  await page.waitForTimeout(150);
  const s = await look(page);
  check(!!s.ask && s.ask.buttons.length === 2 && !!s.ask.remember && s.ask.running === (writing ? '1' : null) && rawKeys([s.ask.title, ...s.ask.body, ...s.ask.buttons]).length === 0 && s.ask.title.trim() !== '',
    T + 'closing the window asks: a title, what minimizing does, Quit and Minimize, "Don\'t ask again"', JSON.stringify(s.ask));
  check(s.focus.startsWith('close question') && s.focus.includes(s.ask.buttons[1].slice(0, 20)), T + 'the keys are on its main answer (the second button)', JSON.stringify({ focus: s.focus, buttons: s.ask.buttons }));
  const before = infos(log).length;
  await page.keyboard.press('Escape');
  await page.waitForSelector('.modal.close-ask', { state: 'detached', timeout: 5000 });
  const after = await look(page);
  check(after.closeAsk === false && infos(log).length === before && after.onClose === '', T + 'Escape keeps the window: the question goes, nothing is chosen or kept', JSON.stringify({ closeAsk: after.closeAsk, said: infos(log).slice(before), onClose: after.onClose }));
  return s;
};

cases.P1 = async (page, T, log) => {
  await until(page, 'the assistant connected', readyFn);
  let s = await look(page);
  const nav = await page.evaluate(() => [...document.querySelectorAll('.rail [data-nav]')].map((b) => b.getAttribute('data-nav')));
  check(!s.broken && nav.includes('agents') && nav.includes('schedules') && nav.includes('connectors') && nav.includes('settings'), T + 'the page starts: the rail has its entries', JSON.stringify({ nav, view: s.view }));

  // The conversation: a kept one opens with its messages, a message goes and is answered.
  await page.click(`.pane .session >> text=${KEPT}`);
  await until(page, 'the conversation', () => document.querySelectorAll('.thread .msg.assistant').length > 0);
  const had = (await look(page)).replies;
  await say(page, 'smoke after the merge');
  await until(page, 'the turn to run', () => !!document.querySelector('.send.stop'));
  await until(page, 'the turn to end', idleFn, null, 60000);
  s = await look(page);
  check(s.users.filter((u) => u === 'smoke after the merge').length === 1 && s.replies > had && s.busy === 0, T + 'the conversation: a message goes once, is answered, and nothing stays busy', JSON.stringify({ users: s.users.slice(-2), replies: s.replies, had, busy: s.busy }));
  // A new chat, a message that waits, and one that joins.
  await page.click('.pane .side-new');
  await say(page, 'first of a new chat after the merge');
  await say(page, 'waits for the turn');
  await page.waitForSelector('.queue-row');
  await until(page, 'both sent and the turns ended', () => !document.querySelector('.send.stop') && !document.querySelector('.msg.pending') && document.querySelectorAll('.queue-row').length === 0 && document.querySelectorAll('.thread .msg.user').length === 2, null, 90000);
  s = await look(page);
  check(s.users.length === 2 && 'first of a new chat after the merge'.startsWith(s.users[0]) && s.users[1] === 'waits for the turn' && s.busy === 0, T + 'a new chat: the first goes, the second waits and goes at the turn\'s end', JSON.stringify({ users: s.users, busy: s.busy }));

  // The rail: every view opens and shows something.
  const views = [];
  for (const name of nav.filter((n) => !['pane', 'settings', 'update', 'main'].includes(n))) {
    await page.click(`.rail [data-nav="${name}"]`);
    await page.waitForTimeout(500);
    const v = await page.evaluate(async () => { const g = (await import('/src/store/index.ts')).getState(); const main = document.querySelector('.app'); return { view: g.view, words: main ? main.textContent.trim().length : 0, broken: /something went wrong/i.test(document.body.textContent) }; });
    views.push([name, v.view, v.words, v.broken]);
  }
  check(views.every(([name, view, words, broken]) => view === name && words > 50 && !broken), T + 'the rail: each view opens and shows its page', JSON.stringify(views));
  await page.click('.rail [data-nav="agents"]');
  await page.click('.rail [data-nav="pane"]');
  await page.waitForTimeout(400);
  const paneNow = () => page.evaluate(async () => { const g = (await import('/src/store/index.ts')).getState(); const p = document.querySelector('.pane'); return { open: g.pane, width: p ? Math.round(p.getBoundingClientRect().width) : 0 }; });
  const foldedAs = await paneNow();
  const folded = foldedAs.open === false && foldedAs.width < 40;
  await page.click('.rail [data-nav="pane"]');
  await page.waitForTimeout(400);
  const backAs = await paneNow();
  const back = backAs.open === true && backAs.width > 150;
  check(folded && back, T + 'the rail: the side pane folds and comes back', JSON.stringify({ folded: foldedAs, back: backAs }));

  // Settings: its rows, the new one for closing the window, the advanced part.
  await page.click('.rail [data-nav="settings"]');
  await page.waitForSelector('.modal [data-action="settings-done"]');
  const rows = await page.evaluate(() => [...document.querySelectorAll('.modal .setting')].map((r) => ({ name: r.getAttribute('data-setting'), label: (r.querySelector('.setting-name') || r).textContent.trim().slice(0, 30), options: [...r.querySelectorAll('.segmented button')].map((b) => (b.getAttribute('aria-checked') === 'true' ? '*' : '') + b.textContent.trim()) })));
  const onClose = rows.find((r) => r.name === 'on-close');
  check(['language', 'theme', 'on-close'].every((n) => rows.some((r) => r.name === n)) && !!onClose && onClose.options.join('|') === '*Ask|Minimize|Quit', T + 'Settings: its rows are there; "When I close the window" is Ask / Minimize / Quit, on Ask', JSON.stringify(rows.map((r) => r.name + ': ' + (r.options.join(' / ') || '-'))));
  if (await page.$('.modal [data-action="settings-advanced"]')) {
    await page.click('.modal [data-action="settings-advanced"]');
    await page.waitForTimeout(200);
    const adv = await page.evaluate(() => ({ save: !!document.querySelector('.modal [data-action="settings-save"]'), fields: document.querySelectorAll('.modal input').length }));
    check(adv.save && adv.fields > 0, T + 'Settings: the advanced part opens with its fields', JSON.stringify(adv));
  }
  // Theme changed and changed back: takes effect, no error.
  const theme = rows.find((r) => r.name === 'theme');
  if (theme && theme.options.length > 1) {
    const other = await page.evaluate(() => { const b = [...document.querySelectorAll('.modal .setting[data-setting="theme"] .segmented button')].find((x) => x.getAttribute('aria-checked') !== 'true'); const was = document.querySelector('.modal .setting[data-setting="theme"] .segmented button[aria-checked="true"]').getAttribute('data-value'); b.click(); return { picked: b.getAttribute('data-value'), was }; });
    await page.waitForTimeout(300);
    const now = await page.evaluate(() => document.querySelector('.modal .setting[data-setting="theme"] .segmented button[aria-checked="true"]').getAttribute('data-value'));
    await page.click(`.modal .setting[data-setting="theme"] .segmented button[data-value="${other.was}"]`);
    await page.waitForTimeout(300);
    const again = await page.evaluate(() => document.querySelector('.modal .setting[data-setting="theme"] .segmented button[aria-checked="true"]').getAttribute('data-value'));
    check(now === other.picked && again === other.was, T + 'Settings: the theme changes when picked and changes back', JSON.stringify({ was: other.was, picked: now, back: again }));
  }
  // The close question over Settings: Escape answers it alone.
  await quit(page);
  await page.waitForSelector('.modal.close-ask');
  s = await look(page);
  const over = s.modals.length;
  await page.keyboard.press('Escape');
  await page.waitForTimeout(300);
  s = await look(page);
  check(over === 2 && s.modals.length === 1 && s.dialog === 'settings' && s.closeAsk === false, T + 'the close question lies over Settings; Escape answers it alone and Settings stays open', JSON.stringify({ modalsWhileAsked: over, after: s.modals, dialog: s.dialog }));
  await page.click('.modal [data-action="settings-done"]');
  await page.waitForSelector('.modal', { state: 'detached' });

  // The other dialogs: each opens with a title and closes with Escape.
  const kinds = await page.evaluate(async (agent) => {
    const store = await import('/src/store/index.ts');
    const g = store.getState();
    const session = ((g.sessions[agent] || {}).list || [])[0];
    return [
      { kind: 'new-agent' }, { kind: 'help' }, { kind: 'main-assistant', name: agent }, { kind: 'kit', name: agent },
      { kind: 'remove-agent', name: agent, sandbox: '' }, { kind: 'delete-session', agent, session }, { kind: 'share', agent, session },
      { kind: 'image', src: 'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==', name: 'dot.png' },
    ];
  }, FIRST);
  const opened = [];
  for (const d of kinds) {
    await page.evaluate(async (d) => (await import('/src/store/index.ts')).openDialog(d), d);
    await page.waitForTimeout(350);
    const a = await page.evaluate(() => { const m = document.querySelector('.modal, .overlay, .lightbox'); return m ? (m.querySelector('h2') ? m.querySelector('h2').textContent.trim() : '(no title) ' + (m.className || '')) : null; });
    await page.keyboard.press('Escape');
    await page.waitForTimeout(250);
    const still = await page.evaluate(async () => (await import('/src/store/index.ts')).getState().dialog);
    if (still) await page.evaluate(async () => (await import('/src/store/index.ts')).openDialog(null));
    opened.push([d.kind, a, still ? 'Escape did not close it' : 'closed']);
  }
  check(opened.every(([, a]) => !!a), T + 'the dialogs: each opens', JSON.stringify(opened));
  check(opened.every(([, , c]) => c === 'closed'), T + 'the dialogs: each closes with Escape', JSON.stringify(opened.filter(([, , c]) => c !== 'closed')));

  // The close question on its own, then while a reply is being written.
  await closeQuestion(page, T, log);
  await page.click(`.pane .session >> text=${KEPT}`);
  await until(page, 'the conversation', () => document.querySelectorAll('.thread .msg.assistant').length > 0);
  await wrap(page, 'Abort');
  await say(page, 'write at length while I close the window');
  await until(page, 'the turn to run', () => !!document.querySelector('.send.stop'));
  await quit(page);
  await page.waitForSelector('.modal.close-ask');
  s = await look(page);
  check(!!s.ask && s.ask.running === '1' && s.ask.body.includes('A reply is still being written.'), T + 'asked while a reply is being written: it says so', JSON.stringify(s.ask));
  let said = infos(log).length;
  await page.keyboard.press('Enter');
  await page.waitForSelector('.modal.close-ask', { state: 'detached' });
  s = await look(page);
  check(infos(log).slice(said).join('|') === '[mock] closing the window: background' && s.onClose === '' && s.stop && (await calls(page, 'Abort')) === 0, T + 'Enter there minimizes (the stand-in says so), keeps nothing for next time, and the reply goes on being written', JSON.stringify({ said: infos(log).slice(said), onClose: s.onClose, turnRuns: s.stop, Abort: await calls(page, 'Abort') }));
  await until(page, 'the turn to end', idleFn, null, 60000);
  // "Don't ask again" with Quit: kept; the next close does not ask; Settings shows it and puts the question back.
  await quit(page);
  await page.waitForSelector('.modal.close-ask');
  await page.click('.modal.close-ask [data-field="close-remember"] input');
  said = infos(log).length;
  await page.click('.modal.close-ask [data-action="close-quit"]');
  await page.waitForSelector('.modal.close-ask', { state: 'detached' });
  await page.waitForTimeout(200);
  s = await look(page);
  const first = infos(log).slice(said);
  said = infos(log).length;
  await quit(page);
  await page.waitForTimeout(400);
  const s2 = await look(page);
  check(first.join('|') === '[mock] closing the window: quit' && s.onClose === 'quit' && s2.closeAsk === false && s2.modals.length === 0 && infos(log).slice(said).join('|') === '[mock] closing the window: quit', T + '"Don\'t ask again" with Quit is kept: the next close quits without asking', JSON.stringify({ first, onClose: s.onClose, next: infos(log).slice(said), asked: s2.closeAsk }));
  await page.click('.rail [data-nav="settings"]');
  await page.waitForSelector('.modal .setting[data-setting="on-close"]');
  const shown = await page.evaluate(() => [...document.querySelectorAll('.modal .setting[data-setting="on-close"] .segmented button')].map((b) => (b.getAttribute('aria-checked') === 'true' ? '*' : '') + b.textContent.trim()).join('|'));
  await page.click('.modal .setting[data-setting="on-close"] .segmented button[data-value=""]');
  await page.waitForTimeout(300);
  await page.click('.modal [data-action="settings-done"]');
  await page.waitForSelector('.modal', { state: 'detached' });
  await quit(page);
  const asksAgain = await page.waitForSelector('.modal.close-ask', { timeout: 3000 }).then(() => true, () => false);
  await page.keyboard.press('Escape');
  check(shown === 'Ask|Minimize|*Quit' && asksAgain, T + 'Settings shows Quit as chosen; set back to Ask, the next close asks again', JSON.stringify({ shown, asksAgain }));

  // The close question while a permission card has the keys: its Enter and Escape are its own.
  await page.click('.pane .side-new');
  await wrap(page, 'ReplyPermission');
  await say(page, 'commit and push this');
  await page.waitForSelector('.thread .permission[role="alertdialog"]', { timeout: 40000 });
  await page.waitForTimeout(300);
  const card = (await look(page)).focus;
  await quit(page);
  await page.waitForSelector('.modal.close-ask');
  await page.waitForTimeout(150);
  const asked = await look(page);
  await page.keyboard.press('Escape');
  await page.waitForSelector('.modal.close-ask', { state: 'detached' });
  await page.waitForTimeout(300);
  s = await look(page);
  check(card === 'permission card' && asked.focus.startsWith('close question') && s.permissions === 1 && (await calls(page, 'ReplyPermission')) === 0 && (await calls(page, 'Abort')) === 0 && s.stop,
    T + 'with a permission card waiting: the close question takes the keys; Escape answers it alone (the request still waits, the turn is not stopped)', JSON.stringify({ keysBefore: card, keysWhileAsked: asked.focus, keysAfter: s.focus, waiting: s.permissions, ReplyPermission: await calls(page, 'ReplyPermission'), Abort: await calls(page, 'Abort') }));
  console.log('   ' + T + 'after the close question went, the keys are on: ' + s.focus);
  await quit(page);
  await page.waitForSelector('.modal.close-ask');
  said = infos(log).length;
  await page.keyboard.press('Enter');
  await page.waitForSelector('.modal.close-ask', { state: 'detached' });
  await page.waitForTimeout(300);
  s = await look(page);
  check(infos(log).slice(said).join('|') === '[mock] closing the window: background' && s.permissions === 1 && (await calls(page, 'ReplyPermission')) === 0, T + 'Enter on the close question minimizes and does not answer the request underneath', JSON.stringify({ said: infos(log).slice(said), waiting: s.permissions, ReplyPermission: await calls(page, 'ReplyPermission'), keysAfter: s.focus }));
  await page.click('.thread .permission[role="alertdialog"] .permission-actions button >> nth=0');
  await until(page, 'the turn to end', idleFn, null, 60000);
  s = await look(page);
  check((await calls(page, 'ReplyPermission')) === 1 && s.permissions === 0 && s.busy === 0, T + 'the request is then answered on its card and the turn ends', JSON.stringify({ ReplyPermission: await calls(page, 'ReplyPermission'), busy: s.busy }));
};

cases.P2 = async (page, T, log) => {
  await until(page, 'the main assistant connected', readyFn);
  let s = await look(page);
  const nav = await page.evaluate(() => [...document.querySelectorAll('.rail [data-nav]')].map((b) => b.getAttribute('data-nav')));
  check(!s.broken && nav.includes('main') && !!(await page.$('.pane[data-pane="main"]')), T + 'the main assistant\'s page starts, with its entry on the rail', JSON.stringify({ nav, view: s.view }));
  await say(page, 'smoke on the main page after the merge');
  await until(page, 'the turn to run', () => !!document.querySelector('.send.stop'));
  await closeQuestion(page, T, log, true).catch((e) => check(false, T + 'the close question while the main assistant writes', String(e.message)));
  await until(page, 'the turn to end', idleFn, null, 60000);
  s = await look(page);
  check(s.users.filter((u) => u.startsWith('smoke on the main page')).length === 1 && s.busy === 0, T + 'the main conversation: a message goes once, is answered, nothing stays busy', JSON.stringify({ users: s.users.slice(-2), busy: s.busy }));
  await page.click('.rail [data-nav="agents"]');
  await page.waitForTimeout(400);
  const there = await page.evaluate(() => document.querySelectorAll('.pane .agent').length);
  await page.click('.rail [data-nav="main"]');
  await page.waitForTimeout(400);
  check(there > 0 && !!(await page.$('.pane[data-pane="main"]')), T + 'the rail goes to Assistants and back to the main assistant', JSON.stringify({ assistants: there }));
};

cases.P3 = async (page, T, log) => {
  await until(page, 'the assistant connected', readyFn);
  const nav = await page.evaluate(() => [...document.querySelectorAll('.rail [data-nav]')].map((b) => b.getAttribute('data-nav')));
  const views = [];
  for (const name of nav.filter((n) => !['pane', 'settings', 'update', 'main'].includes(n))) {
    await page.click(`.rail [data-nav="${name}"]`);
    await page.waitForTimeout(700);
    const v = await page.evaluate(async () => { const g = (await import('/src/store/index.ts')).getState(); return { view: g.view, words: document.querySelector('.app').textContent.trim().length, cards: document.querySelectorAll('.card').length, broken: /something went wrong/i.test(document.body.textContent) }; });
    views.push([name, v.view, v.words, v.cards, v.broken]);
  }
  check(nav.includes('apps') && views.every(([name, view, words, , broken]) => view === name && words > 50 && !broken), T + 'signed in to the portal: the rail has Apps, and each view opens and shows its page', JSON.stringify(views));
  await page.click('.rail [data-nav="apps"]');
  await page.waitForTimeout(500);
  if (await page.$('[data-action="app-new-pane"]')) {
    await page.click('[data-action="app-new-pane"]');
    await page.waitForTimeout(400);
    const form = await page.evaluate(() => ({ name: !!document.querySelector('[data-field="app-name"]'), what: !!document.querySelector('[data-field="app-what"]'), create: !!document.querySelector('[data-action="app-new-create"]') }));
    check(form.name && form.what && form.create, T + 'Apps: the form for a new app opens', JSON.stringify(form));
    await page.keyboard.press('Escape');
    await page.evaluate(async () => (await import('/src/store/index.ts')).openDialog(null));
  }
  await closeQuestion(page, T, log);
};

const inLanguage = async (page, T, log) => {
  await until(page, 'the assistant connected', readyFn);
  const s = await closeQuestion(page, T, log);
  console.log('   ' + T + 'the close question reads: ' + JSON.stringify(s.ask));
  await page.click('.rail [data-nav="settings"]');
  await page.waitForSelector('.modal .setting[data-setting="on-close"]');
  const row = await page.evaluate(() => { const r = document.querySelector('.modal .setting[data-setting="on-close"]'); return { name: r.querySelector('.setting-name').textContent, hint: r.querySelector('.setting-hint').textContent, options: [...r.querySelectorAll('.segmented button')].map((b) => b.textContent.trim()) }; });
  check(rawKeys([row.name, row.hint, ...row.options]).length === 0 && row.options.length === 3 && /[一-鿿]/.test(row.name + s.ask.title), T + 'the close question and its row in Settings are in the page\'s language', JSON.stringify(row));
  await page.click('.modal [data-action="settings-done"]');
};
cases.P4a = inLanguage;
cases.P4b = inLanguage;

(async () => {
  const browser = await chromium.launch();
  const only = process.argv.slice(2);
  const urls = { P2: '?main=1', P3: '?portal=in', P4a: '?lang=zh-Hans', P4b: '?lang=zh-Hant-HK' };
  const tally = {};
  let before = 0;
  for (const name of Object.keys(cases)) {
    if (only.length && !only.includes(name)) continue;
    const { context, page, log } = await open(browser, urls[name] || '');
    const T = name + ': ';
    try {
      await cases[name](page, T, log);
    } catch (e) {
      check(false, T + 'ran to its end', String(e.stack || e.message).slice(0, 600));
      await page.screenshot({ path: `${__dirname}/fail-smoke5-${name}.png` }).catch(() => null);
      console.log('   state: ' + JSON.stringify(await look(page).catch((x) => String(x))).slice(0, 1500));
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
