import { useEffect, useState } from 'react';
import { appWindow, errorText, onFileDrop } from './api';
import {
  attachDropped, boot, getState, newChat, openDialog, sessionTitle, setDragging, setView, togglePane, useStore, useT, windowFocused,
} from './store';
import { isMac } from './platform';
import { Mark } from './brand';
import { Rail } from './components/Rail';
import { AgentsPane } from './components/Sidebar';
import { ConnectorsPane, ConnectorsView } from './components/Connectors';
import { AppsPane, AppsView, TasksPane, TasksView } from './components/Portal';
import { ChatView, Header } from './components/Chat';
import { DialogHost, Welcome } from './components/Dialogs';
import { Toasts } from './components/Common';
import { WindowControls } from './components/Window';

/**
 * Three columns, as in the EFP Portal: a rail that picks the view, the list
 * of that view, and the page the list opens.
 */
export default function App() {
  const booted = useStore((s) => s.booted);
  const env = useStore((s) => s.env);
  const pane = useStore((s) => s.pane);
  const view = useStore((s) => s.view);
  const single = useStore((s) => s.single !== null);
  const [error, setError] = useState('');

  useEffect(() => {
    boot().catch((e) => setError(errorText(e)));
  }, []);

  // Files dropped anywhere on the window go to the message being written;
  // while they are dragged over it, the conversation says so.
  useEffect(() => {
    onFileDrop((paths) => void attachDropped(paths));
    let depth = 0;
    const files = (e: DragEvent) => !!e.dataTransfer?.types.includes('Files');
    const enter = (e: DragEvent) => {
      if (!files(e)) return;
      depth++;
      setDragging(true);
    };
    const leave = (e: DragEvent) => {
      if (!files(e)) return;
      depth = Math.max(0, depth - 1);
      if (depth === 0) setDragging(false);
    };
    const end = () => {
      depth = 0;
      setDragging(false);
    };
    window.addEventListener('dragenter', enter);
    window.addEventListener('dragleave', leave);
    window.addEventListener('drop', end);
    window.addEventListener('focus', windowFocused);
    window.addEventListener('keydown', shortcut);
    return () => {
      window.removeEventListener('dragenter', enter);
      window.removeEventListener('dragleave', leave);
      window.removeEventListener('drop', end);
      window.removeEventListener('focus', windowFocused);
      window.removeEventListener('keydown', shortcut);
    };
  }, []);

  if (!booted || !env) {
    return (
      <div className="splash">
        <div className="drag-top" />
        <Mark size={44} state={error ? 'still' : 'idle'} />
        {error && <p className="splash-error">{error}</p>}
        <WindowControls />
      </div>
    );
  }
  const needsLor = !env.lorPath && !env.settings.demo;
  if (single) {
    // A window of one conversation: the conversation, and nothing to pick another.
    return (
      <div className="app single">
        <WindowTitle />
        <main className="main">
          <ChatView />
          <DropHint />
        </main>
        <DialogHost />
        <Toasts />
        <WindowControls />
      </div>
    );
  }
  const list = view === 'connectors' ? <ConnectorsPane /> : view === 'apps' ? <AppsPane /> : view === 'tasks' ? <TasksPane /> : <AgentsPane />;
  const page = view === 'connectors' ? <ConnectorsView /> : view === 'apps' ? <AppsView /> : view === 'tasks' ? <TasksView /> : <ChatView />;
  return (
    <div className={`app${pane ? '' : ' no-pane'}`}>
      <Rail />
      {list}
      <main className="main">
        {needsLor ? (
          <>
            <Header title="" />
            <Welcome />
          </>
        ) : page}
        <DropHint />
      </main>
      <DialogHost />
      <Toasts />
      <WindowControls />
    </div>
  );
}

/**
 * The app's own keys, with Ctrl (⌘ on a Mac): N a new conversation, K the
 * search of conversations, B the list column, comma the settings. Not while
 * a dialog is open, but for the settings themselves.
 */
function shortcut(e: KeyboardEvent) {
  if (!(isMac ? e.metaKey : e.ctrlKey) || e.altKey || e.shiftKey || e.isComposing) return;
  const s = getState();
  if (!s.booted || s.single) return;
  const key = e.key.toLowerCase();
  if (key === ',') {
    e.preventDefault();
    if (!s.dialog) openDialog({ kind: 'settings' });
    return;
  }
  if (s.dialog || !['n', 'k', 'b'].includes(key)) return;
  e.preventDefault();
  if (key === 'b') togglePane();
  else if (key === 'n') newChat();
  else {
    setView('agents'); // which shows the list column, if it was folded
    requestAnimationFrame(() => document.querySelector<HTMLInputElement>('[data-search]')?.focus());
  }
}

/** A window of one conversation is called after it in the taskbar and the window switcher. */
function WindowTitle() {
  const t = useT();
  const title = useStore((s) => {
    const open = s.sessions[s.agent]?.list.find((x) => x.id === s.session);
    return open ? sessionTitle(open, t('untitled')) : '';
  });
  useEffect(() => {
    const name = title ? `${title} – EFP Desktop` : 'EFP Desktop';
    document.title = name;
    appWindow.setTitle(name);
  }, [title]);
  return null;
}

/** Over the conversation while files are dragged onto the window. */
function DropHint() {
  const t = useT();
  const dragging = useStore((s) => s.dragging);
  const shown = useStore((s) => s.dragging && s.view === 'agents' && !s.dialog && !!s.agents.find((a) => a.name === s.agent)?.managed);
  if (!dragging || !shown) return null;
  return (
    <div className="drop-hint" aria-hidden="true">
      <div className="drop-hint-box">{t('dropHint')}</div>
    </div>
  );
}
