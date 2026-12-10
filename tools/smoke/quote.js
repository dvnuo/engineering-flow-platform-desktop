// Quote selection in the browser mock or a smoke build with an open reply.
// Selects through the DOM as keyboard/pointer selection does; never sends.
(async () => {
  const report = (text) => {
    const out = document.getElementById('quote-test-report');
    if (out) out.textContent += text + '\n';
    else console.info(text);
    if (text === 'DONE' || text.startsWith('FAILED')) document.title = text === 'DONE' ? 'Quote checks passed' : text;
  };
  const until = async (label, test) => {
    const start = Date.now();
    while (Date.now() - start < 20000) {
      const value = test();
      if (value) return value;
      await new Promise((resolve) => setTimeout(resolve, 50));
    }
    throw new Error('Timed out: ' + label);
  };
  const expect = (ok, label) => { if (!ok) throw new Error(label); report('PASS ' + label); };
  const settle = () => new Promise((resolve) => setTimeout(resolve, 100));
  const pick = async (start, end = start, backwards = false) => {
    if (start.nodeType !== Node.TEXT_NODE) start = document.createTreeWalker(start, NodeFilter.SHOW_TEXT).nextNode();
    if (end.nodeType !== Node.TEXT_NODE) end = document.createTreeWalker(end, NodeFilter.SHOW_TEXT).nextNode();
    start.parentElement.dispatchEvent(new PointerEvent('pointerdown', { bubbles: true }));
    const selection = window.getSelection();
    selection.removeAllRanges();
    if (backwards) selection.setBaseAndExtent(end, end.textContent.length, start, 0);
    else { const range = document.createRange(); range.setStart(start, 0); range.setEnd(end, end.textContent.length); selection.addRange(range); }
    document.dispatchEvent(new Event('selectionchange'));
    document.dispatchEvent(new PointerEvent('pointerup', { bubbles: true }));
    await settle();
  };
  const quote = () => document.querySelector('[data-action="quote-selection"]');
  const area = () => document.querySelector('.composer textarea');
  // What is quoted is kept beside the message, as cards above its box.
  const cards = () => [...document.querySelectorAll('.composer .quoted-text')].map((el) => el.textContent);
  try {
    await until('app', () => document.querySelector('.app'));
    const session = await until('seeded session', () => document.querySelector('.session'));
    session.click();
    const paragraph = await until('reply prose', () => document.querySelector('.msg.assistant > .md p'));
    const input = area();
    Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value').set.call(input, 'My existing question');
    input.dispatchEvent(new Event('input', { bubbles: true }));
    await settle();
    const text = document.createTreeWalker(paragraph, NodeFilter.SHOW_TEXT).nextNode();
    await pick(text);
    await until('Quote action', quote);
    const before = document.querySelectorAll('.msg.user').length;
    quote().dispatchEvent(new PointerEvent('pointerdown', { bubbles: true, cancelable: true }));
    quote().click();
    await settle();
    expect(area().value === 'My existing question', 'existing draft is preserved, and takes no quote mark');
    expect(cards().length === 1 && cards()[0].includes(text.textContent.trim()), 'selected content is quoted beside the box');
    expect(document.activeElement === area(), 'composer receives focus');
    expect(document.querySelectorAll('.msg.user').length === before, 'Quote does not send');
    expect(!quote(), 'Quote dismisses after insertion');

    // A real multi-block range includes hidden/control nodes in its DOM fragment.
    const markdown = paragraph.parentElement;
    const fixture = document.createElement('div');
    fixture.innerHTML = '<p>First line<span hidden>hidden text</span><button>Copy control</button></p><p>Second line</p>';
    markdown.append(fixture);
    await pick(fixture.firstChild.firstChild, fixture.lastChild.firstChild);
    await until('multi-line Quote', quote);
    quote().click();
    await settle();
    const both = cards()[cards().length - 1] || '';
    expect(cards().length === 2 && /First line\s+Second line/.test(both), 'paragraphs are quoted together, apart');
    expect(!both.includes('hidden text') && !both.includes('Copy control'), 'hidden text and controls are omitted');
    expect(area().value === 'My existing question', 'the box still has only what was typed');
    document.querySelectorAll('.composer [data-action="quote-remove"]')[1].click();
    await settle();
    expect(cards().length === 1 && !cards()[0].includes('Second line'), 'a quote is taken off with its cross');
    fixture.remove();

    await pick(text, text, true);
    expect(!!quote(), 'backward selection is supported');
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true }));
    await settle();
    expect(!quote(), 'Escape dismisses Quote');

    const user = document.querySelector('.msg.user .bubble').firstChild;
    await pick(user);
    expect(!quote(), 'user messages are excluded');
    const code = document.querySelector('.msg.assistant > .md pre code');
    if (code) {
      await pick(code.firstChild);
      expect(!!quote(), 'code selections are supported');
    }
    const otherReply = document.createElement('div');
    otherReply.className = 'msg assistant';
    otherReply.innerHTML = '<div class="md"><p>Another response</p></div>';
    document.querySelector('.thread .column').append(otherReply);
    await pick(text, otherReply.querySelector('p').firstChild);
    expect(!quote(), 'selections spanning assistant replies are excluded');
    otherReply.remove();
    document.querySelector('.work-head')?.click();
    await settle();
    const tool = document.querySelector('.tool-head');
    if (tool) {
      await pick(tool);
      expect(!quote(), 'tool controls are excluded');
    }
    const last = document.querySelectorAll('.session');
    if (last.length > 1) {
      last[1].click();
      await settle();
      expect(!quote(), 'session switch dismisses Quote');
      expect(!area().value.includes('My existing question') && cards().length === 0, 'drafts stay isolated between sessions');
      session.click();
      await settle();
      expect(area().value.startsWith('My existing question') && cards().length === 1, 'original session keeps its draft and its quote');
    }
    report('DONE');
  } catch (error) { report('FAILED ' + error.message); }
})();
