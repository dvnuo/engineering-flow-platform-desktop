import { useEffect, useState } from 'react';
import { errorText } from './api';
import { boot, useStore } from './store';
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
  const [error, setError] = useState('');

  useEffect(() => {
    boot().catch((e) => setError(errorText(e)));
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
      </main>
      <DialogHost />
      <Toasts />
      <WindowControls />
    </div>
  );
}
