import { useEffect, useState, type CSSProperties, type ReactNode } from 'react';
import { useStore, useT } from '../../store';

const WIDTH_KEY = 'spark.paneWidth';
const MIN = 180;
const MAX = 480;

function keptWidth() {
  const n = Number(localStorage.getItem(WIDTH_KEY));
  return n >= MIN && n <= MAX ? n : null;
}

/** Keep the preferred list width when a narrower window or the side panel temporarily takes room. */
export function Columns({ children }: { children: ReactNode }) {
  const t = useT();
  const pane = useStore((s) => s.pane);
  const panel = useStore((s) => s.view === 'agents' && !!s.panel);
  const [viewport, setViewport] = useState(window.innerWidth);
  const [preferred, setPreferred] = useState(keptWidth);
  const [drag, setDrag] = useState<{ id: number; x: number; start: number; width: number } | null>(null);
  const dragging = !!drag;
  // Leave the rail and enough room for the chat, including the panel's 300px beside a 320px chat.
  const max = Math.max(MIN, Math.min(MAX, viewport - 48 - (panel ? 620 : 520)));
  const clamp = (n: number) => Math.min(max, Math.max(MIN, Math.round(n)));
  const width = clamp(drag?.width ?? preferred ?? (viewport <= 760 ? 200 : 224));

  useEffect(() => {
    const resize = () => setViewport(window.innerWidth);
    window.addEventListener('resize', resize);
    return () => window.removeEventListener('resize', resize);
  }, []);

  useEffect(() => {
    if (!dragging) return;
    // Hiding the list with the keyboard removes the handle before it can receive pointerup.
    if (!pane) {
      setDrag(null);
      return;
    }
    // As with the panel, keep embedded pages from taking the pointer.
    const cancel = () => setDrag(null);
    document.body.classList.add('resizing');
    window.addEventListener('blur', cancel);
    return () => {
      document.body.classList.remove('resizing');
      window.removeEventListener('blur', cancel);
    };
  }, [dragging, pane]);

  const save = (n: number | null) => {
    setPreferred(n);
    if (n === null) localStorage.removeItem(WIDTH_KEY);
    else localStorage.setItem(WIDTH_KEY, String(n));
  };
  const hint = t('paneResize');
  return (
    <div className={`app${pane ? '' : ' no-pane'}${dragging ? ' sizing' : ''}`} style={{ '--pane': `${width}px` } as CSSProperties}>
      {children}
      {pane && (
        <div
          className="pane-resize" role="separator" tabIndex={0} aria-label={hint} title={hint}
          aria-orientation="vertical" aria-valuemin={MIN} aria-valuemax={max} aria-valuenow={width}
          onPointerDown={(e) => {
            if (!e.isPrimary || e.button !== 0) return;
            e.preventDefault();
            e.currentTarget.setPointerCapture(e.pointerId);
            setDrag({ id: e.pointerId, x: e.clientX, start: width, width });
          }}
          onPointerMove={(e) => {
            if (drag?.id === e.pointerId) setDrag({ ...drag, width: clamp(drag.start + e.clientX - drag.x) });
          }}
          onPointerUp={(e) => {
            if (drag?.id !== e.pointerId) return;
            const next = clamp(drag.start + e.clientX - drag.x);
            if (next !== drag.start) save(next);
            setDrag(null);
          }}
          onLostPointerCapture={(e) => {
            if (drag?.id === e.pointerId) setDrag(null);
          }}
          onDoubleClick={() => save(null)}
          onKeyDown={(e) => {
            if (e.key === 'ArrowLeft') save(clamp(width - 12));
            else if (e.key === 'ArrowRight') save(clamp(width + 12));
            else if (e.key === 'Home') save(MIN);
            else if (e.key === 'End') save(max);
            else if (e.key === 'Enter') save(null);
            else return;
            e.preventDefault();
          }}
        />
      )}
    </div>
  );
}
