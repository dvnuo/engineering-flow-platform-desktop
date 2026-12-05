import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import App from './App';
import { isMac } from './platform';
import './styles.css';

// The styles leave no room for window buttons of the page's own on a Mac.
if (isMac) document.documentElement.classList.add('mac');

async function start() {
  // `npm run dev` in a plain browser has no Go side; a scripted one stands in.
  if (import.meta.env.DEV && !('go' in window)) {
    const { installMock } = await import('./mock');
    installMock();
  }
  createRoot(document.getElementById('root')!).render(
    <StrictMode>
      <App />
    </StrictMode>,
  );
}

void start();
