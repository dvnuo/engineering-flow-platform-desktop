// Quote the visible prose/code of one reply, never transcript controls or tools.
const excluded = 'button, input, textarea, select, script, style, svg, .diagram, .code-head, .work, .tool, .reasoning, .todo-card, .msg-foot, [hidden], [aria-hidden="true"]';

export function appendQuote(draft: string, text: string): string {
  const quote = text.replace(/\r\n?/g, '\n').trim().split('\n').map((line) => line ? `> ${line}` : '>').join('\n');
  return `${draft}${draft ? draft.endsWith('\n\n') ? '' : draft.endsWith('\n') ? '\n' : '\n\n' : ''}${quote}\n\n`;
}

export function responseSelection(root: HTMLElement, selection: Selection | null): { text: string; range: Range } | null {
  if (!selection || selection.isCollapsed || selection.rangeCount !== 1) return null;
  const range = selection.getRangeAt(0);
  const elementOf = (node: Node) => node.nodeType === Node.ELEMENT_NODE ? node as Element : node.parentElement;
  const start = elementOf(range.startContainer);
  const end = elementOf(range.endContainer);
  const reply = start?.closest('.msg.assistant');
  if (!reply || !root.contains(reply) || end?.closest('.msg.assistant') !== reply) return null;
  if (!start?.closest('.md') || !end?.closest('.md') || start.closest(excluded) || end.closest(excluded)) return null;
  // Only top-level reply Markdown, not Markdown nested in a tool result.
  if (start.closest('.md')?.parentElement !== reply || end.closest('.md')?.parentElement !== reply) return null;
  const copy = document.createElement('div');
  copy.append(range.cloneContents());
  copy.querySelectorAll(excluded).forEach((el) => el.remove());
  // innerText supplies rendered block/line breaks; textContent would join paragraphs.
  // Words taken from inside a code block come without the block around them, and keep
  // their lines only if told to; anywhere else that would make a line of every line
  // break the Markdown has between two blocks.
  const code = elementOf(range.commonAncestorContainer)?.closest('pre');
  copy.style.cssText = `position:fixed;left:-100000px;top:0;white-space:${code ? 'pre-wrap' : 'normal'};pointer-events:none`;
  copy.setAttribute('aria-hidden', 'true');
  document.body.append(copy);
  const text = copy.innerText.trim();
  copy.remove();
  return text ? { text, range: range.cloneRange() } : null;
}
