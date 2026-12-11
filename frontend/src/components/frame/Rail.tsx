import type { ReactNode } from 'react';
import { chatKey, mainOf, mainShown, openAssistants, openDialog, openMain, setView, shownOf, togglePane, useStore, useT, type View } from '../../store';
import { IconChat, IconClock, IconDownload, IconGrid, IconPlug, IconSettings, IconSidebar, IconSparkles } from '../../icons';

/**
 * The first column: what the window shows. Picking the view that is already
 * open folds the list column away, and picking it again brings it back. Apps
 * are the EFP Portal's: they are offered to a member who signed in.
 * Scheduled conversations run on this computer and are there for everyone.
 * As on the Portal, what one works with is at the top, and the connectors sit
 * at the foot with the settings. Help (keys and commands) is in the settings
 * and behind /help.
 *
 * A member who made one of their assistants the main one has it above the
 * others: its one conversation, with a mark when it waits for them or has
 * said something they have not read. The Agents view under it is as it was.
 */
export function Rail() {
  const t = useT();
  const view = useStore((s) => s.view);
  const pane = useStore((s) => s.pane);
  const update = useStore((s) => s.update);
  const member = useStore((s) => s.tools?.signedIn === true);
  const main = useStore((s) => mainOf(s)?.name ?? '');
  const mainCalled = useStore((s) => shownOf(s, mainOf(s)?.name ?? ''));
  const mainOpen = useStore((s) => mainShown(s) !== '');
  // The main assistant is the one selected, in whatever view: the Agents view opens another.
  const mainPicked = useStore((s) => !!s.agent && mainOf(s)?.name === s.agent);
  const mainMark = useStore((s) => {
    const m = mainOf(s);
    if (!m || !m.mainSession) return '';
    const key = chatKey(m.name, m.mainSession);
    const chat = s.chats[key];
    if (chat && (chat.questions.length > 0 || chat.permissions.length > 0)) return 'waiting';
    return s.unread[key] ? 'unread' : '';
  });

  const item = (id: View, icon: ReactNode, label: string) => {
    const on = view === id && !(id === 'agents' && mainOpen);
    const open = () => (id === 'agents' && mainPicked ? openAssistants() : setView(id));
    return (
      <button
        type="button" data-nav={id} className={`rail-btn${on ? ' on' : ''}`} title={label} aria-label={label}
        aria-pressed={on} onClick={() => (on ? togglePane() : open())}
      >
        {icon}
      </button>
    );
  };

  return (
    <nav className="rail">
      <div className="rail-top">
        <button type="button" data-nav="pane" className="rail-btn" title={t(pane ? 'collapse' : 'expand')} aria-label={t(pane ? 'collapse' : 'expand')} onClick={togglePane}>
          <IconSidebar size={18} />
        </button>
      </div>
      {main && (
        <button
          type="button" data-nav="main" className={`rail-btn marked${mainOpen ? ' on' : ''}`} title={`${t('mainAssistant')}: ${mainCalled}`}
          aria-label={t('mainAssistant')} aria-pressed={mainOpen} onClick={() => (mainOpen ? togglePane() : openMain())}
        >
          <IconSparkles size={18} />
          {mainMark && <span className={`rail-dot ${mainMark}`} title={t(mainMark === 'waiting' ? 'needsYou' : 'unreadReply')} />}
        </button>
      )}
      {item('agents', <IconChat size={18} />, t('agents'))}
      {member && item('apps', <IconGrid size={18} />, t('apps'))}
      {item('schedules', <IconClock size={18} />, t('schedules'))}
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
      <button type="button" data-nav="settings" className="rail-btn" title={t('settings')} aria-label={t('settings')} onClick={() => openDialog({ kind: 'settings' })}>
        <IconSettings size={18} />
      </button>
    </nav>
  );
}
