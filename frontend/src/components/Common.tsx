import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react';
import { dismissToast, useStore } from '../store';
import { IconAlert, IconX } from '../icons';

export interface MenuItem {
  label: string;
  hint?: string;
  icon?: ReactNode;
  danger?: boolean;
  checked?: boolean;
  disabled?: boolean;
  heading?: boolean; // a group title, not a choice
  onSelect?: () => void;
}

/** A button that opens a small menu. The menu is fixed to the window so a scrolling parent cannot clip it. */
export function Menu(props: {
  items: MenuItem[];
  children: ReactNode;
  className?: string;
  title?: string;
  align?: 'left' | 'right';
  up?: boolean;
  disabled?: boolean;
}) {
  const [open, setOpen] = useState(false);
  const [place, setPlace] = useState<{ left: number; top: number } | null>(null);
  const button = useRef<HTMLButtonElement>(null);
  const list = useRef<HTMLDivElement>(null);

  useLayoutEffect(() => {
    if (!open || !button.current || !list.current) return;
    const b = button.current.getBoundingClientRect();
    const m = list.current.getBoundingClientRect();
    let left = props.align === 'right' ? b.right - m.width : b.left;
    left = Math.max(8, Math.min(left, window.innerWidth - m.width - 8));
    let top = props.up ? b.top - m.height - 6 : b.bottom + 6;
    if (top + m.height > window.innerHeight - 8) top = Math.max(8, b.top - m.height - 6);
    if (top < 8) top = Math.min(b.bottom + 6, window.innerHeight - m.height - 8);
    setPlace({ left, top });
  }, [open, props.align, props.up, props.items.length]);

  useEffect(() => {
    if (!open) return;
    const close = (e: Event) => {
      if (e instanceof KeyboardEvent ? e.key === 'Escape' : !list.current?.contains(e.target as Node) && !button.current?.contains(e.target as Node)) {
        setOpen(false);
      }
    };
    const shut = () => setOpen(false);
    document.addEventListener('mousedown', close);
    document.addEventListener('keydown', close);
    window.addEventListener('resize', shut);
    window.addEventListener('blur', shut);
    return () => {
      document.removeEventListener('mousedown', close);
      document.removeEventListener('keydown', close);
      window.removeEventListener('resize', shut);
      window.removeEventListener('blur', shut);
    };
  }, [open]);

  return (
    <>
      <button
        ref={button} type="button" className={props.className} title={props.title} disabled={props.disabled}
        aria-haspopup="menu" aria-expanded={open}
        onClick={(e) => {
          e.stopPropagation();
          setPlace(null);
          setOpen(!open);
        }}
      >
        {props.children}
      </button>
      {open && (
        <div
          ref={list} className="menu" role="menu"
          style={{ left: place?.left ?? 0, top: place?.top ?? 0, visibility: place ? 'visible' : 'hidden' }}
          onClick={(e) => e.stopPropagation()}
        >
          {props.items.map((item, i) =>
            item.heading ? (
              <div key={i} className="menu-heading">{item.label}</div>
            ) : (
              <button
                key={i} type="button" role="menuitem" disabled={item.disabled}
                className={`menu-item${item.danger ? ' danger' : ''}${item.checked ? ' checked' : ''}`}
                onClick={() => {
                  setOpen(false);
                  item.onSelect?.();
                }}
              >
                {item.icon && <span className="menu-icon">{item.icon}</span>}
                <span className="menu-label">{item.label}</span>
                {item.hint && <span className="menu-hint">{item.hint}</span>}
              </button>
            ),
          )}
        </div>
      )}
    </>
  );
}

/** A dialog over the page. Escape and a click on the backdrop close it unless it is busy. */
export function Modal(props: { title: string; onClose: () => void; busy?: boolean; wide?: boolean; children: ReactNode; footer?: ReactNode }) {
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
      <div ref={box} className={`modal${props.wide ? ' wide' : ''}`} role="dialog" aria-modal="true" aria-label={props.title} tabIndex={-1}>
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

export async function copyText(text: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch {
    const area = document.createElement('textarea');
    area.value = text;
    area.style.position = 'fixed';
    area.style.opacity = '0';
    document.body.appendChild(area);
    area.select();
    const ok = document.execCommand('copy');
    area.remove();
    return ok;
  }
}
