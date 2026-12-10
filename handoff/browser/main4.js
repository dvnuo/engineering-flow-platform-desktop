// Check 3, fourth part: where the two sides of the merge meet in the main assistant's conversation:
// Spark's own message (an errand's outcome) and the messages that wait for a turn's end.
const { chromium, open, printLog, problems, check, summary, until, threadFn } = require('./lib');

const MAIN = 'opencode-lor-work';
const box = '.composer textarea';
const say = async (page, text, keys = 'Enter') => { await page.click(box); await page.keyboard.type(text); await page.keyboard.press(keys); };
const idleFn = () => !document.querySelector('.send.stop') && !document.querySelector('.working') && !document.querySelector('.msg.pending') && document.querySelectorAll('.queue-row').length === 0;
const order = (thread) => thread.map((m) => (m.role === 'user' ? (m.note ? 'SPARK: ' : 'me: ') + m.text.slice(0, 50).replace(/\n/g, ' ') + (m.quotes.length ? ` [quotes ${m.quotes.length}]` : '') : 'reply')).join(' / ');
const rowsOf = (page) => page.evaluate(() => [...document.querySelectorAll('.queue-row .queue-text')].map((r) => r.textContent));
const serverSaid = (page) => page.evaluate(async () => {
  const s = (await import('/src/store/index.ts')).getState();
  const tr = await window.go.desktop.App.GetTranscript(s.agent, s.session);
  return tr.messages.filter((m) => m.role === 'user').map((m) => ({ text: m.parts.filter((p) => p.type === 'text').map((p) => p.text).join(''), note: !!m.parts.find((p) => p.type === 'note') }));
});
const handOver = async (page, words, n) => {
  await say(page, 'hand this over: ' + words);
  await until(page, 'the errand to wait for the member', (n) => document.querySelectorAll('.thread .errand-waits .errand-ask').length === 1 && document.querySelectorAll('.thread .msg.user [data-note]').length === n, n, 40000);
  await until(page, 'the hand-over turn to end', idleFn, null, 30000);
};

