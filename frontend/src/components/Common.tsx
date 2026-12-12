import { useEffect, useLayoutEffect, useRef, useState, type KeyboardEvent as KeyEvent, type MouseEvent, type ReactNode } from 'react';
import { agentOf, dismissToast, useStore, useT } from '../store';
import { fixedName, shownName } from '../names';
import { IconAlert, IconChevron, IconX } from '../icons';

export interface MenuItem {
  label: string;
  hint?: string;
  title?: string;
  icon?: ReactNode;
  danger?: boolean;
  checked?: boolean;
  disabled?: boolean;
  heading?: boolean; // a group title, not a choice
  divider?: boolean; // a line between groups, not a choice
  /** A menu of its own, opened beside this one when the item is pointed at or clicked. */
  submenu?: MenuItem[];
  /** Names the item in the page (data-item), for the smoke runs. */
  name?: string;
  onSelect?: () => void;
}

/** The items of a menu: choices, group titles and lines. */
function MenuItems(props: {
  items: MenuItem[];
  pick: (item: MenuItem) => void;
  sub?: number | null;
  point?: (i: number, item: HTMLElement) => void;
  toggle?: (i: number, e: MouseEvent<HTMLButtonElement>) => void;
}) {
  return props.items.map((item, i) => {
    if (item.divider) return <div key={i} className="menu-divider" role="separator" />;
    if (item.heading) return <div key={i} className="menu-heading">{item.label}</div>;
    const nested = !!item.submenu && !!props.toggle;
    return (
      <button
        key={i} type="button" role="menuitem" disabled={item.disabled} data-item={item.name} title={item.title}
        aria-haspopup={nested ? 'menu' : undefined} aria-expanded={nested ? props.sub === i : undefined}
        className={`menu-item${item.danger ? ' danger' : ''}${item.checked ? ' checked' : ''}${nested ? ' has-sub' : ''}${nested && props.sub === i ? ' open' : ''}`}
        onMouseEnter={(e) => props.point?.(i, e.currentTarget)}
        onClick={(e) => (nested ? props.toggle!(i, e) : props.pick(item))}
      >
        {item.icon && <span className="menu-icon">{item.icon}</span>}
        <span className="menu-label">{item.label}</span>
        {item.hint && <span className="menu-hint">{item.hint}</span>}
        {nested && <span className="menu-arrow"><IconChevron size={13} /></span>}
      </button>
    );
  });
}

/**
 * A menu opened from an item of another: beside it, on the side with room,
 * its first choice level with the item.
 */
function SubMenu(props: { items: MenuItem[]; anchor: HTMLElement; focus: boolean; pick: (item: MenuItem) => void; reached: () => void }) {
  const [place, setPlace] = useState<{ left: number; top: number } | null>(null);
  const list = useRef<HTMLDivElement>(null);
  const { anchor, focus } = props;

  useLayoutEffect(() => {
    if (!list.current) return;
    const a = anchor.getBoundingClientRect();
    const parent = anchor.closest('.menu')?.getBoundingClientRect() ?? a;
    const m = list.current.getBoundingClientRect();
    let left = parent.right + 4;
    if (left + m.width > window.innerWidth - 8) left = Math.max(8, parent.left - m.width - 4);
    const top = Math.max(8, Math.min(a.top - 5, window.innerHeight - m.height - 8));
    setPlace({ left, top });
  }, [anchor, props.items.length]);

  // Opened from the keyboard: its first choice takes the focus.
  useEffect(() => {
    if (place && focus) list.current?.querySelector<HTMLButtonElement>('.menu-item:not(:disabled)')?.focus();
  }, [place, focus]);

  return (
    <div
      ref={list} className="menu sub" role="menu" onMouseEnter={props.reached}
      style={{ left: place?.left ?? 0, top: place?.top ?? 0, visibility: place ? 'visible' : 'hidden' }}
    >
      <MenuItems items={props.items} pick={props.pick} />
    </div>
  );
}

/**
 * A button that opens a small menu. The menu is fixed to the window so a
 * scrolling parent cannot clip it. An item with a submenu opens it beside the
 * menu, as a desktop menu does.
 */
