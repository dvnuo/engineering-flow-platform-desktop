// Quoting a reply and pasting a long text, in the real window, from the page
// through Go and the stand-in OpenCode and back: -Script tools\smoke\quote-paste.js.
// Words selected in a reply get the Quote button, which puts them beside the
// message, as a card above its box: the box itself takes none of it. A long
// text pasted there becomes a chip beside the message, not words in the box;
// Ctrl+Z takes it away and Ctrl+Y gives it back, the chip opens it in the
// Preview tab, where it is changed and saved as a file (into the run's
// "saved" folder). The message is sent: what comes back from the server
// shows the quotation as a block of its own, with no "> " in sight, and the
// chip, and the chip opens the text as it was sent, to the character, to read
// only; from there it is copied into the next message. The up arrow gives
// the message back with its card and its chip. Last, a command is sent with
// a quote beside it, which must not keep it from running, and with a pasted
// text as its only words: each message must tell the command and show what
// was beside it.
(async () => {
  const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
  while (!(window.go && window.go.desktop && window.go.desktop.Smoke)) await sleep(100);
  const smoke = window.go.desktop.Smoke;
  const report = (line) => smoke.Report(String(line));
  const until = async (what, test, timeout = 60000) => {
    const start = Date.now();
    while (Date.now() - start < timeout) {
      try { const v = await test(); if (v) return v; } catch (e) {}
      await sleep(200);
    }
    throw new Error('timed out waiting for ' + what + ' | page: ' + document.body.innerText.slice(0, 400).replace(/\n/g, ' / '));
  };
  const shot = async (name) => { await smoke.Report('SHOT ' + name); await sleep(4500); };
  const one = (sel) => document.querySelector(sel);
  const all = (sel) => [...document.querySelectorAll(sel)];
  const click = (pattern) => { const b = all('button').find((b) => pattern.test(b.textContent) && !b.disabled); if (!b) throw new Error('no button ' + pattern); b.click(); };
  const box = () => one('.composer textarea');
  const set = Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value').set;
  const type = (el, text) => { set.call(el, text); el.dispatchEvent(new Event('input', { bubbles: true })); };
  const key = (el, name, more = {}) => el.dispatchEvent(new KeyboardEvent('keydown', { key: name, bubbles: true, cancelable: true, ...more }));
  const idle = () => !one('.send.stop') && !one('.working');
  const expect = (ok, what) => { if (!ok) throw new Error('not as expected: ' + what); };
  const chips = () => all('.composer [data-action="paste-preview"]');
  const quotes = () => all('.composer .quoted-text');
  // Words of the first reply, long enough to tell.
  const someWords = () => {
    const walker = document.createTreeWalker(one('.msg.assistant > .md'), NodeFilter.SHOW_TEXT);
    for (let node = walker.nextNode(); node; node = walker.nextNode()) if (node.textContent.trim().length >= 6) return node;
    return null;
  };
  // Selects them as a pointer does, and gives the Quote button, which shows only over words in sight.
  const select = async (node, from, length) => {
    node.parentElement.scrollIntoView({ block: 'center' });
    await sleep(300);
    node.parentElement.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true }));
    const range = document.createRange();
    range.setStart(node, from);
    range.setEnd(node, from + length);
    window.getSelection().removeAllRanges();
    window.getSelection().addRange(range);
    document.dispatchEvent(new PointerEvent('pointerup', { bubbles: true }));
    return until('the Quote button', () => { const b = one('[data-action="quote-selection"]'); return b && getComputedStyle(b).visibility === 'visible' && b; });
  };
  const press = (button) => { button.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, cancelable: true })); button.click(); };
  const editor = () => one('[data-action="paste-editor"]');
  const clear = () => all('.toast .icon-btn').forEach((b) => b.click());

  try {
    await until('the page', () => one('.app'));
    click(/演示|示範|demo/i);
    await until('the agent to connect', () => one('.pill.ready'));
    type(box(), '解释一下重试的间隔');
    key(box(), 'Enter');
    await until('the turn to end', () => all('.msg.assistant > .md').length > 0 && idle());

    // Words of the reply, selected as a pointer selects them.
    const words = await until('a paragraph of the reply', someWords);
    const picked = words.textContent.trim().slice(0, 6);
    const quote = await select(words, words.textContent.indexOf(picked), picked.length);
    await shot('quote-1');
    press(quote);
    await until('the quotation beside the box', () => quotes().length === 1 && quotes()[0].innerText.trim() === picked);
    expect(box().value === '', 'the box takes none of it: ' + JSON.stringify(box().value));
    expect(!one('[data-action="quote-selection"]') && window.getSelection().isCollapsed, 'the button and the selection are gone');
    expect(document.activeElement === box(), 'the box has the keys');
    await report('quoted: a card with ' + JSON.stringify(quotes()[0].innerText.trim()) + ', the box ' + JSON.stringify(box().value));

    // A long text, with the line ends Windows puts on its clipboard.
    type(box(), box().value + '看这段日志');
    const typed = box().value;
    const lines = Array.from({ length: 400 }, (_, i) => `2026-12-09 22:${String(i % 60).padStart(2, '0')}:07 WARN try ${i}: upstream timed out`);
    const long = lines.join('\r\n') + '\r\n';
    const pasteInto = (text) => {
      const data = new DataTransfer();
      data.setData('text/plain', text);
      box().dispatchEvent(new ClipboardEvent('paste', { clipboardData: data, bubbles: true, cancelable: true }));
    };
    pasteInto(long);
    await until('the chip', () => chips().length === 1);
    expect(box().value === typed, 'the box keeps only what was typed: ' + JSON.stringify(box().value.slice(0, 80)));
    expect(/400/.test(chips()[0].innerText), 'the chip counts 400 lines: ' + chips()[0].innerText);
    await report('pasted ' + long.length + ' characters -> ' + JSON.stringify(chips()[0].innerText.replace(/\s+/g, ' ')));

    key(box(), 'z', { ctrlKey: true });
    await until('the chip to go with Ctrl+Z', () => chips().length === 0);
    expect(box().value === typed && quotes().length === 1, 'what was typed stays, and what was quoted');
    key(box(), 'y', { ctrlKey: true });
    await until('the chip to come back with Ctrl+Y', () => chips().length === 1);
    await report('undone and done again');

    // The chip opens the text, which is changed there.
    chips()[0].click();
    await until('the text in the Preview tab', () => editor() && !editor().readOnly);
    expect(editor().value === long.replace(/\r\n/g, '\n'), 'the tab shows the whole text: ' + editor().value.length + ' characters');
    const changed = editor().value + 'the last line, added in the panel  \n';
    type(editor(), changed);
    await until('the chip to count the new line', () => /401/.test(chips()[0].innerText));
    await report('changed in the panel: ' + JSON.stringify(one('.pasted-editor-bar').innerText.replace(/\s+/g, ' ')));

    // Download: the text as a file.
    clear();
    await sleep(200);
    const save = one('[data-action="preview-save"]');
    expect(save && save.dataset.way === 'save-paste', 'Download saves the pasted text: ' + (save && save.dataset.way));
    save.click();
    const toast = await until('a word about the copy saved', () => one('.toast'), 20000);
    expect(!toast.classList.contains('error'), 'saving said: ' + toast.textContent);
    const path = (/[A-Za-z]:\\.*$/.exec(toast.textContent) || [''])[0];
    const size = await smoke.FileSize(path);
    expect(size === new TextEncoder().encode(changed).length, 'the file has the text: ' + path + ' ' + size + ' bytes');
    await report('saved ' + path.replace(/^.*\\saved\\/, 'saved\\') + ' ' + size + ' bytes');
    await shot('quote-2');

    // Sent: the message comes back from the server with its quotation and its chip.
    const before = all('.msg.user:not(.pending)').length;
    key(box(), 'Enter');
    const sent = await until('the message as the server has it', () => {
      const mine = all('.msg.user:not(.pending)');
      return mine.length > before && idle() && mine[mine.length - 1];
    }, 90000);
    const bubble = sent.querySelector('.bubble');
    const block = bubble.querySelector('.quoted-text');
    expect(block && block.innerText.trim() === picked && bubble.innerText.includes('看这段日志'), 'the message shows what was quoted and typed: ' + JSON.stringify(bubble.innerText.slice(0, 120)));
    expect(!/^>/m.test(bubble.innerText), 'no quote mark shows: ' + JSON.stringify(bubble.innerText.slice(0, 120)));
    expect(!bubble.innerText.includes('Spark pasted text'), 'no frame shows: ' + JSON.stringify(bubble.innerText.slice(0, 200)));
    const kept = sent.querySelector('[data-action="paste-preview"]');
    expect(kept, 'the message has its chip');
    expect(chips().length === 0 && quotes().length === 0 && box().value === '', 'the box is empty again');
    kept.click();
    await until('the text of the message, to read only', () => editor() && editor().readOnly && editor().value === changed);
    await report('sent and back: ' + editor().value.length + ' characters, the same; ' + JSON.stringify(one('.pasted-editor-bar').innerText.replace(/\s+/g, ' ')));

    // From a message into the next one.
    one('[data-action="paste-restore"]').click();
    await until('a chip of the next message', () => chips().length === 1 && editor() && !editor().readOnly);
    expect(editor().value === changed, 'the copy is whole');
    one('.composer [data-action="paste-remove"]').click();
    await until('the chip to go', () => chips().length === 0);
    await report('copied into the next message, and taken off it');
    await shot('quote-3');

    // The up arrow gives the message back as it was written: its card, its chip, its words.
    key(box(), 'ArrowUp');
    await until('the message back in the box', () => quotes().length === 1 && chips().length === 1 && box().value === '看这段日志');
    expect(quotes()[0].innerText.trim() === picked, 'the card has the words again: ' + quotes()[0].innerText);
    key(box(), 'z', { ctrlKey: true });
    await until('the box empty again', () => quotes().length === 0 && chips().length === 0 && box().value === '');
    await report('taken back with the up arrow: a card, a chip and the words; then undone');

    // A command with a quote beside it: it has to begin the message to run, so what is quoted follows its words.
    const again = await until('the words again', someWords);
    press(await select(again, again.textContent.indexOf(picked), picked.length));
    await until('a card beside the command', () => quotes().length === 1);
    type(box(), '/review the retries');
    const told = all('.msg.user:not(.pending)').length;
    key(box(), 'Enter');
    const reviewed = await until('the command as the server has it', () => {
      const mine = all('.msg.user:not(.pending)');
      return mine.length > told && idle() && mine[mine.length - 1];
    }, 90000);
    expect(reviewed.querySelector('[data-skill="review"]'), 'the command ran: ' + JSON.stringify(reviewed.innerText.slice(0, 200)));
    const beside = reviewed.querySelector('.bubble .quoted-text');
    expect(beside && beside.innerText.trim() === picked, "the command's message shows what was quoted: " + JSON.stringify(reviewed.innerText.slice(0, 200)));
    expect(reviewed.querySelector('.bubble').innerText.includes('/review the retries') && !/^>/m.test(reviewed.querySelector('.bubble').innerText), 'and the command as typed: ' + JSON.stringify(reviewed.querySelector('.bubble').innerText));
    await report('a command with a quote: ' + JSON.stringify(reviewed.querySelector('.bubble').innerText.replace(/\s+/g, ' ')));
    await shot('quote-5');

    // A command whose only words are a pasted text: Go passes its words trimmed.
    type(box(), '/review ');
    pasteInto(long);
    await until('the chip beside the command', () => chips().length === 1);
    const messages = all('.msg.user:not(.pending)').length;
    key(box(), 'Enter');
    const ran = await until('the command as the server has it', () => {
      const mine = all('.msg.user:not(.pending)');
      return mine.length > messages && idle() && mine[mine.length - 1];
    }, 90000);
    expect(ran.querySelector('[data-action="paste-preview"]'), "the command's message has its chip: " + JSON.stringify(ran.innerText.slice(0, 200)));
    expect(!ran.innerText.includes('Spark pasted text'), 'no frame shows in it: ' + JSON.stringify(ran.innerText.slice(0, 200)));
    await report('a command with a pasted text: ' + JSON.stringify(ran.innerText.replace(/\s+/g, ' ').slice(0, 80)));
    await shot('quote-4');
    await report('PASSED');
  } catch (e) {
    await report('FAILED ' + (e && e.stack ? e.stack : e));
    await shot('failed');
  }
  await smoke.Report('DONE');
})();
