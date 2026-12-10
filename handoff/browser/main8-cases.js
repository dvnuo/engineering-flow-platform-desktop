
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