(async () => {
  const browser = await chromium.launch();
  const { context, page, log } = await open(browser, '?main=1');
  try {
    await until(page, 'the main assistant connected', () => /Connected/.test(document.body.innerText));

    // --- X1: Spark's message arrives during a turn of the member's, behind which a message waits ---
    await handOver(page, 'push the release branch', 0);
    await say(page, 'tell me more about the project');
    await until(page, 'the turn to run', () => !!document.querySelector('.send.stop'));
    await say(page, 'queued while the errand ends');
    const rows1 = await rowsOf(page);
    await page.click('.thread .errand-waits .errand-ask .btn.primary');
    await until(page, 'Spark\'s message', () => !!document.querySelector('.thread .msg.user [data-note]'), null, 30000);
    const atArrival = await page.evaluate(() => ({ running: !!document.querySelector('.send.stop'), rows: [...document.querySelectorAll('.queue-row .queue-text')].map((r) => r.textContent), queuedInThread: [...document.querySelectorAll('.thread .msg.user .bubble')].some((b) => b.textContent.includes('queued while the errand ends')) }));
    console.log('   X1, when Spark\'s message arrived: ' + JSON.stringify(atArrival));
    check(rows1.join('|') === 'queued while the errand ends' && atArrival.running && atArrival.rows.join('|') === 'queued while the errand ends' && !atArrival.queuedInThread,
      'X1: Spark\'s message arrived while the member\'s turn ran; the message that waited still waits and was not sent by it', JSON.stringify({ rows1, atArrival }));
    await until(page, 'the queued message to go', () => [...document.querySelectorAll('.thread .msg.user:not(.pending) .bubble')].some((b) => b.textContent.includes('queued while the errand ends')), null, 60000);
    await until(page, 'all turns to end', idleFn, null, 60000);
    await page.waitForTimeout(1200);
    let thread = await page.evaluate(threadFn);
    let tail = thread.slice(thread.findIndex((m) => m.text === 'tell me more about the project'));
    const o1 = order(tail);
    check(/^me: tell me more about the project \/ reply( \/ reply)* \/ SPARK: Errand .* \/ reply( \/ reply)* \/ me: queued while the errand ends \/ reply( \/ reply)*$/.test(o1), 'X1: the turn took Spark\'s message in, and the message that waited went after the turn, once', o1);
    let said = await serverSaid(page);
    check(said.filter((m) => !m.note && m.text === 'queued while the errand ends').length === 1 && said.filter((m) => m.note).length === 1 && said.filter((m) => !m.note && m.text === 'tell me more about the project').length === 1,
      'X1: the stand-in server has each once', JSON.stringify(said.map((m) => (m.note ? 'SPARK: ' : '') + m.text.slice(0, 40))));

    // --- X4/X5: after an outcome with nothing said since: the up arrow, and selecting words of the folded reply ---
    await handOver(page, 'push the hotfix branch', 1);
    await page.click('.thread .errand-waits .errand-ask .btn.primary');
    await until(page, 'the second outcome', () => document.querySelectorAll('.thread .msg.user [data-note]').length === 2, null, 30000);
    await until(page, 'the turn to end', idleFn, null, 60000);
    await page.waitForTimeout(600);
    await page.click(box);
    await page.keyboard.press('ArrowUp');
    await page.waitForTimeout(200);
    const recalled = await page.evaluate(() => ({ box: document.querySelector('.composer textarea').value, cards: [...document.querySelectorAll('.composer .quoted-text')].map((e) => e.textContent) }));
    console.log('   X4, the up arrow on the empty box after Spark\'s message: ' + JSON.stringify(recalled));
    check(!/Sent by Spark for the assistant/.test(recalled.box), 'X4: the up arrow on an empty box does not give Spark\'s own message back as the member\'s last words', JSON.stringify(recalled));
    await page.evaluate(async () => { const store = await import('/src/store/index.ts'); const s = store.getState(); store.clearDraft(store.chatKey(s.agent, s.session)); });
    // Words of the reply folded under Spark's message.
    const notes = await page.$$('.thread .msg.user [data-note] [data-action="message-note"]');
    await notes[notes.length - 1].click();
    const r = await page.evaluate(() => {
      const all = [...document.querySelectorAll('.thread .msg.user [data-note] .msg-skill-text')];
      const p = all[all.length - 1].querySelector('p, li') || all[all.length - 1];
      p.scrollIntoView({ block: 'center' });
      const node = document.createTreeWalker(p, NodeFilter.SHOW_TEXT).nextNode();
      const range = document.createRange();
      range.selectNodeContents(node);
      const line = range.getClientRects()[0];
      return { left: line.left, right: line.right, y: line.top + line.height / 2 };
    });
    await page.mouse.move(r.left + 1, r.y);
    await page.mouse.down();
    await page.mouse.move(Math.min(r.right - 1, r.left + 200), r.y, { steps: 6 });
    await page.mouse.up();
    await page.waitForTimeout(300);
    const inNote = await page.evaluate(() => ({ selected: window.getSelection().toString(), quoteButton: !!document.querySelector('[data-action="quote-selection"]') }));
    console.log('   X5, words selected in the reply folded under Spark\'s message: ' + JSON.stringify(inNote) + ' (no Quote button is offered there: it is offered in the assistant\'s replies only)');
    await page.evaluate(() => window.getSelection().removeAllRanges());
    await notes[notes.length - 1].click();

    // --- X2: a message sent while the turn Spark's message started runs ---
    await handOver(page, 'push the docs branch', 2);
    await page.click('.thread .errand-waits .errand-ask .btn.primary');
    await until(page, 'the third outcome to start a turn', () => document.querySelectorAll('.thread .msg.user [data-note]').length === 3 && !!document.querySelector('.send.stop'), null, 30000);
    await say(page, 'sent while the turn of Spark runs');
    const during = await page.evaluate(() => ({ running: !!document.querySelector('.send.stop'), rows: [...document.querySelectorAll('.queue-row .queue-text')].map((r) => r.textContent) }));
    console.log('   X2, right after it was sent: ' + JSON.stringify(during));
    await until(page, 'it to go', () => [...document.querySelectorAll('.thread .msg.user:not(.pending) .bubble')].some((b) => b.textContent.includes('sent while the turn of Spark runs')), null, 60000);
    await until(page, 'all turns to end', idleFn, null, 60000);
    await page.waitForTimeout(1200);
    thread = await page.evaluate(threadFn);
    tail = thread.slice(thread.findIndex((m) => /push the docs branch/.test(m.text) && !m.note));
    const o2 = order(tail);
    if (during.rows.length) {
      check(/^me: hand this over: push the docs branch \/ reply( \/ reply)* \/ SPARK: Errand .* \/ reply( \/ reply)* \/ me: sent while the turn of Spark runs \/ reply( \/ reply)*$/.test(o2), 'X2: sent while the turn Spark\'s message started ran, the member\'s message waited and went after it, once', JSON.stringify(during) + ' | ' + o2);
    } else {
      check(tail.filter((m) => m.text === 'sent while the turn of Spark runs').length === 1, 'X2: (the turn had ended before the message was sent: it went at once) it is in the thread once', o2);
    }

    // --- X3: a stop gives what waited back to the box ---
    await say(page, 'write a long answer');
    await until(page, 'the turn to run', () => !!document.querySelector('.send.stop'));
    await say(page, 'waits for the stop');
    await page.keyboard.type('a draft');
    const before = await rowsOf(page);
    await page.keyboard.press('Escape');
    await until(page, 'the stopped turn to end', () => !document.querySelector('.send.stop') && !document.querySelector('.working'), null, 20000);
    await page.waitForTimeout(1500);
    const stopped = await page.evaluate(() => ({ box: document.querySelector('.composer textarea').value, rows: document.querySelectorAll('.queue-row').length, inThread: [...document.querySelectorAll('.thread .msg.user .bubble')].some((b) => b.textContent.includes('waits for the stop')) }));
    check(before.join('|') === 'waits for the stop' && stopped.box === 'waits for the stop\n\na draft' && stopped.rows === 0 && !stopped.inThread, 'X3: stopping the main assistant\'s turn sends nothing of what waited: it is back in the box before what was being written', JSON.stringify({ before, stopped }));
    said = await serverSaid(page);
    const mineSaid = said.filter((m) => !m.note).map((m) => m.text);
    const expected = ['hand this over: push the release branch', 'tell me more about the project', 'queued while the errand ends', 'hand this over: push the hotfix branch', 'hand this over: push the docs branch', 'sent while the turn of Spark runs', 'write a long answer'];
    check(mineSaid.join('|') === expected.join('|') && said.filter((m) => m.note).length === 3, 'at the end the stand-in server has the member\'s seven messages once each, in order, and Spark\'s three', JSON.stringify({ mine: mineSaid, sparks: said.filter((m) => m.note).length }));
  } catch (e) {
    check(false, 'ran to its end', String(e.stack || e.message).slice(0, 600));
    await page.screenshot({ path: __dirname + '/fail-main4.png' });
    console.log('   thread: ' + order(await page.evaluate(threadFn)));
  }
  check(problems(log).length === 0, 'no console error or warning', problems(log).map((l) => l.text.slice(0, 300)).join(' || '));
  printLog(log, 'main assistant, part 4');
  await context.close();
  await browser.close();
  summary();
})();
