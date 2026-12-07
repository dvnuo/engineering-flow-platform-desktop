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
  );
}
