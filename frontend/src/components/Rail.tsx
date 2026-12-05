import type { ReactNode } from 'react';
import { openDialog, setView, togglePane, useStore, useT, type View } from '../store';
import { IconChat, IconDownload, IconGrid, IconHelp, IconList, IconPlug, IconSettings, IconSidebar } from '../icons';

/**
 * The first column: what the window shows. Picking the view that is already
 * open folds the list column away, and picking it again brings it back. Apps
 * and tasks are the EFP Portal's: they are offered to a member who signed in.
 * As on the Portal, what one works with is at the top, and the connectors sit
 * at the foot with the settings.
 */
export function Rail() {
  const t = useT();
  const view = useStore((s) => s.view);
  const pane = useStore((s) => s.pane);
  const update = useStore((s) => s.update);
  const member = useStore((s) => s.tools?.signedIn === true);

  const item = (id: View, icon: ReactNode, label: string) => (
    <button
      type="button" data-nav={id} className={`rail-btn${view === id ? ' on' : ''}`} title={label} aria-label={label}
      aria-pressed={view === id} onClick={() => (view === id ? togglePane() : setView(id))}
    >
      {icon}
    </button>
  );

  return (
    <nav className="rail">
      <div className="rail-top">
        <button type="button" data-nav="pane" className="rail-btn" title={t(pane ? 'collapse' : 'expand')} aria-label={t(pane ? 'collapse' : 'expand')} onClick={togglePane}>
          <IconSidebar size={18} />
        </button>
      </div>
      {item('agents', <IconChat size={18} />, t('agents'))}
      {member && item('apps', <IconGrid size={18} />, t('apps'))}
      {member && item('tasks', <IconList size={18} />, t('tasks'))}
      <span className="grow" />
      {item('connectors', <IconPlug size={18} />, t('connectors'))}
      {update && (update.available || update.required) && (
        <button
          type="button" data-nav="update" className={`rail-btn update${update.required ? ' must' : ''}`}
          title={t('updateNav')} aria-label={t('updateNav')} onClick={() => openDialog({ kind: 'update' })}
        >
          <IconDownload size={18} />
          <span className="rail-dot" />
        </button>
      )}
      <button type="button" data-nav="help" className="rail-btn" title={t('help')} aria-label={t('help')} onClick={() => openDialog({ kind: 'help' })}>
        <IconHelp size={18} />
      </button>
      <button type="button" data-nav="settings" className="rail-btn" title={t('settings')} aria-label={t('settings')} onClick={() => openDialog({ kind: 'settings' })}>
        <IconSettings size={18} />
      </button>
    </nav>
  );
}
