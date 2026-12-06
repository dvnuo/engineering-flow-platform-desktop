// The Terminal tab of the panel beside a conversation: a shell inside the
// assistant's sandbox, in /workspace (terminal.go). The shell runs on in Spark
// while the panel is closed; opening the tab again draws what it drew so far.
// Every page that shows it, a conversation's own window too, shows the same
// shell.

import { useEffect, useRef, useState } from 'react';
import { Terminal, type ITheme } from '@xterm/xterm';
import { FitAddon } from '@xterm/addon-fit';
import '@xterm/xterm/css/xterm.css';
import { api, errorText, on, type AgentView, type TerminalExit, type TerminalOutput } from '../api';
import { connect, getState, useStore, useT } from '../store';
import { isMac } from '../platform';
import { IconPower, IconRefresh, IconTerminal } from '../icons';
import { copyText, Spinner } from './Common';

const bytes = (b64: string) => Uint8Array.from(atob(b64), (c) => c.charCodeAt(0));

/** The sixteen colours, in a light and a dark set; the rest follows the app's colours. */
const LIGHT: ITheme = {
  black: '#24292f', red: '#cf222e', green: '#116329', yellow: '#7d4e00', blue: '#0969da', magenta: '#8250df', cyan: '#1b7c83', white: '#6e7781',
  brightBlack: '#57606a', brightRed: '#a40e26', brightGreen: '#1a7f37', brightYellow: '#633c01', brightBlue: '#218bff', brightMagenta: '#a475f9',
  brightCyan: '#3192aa', brightWhite: '#8c959f',
};
const DARK: ITheme = {
  black: '#484f58', red: '#ff7b72', green: '#3fb950', yellow: '#d29922', blue: '#58a6ff', magenta: '#bc8cff', cyan: '#39c5cf', white: '#b1bac4',
  brightBlack: '#6e7681', brightRed: '#ffa198', brightGreen: '#56d364', brightYellow: '#e3b341', brightBlue: '#79c0ff', brightMagenta: '#d2a8ff',
  brightCyan: '#56d4dd', brightWhite: '#f0f6fc',
};

function themeOf(dark: boolean): ITheme {
  const css = getComputedStyle(document.documentElement);
  const v = (name: string, fallback: string) => css.getPropertyValue(name).trim() || fallback;
  return {
    ...(dark ? DARK : LIGHT),
    background: v('--bg', dark ? '#191919' : '#ffffff'),
    foreground: v('--text', dark ? '#f5f5f5' : '#212121'),
    cursor: v('--text', dark ? '#f5f5f5' : '#212121'),
    cursorAccent: v('--bg', dark ? '#191919' : '#ffffff'),
    selectionBackground: dark ? 'rgba(120, 160, 255, 0.35)' : 'rgba(9, 105, 218, 0.22)',
  };
}

interface Shell {
  id: string;
  running: boolean;
  code: number;
  note: string;
}

