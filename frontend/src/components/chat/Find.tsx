import { useEffect, useLayoutEffect, useRef, useState, type RefObject } from 'react';
import { focusComposer, useT } from '../../store';
import { IconChevronDown, IconChevronUp, IconX } from '../../icons';

/**
 * What the find bar is asked to do: open on the member's keys (focus), or on
 * a conversation a search found, with its words and the message to go to.
 */
export interface FindStart {
  nonce: number;
  query: string;
  message: string;
  focus: boolean;
}

/**
 * Find in the open conversation (Ctrl+F, ⌘F on a Mac), as a browser finds in
 * a page: the words in that order, in any case, through the conversation as
 * it is drawn. That is what was said, the names of steps and files and what
 * an open step shows; a folded step's output is not drawn, so it is not
 * found. The places are marked with the CSS Custom Highlight API, which
 * leaves the elements React drew as they are; where a web view lacks it, the
 * place found is selected instead.
 */
export function FindBar(props: {
  start: FindStart;
  scroller: RefObject<HTMLDivElement | null>;
  column: RefObject<HTMLDivElement | null>;
  /** The transcript is in: a message to go to that is not found will not be. */
  loaded: boolean;
  /** The view is about to move to a place found: the thread stops following its end. */
  onJump: () => void;
  onClose: () => void;
}) {
  const { start, scroller, column, loaded, onJump, onClose } = props;
  const t = useT();
  const input = useRef<HTMLInputElement>(null);
  const [query, setQuery] = useState(start.query);
  const [count, setCount] = useState(0);
  const [index, setIndex] = useState(-1);
  const [asked, setAsked] = useState(0); // counts the searches of the words: typed, from a search, the next word tried
  // A search of other words was asked for and has not looked yet: what the
  // conversation does meanwhile waits for it.
  const asking = useRef(false);
  const search = (words: string) => {
    asking.current = true;
    setQuery(words);
    setAsked((n) => n + 1);
  };
  const ranges = useRef<Range[]>([]);
  const at = useRef(-1);
  // The message to go to once the places are known; the words to try in turn
  // when the words searched for are not next to each other in it.
  const target = useRef(start.message);
  const fallback = useRef<string[]>([]);

  const show = (i: number, move: boolean) => {
    const list = ranges.current;
    at.current = list.length ? (i + list.length) % list.length : -1;
    setIndex(at.current);
    setCount(list.length);
    const current = list[at.current];
    paint(list, current, move);
    if (current && move) reveal(current, scroller.current, onJump);
  };

  // Look again: the words changed, or the conversation did. A change of the
  // conversation keeps the place, and the view where it is.
  const look = (move: boolean) => {
    if (move) asking.current = false;
    else if (asking.current) return;
    const root = column.current;
    ranges.current = root ? rangesOf(root, query) : [];
    const goal = target.current;
    if (goal && (ranges.current.length > 0 || loaded)) {
      const message = root?.querySelector(`[data-msg~="${CSS.escape(goal)}"]`);
      const inside = message ? ranges.current.findIndex((r) => message.contains(r.startContainer)) : -1;
      if (inside < 0 && message && fallback.current.length > 0) {
        search(fallback.current.shift()!); // looks again with the next word
        return;
      }
      target.current = '';
      fallback.current = [];
      // Not in the message after all (a folded step had them): the first place after it.
      const after = message
        ? ranges.current.findIndex((r) => message.compareDocumentPosition(r.startContainer) & Node.DOCUMENT_POSITION_FOLLOWING)
        : -1;
      show(Math.max(0, inside >= 0 ? inside : after), true);
      return;
    }
    if (goal) return; // the conversation is still on its way
    show(move ? inView() : Math.min(Math.max(at.current, 0), ranges.current.length - 1), move);
  };
  // As a browser does, new words start at the first place in view, or the first below it.
  const inView = () => {
    const top = scroller.current?.getBoundingClientRect().top ?? 0;
    return Math.max(0, ranges.current.findIndex((r) => r.getBoundingClientRect().bottom > top));
  };
  const looks = useRef(look);
  looks.current = look;

  // A start: the member's keys put the cursor in the box (with the words
  // selected in the conversation, if any), a search puts its words there and
  // goes to its message. The bar's first start is its state as it opens.
  const opened = useRef(false);
  useLayoutEffect(() => {
    const first = !opened.current;
    opened.current = true;
    if (start.focus) {
      target.current = '';
      fallback.current = [];
      const el = input.current;
      if (el && start.query) el.value = start.query; // what React draws next; selected now
      el?.focus();
      el?.select();
      if (start.query && !first) search(start.query);
      return;
    }
    target.current = start.message;
    const words = [...new Set(start.query.split(/\s+/).filter(Boolean))];
    fallback.current = words.length > 1 ? words.sort((a, b) => b.length - a.length) : [];
    if (!first) search(start.query);
  }, [start.nonce]); // eslint-disable-line react-hooks/exhaustive-deps

  // Each new search of the words looks once, and moves to what it found.
  useEffect(() => {
    look(true);
  }, [asked]); // eslint-disable-line react-hooks/exhaustive-deps

  // The transcript came in.
  const wasLoaded = useRef(loaded);
  useEffect(() => {
    if (loaded && !wasLoaded.current) look(false);
    wasLoaded.current = loaded;
  }, [loaded]); // eslint-disable-line react-hooks/exhaustive-deps

  // The conversation grows while a reply is written, and steps open and
  // close: looked at again at most every 150 ms, and once it is still.
  useEffect(() => {
    const root = column.current;
    if (!root) return;
    let timer = 0;
    const watch = new MutationObserver(() => {
      if (timer) return;
      timer = window.setTimeout(() => {
        timer = 0;
        looks.current(false);
      }, 150);
    });
    watch.observe(root, { childList: true, subtree: true, characterData: true });
    return () => {
      clearTimeout(timer);
      watch.disconnect();
    };
  }, [column]);

  useEffect(() => () => unpaint(), []);

  const step = (by: number) => {
    if (ranges.current.length) show(at.current + by, true);
  };

  return (
    <div className="find-bar" role="search">
      <input
        ref={input} value={query} placeholder={t('findPlaceholder')} aria-label={t('findPlaceholder')} spellCheck={false} data-find
        onChange={(e) => {
          target.current = '';
          fallback.current = [];
          search(e.target.value);
        }}
        onKeyDown={(e) => {
          if (e.nativeEvent.isComposing || e.keyCode === 229) return;
          if (e.key === 'Enter') {
            e.preventDefault();
            step(e.shiftKey ? -1 : 1);
          } else if (e.key === 'Escape') {
            e.preventDefault();
            onClose();
            focusComposer();
          }
        }}
      />
      <span className="find-count" aria-live="polite">{count > 0 ? `${index + 1}/${count}` : query.trim() ? t('findNone') : ''}</span>
      <button type="button" className="icon-btn sm" title={t('findPrev')} disabled={count === 0} onClick={() => step(-1)}><IconChevronUp size={15} /></button>
      <button type="button" className="icon-btn sm" title={t('findNext')} disabled={count === 0} onClick={() => step(1)}><IconChevronDown size={15} /></button>
      <button type="button" className="icon-btn sm" title={t('findClose')} onClick={onClose}><IconX size={14} /></button>
    </div>
  );
}

