import { useEffect, useState, type ComponentType } from 'react';
import { appWindow, errorText, onFileDrop } from './api';
import {
  agentOf, attachDropped, boot, getState, newChat, openDialog, sessionTitle, setDragging, setView, togglePane, togglePanel, useStore, useT,
  windowFocused, type View,
} from './store';
import { isMac } from './platform';
import { setChatLook, zoomChat } from './chatlook';
import { Mark, Wordmark, reducedMotion } from './brand';
import { Rail } from './components/frame/Rail';
import { AgentsPane } from './components/agents/Sidebar';
import { ConnectorsPane, ConnectorsView } from './components/connectors/Connectors';
import { TasksPane, TasksView } from './components/tasks/Tasks';
import { SchedulesPane, SchedulesView } from './components/schedules/Schedules';
import { ScheduledApps } from './components/schedules/ScheduledApps';
import { AppHost, AppsPane, AppsView } from './components/apps/Apps';
import { TrialHost } from './components/panel/Trial';
import { listenTrial } from './trial';
import { ChatView, Header } from './components/chat/Chat';
import { DialogHost, Welcome } from './components/frame/Dialogs';
import { Toasts } from './components/Common';
import { WindowControls } from './components/frame/Window';

/** What each view of the rail shows: its list column, and the page the list opens. */
const panes: Record<View, ComponentType> = {
  agents: AgentsPane, schedules: SchedulesPane, connectors: ConnectorsPane, apps: AppsPane, tasks: TasksPane,
};
const pages: Record<View, ComponentType> = {
  agents: ChatView, schedules: SchedulesView, connectors: ConnectorsView, apps: AppsView, tasks: TasksView,
};

/**
 * When the flame winks while the app starts, in milliseconds. The first wink
 * comes once the screen has faded in, so a start quicker than that shows the
 * flame at rest.
 */
const FIRST_WINK = 400;
const WINK_LASTS = 900;
const WINK_EVERY = 2600;

/**
 * What shows while the app starts: the flame, winking now and then, the name
 * and the tagline under it, and under them what is going on (or why it could
 * not start, with the flame showing the error). The platform it belongs to is
 * named at the foot. With animation effects turned off the flame stands still.
 */
function Splash({ error }: { error: string }) {
  const t = useT();
  const [winking, setWinking] = useState(false);
  useEffect(() => {
    if (error || reducedMotion()) return;
    let timer = setTimeout(function wink() {
      setWinking(true);
      timer = setTimeout(() => {
        setWinking(false);
        timer = setTimeout(wink, WINK_EVERY - WINK_LASTS);
      }, WINK_LASTS);
    }, FIRST_WINK);
    return () => clearTimeout(timer);
  }, [error]);
  return (
    <div className="splash">
      <div className="drag-top" />
      <div className="splash-body">
        <Mark size={72} state={error ? 'error' : winking ? 'wink' : 'idle'} />
        <Wordmark className="splash-name" />
        {/* The tagline and the foot are the brand's, in English in every language. */}
        <div className="splash-tagline" lang="en">Think it. Build it.</div>
        {error ? <p className="splash-error">{error}</p> : <div className="splash-status" role="status">{t('starting')}</div>}
      </div>
      <div className="splash-foot" lang="en">Powered by Engineering Flow Platform</div>
      <WindowControls />
    </div>
  );
}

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

  // An app being made is tried in the main window, and the assistant's efp app reaches it there.
  useEffect(() => {
    if (!booted || single) return;
    return listenTrial();
  }, [booted, single]);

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

  if (!booted || !env) return <Splash error={error} />;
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
  const List = panes[view];
  const Page = pages[view];
  const list = <List />;
  const page = <Page />;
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
        {!needsLor && <AppHost />}
        {!needsLor && <TrialHost />}
        <ScheduledApps />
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
  // Reading zoom works in detached conversations and Settings too. The
  // terminal and embedded pages keep their own shortcuts.
  if ((isMac ? e.metaKey : e.ctrlKey) && !e.altKey && !e.isComposing && !e.defaultPrevented &&
      !document.activeElement?.closest('.side-panel, .app-host, .trial-host')) {
    const plus = e.key === '+' || e.key === '=';
    const minus = e.key === '-' && !e.shiftKey;
    const reset = e.key === '0' && !e.shiftKey;
    if (plus || minus || reset) {
      e.preventDefault();
      if (reset) setChatLook({ zoom: 100 });
      else zoomChat(plus ? 10 : -10);
      return;
    }
  }
  // Ctrl+` (on a Mac too, as in other editors): the terminal of the assistant shown.
  if (e.ctrlKey && !e.altKey && !e.shiftKey && !e.metaKey && (e.code === 'Backquote' || e.key === '`')) {
    const s = getState();
    if (s.booted && !s.dialog && s.view === 'agents' && agentOf(s, s.agent)?.managed) {
      e.preventDefault();
      togglePanel('terminal');
    }
    return;
  }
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
    const name = title ? `${title} – Spark` : 'Spark';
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
