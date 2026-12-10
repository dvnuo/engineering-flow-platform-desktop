// Messages written while a turn runs, in the real window: -Script tools\smoke\queue.js.
// Three messages are sent while the assistant answers: none goes, each waits
// above the message box. One is changed (back into the box, then in line
// again), one is taken off, the up arrow takes the last one back. When the
// turn ends the first goes by itself, and the next only when that turn has
// ended: the thread must have them in that order, each after a reply. Then,
// during another turn: Send now and Ctrl+Enter put a message into the turn
// at once, and stopping the turn sends nothing of what waited, which comes
// back into the box before what was being written. Last, a turn that waits
// for the member's answer takes a message at once.
(async () => {
  const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
  while (!(window.go && window.go.desktop && window.go.desktop.Smoke)) await sleep(100);
  const smoke = window.go.desktop.Smoke;
  const report = (line) => smoke.Report(String(line));
  const until = async (what, test, timeout = 90000) => {
    const start = Date.now();
    while (Date.now() - start < timeout) {
      try { const v = await test(); if (v) return v; } catch (e) {}
      await sleep(150);
    }
    throw new Error('timed out waiting for ' + what + ' | page: ' + document.body.innerText.slice(0, 500).replace(/\n/g, ' / '));
  };
  const shot = async (name) => { await smoke.Report('SHOT ' + name); await sleep(4500); };
  const one = (sel) => document.querySelector(sel);
  const all = (sel) => [...document.querySelectorAll(sel)];
  const click = (pattern) => { const b = all('button').find((b) => pattern.test(b.textContent) && !b.disabled); if (!b) throw new Error('no button ' + pattern); b.click(); };
  const box = () => one('.composer textarea');
  const type = (text) => {
    Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value').set.call(box(), text);
    box().dispatchEvent(new Event('input', { bubbles: true }));
  };
  const key = (name, more = {}) => box().dispatchEvent(new KeyboardEvent('keydown', { key: name, bubbles: true, cancelable: true, ...more }));
  const say = async (text, more) => { type(text); await sleep(80); key('Enter', more); await sleep(120); };
  const running = () => !!one('.send.stop');
  const idle = () => !one('.send.stop') && !one('.working');
  const expect = (ok, what) => { if (!ok) throw new Error('not as expected: ' + what); };
  const rows = () => all('.queue-row').map((r) => r.querySelector('.queue-text').textContent);
  const row = (text) => all('.queue-row').find((r) => r.querySelector('.queue-text').textContent === text);
  // The thread from top to bottom: "me: ..." for a message of the member, "reply" for one of the assistant.
  const thread = () => all('.thread .msg').filter((m) => !m.classList.contains('pending'))
    .map((m) => (m.classList.contains('user') ? 'me: ' + m.querySelector('.bubble').textContent.trim() : 'reply'));
  const said = (text) => thread().includes('me: ' + text);

  try {
    await until('the page', () => one('.app'));
    click(/演示|示範|demo/i);
    await until('the agent to connect', () => one('.pill.ready'));

    // While a turn runs, what is sent waits.
    await say('write a long answer');
    await until('the turn to run', running);
    await say('queued one');
    await say('queued two');
    await say('queued three');
    expect(rows().join('|') === 'queued one|queued two|queued three', 'three messages wait: ' + rows().join('|'));
    expect(box().value === '' && running(), 'the box is empty and the turn still runs');
    expect(!said('queued one') && !one('.msg.user.pending'), 'nothing of them was sent: ' + thread().join(' / '));
    await report('waiting: ' + rows().join(' | ') + ' | ' + one('.queue-head').textContent);
    await report('the box says: ' + box().placeholder);
    // (No picture here: the scripted turn is short, and the steps below must all fit into it.)

    // Changed: back into the box, then in line again, last.
    row('queued two').querySelector('[data-action="queued-edit"]').click();
    await until('the message in the box', () => box().value === 'queued two' && rows().length === 2);
    expect(document.activeElement === box(), 'the box has the keys');
    await say('queued two, changed');
    // Taken off.
    row('queued three').querySelector('[data-action="queued-remove"]').click();
    await until('one less', () => rows().join('|') === 'queued one|queued two, changed');
    // The up arrow on an empty box takes the last one back.
    key('ArrowUp');
    await until('the last one back in the box', () => box().value === 'queued two, changed' && rows().join('|') === 'queued one');
    key('Enter');
    await until('in line again', () => rows().join('|') === 'queued one|queued two, changed');
    await report('changed, taken off, taken back: ' + rows().join(' | ') + ' | still running: ' + running());

    // The turn ends: the first goes by itself; the next waits for that turn's end.
    await until('the first to go', () => said('queued one'), 120000);
    expect(rows().join('|') === 'queued two, changed', 'the second still waits while the first is answered: ' + rows().join('|'));
    await until('its turn to run', running);
    await until('the second to go', () => said('queued two, changed'), 120000);
    await until('the last turn to end', () => idle() && rows().length === 0, 120000);
    const order = thread();
    const mine = order.filter((m) => m.startsWith('me: '));
    expect(mine.join('|') === 'me: write a long answer|me: queued one|me: queued two, changed', 'sent in the order they waited: ' + mine.join('|'));
    const at = (text) => order.indexOf('me: ' + text);
    expect(order.slice(at('write a long answer') + 1, at('queued one')).includes('reply')
      && order.slice(at('queued one') + 1, at('queued two, changed')).includes('reply')
      && order.slice(at('queued two, changed') + 1).includes('reply'), 'each after a reply: ' + order.join(' / '));
    expect(!said('queued three'), 'what was taken off was not sent');
    await report('sent one by one: ' + order.join(' / '));
    await shot('queue-2');

    // Sent now, a waiting message joins the turn that runs.
    await say('write a long answer');
    await until('the next turn to run', running);
    await say('join it now');
    expect(rows().join('|') === 'join it now', 'it waits first: ' + rows().join('|'));
    row('join it now').querySelector('[data-action="queued-send"]').click();
    await until('the message in the thread', () => said('join it now') && rows().length === 0);
    expect(running(), 'the turn it joined still runs');
    // Ctrl+Enter does not wait at all.
    await say('at once', { ctrlKey: true });
    await until('the message sent with Ctrl+Enter', () => said('at once'));
    expect(rows().length === 0, 'it never waited: ' + rows().join('|'));
    await report('sent now: in the thread, turn still running = ' + running());

    // A stop sends nothing of what waited: it comes back, before what was being written.
    await until('the turn to run on', running);
    await say('waits for the stop');
    await say('and so does this');
    expect(rows().length === 2 && running(), 'two wait while the turn runs: ' + rows().join('|') + ' ' + running());
    type('a draft');
    // This turn has the two messages sent into it still to answer: time for a picture.
    await shot('queue-1');
    expect(rows().length === 2 && running(), 'they still wait, the turn still runs: ' + rows().join('|') + ' ' + running());
    key('Escape');
    await until('the stopped turn to end', idle);
    await until('what waited, back in the box', () => rows().length === 0 && box().value === 'waits for the stop\n\nand so does this\n\na draft');
    await sleep(1500);
    expect(!said('waits for the stop') && !said('and so does this') && idle(), 'nothing was sent after the stop: ' + thread().slice(-4).join(' / '));
    await report('stopped: back in the box = ' + JSON.stringify(box().value));
    await shot('queue-3');
    type('');
    await sleep(100);

    // A turn that waits for the member does not make a message wait for it.
    await say('开始之前先问我');
    await until('the question card', () => one('.question .question-option'));
    await say('typed while asked');
    await until('the message sent while asked', () => said('typed while asked'));
    expect(rows().length === 0, 'it did not wait behind the question: ' + rows().join('|'));
    await report('while a question waits: sent at once');
    one('[data-action="question-dismiss"]').click();
    await until('the turns to end', () => idle() && !one('.question'), 120000);
    await report('PASSED');
  } catch (e) {
    await report('FAILED ' + (e && e.stack ? e.stack : e));
    await shot('failed');
  }
  await smoke.Report('DONE');
})();