/** Text that is not part of the conversation's words: drawings, formulas' hidden copy, the bar itself. */
const SKIP = 'svg, script, style, textarea, input, .katex-mathml, .find-bar';

/** Elements that run on inside a line: a match may span them, but not two blocks. */
const INLINE = new Set([
  'A', 'ABBR', 'B', 'BDI', 'BDO', 'CITE', 'CODE', 'DEL', 'DFN', 'EM', 'I', 'INS', 'KBD', 'MARK', 'Q', 'S', 'SAMP', 'SMALL', 'SPAN',
  'STRONG', 'SUB', 'SUP', 'TIME', 'U', 'VAR', 'WBR',
]);

/** Where the words are in the drawn text of root, in reading order. */
export function rangesOf(root: HTMLElement, query: string): Range[] {
  const words = query.trim().split(/\s+/).filter(Boolean);
  if (words.length === 0) return [];
  const pattern = new RegExp(words.map((w) => w.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')).join('\\s+'), 'giu');
  const shown = new Map<Element, boolean>();
  const visible = (el: Element) => {
    let v = shown.get(el);
    if (v === undefined) {
      v = !el.closest(SKIP) && (typeof el.checkVisibility !== 'function' || el.checkVisibility());
      shown.set(el, v);
    }
    return v;
  };
  const blockOf = (el: Element) => {
    let at: Element | null = el;
    while (at && at !== root && INLINE.has(at.tagName)) at = at.parentElement;
    return at;
  };

  const found: Range[] = [];
  let block: Element | null = null;
  let nodes: Text[] = [];
  let starts: number[] = [];
  let text = '';
  // The node and offset of a place in the block's text; an end belongs to the node it ends.
  const locate = (offset: number, end: boolean): [Text, number] => {
    let i = 0;
    while (i < nodes.length - 1 && (end ? starts[i + 1] < offset : starts[i + 1] <= offset)) i++;
    return [nodes[i], offset - starts[i]];
  };
  const flush = () => {
    if (text) {
      pattern.lastIndex = 0;
      for (let m = pattern.exec(text); m; m = pattern.exec(text)) {
        if (!m[0]) {
          pattern.lastIndex++;
          continue;
        }
        const range = document.createRange();
        range.setStart(...locate(m.index, false));
        range.setEnd(...locate(m.index + m[0].length, true));
        found.push(range);
      }
    }
    nodes = [];
    starts = [];
    text = '';
  };

  const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
  for (let node = walker.nextNode() as Text | null; node; node = walker.nextNode() as Text | null) {
    const parent = node.parentElement;
    if (!node.data || !parent || !visible(parent)) continue;
    const here = blockOf(parent);
    if (here !== block) {
      flush();
      block = here;
    }
    nodes.push(node);
    starts.push(text.length);
    text += node.data;
  }
  flush();
  return found;
}

const canPaint = typeof CSS !== 'undefined' && 'highlights' in CSS;

function paint(all: Range[], current: Range | undefined, moved: boolean) {
  if (!canPaint) {
    // Without highlights, the place gone to is selected; a reply coming in does not take the member's own selection.
    if (!moved) return;
    const selection = window.getSelection();
    selection?.removeAllRanges();
    if (current) selection?.addRange(current.cloneRange());
    return;
  }
  CSS.highlights.set('spark-find', new Highlight(...all));
  if (current) CSS.highlights.set('spark-find-current', new Highlight(current));
  else CSS.highlights.delete('spark-find-current');
}

function unpaint() {
  if (canPaint) {
    CSS.highlights.delete('spark-find');
    CSS.highlights.delete('spark-find-current');
  }
}

/** Brings a place found into view: a third of the way down, and into a wide code block's view. */
function reveal(range: Range, scroller: HTMLDivElement | null, onJump: () => void) {
  if (!scroller) return;
  const box = range.getBoundingClientRect();
  const view = scroller.getBoundingClientRect();
  if (box.top < view.top + 48 || box.bottom > view.bottom - 48) {
    onJump();
    scroller.scrollTo({ top: scroller.scrollTop + box.top - view.top - scroller.clientHeight / 3 });
  }
  const wide = range.startContainer.parentElement?.closest('pre');
  if (wide) {
    const shown = wide.getBoundingClientRect();
    if (box.left < shown.left || box.right > shown.right) wide.scrollLeft += box.left - shown.left - shown.width / 3;
  }
}
