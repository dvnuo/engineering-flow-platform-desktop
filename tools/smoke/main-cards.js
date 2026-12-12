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

  /** Has the main assistant propose a change to Jira, and saves it on its card. */
  const proposeAndSave = async (text) => {
    await say(text);
    const card = await until('the card of the change', () => one('.thread [data-connector-proposal]'));
    card.querySelector('[data-action="conn-proposal-save"]').click();
    await until('the card to be saved', () => !one('.thread [data-connector-proposal]') && one('.thread [data-connector-note]'), 20000);
    await sleep(300);
  };
  const lines = () => all('.thread [data-connector-note]');

  const checks = {
    // The separator has to cover the actual border, even after the list changes width.
    async sidebar() {
      await until('the main assistant to connect', ready);
      const pane = one('.pane[data-pane="main"]');
      const edge = one('.pane-resize');
      const onBorder = () => document.elementFromPoint(pane.getBoundingClientRect().right, 160) === edge;
      const key = (key) => edge.dispatchEvent(new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true }));
      expect(onBorder(), 'sidebar: the separator can be grabbed on the right edge');
      const width = pane.offsetWidth;
      const wider = width < Number(edge.getAttribute('aria-valuemax'));
      key(wider ? 'ArrowRight' : 'ArrowLeft');
      await until('the list to resize', () => pane.offsetWidth !== width, 3000);
      expect(onBorder(), 'sidebar: the separator follows the list');
      key(wider ? 'ArrowLeft' : 'ArrowRight');

      const { putErrands } = await import('/src/store/main.ts');
      const { agent: from, agents, errands } = getState();
      const agent = agents.find((a) => !a.main && a.managed).name;
      const now = new Date();
      const stamp = now.toISOString();
      const row = (id, state, ended) => ({ id, state, ended, agent, from, title: id, started: stamp, sent: stamp, session: '' });
      const today = Array.from({ length: 16 }, (_, i) => row('done-' + i, 'done', stamp));
      now.setDate(now.getDate() - 1);
      const shown = () => all('.errand-group .session.errand').length;
      const heading = () => one('.errand-group > button.flat');
      try {
        putErrands([row('live', 'working'), ...today, row('older', 'failed', now.toISOString())]);
        await until('ended errands', heading, 3000);
        expect(heading().querySelector('.group-count').textContent === '17' && shown() === 5, 'sidebar: five today with yesterday folded');
        one('.errand-group .session-more').click();
        await until('ten more', () => shown() === 15, 3000);
        heading().click();
        await until('the history to fold', () => shown() === 0, 3000);
        expect(!!one('.pane [data-errand="live"]') && !!one('.pane .side-label button'), 'sidebar: live errands and notes stay visible');
        heading().click();
        await until('the short preview again', () => shown() === 5, 3000);
      } finally {
        putErrands(errands);
      }
    },

    // A message Spark sent (an errand's outcome, with the other assistant's
    // reply folded under it, drawn as an event since 0.57.2) is not sent again
    // as the member's: no Regenerate under the reply to it. A message of the
    // member's still has it.
    async regenerate() {
      await until('the main assistant to connect', ready);
      await say('Hello');
      expect(!!lastReply()?.querySelector('[data-action="regenerate"]'), 'regenerate: the reply to the member\'s own message can be written again');
      await say('Please hand this over: check the invoice numbers');
      await until('Spark\'s message with the errand\'s outcome, and the reply to it', () => {
        const c = chat();
        const spark = c?.messages.findIndex((m) => m.role === 'user' && m.parts.some((p) => p.type === 'note' || p.errand)) ?? -1;
        return spark >= 0 && c.messages.slice(spark + 1).some((m) => m.role === 'assistant' && m.completed) && idle() && one('.thread .msg.event');
      }, 90000);
      const turnOf = one('.thread .msg.event');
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

    // A request that names no kind (each of OpenCode's shapes names one, so
    // this is one Spark cannot tell the kind of) shows what it asks for and no
    // empty mark for its kind. The stand-in's own event brings it into the
    // errand's conversation, beside the errand's edit.
    async errandbare() {
      await until('the main assistant to connect', ready);
      await say('Hand this over: change the port');
      await until('the errand to ask before it changes a file', () => one('.thread .errand-waits .errand-ask'), 60000);
      const errand = (await window.go.desktop.App.ListErrands()).find((e) => e.state === 'waiting');
      const { emit } = await import('/src/mock/core.ts');
      const permission = { id: 'per_bare', sessionId: errand.session, tool: '', title: '', patterns: ['/outside/the/project'], detail: '' };
      emit('chat:permission', { agent: errand.agent, sessionId: errand.session, permission });
      const ask = await until('the request with no kind', () => one('.thread .errand-waits .errand-ask[data-permission="per_bare"]'), 5000);
      expect(!ask.querySelector('.errand-ask-tool') && !ask.querySelector('.permission-tool'), 'errandbare: a request of no kind has no mark for its kind', ask.innerHTML.slice(0, 160));
      expect(ask.querySelector('.permission-detail')?.textContent === '/outside/the/project', 'errandbare: it shows what it asks for', ask.textContent.slice(0, 120));
    },

    // A question an errand asks is answered in the main conversation with the
    // card its own conversation has, and the answer goes to the errand's
    // assistant, not to the main one. Its permission waits beside it.
    async errandquestion() {
      await until('the main assistant to connect', ready);
      const answers = tap('ReplyQuestion');
      const main = getState().agent;
      await say('Hand this over: clear out the old builds');
      const card = await until('the errand to ask its question here', () => one('.thread .errand-waits .question'), 60000);
      expect(!!one('.thread .errand-waits .errand-ask'), 'errandquestion: its permission is asked beside the question');
      const errand = (await window.go.desktop.App.ListErrands()).find((e) => e.state === 'waiting');
      const option = [...card.querySelectorAll('.question-option')].find((b) => b.textContent.includes('Archive them'));
      option.click();
      await until('the question to go', () => !one('.thread .errand-waits .question'), 20000).catch(() => false);
      expect(answers.length === 1 && answers[0][0] === errand.agent && answers[0][0] !== main && JSON.stringify(answers[0][2]) === '[["Archive them"]]',
        'errandquestion: the answer goes to the errand\'s assistant', JSON.stringify({ answers, errand: errand.agent, main }));
      expect(!one('.thread .errand-waits .question') && !getState().chats[chatKey(errand.agent, errand.session)].questions.length,
        'errandquestion: answered here, the question is gone here and from its own conversation');
      one('.thread .errand-waits .errand-ask .btn.primary').click();
      await until('the card to go', () => !one('.thread .errand-waits'), 20000);
    },

    // What the errand was doing is one line under the card's head, unfolded
    // to its words and its last three steps; View alongside shows its
    // conversation in the panel, read only, and the main one stays shown.
    async errandalongside() {
      await until('the main assistant to connect', ready);
      await say('Hand this over: clear out the old builds');
      await until('the errand to ask its question here', () => one('.thread .errand-waits .question'), 60000);
      const shown = [getState().agent, getState().session];
      const errand = (await window.go.desktop.App.ListErrands()).find((e) => e.state === 'waiting');
      const doing = one('.thread .errand-waits [data-errand-doing]');
      expect(!!doing && doing.textContent.startsWith(words('errandDoing').split('{text}')[0] + 'I read the release checklist'), 'errandalongside: the line says what it wrote last',
        doing?.textContent ?? 'no line');
      doing.querySelector('[data-action="errand-doing"]').click();
      const steps = await until('the line to unfold', () => { const list = all('.thread .errand-doing-steps li'); return list.length ? list : null; }, 5000);
      const seen = steps.map((li) => li.textContent);
      expect(seen.length === 3 && /ls build/.test(seen[0]) && /manifest/.test(seen[1]) && /Keep a copy/.test(seen[2]), 'errandalongside: unfolded, its last three steps', JSON.stringify(seen));
      one('.thread [data-action="errand-alongside"]').click();
      const panel = await until('the errand\'s conversation beside', () => one(`.side-panel [data-alongside="${errand.session}"]`), 5000);
      await until('its messages', () => panel.querySelector('.msg.assistant'), 5000);
      expect(!panel.querySelector('.composer, textarea') && !panel.querySelector('[data-action="message-edit"], [data-action="regenerate"], [data-action="reply-fork"]'),
        'errandalongside: read only: no message box, no edit, regenerate or fork');
      expect(getState().agent === shown[0] && getState().session === shown[1] && getState().panel === 'errand', 'errandalongside: the main conversation stays shown',
        JSON.stringify([getState().agent, getState().session, getState().panel]));
    },

    // A connector's card that asks for a token: a turn that begins while the
    // member types it (here their own next message; an errand's outcome or a
    // schedule's run is the same to the page) leaves the card and what was
    // typed. A save that is on its way when a turn begins keeps Save off.
    async cardturn() {
      await until('the main assistant to connect', ready);
      // A card proposed in the turn that runs comes when that turn is over.
      let early = 0;
      const watch = setInterval(() => {
        if (chat()?.busy && getState().proposals.some((p) => p.state === 'proposed') && one('.thread [data-connector-proposal]')) early++;
      }, 20);
      await say('Please put a new Jira token in');
      clearInterval(watch);
      expect(early === 0, 'cardturn: the card of a change proposed in a turn is not shown before that turn is over', `${early} times`);
      const card = await until('the card that asks for the token', () => one('.thread [data-connector-proposal] input[data-ask="token"]') && one('.thread [data-connector-proposal]'));
      // What the member types, made as the check runs so that no line reads
      // like a token left behind (as internal/desktop/standins_test.go does).
      const typed = ['typed', 'by', 'the', 'member'].join('-');
      fill(card.querySelector('input[data-ask="token"]'), typed);
      await sleep(100);
      void store.send('Hello');
      await until('the turn to begin', () => chat().busy && chat().pending.length === 0);
      const during = one('.thread [data-connector-proposal]');
      expect(during === card && during.querySelector('input[data-ask="token"]').value === typed, 'cardturn: while a turn runs the card stays, with what was typed',
        JSON.stringify({ card: !!during, same: during === card, typed: during?.querySelector('input')?.value }));
      await until('the turn to end', idle);
      const after = one('.thread [data-connector-proposal]');
      expect(after === card && after.querySelector('input[data-ask="token"]').value === typed, 'cardturn: after the turn the card is the one it was, with what was typed',
        JSON.stringify({ card: !!after, same: after === card, typed: after?.querySelector('input')?.value }));

      // Save, held on its way as a slow Portal would; a turn begins meanwhile.
      const app = window.go.desktop.App;
      const real = app.SaveConnectorProposal.bind(app);
      const saves = [];
      let release;
      const held = new Promise((r) => { release = r; });
      app.SaveConnectorProposal = async (...args) => { saves.push(args); await held; return real(...args); };
      after.querySelector('[data-action="conn-proposal-save"]').click();
      await until('the save to be on its way', () => saves.length === 1);
      void store.send('Hello again');
      await until('the turn to begin', () => chat().busy && chat().pending.length === 0);
      await sleep(300);
      const save = () => one('.thread [data-connector-proposal] [data-action="conn-proposal-save"]');
      expect(!!save() && save().disabled, 'cardturn: while a turn runs, Save is off for the save on its way', JSON.stringify({ save: !!save(), disabled: save()?.disabled }));
      await until('the turn to end', idle);
      await sleep(300);
      expect(!!save() && save().disabled, 'cardturn: after the turn, Save is still off for the save on its way', JSON.stringify({ save: !!save(), disabled: save()?.disabled }));
      save()?.click();
      release();
      await until('the card to be saved', () => !one('.thread [data-connector-proposal]'), 20000);
      app.SaveConnectorProposal = real;
      expect(saves.length === 1 && saves[0][1].token === typed, 'cardturn: one save, with the token typed before the turns',
        JSON.stringify(saves.map((a) => a[1])));
    },

    // A card shown before a turn stays through it, but is answered once the
    // turn is over: the turn may propose the same card again in its place
    // (here the member's next message asks for another address), and a Save
    // pressed meanwhile would carry out a change the main assistant is told is
    // gone. The member presses Save and Decline all through the turn.
    async cardanswer() {
      await until('the main assistant to connect', ready);
      await say('Change my Jira address to https://jira.a.example');
      const first = (await until('the card of the change', () => one('.thread [data-connector-proposal]'))).getAttribute('data-connector-proposal');
      const saves = tap('SaveConnectorProposal');
      const declines = tap('DeclineConnectorProposal');
      const seen = [];
      const press = setInterval(() => {
        const shown = chat()?.busy && one(`.thread [data-connector-proposal="${first}"]`);
        if (!shown) return;
        const save = shown.querySelector('[data-action="conn-proposal-save"]');
        const decline = shown.querySelector('[data-action="conn-proposal-decline"]');
        seen.push({ save: !save.disabled, decline: !decline.disabled });
        save.click();
        decline.click();
      }, 20);
      void store.send('Change my Jira address to https://jira.b.example instead');
      await until('the turn to begin', () => chat().busy);
      await until('the turn to end', idle);
      clearInterval(press);
      expect(seen.length > 0 && seen.every((x) => !x.save && !x.decline), 'cardanswer: while a turn runs, the card that stays offers neither Save nor Decline',
        `${seen.length} looks, ${seen.filter((x) => x.save || x.decline).length} with one offered`);
      expect(saves.length === 0 && declines.length === 0, 'cardanswer: nothing is saved or declined while the turn runs', JSON.stringify({ saves: saves.length, declines: declines.length }));
      const next = await until('the card proposed in its place', () => one('.thread [data-connector-proposal]'), 10000).catch(() => null);
      expect(!!next && next.getAttribute('data-connector-proposal') !== first && /jira\.b\.example/.test(next.textContent)
        && !next.querySelector('[data-action="conn-proposal-save"]').disabled && !next.querySelector('[data-action="conn-proposal-decline"]').disabled,
      'cardanswer: after the turn, the card proposed in its place can be saved or declined', next?.textContent.slice(0, 120));
    },

    // The main conversation in a window of its own (a page loaded with
    // ?window=opencode-lor-work&title=Explain%20the%20retry%20middleware&lang=en,
    // whose conversation this check makes the main one): the card of a change
    // to a connector and an errand that waits are shown there too, and answered
    // there. The links to the main window's pages are not offered; the errand's
    // conversation opens in a window of its own.
    async window() {
      const target = getState().single;
      if (!target) throw new Error('this check runs in a window of one conversation');
      await until('the assistant to connect', ready);
      await window.go.desktop.App.SetMainAssistant(target.agent, target.session);
      await until('the conversation to be the main one', () => getState().agents.find((a) => a.name === target.agent)?.mainSession === target.session);
      await say('Change my Jira address to https://jira.new.example');
      await until('the proposal', () => getState().proposals.length > 0 || window.go.desktop.App.ListConnectorProposals().then((l) => l.length > 0), 10000);
      await sleep(500);
      const card = one('.thread [data-connector-proposal]');
      expect(!!card, 'window: the card of the change is in the window', JSON.stringify({ proposals: (await window.go.desktop.App.ListConnectorProposals()).map((p) => p.state), cards: all('.thread [data-connector-proposal]').length }));
      expect(!!card && !card.querySelector('[data-action="conn-proposal-open"]'), 'window: the card does not offer the connectors\' page, which is in the main window');
      card?.querySelector('[data-action="conn-proposal-save"]').click();
      await until('the change to be saved', async () => (await window.go.desktop.App.ListConnectorProposals()).some((p) => p.state === 'saved') && !one('.thread [data-connector-proposal]'), 10000).catch(() => false);
      const line = one('.thread [data-connector-note]');
      expect(!!line, 'window: saved there, the card is a line', document.querySelector('.thread .column')?.lastElementChild?.textContent?.slice(0, 120));

      const opened = tap('OpenWindow');
      await say('Please hand this over: push the branch');
      const waits = await until('the errand to wait', () => one('.thread .errand-waits .errand-ask'), 60000).catch(() => null);
      expect(!!waits, 'window: the errand that waits for a permission is asked about in the window',
        JSON.stringify((await window.go.desktop.App.ListErrands()).map((e) => e.state)));
      if (!waits) return;
      one('.thread .errand-waits > .permission-actions .btn').click();
      await sleep(500);
      const errand = (await window.go.desktop.App.ListErrands())[0];
      expect(getState().agent === target.agent && getState().session === target.session && opened.length === 1 && opened[0][0] === errand.agent && opened[0][1] === errand.session,
        'window: "Open its conversation" opens the errand\'s in a window of its own and leaves this one as it is', JSON.stringify({ shown: [getState().agent, getState().session], opened }));
      waits.querySelector('.permission-actions .btn.primary').click();
      await until('the card to go', () => !one('.thread .errand-waits'), 20000).catch(() => false);
      expect(!one('.thread .errand-waits'), 'window: Allow once there answers it');
    },

    // A saved change is a line under the reply it follows, until the next
    // message of the conversation: the main conversation never ends, and the
    // lines did not pile up under its newest reply.
    async savedline() {
      await until('the main assistant to connect', ready);
      await proposeAndSave('Change my Jira address to https://jira.new.example');
      expect(lines().length === 1, 'savedline: saved, the card is a line under the reply', `${lines().length} lines`);
      await say('Hello');
      expect(lines().length === 0, 'savedline: the line goes with the next message', lines().map((l) => l.textContent.slice(0, 60)).join(' / '));
      await proposeAndSave('Change my Jira address to https://jira2.new.example');
      expect(lines().length === 1, 'savedline: the next change saved is one line, not two', lines().map((l) => l.textContent.slice(0, 60)).join(' / '));
    },

    // The saved line's Test tries the card as the change left it (with
    // ?portal=in, which has Jira ready): by its new name after a rename; not
    // at all once the change switched it off, as the connector's page does not.
    async savedtest() {
      await until('the main assistant to connect', ready);
      await until('Jira to be ready', () => getState().tools?.connectors.find((c) => c.id === 'jira')?.state === 'ready', 10000);
      await proposeAndSave('Rename my Jira card main to primary');
      let line = lines()[0];
      expect(/Jira · primary/.test(line?.textContent ?? ''), 'savedtest: the line names the card by its new name', line?.textContent);
      const test = line?.querySelector('[data-action="proposal-test"]');
      expect(!!test, 'savedtest: the renamed card can be tested');
      test?.click();
      const result = test ? await until('the test\'s result', () => lines()[0]?.querySelector('[data-test-result]'), 20000) : null;
      expect(result?.getAttribute('data-test-result') === 'ok' && /Demo Member/.test(result.textContent), 'savedtest: Test signs in with the renamed card', result?.textContent);
      await say('Hello');
      await proposeAndSave('Please switch my Jira card off');
      line = lines().pop();
      expect(!!line && !line.querySelector('[data-action="proposal-test"]'), 'savedtest: a card the change switched off is not offered a Test', line?.textContent);
    },

    // Save on the card tells what the Portal said as the connector's own page
    // does: a change it stored is saved whatever its level, and a warning or
    // an error (handing it to the assistants on the Portal) is said with the
    // Portal's words. The levels are put on what the stand-in answers.
    async savelevel() {
      await until('the main assistant to connect', ready);
      const app = window.go.desktop.App;
      const real = app.SaveConnectorProposal.bind(app);
      const said = {
        success: 'Saved. Restarting 1 idle assistant to apply it.',
        warning: 'Saved. Restart failed for 2 assistants; restart them yourself.',
        error: 'Saved, but handing the change to your assistants failed. Save again to retry.',
      };
      let n = 0;
      for (const level of ['warning', 'error', 'success']) {
        app.SaveConnectorProposal = async (...args) => ({ ...(await real(...args)), level, message: said[level] });
        const before = all('.toast').length;
        await proposeAndSave(`Change my Jira address to https://jira${++n}.new.example`);
        const toast = await until('the word of the save', () => all('.toast').slice(before).pop() ?? all('.toast').pop(), 5000);
        const text = toast.textContent;
        const right = level === 'success'
          ? text === words('connSaved') && !toast.classList.contains('error')
          : text.includes(said[level]) && text !== words('connSaved') && toast.classList.contains('error');
        expect(right, `savelevel: a save the Portal answered "${level}" says so`, `${toast.className}: ${text}`);
        await say('Hello');
      }
      app.SaveConnectorProposal = real;
    },

    // While a turn runs, Save and Decline on a card shown before it are off
    // (cardanswer), and the card says why in one quiet line: they wait for
    // the reply. With window.mainChecksShot (the driver's), a picture of it.
    async cardhint() {
      await until('the main assistant to connect', ready);
      await say('Change my Jira address to https://jira.a.example');
      const card = await until('the card of the change', () => one('.thread [data-connector-proposal]'));
      expect(!card.querySelector('[data-proposal-turn]'), 'cardhint: between turns the card has no word of a turn', card.textContent.slice(0, 160));
      void store.send('Hello');
      await until('the turn to begin', () => chat().busy);
      const hint = await until('the word on the card', () => one('.thread [data-connector-proposal] [data-proposal-turn]'), 5000).catch(() => null);
      const save = one('.thread [data-connector-proposal] [data-action="conn-proposal-save"]');
      expect(!!hint && hint.textContent === words('connProposalAfterTurn') && hint.classList.contains('proposal-hint') && !!save?.disabled,
        'cardhint: while a turn runs, the card says that Save and Decline wait for the reply', hint?.outerHTML ?? one('.thread [data-connector-proposal]')?.textContent.slice(0, 200));
      if (hint && window.mainChecksShot) await window.mainChecksShot('.thread [data-connector-proposal]');
      await until('the turn to end', idle);
      await sleep(200);
      const after = one('.thread [data-connector-proposal]');
      expect(!!after && !after.querySelector('[data-proposal-turn]') && !after.querySelector('[data-action="conn-proposal-save"]').disabled,
        'cardhint: after the turn the line goes and Save is on', after?.textContent.slice(0, 160));
    },

    // A save or a decline that Go refuses because the proposal is being
    // answered already, or was answered, is said in the member's language
    // (run it with &lang=zh-Hans or &lang=zh-Hant-HK as well). Go's refusals,
    // with their codes, are put on what the stand-in answers.
    async refusal() {
      await until('the main assistant to connect', ready);
      await say('Change my Jira address to https://jira.a.example');
      const card = await until('the card of the change', () => one('.thread [data-connector-proposal]'));
      const app = window.go.desktop.App;
      const real = { save: app.SaveConnectorProposal, decline: app.DeclineConnectorProposal };
      app.SaveConnectorProposal = async () => { throw 'proposal_answering: that proposal is being saved or declined already'; };
      app.DeclineConnectorProposal = async () => { throw 'proposal_answered: that proposal is answered already, or gone'; };
      try {
        for (const [action, key] of [['conn-proposal-save', 'connProposalAnswering'], ['conn-proposal-decline', 'connProposalAnswered']]) {
          const before = all('.toast').length;
          card.querySelector(`[data-action="${action}"]`).click();
          const toast = await until('the word of the refusal', () => all('.toast').slice(before)[0], 5000).catch(() => null);
          expect(!!toast && toast.textContent === words(key) && toast.classList.contains('error'), `refusal: ${action} refused is said as ${getState().lang} says it`,
            toast ? `${toast.className}: ${toast.textContent}` : 'no word');
          await sleep(300);
        }
      } finally {
        app.SaveConnectorProposal = real.save;
        app.DeclineConnectorProposal = real.decline;
      }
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
