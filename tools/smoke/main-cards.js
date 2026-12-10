// The main assistant's conversation in the page's own stand-in (`npm run dev`
// with ?main=1&lang=en): what is offered under a message Spark sent, and the
// cards that wait for the member there. Never uses a live agent; it reads the
// page's own modules, so it runs nowhere else. In the console of a page loaded
// anew: await import('/@fs/<the repository>/tools/smoke/main-cards.js').
// window.mainChecks = ['regenerate', ...] set before it runs only those, each
// best on a page of its own. Every check prints PASS or FAIL lines; the last
// line, also the page's title, is DONE or FAILED with the number that failed.
(async () => {
  const store = await import('/src/store/index.ts');
  const { getState, chatKey } = store;
  let failed = 0;
  const report = (line) => {
    console.info(line);
    if (window.mainChecksTell) window.mainChecksTell(line);
  };
  const expect = (ok, label, seen = '') => {
    if (ok) report('PASS ' + label);
    else {
      failed++;
      report('FAIL ' + label + (seen ? ' | seen: ' + seen : ''));
    }
    return ok;
  };
  const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
  const until = async (label, test, timeout = 60000) => {
    const start = Date.now();
    for (;;) {
      const value = await test();
      if (value) return value;
      if (Date.now() - start > timeout) throw new Error('timed out waiting for ' + label);
      await sleep(100);
    }
  };
  const one = (sel) => document.querySelector(sel);
  const all = (sel) => [...document.querySelectorAll(sel)];
  const chat = () => getState().chats[chatKey(getState().agent, getState().session)];
  const idle = () => { const c = chat(); return !c || (!c.busy && c.pending.length === 0 && c.queue.length === 0); };
  const ready = () => { const s = getState(); return s.agents.find((a) => a.name === s.agent)?.state === 'ready'; };
  /** Sends a message as the member, in the conversation shown, and waits for the turn it begins to end. */
  const say = async (text) => {
    await until('the conversation to be idle', idle);
    const before = chat()?.messages.length ?? 0;
    void store.send(text);
    await until('the turn of "' + text.slice(0, 30) + '" to begin', () => (chat()?.messages.length ?? 0) > before);
    await until('the turn of "' + text.slice(0, 30) + '" to end', idle);
  };
  const lastReply = () => all('.thread .msg.assistant').pop();
  /** Counts the calls the page makes of a method of the Go side (here the stand-in's); the calls' arguments, as they were. */
  const tap = (method) => {
    const app = window.go.desktop.App;
    const real = app[method].bind(app);
    const calls = [];
    app[method] = (...args) => {
      calls.push(args);
      return real(...args);
    };
    return calls;
  };
  /** Types into a field as the member does: React hears it. */
  const fill = (el, text) => {
    const proto = el instanceof HTMLTextAreaElement ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype;
    Object.getOwnPropertyDescriptor(proto, 'value').set.call(el, text);
    el.dispatchEvent(new Event('input', { bubbles: true }));
  };
  const { translate } = await import('/src/i18n/index.ts');
  const words = (key) => translate(getState().lang, key);

  const checks = {
    // A message Spark sent (an errand's outcome, with the other assistant's
    // reply folded under it) is not sent again as the member's: no Regenerate
    // under the reply to it. A message of the member's still has it.
    async regenerate() {
      await until('the main assistant to connect', ready);
      await say('Hello');
      expect(!!lastReply()?.querySelector('[data-action="regenerate"]'), 'regenerate: the reply to the member\'s own message can be written again');
      await say('Please hand this over: check the invoice numbers');
      await until('Spark\'s message with the errand\'s outcome, and the reply to it', () => {
        const c = chat();
        const spark = c?.messages.findIndex((m) => m.role === 'user' && m.parts.some((p) => p.type === 'note')) ?? -1;
        return spark >= 0 && c.messages.slice(spark + 1).some((m) => m.role === 'assistant' && m.completed) && idle() && one('.thread .msg.user [data-note]');
      }, 90000);
      const turnOf = one('.thread .msg.user:has([data-note])');
      const reply = turnOf?.nextElementSibling;
      expect(reply?.classList.contains('msg') && reply.classList.contains('assistant') && reply === lastReply(), 'regenerate: the reply to Spark\'s message is the last one');
      expect(!reply?.querySelector('[data-action="regenerate"]'), 'regenerate: not offered under the reply to a message Spark sent',
        [...(reply?.querySelectorAll('.msg-foot [data-action]') ?? [])].map((b) => b.getAttribute('data-action')).join(','));
      expect(!turnOf?.querySelector('[data-action="message-edit"]'), 'regenerate: Spark\'s message cannot be edited either');
    },

    // The member's own note under "Kept for you": on a Mac, WebKit sends the
    // Enter that takes an input method's candidate after the composition has
    // ended, with isComposing false and keyCode 229. That Enter keeps nothing
    // and leaves the field open, as does the Escape that closes a candidate list.
    async notekeys() {
      await until('the list column of the main assistant', () => all('.pane .side-label button').find((b) => b.getAttribute('aria-label') === words('notesAdd')));
      const adds = tap('AddNote');
      all('.pane .side-label button').find((b) => b.getAttribute('aria-label') === words('notesAdd')).click();
      const field = await until('the note field', () => one('.note-write textarea'));
      fill(field, '以后发票都寄到');
      await sleep(100);
      const key = (k, code) => one('.note-write textarea')?.dispatchEvent(new KeyboardEvent('keydown', { key: k, keyCode: code, bubbles: true, cancelable: true }));
      key('Enter', 229);
      await sleep(400);
      expect(adds.length === 0 && one('.note-write textarea')?.value === '以后发票都寄到', 'notekeys: the Enter that takes a candidate keeps no note and leaves the field as it was',
        JSON.stringify({ calls: adds.map((a) => a[0]), field: one('.note-write textarea')?.value ?? 'closed' }));
      key('Escape', 229);
      await sleep(200);
      expect(!!one('.note-write textarea'), 'notekeys: the Escape that closes a candidate list leaves the field open');
      fill(one('.note-write textarea'), '以后发票都寄到财务部');
      await sleep(100);
      key('Enter', 13);
      await until('the note to be kept', () => adds.length === 1 && !one('.note-write textarea'), 10000).catch(() => false);
      expect(adds.length === 1 && adds[0][0] === '以后发票都寄到财务部' && !one('.note-write textarea'), 'notekeys: an Enter of its own keeps the note and closes the field',
        JSON.stringify({ calls: adds.map((a) => a[0]) }));
    },

    // An errand that waits for a permission is answered from the main
    // conversation: its card there shows what kind of request it is and the
    // change itself, as the errand's own conversation does, before Allow once.
    async errandask() {
      await until('the main assistant to connect', ready);
      const answers = tap('ReplyPermission');
      await say('Hand this over: change the port');
      const ask = await until('the errand to ask before it changes a file', () => one('.thread .errand-waits .errand-ask'), 60000);
      await until('its change to be read', () => ask.querySelector('.permission-diff, .permission-detail'));
      const diff = ask.querySelector('.permission-diff');
      const seen = JSON.stringify({ tool: ask.querySelector('.permission-tool')?.textContent ?? '', diff: !!diff, text: ask.textContent.slice(0, 160) });
      expect(ask.querySelector('.permission-tool')?.textContent === 'edit', 'errandask: the card says it is an edit', seen);
      expect(!!diff && /9090/.test(diff.textContent) && /8080/.test(diff.textContent) && /config\.go/.test(diff.textContent), 'errandask: the card shows the change, from 8080 to 9090, and its file', seen);
      const buttons = [...ask.querySelectorAll('.permission-actions button')].map((b) => b.textContent.trim());
      expect(JSON.stringify(buttons) === JSON.stringify([words('permOnce'), words('permReject')]), 'errandask: Allow once and Reject, as before', JSON.stringify(buttons));
      ask.querySelector('.permission-actions .btn.primary').click();
      await until('the card to go', () => !one('.thread .errand-waits'), 20000);
      expect(answers.length === 1 && answers[0][2] === 'once', 'errandask: Allow once answers the errand\'s request once', JSON.stringify(answers));
    },
  };

  const picked = window.mainChecks ?? Object.keys(checks);
  for (const name of picked) {
    try {
      if (!checks[name]) throw new Error('there is no such check');
      await checks[name]();
    } catch (e) {
      failed++;
      report(`FAIL ${name}: ${e.message}`);
    }
  }
  const end = failed ? `FAILED ${failed}` : 'DONE';
  report(end);
  document.title = end;
})();
