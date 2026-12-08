import { useEffect, useState } from 'react';
import { appWindow } from '../../api';
import { isMac } from '../../platform';
import { useT } from '../../store';

/**
 * The window's three buttons, drawn by the page in its top right corner the
 * way Windows draws them. The window has no title bar of its own: the top row
 * of the page (the sidebar's head and the top bar) is what it is moved by, and
 * a double click there maximises, as on a title bar.
 *
 * On a Mac the window keeps the system's title bar and buttons, and nothing
 * is drawn here.
 */
export function WindowControls() {
  const t = useT();
  const [maximized, setMaximized] = useState(false);

  useEffect(() => {
    if (isMac) return undefined;
    const sync = () => void appWindow.isMaximized().then(setMaximized).catch(() => undefined);
    const onDoubleClick = (e: MouseEvent) => {
      const handle = e.target instanceof Element && getComputedStyle(e.target).getPropertyValue('--wails-draggable').trim() === 'drag';
      if (handle) appWindow.toggleMaximize();
    };
    sync();
    window.addEventListener('resize', sync);
    window.addEventListener('dblclick', onDoubleClick);
    return () => {
      window.removeEventListener('resize', sync);
      window.removeEventListener('dblclick', onDoubleClick);
    };
  }, []);

  if (isMac) return null;
  return (
    <>
    <ResizeEdges maximized={maximized} />
    <div className="window-controls">
      <button type="button" tabIndex={-1} title={t('minimize')} onClick={appWindow.minimize}>
        <svg width="10" height="10" viewBox="0 0 10 10" aria-hidden="true"><path d="M0 5.5h10" stroke="currentColor" fill="none" /></svg>
      </button>
      <button type="button" tabIndex={-1} title={maximized ? t('restore') : t('maximize')} onClick={appWindow.toggleMaximize}>
        <svg width="10" height="10" viewBox="0 0 10 10" aria-hidden="true">
          {maximized
            ? <path d="M2.5 2.5v-2h7v7h-2M.5 2.5h7v7h-7z" stroke="currentColor" fill="none" />
            : <path d="M.5.5h9v9h-9z" stroke="currentColor" fill="none" />}
        </svg>
      </button>
      <button type="button" tabIndex={-1} className="close" title={t('closeWindow')} onClick={appWindow.close}>
        <svg width="10" height="10" viewBox="0 0 10 10" aria-hidden="true"><path d="M0 0l10 10M10 0 0 10" stroke="currentColor" fill="none" /></svg>
      </button>
    </div>
    </>
  );
}

type WailsFlags = { enableResize?: boolean; borderThickness?: number };

/**
 * Strips along the right and bottom edges, over everything in the page. The
 * window has no frame: it is resized by this page, which watches for the
 * pointer within a few pixels of an edge (Wails's runtime). A frame of another
 * page lying against an edge (an app in the App tab, the Mobile tab's
 * Inspector, a page in Preview) would take the pointer there, and the edge
 * would neither show the resize cursor nor resize. The strips keep those
 * pixels this page's own. Nothing lies against the top and left edges but the
 * page itself; a maximised window is not resized from its edges.
 */
function ResizeEdges({ maximized }: { maximized: boolean }) {
  const flags = (window as { wails?: { flags?: WailsFlags } }).wails?.flags;
  if (!flags?.enableResize || maximized) return null;
  // As wide as Wails's own edge, no wider: a scrollbar against the edge keeps
  // the rest of its width.
  const size = flags.borderThickness ?? 6;
  return (
    <>
      <div className="resize-edge right" style={{ width: size }} aria-hidden="true" />
      <div className="resize-edge bottom" style={{ height: size }} aria-hidden="true" />
    </>
  );
}