export function TerminalTab({ agent, shown }: { agent: AgentView; shown: boolean }) {
  const t = useT();
  const dark = useStore((s) => s.dark);
  const host = useRef<HTMLDivElement>(null);
  const term = useRef<Terminal | null>(null);
  const fit = useRef<FitAddon | null>(null);
  const id = useRef(''); // the shell drawn
  const at = useRef(0); // how much of what it drew is drawn here
  const [shell, setShell] = useState<Shell | null>(null);
  const [error, setError] = useState('');
  const [restarts, setRestarts] = useState(0);
  const up = agent.sandbox === 'running';

  const refit = () => {
    const el = host.current;
    if (!el || el.offsetWidth === 0 || el.offsetHeight === 0) return; // not shown: nothing to measure
    try {
      fit.current?.fit();
    } catch {
      // measured while being laid out: the next change fits it
    }
  };

  // The terminal on the page, once.
  useEffect(() => {
    const t = new Terminal({
      fontFamily: getComputedStyle(document.documentElement).getPropertyValue('--mono').trim() || 'monospace',
      fontSize: 13,
      lineHeight: 1.15,
      cursorBlink: true,
      scrollback: 5000,
      macOptionIsMeta: true,
      theme: themeOf(getState().dark),
    });
    const f = new FitAddon();
    t.loadAddon(f);
    t.open(host.current!);
    term.current = t;
    fit.current = f;
    // Copy and paste as other terminals here have them: Ctrl+C copies what is
    // selected and is Ctrl+C to the shell otherwise; Ctrl+V and Ctrl+Shift+V
    // paste (the page's own paste, which the terminal takes in as pasted).
    t.attachCustomKeyEventHandler((e) => {
      if (e.type !== 'keydown') return true;
      const mod = isMac ? e.metaKey : e.ctrlKey;
      const key = e.key.toLowerCase();
      if (mod && key === 'c' && (t.hasSelection() || e.shiftKey || isMac)) {
        if (t.hasSelection()) void copyText(t.getSelection());
        if (!isMac) t.clearSelection();
        e.preventDefault();
        return false;
      }
      if (mod && key === 'v') return false; // left to the page: a paste
      if (e.ctrlKey && (e.code === 'Backquote' || e.key === '`')) return false; // the app's key for the terminal: closes the panel
      return true;
    });
    t.onData((data) => {
      if (id.current) void api.TerminalWrite(id.current, data).catch(() => undefined);
    });
    t.onResize(({ cols, rows }) => {
      if (id.current) void api.TerminalResize(id.current, cols, rows).catch(() => undefined);
    });
    const watch = new ResizeObserver(() => refit());
    watch.observe(host.current!);
    return () => {
      watch.disconnect();
      t.dispose();
      term.current = null;
      fit.current = null;
    };
  }, []);

  useEffect(() => {
    if (term.current) term.current.options.theme = themeOf(dark);
  }, [dark]);

  useEffect(() => {
    if (!shown) return;
    refit();
    term.current?.focus();
  }, [shown]);

  // The shell: opened when the sandbox runs, and again on "start again".
  useEffect(() => {
    const t = term.current;
    if (!t || !up) return;
    let live = true;
    let waiting: TerminalOutput[] | null = []; // what came before the terminal was opened
    const draw = (out: TerminalOutput) => {
      if (out.id !== id.current) return;
      const data = bytes(out.data);
      const skip = at.current - out.from; // drawn already, from what the opening gave
      if (skip >= data.length) return;
      t.write(skip > 0 ? data.subarray(skip) : data);
      at.current = out.from + data.length;
    };
    const offOutput = on<TerminalOutput>('terminal:output', (out) => (waiting ? waiting.push(out) : draw(out)));
    const offExit = on<TerminalExit>('terminal:exit', (end) => {
      if (live && end.id === id.current) setShell((s) => s && { ...s, running: false, code: end.code, note: end.note });
    });
    refit();
    setError('');
    const open = restarts > 0 ? api.TerminalRestart : api.TerminalOpen;
    open(agent.name, t.cols, t.rows).then(
      (view) => {
        if (!live) return;
        id.current = view.id;
        at.current = view.at;
        t.reset();
        t.write(bytes(view.drawn));
        const before = waiting ?? [];
        waiting = null;
        before.forEach(draw);
        setShell({ id: view.id, running: view.running, code: view.code, note: view.note });
        if (view.running) {
          void api.TerminalResize(view.id, t.cols, t.rows).catch(() => undefined);
          if (shown) t.focus();
        }
      },
      (e) => live && setError(errorText(e)),
    );
    return () => {
      live = false;
      offOutput();
      offExit();
    };
  }, [agent.name, up, restarts]); // eslint-disable-line react-hooks/exhaustive-deps

  const again = () => setRestarts((n) => n + 1);
  const ended = shell && !shell.running;
  return (
    <div className={`terminal-tab${shown ? '' : ' hidden'}`}>
      <div className="terminal-head">
        <IconTerminal size={14} />
        <span className="terminal-title" title={agent.workspace}>{t('terminalWhere', { agent: agent.name })}</span>
        {up && !shell && !error && <Spinner />}
        <span className="grow" />
        {up && (
          <button type="button" className="icon-btn" title={t('terminalRestart')} data-action="terminal-restart" onClick={again}>
            <IconRefresh size={15} />
          </button>
        )}
      </div>
      <div className="term-host" ref={host} />
      {!up && (
        <div className="terminal-cover">
          <div className="muted">{agent.sandbox === 'missing' ? t('terminalNoSandbox') : t('terminalStopped')}</div>
          {agent.sandbox !== 'missing' && (
            <button type="button" className="btn small primary" onClick={() => void connect(agent.name)}>
              <IconPower size={14} /> {t('start')}
            </button>
          )}
        </div>
      )}
      {up && (ended || error) && (
        <div className="terminal-end" role="status">
          <span className={error ? 'error' : ''} title={error || shell?.note}>
            {error || (shell!.note ? t('terminalEndedNote', { code: String(shell!.code), note: shell!.note }) : t('terminalEnded', { code: String(shell!.code) }))}
          </span>
          <button type="button" className="btn small" data-action="terminal-again" onClick={again}>{t('terminalAgain')}</button>
        </div>
      )}
    </div>
  );
}