export function Menu(props: {
  items: MenuItem[];
  children: ReactNode;
  className?: string;
  title?: string;
  align?: 'left' | 'right';
  up?: boolean;
  disabled?: boolean;
  /** data-* attributes of the button. */
  data?: Record<`data-${string}`, string>;
}) {
  const [open, setOpen] = useState(false);
  const [place, setPlace] = useState<{ left: number; top: number; maxHeight?: number } | null>(null);
  const [sub, setSub] = useState<{ index: number; anchor: HTMLElement; focus: boolean } | null>(null);
  const button = useRef<HTMLButtonElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const later = useRef(0);
  const shown = useRef(sub); // the submenu as the handlers below see it
  shown.current = sub;

  useLayoutEffect(() => {
    if (!open || !button.current || !list.current) return;
    const b = button.current.getBoundingClientRect();
    const roomAbove = Math.max(120, Math.floor(b.top - 14));
    const roomBelow = Math.max(120, Math.floor(window.innerHeight - b.bottom - 14));
    const naturalHeight = list.current.scrollHeight + 2;
    const openUp = props.up ? roomAbove >= Math.min(naturalHeight, roomBelow) : naturalHeight > roomBelow && roomAbove > roomBelow;
    const maxHeight = openUp ? roomAbove : roomBelow;
    const height = Math.min(naturalHeight, maxHeight);
    const m = list.current.getBoundingClientRect();
    let left = props.align === 'right' ? b.right - m.width : b.left;
    left = Math.max(8, Math.min(left, window.innerWidth - m.width - 8));
    const top = openUp ? Math.max(8, b.top - height - 6) : Math.min(b.bottom + 6, window.innerHeight - height - 8);
    setPlace({ left, top, maxHeight });
  }, [open, props.align, props.up, props.items.length]);

  const close = () => {
    window.clearTimeout(later.current);
    setOpen(false);
    setSub(null);
  };

  useEffect(() => {
    if (!open) return;
    const away = (e: Event) => {
      if (e instanceof KeyboardEvent) {
        if (e.key !== 'Escape') return;
        // Escape closes an open submenu first, and gives the focus back to its item.
        const open = shown.current;
        if (open) {
          window.clearTimeout(later.current);
          setSub(null);
          open.anchor.focus();
        } else close();
        return;
      }
      // The submenu is inside the menu's element, so a click in it is a click in the menu.
      if (!list.current?.contains(e.target as Node) && !button.current?.contains(e.target as Node)) close();
    };
    document.addEventListener('mousedown', away);
    document.addEventListener('keydown', away);
    window.addEventListener('resize', close);
    window.addEventListener('blur', close);
    return () => {
      document.removeEventListener('mousedown', away);
      document.removeEventListener('keydown', away);
      window.removeEventListener('resize', close);
      window.removeEventListener('blur', close);
    };
  }, [open]); // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => () => window.clearTimeout(later.current), []);

  const pick = (item: MenuItem) => {
    close();
    item.onSelect?.();
  };
  // Pointing at another item closes an open submenu after a moment, so that
  // the pointer can cross an item on its way into the submenu.
  const point = (i: number, anchor: HTMLElement) => {
    window.clearTimeout(later.current);
    if (sub?.index === i) return;
    const next = props.items[i].submenu ? { index: i, anchor, focus: false } : null;
    if (!sub) setSub(next);
    else later.current = window.setTimeout(() => setSub(next), 200);
  };
  const toggle = (i: number, e: MouseEvent<HTMLButtonElement>) => {
    window.clearTimeout(later.current);
    // A click from the keyboard (Enter, Space) has no pointer behind it, and
    // opens or closes the submenu. Pointing has opened it already: a click
    // with the pointer keeps it open.
    const keys = e.detail === 0;
    if (keys && sub?.index === i) setSub(null);
    else if (sub?.index !== i) setSub({ index: i, anchor: e.currentTarget, focus: keys });
  };

  const opened = sub ? props.items[sub.index]?.submenu : undefined;
  return (
    <>
      <button
        ref={button} type="button" className={props.className} title={props.title} disabled={props.disabled}
        aria-haspopup="menu" aria-expanded={open} {...props.data}
        onClick={(e) => {
          e.stopPropagation();
          setPlace(null);
          if (open) close();
          else setOpen(true);
        }}
      >
        {props.children}
      </button>
      {open && (
        <div
          ref={list} className="menu" role="menu"
          style={{ left: place?.left ?? 0, top: place?.top ?? 0, maxHeight: place?.maxHeight, visibility: place ? 'visible' : 'hidden' }}
          onClick={(e) => e.stopPropagation()}
          onScroll={() => setSub(null)}
        >
          <MenuItems items={props.items} pick={pick} sub={sub?.index ?? null} point={point} toggle={toggle} />
          {sub && opened && (
            <SubMenu
              key={sub.index} items={opened} anchor={sub.anchor} focus={sub.focus} pick={pick}
              reached={() => window.clearTimeout(later.current)}
            />
          )}
        </div>
      )}
    </>
  );
}

