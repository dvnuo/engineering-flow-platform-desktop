import { useEffect, useLayoutEffect, useRef, useState, type RefObject } from 'react';
import { chatKey, emptyDraft, getState, setDraft, focusComposer, useStore, useT } from '../../store';
import { appendQuote, responseSelection } from './responseSelection';

/**
 * Words selected in a reply can be quoted into the message box. They are
 * captured before focus or a streaming render can replace them. onHold says
 * when the view has to stay where it is (a selection is being made, or is
 * there) and when it no longer has to.
 */
export function QuoteSelection({ root, onHold }: { root: RefObject<HTMLDivElement | null>; onHold: (held: boolean) => void }) {
  const t = useT();
  const dialog = useStore((s) => s.dialog);
  const [picked, setPicked] = useState<{ text: string; range: Range; agent: string; session: string } | null>(null);
  const [place, setPlace] = useState<{ left: number; top: number } | null>(null);
  const button = useRef<HTMLButtonElement>(null);
  const selecting = useRef(false);
  const dismissed = useRef(false);
  const hold = useRef(onHold);
  hold.current = onHold;
  useEffect(() => { if (dialog) setPicked(null); }, [dialog]);

  useEffect(() => {
    const read = () => {
      if (selecting.current || dismissed.current || getState().dialog || !root.current) return;
      const found = responseSelection(root.current, window.getSelection());
      setPlace(null);
      hold.current(!!found);
      if (!found) { setPicked(null); return; }
      const { agent, session } = getState();
      setPicked({ ...found, agent, session });
    };
    const down = (e: PointerEvent) => {
      if (button.current?.contains(e.target as Node)) return;
      dismissed.current = false;
      setPicked(null);
      // On the thread's own scroll bar the pointer selects nothing, and its
      // release may never be told: nothing is held for it.
      if (e.target === root.current) return;
      selecting.current = true;
      // A reply that is still being written must not move under the pointer.
      if (root.current?.contains(e.target as Node)) hold.current(true);
    };
    const up = () => { selecting.current = false; read(); };
    const key = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && button.current) {
        e.preventDefault();
        dismissed.current = true;
        setPicked(null);
        window.getSelection()?.removeAllRanges();
        hold.current(false);
      } else if (e.shiftKey && e.key.startsWith('Arrow')) dismissed.current = false;
    };
    const blur = () => setPicked(null);
    // Back from another program the words are still selected: the button comes back with them.
    const focus = () => { selecting.current = false; read(); };
    document.addEventListener('selectionchange', read);
    document.addEventListener('pointerdown', down);
    document.addEventListener('pointerup', up);
    document.addEventListener('pointercancel', up);
    document.addEventListener('keydown', key, true);
    window.addEventListener('blur', blur);
    window.addEventListener('focus', focus);
    return () => {
      document.removeEventListener('selectionchange', read);
      document.removeEventListener('pointerdown', down);
      document.removeEventListener('pointerup', up);
      document.removeEventListener('pointercancel', up);
      document.removeEventListener('keydown', key, true);
      window.removeEventListener('blur', blur);
      window.removeEventListener('focus', focus);
    };
  }, [root]);

  useLayoutEffect(() => {
    if (!picked) return;
    const position = () => {
      const host = root.current;
      const b = button.current;
      if (!host || !b || !host.contains(picked.range.commonAncestorContainer)) { setPicked(null); return; }
      const r = picked.range.getBoundingClientRect();
      const bounds = host.getBoundingClientRect();
      if (!r.height || r.bottom < bounds.top || r.top > bounds.bottom) { setPlace(null); return; }
      const left = Math.max(bounds.left + 4, Math.min(r.left, bounds.right - b.offsetWidth - 4, window.innerWidth - b.offsetWidth - 8));
      const top = r.top - b.offsetHeight - 6 >= bounds.top ? r.top - b.offsetHeight - 6 : Math.min(r.bottom + 6, bounds.bottom - b.offsetHeight - 4);
      setPlace({ left, top });
    };
    position();
    window.addEventListener('resize', position);
    root.current?.addEventListener('scroll', position);
    const host = root.current;
    const watch = new ResizeObserver(position);
    if (host) watch.observe(host);
    return () => { watch.disconnect(); window.removeEventListener('resize', position); host?.removeEventListener('scroll', position); };
  }, [picked, root]);

  if (!picked || dialog) return null;
  const quote = () => {
    const s = getState();
    if (s.agent !== picked.agent || s.session !== picked.session || s.dialog) { setPicked(null); return; }
    const key = chatKey(picked.agent, picked.session);
    const draft = s.drafts[key] ?? emptyDraft;
    setDraft(key, { ...draft, text: appendQuote(draft.text, picked.text) });
    dismissed.current = true;
    setPicked(null);
    window.getSelection()?.removeAllRanges();
    onHold(false);
    focusComposer();
  };
  return (
    <button
      ref={button} type="button" className="quote-selection" data-action="quote-selection" title={t('quoteSelection')} aria-label={t('quoteSelection')}
      style={{ left: place?.left ?? 0, top: place?.top ?? 0, visibility: place ? 'visible' : 'hidden' }}
      onPointerDown={(e) => e.preventDefault()} onClick={quote}
    >
      {t('quoteSelection')}
    </button>
  );
}
