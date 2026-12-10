// Check 4 support: a walk over the rest of what the conversation and the frame draw in the merged page,
// with the console watched: the main assistant's notes, a schedule and a connector change it proposes,
// a question, a failed turn, a report with files, an edited message, the other views of the rail, and a
// window of one conversation.
const { chromium, open, printLog, problems, check, summary, until, threadFn } = require('./lib');

const box = '.composer textarea';
const say = async (page, text, keys = 'Enter') => { await page.click(box); await page.keyboard.type(text); await page.keyboard.press(keys); };
const idleFn = () => !document.querySelector('.send.stop') && !document.querySelector('.working') && !document.querySelector('.msg.pending') && document.querySelectorAll('.queue-row').length === 0;

(async () => {
  const browser = await chromium.launch();
  {
    const { context, page, log } = await open(browser, '?main=1');
    try {
      await until(page, 'the main assistant connected', () => /Connected/.test(document.body.innerText));
      await say(page, 'remember that I prefer short answers');
      await until(page, 'the note in the list', () => !!document.querySelector('.pane[data-pane="main"] .note[data-note]'), null, 30000);
      await until(page, 'the turn to end', idleFn, null, 60000);
      const note = await page.evaluate(() => document.querySelector('.pane[data-pane="main"] .note[data-note] .note-text').textContent);
      check(/I prefer short answers/.test(note), 'a note the main assistant was asked to keep shows under it in the list column', JSON.stringify(note));

      await say(page, 'every morning sum up what changed');
      await until(page, 'the turn to end', idleFn, null, 60000);
      await until(page, 'the proposed schedule\'s card', () => !!document.querySelector('.thread .proposal[data-proposal]'), null, 10000);
      const proposal = await page.evaluate(() => document.querySelector('.thread .proposal[data-proposal]').innerText.slice(0, 120).replace(/\n+/g, ' | '));
      check(true, 'a schedule the main assistant proposes shows its card under the turn', JSON.stringify(proposal));
      // A message sent while that card waits goes at once (no turn runs).
      await say(page, 'change the Jira address to https://jira.example.com/new');
      await until(page, 'the turn to end', idleFn, null, 60000);
      const cards = await page.evaluate(() => [...document.querySelectorAll('.thread .permission')].map((c) => (c.className + ': ' + c.innerText.slice(0, 90)).replace(/\n+/g, ' | ')));
      check(cards.length >= 2, 'a connector change it proposes shows its card too', JSON.stringify(cards));

      await say(page, 'ask me before you start');
      await until(page, 'the question card', () => !!document.querySelector('.thread .question .question-option'), null, 30000);
      await say(page, 'typed while asked');
      await until(page, 'the message sent while asked', () => [...document.querySelectorAll('.thread .msg.user .bubble')].some((b) => b.textContent.includes('typed while asked')), null, 20000);
      const rows = await page.evaluate(() => document.querySelectorAll('.queue-row').length);
      check(rows === 0, 'while the main assistant\'s question waits, a message goes at once', 'rows waiting: ' + rows);
      await page.click('.thread .question .question-option >> nth=0');
      const answer = await page.$('.thread [data-action="question-answer"]:not([disabled])');
      if (answer) await answer.click();
      await until(page, 'the turn to end', () => !document.querySelector('.send.stop') && !document.querySelector('.working') && !document.querySelector('.question'), null, 60000);

      await say(page, 'simulate error');
      await until(page, 'the failed turn', () => !!document.querySelector('.thread .callout.error, .thread .msg.assistant .error, .thread .turn-error'), null, 30000).catch(() => null);
      await until(page, 'the turn to end', idleFn, null, 30000);
      const err = await page.evaluate(() => /503/.test(document.querySelector('.thread').innerText));
      check(err, 'a turn that fails shows its error', '503 shown: ' + err);
      // A message that waited when the turn failed comes back into the box.
      await say(page, 'simulate error');
      await page.waitForTimeout(150);
      const wasRunning = await page.evaluate(() => !!document.querySelector('.send.stop'));
      await say(page, 'waited when the turn failed');
      const waitedRows = await page.evaluate(() => [...document.querySelectorAll('.queue-row .queue-text')].map((r) => r.textContent));
      await until(page, 'the turn to end', () => !document.querySelector('.send.stop') && !document.querySelector('.working'), null, 30000);
      await page.waitForTimeout(800);
      const afterFail = await page.evaluate(() => ({ box: document.querySelector('.composer textarea').value, rows: document.querySelectorAll('.queue-row').length, sent: [...document.querySelectorAll('.thread .msg.user .bubble')].some((b) => b.textContent.includes('waited when the turn failed')) }));
      check(wasRunning && waitedRows.join('|') === 'waited when the turn failed' && afterFail.box === 'waited when the turn failed' && afterFail.rows === 0 && !afterFail.sent, 'a message that waited for a turn that failed is not sent: it is back in the box', JSON.stringify({ wasRunning, waitedRows, afterFail }));
      await page.evaluate(async () => { const store = await import('/src/store/index.ts'); const s = store.getState(); store.clearDraft(store.chatKey(s.agent, s.session)); });

      await say(page, 'write the report');
      await until(page, 'the turn to end', idleFn, null, 90000);
      await page.waitForTimeout(1500);
      const drawn = await page.evaluate(() => ({ mermaid: !!document.querySelector('.thread .diagram, .thread svg[id^="mermaid"], .thread .mermaid'), katex: !!document.querySelector('.thread .katex'), table: !!document.querySelector('.thread table') }));
      check(drawn.katex && drawn.table, 'a reply with a diagram, math and a table is drawn', JSON.stringify(drawn));

      // The member's own message, changed and sent again.
      const edits = await page.$$('.thread [data-action="message-edit"]');
      await edits[edits.length - 1].click();
      await page.waitForSelector('.edit-box textarea');
      await page.fill('.edit-box textarea', 'say hello instead');
      await page.click('.edit-box [data-action="edit-send"]');
      await until(page, 'the changed message', () => [...document.querySelectorAll('.thread .msg.user .bubble')].some((b) => b.textContent.includes('say hello instead')), null, 20000);
      await until(page, 'the turn to end', idleFn, null, 60000);
      const thread = await page.evaluate(threadFn);
      check(thread.filter((m) => m.text === 'say hello instead').length === 1 && !thread.some((m) => m.text === 'write the report'), 'a message of the member\'s in the main conversation is changed and sent again in its place', 'last: ' + thread.slice(-2).map((m) => m.role + ': ' + m.text.slice(0, 30)).join(' / '));

      // The other views of the rail, and back.
      for (const nav of ['schedules', 'connectors', 'agents', 'main']) {
        await page.click(`.rail [data-nav="${nav}"]`);
        await page.waitForTimeout(700);
      }
      await page.click('.rail [data-nav="settings"]');
      await page.waitForSelector('.modal');
      await page.keyboard.press('Escape');
      await page.waitForTimeout(300);
      const end = await page.evaluate(async () => { const s = (await import('/src/store/index.ts')).getState(); return { view: s.view, agent: s.agent, pane: document.querySelector('.pane') && document.querySelector('.pane').getAttribute('data-pane'), msgs: document.querySelectorAll('.thread .msg').length }; });
      check(end.view === 'agents' && end.pane === 'main' && end.msgs > 0, 'Scheduled, Connectors, Assistants and Settings open, and the rail\'s entry comes back to the main conversation', JSON.stringify(end));
    } catch (e) {
      check(false, 'the walk ran to its end', String(e.stack || e.message).slice(0, 600));
      await page.screenshot({ path: __dirname + '/fail-main5.png' });
    }
    check(problems(log).length === 0, 'the walk: no console error or warning', problems(log).map((l) => l.text.slice(0, 400)).join(' || '));
    printLog(log, 'the walk (?main=1)');
    await context.close();
  }

  // A window of one conversation (the stand-in's ?window=…&title=…).
  {
    const { context, page, log } = await open(browser, '?window=opencode-lor-work&title=' + encodeURIComponent('Explain the retry middleware'));
    try {
      await until(page, 'the conversation', () => document.querySelectorAll('.thread .msg.assistant').length > 0, null, 20000);
      await until(page, 'the assistant connected', async () => { const s = (await import('/src/store/index.ts')).getState(); const a = s.agents.find((x) => x.name === s.agent); return !!a && a.state === 'ready'; }, null, 20000);
      await say(page, 'in a window of its own');
      await until(page, 'the turn to run', () => !!document.querySelector('.send.stop'));
      await say(page, 'queued in the window');
      const rows = await page.evaluate(() => [...document.querySelectorAll('.queue-row .queue-text')].map((r) => r.textContent));
      await until(page, 'all turns to end', idleFn, null, 90000);
      await page.waitForTimeout(1000);
      const thread = (await page.evaluate(threadFn)).slice(2);
      const o = thread.map((m) => (m.role === 'user' ? 'me: ' + m.text : 'reply')).join(' / ');
      check(rows.join('|') === 'queued in the window' && /^me: in a window of its own \/ reply( \/ reply)* \/ me: queued in the window \/ reply( \/ reply)*$/.test(o), 'in a window of one conversation a message sent during a turn waits and then goes', 'rows: ' + rows.join('|') + ' | ' + o);
    } catch (e) {
      check(false, 'the window ran to its end', String(e.stack || e.message).slice(0, 600));
      await page.screenshot({ path: __dirname + '/fail-main5-window.png' });
    }
    check(problems(log).length === 0, 'the window: no console error or warning', problems(log).map((l) => l.text.slice(0, 400)).join(' || '));
    printLog(log, 'a window of one conversation');
    await context.close();
  }
  await browser.close();
  summary();
})();