/** A menu to open where the pointer is, and what it offers. */
export interface MenuAt {
  x: number;
  y: number;
  items: MenuItem[];
}

/**
 * A menu opened where the pointer is, as a right click opens one. A click
 * beside it, Escape, a scroll of what it was opened on, and the window losing
 * the focus close it. A scroll elsewhere (a reply being written in the
 * conversation) leaves it.
 */
export function PointMenu({ at, onClose }: { at: MenuAt; onClose: () => void }) {
  const [place, setPlace] = useState<{ left: number; top: number } | null>(null);
  const list = useRef<HTMLDivElement>(null);
  // What is under the pointer: the menu goes with it when it scrolls away.
  const under = useRef<Element | null>(null);
  const close = useRef(onClose);
  close.current = onClose;

  useLayoutEffect(() => {
    if (!list.current) return;
    const found = document.elementFromPoint(at.x, at.y);
    if (!found || !list.current.contains(found)) under.current = found;
    const m = list.current.getBoundingClientRect();
    setPlace({
      left: Math.max(8, Math.min(at.x, window.innerWidth - m.width - 8)),
      top: Math.max(8, Math.min(at.y, window.innerHeight - m.height - 8)),
    });
  }, [at]);

  useEffect(() => {
    const done = () => close.current();
    const away = (e: Event) => {
      if (e instanceof KeyboardEvent) {
        if (e.key === 'Escape') done();
      } else if (e.type === 'scroll') {
        const moved = e.target as Node;
        if (!under.current || moved.contains(under.current)) done();
      } else if (!list.current?.contains(e.target as Node)) done();
    };
    document.addEventListener('mousedown', away);
    document.addEventListener('keydown', away);
    document.addEventListener('scroll', away, true);
    window.addEventListener('resize', done);
    window.addEventListener('blur', done);
    return () => {
      document.removeEventListener('mousedown', away);
      document.removeEventListener('keydown', away);
      document.removeEventListener('scroll', away, true);
      window.removeEventListener('resize', done);
      window.removeEventListener('blur', done);
    };
  }, []);

  const pick = (item: MenuItem) => {
    onClose();
    item.onSelect?.();
  };
  return (
    <div
      ref={list} className="menu" role="menu" data-menu="point"
      style={{ left: place?.left ?? 0, top: place?.top ?? 0, visibility: place ? 'visible' : 'hidden' }}
      onContextMenu={(e) => e.preventDefault()}
    >
      <MenuItems items={at.items} pick={pick} />
    </div>
  );
}

/**
 * Text that can run long, such as what a skill is for, kept to two lines.
 * When it is cut, a click (or Enter or Space) shows all of it and another
 * puts it back; text that fits is plain text. lead, such as the skill's
 * name, goes in front of it on the first line and counts toward the two.
 */
export function Clamp({ text, lead }: { text: string; lead?: ReactNode }) {
  const box = useRef<HTMLSpanElement>(null);
  const [openFor, setOpenFor] = useState<string | null>(null); // the text that was opened: other text starts closed
  const [cut, setCut] = useState(false);
  const open = openFor === text;

  // Whether the text is cut changes with the width it is given, so it is
  // measured again when that changes; it can be told only while closed.
  useLayoutEffect(() => {
    const el = box.current;
    if (!el || open) return;
    const measure = () => setCut(el.scrollHeight > el.clientHeight + 1);
    measure();
    const watch = new ResizeObserver(measure);
    watch.observe(el);
    return () => watch.disconnect();
  }, [text, open]);

  const toggle = () => setOpenFor(open ? null : text);
  const can = cut || open;
  return (
    <span
      ref={box} className={`clamp${open ? ' open' : ''}${can ? ' can-open' : ''}`}
      {...(can && {
        role: 'button', tabIndex: 0, 'aria-expanded': open,
        onClick: () => {
          // Letting go after picking out some of the text is not a click on it.
          const picked = window.getSelection();
          if (picked && !picked.isCollapsed && (box.current?.contains(picked.anchorNode) || box.current?.contains(picked.focusNode))) return;
          toggle();
        },
        onKeyDown: (e: KeyEvent) => {
          if (e.key === 'Enter' || e.key === ' ') {
            e.preventDefault();
            if (!e.repeat) toggle(); // held down, it would open and shut again and again
          }
        },
      })}
    >
      {lead}{lead && ' '}{text}
    </span>
  );
}

