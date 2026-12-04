import { useEffect, useState } from 'react';
import { errorText } from './api';
import { boot, useStore } from './store';
import { Logo } from './brand';
import { Sidebar } from './components/Sidebar';
import { ChatView, Header } from './components/Chat';
import { DialogHost, Welcome } from './components/Dialogs';
import { Toasts } from './components/Common';
import { WindowControls } from './components/Window';

export default function App() {
  const booted = useStore((s) => s.booted);
  const env = useStore((s) => s.env);
  const sidebar = useStore((s) => s.sidebar);
  const [error, setError] = useState('');

  useEffect(() => {
    boot().catch((e) => setError(errorText(e)));
  }, []);

  if (!booted || !env) {
    return (
      <div className="splash">
        <div className="drag-top" />
        <Logo size={44} />
        {error && <p className="splash-error">{error}</p>}
        <WindowControls />
      </div>
    );
  }
  const needsLor = !env.lorPath && !env.settings.demo;
  return (
    <div className={`app${sidebar ? '' : ' no-sidebar'}`}>
      <Sidebar />
      <main className="main">
        {needsLor ? (
          <>
            <Header sidebar={sidebar} title="" />
            <Welcome />
          </>
        ) : <ChatView />}
      </main>
      <DialogHost />
      <Toasts />
      <WindowControls />
    </div>
  );
}