/** A dialog over the page. Escape and a click on the backdrop close it unless it is busy. */
export function Modal(props: { title: string; onClose: () => void; busy?: boolean; wide?: boolean; className?: string; children: ReactNode; footer?: ReactNode }) {
  const box = useRef<HTMLDivElement>(null);
  const { onClose, busy } = props;

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !busy) onClose();
    };
    document.addEventListener('keydown', onKey);
    return () => document.removeEventListener('keydown', onKey);
  }, [onClose, busy]);

  useEffect(() => {
    const first = box.current?.querySelector<HTMLElement>('[data-autofocus], input:not([type=radio]):not([type=checkbox]), select, textarea');
    (first ?? box.current)?.focus();
  }, []);

  return (
    <div className="overlay" onMouseDown={(e) => e.target === e.currentTarget && !busy && onClose()}>
      <div className="overlay-drag" />
      <div ref={box} className={`modal${props.wide ? ' wide' : ''}${props.className ? ` ${props.className}` : ''}`} role="dialog" aria-modal="true" aria-label={props.title} tabIndex={-1}>
        <div className="modal-head">
          <h2>{props.title}</h2>
          <button type="button" className="icon-btn" onClick={onClose} disabled={busy} aria-label="Close"><IconX /></button>
        </div>
        <div className="modal-body">{props.children}</div>
        {props.footer && <div className="modal-foot">{props.footer}</div>}
      </div>
    </div>
  );
}

/** A download's size, as people say it. */
export function megabytes(bytes: number) {
  const mb = bytes / (1 << 20);
  return `${mb >= 10 ? Math.round(mb) : Math.max(0.1, Math.round(mb * 10) / 10)} MB`;
}

export function Toasts() {
  const toasts = useStore((s) => s.toasts);
  return (
    <div className="toasts" aria-live="polite">
      {toasts.map((toast) => (
        <div key={toast.id} className={`toast ${toast.kind}`}>
          {toast.kind === 'error' && <IconAlert size={16} />}
          <span>{toast.text}</span>
          <button type="button" className="icon-btn sm" onClick={() => dismissToast(toast.id)} aria-label="Dismiss"><IconX size={14} /></button>
        </div>
      ))}
    </div>
  );
}

export function Spinner({ size = 14 }: { size?: number }) {
  return <span className="spinner" style={{ width: size, height: size }} aria-hidden="true" />;
}

/** A list of a view (Apps, Tasks) that could not be loaded, and a way to try again. */
export function Problem({ text, retry }: { text: string; retry: () => void }) {
  const t = useT();
  return (
    <div className="callout error selectable page-callout">
      <IconAlert size={16} />
      <div>
        {text}
        <div className="callout-note"><button type="button" className="link-btn" onClick={retry}>{t('retry')}</button></div>
      </div>
    </div>
  );
}

/** Brings what was picked in a view's list into view on the page. */
export function useShown(picked: boolean) {
  const ref = useRef<HTMLElement>(null);
  useEffect(() => {
    if (picked) ref.current?.scrollIntoView({ block: 'nearest', behavior: 'smooth' });
  }, [picked]);
  return ref;
}

export { copyText } from '../clipboard';

/**
 * An assistant as the member calls it, with its fixed name beside it in muted
 * text when that differs: for where which assistant it is matters.
 */
export function AgentShown({ name }: { name: string }) {
  const agent = useStore((s) => agentOf(s, name));
  if (!agent || !fixedName(agent)) return <>{agent ? shownName(agent) : name}</>;
  return <>{shownName(agent)} <span className="muted">{agent.name}</span></>;
}
