// The panel beside a conversation, in three tabs: the files of the
// assistant's project, a preview of a file or of a block of a reply, and a
// terminal in the assistant's sandbox; a fourth, App, while an app the
// assistant makes is tried beside it (Trial.tsx). Its width is kept. Escape
// closes it, but not from the terminal, which takes Escape itself, nor from
// the app, whose own keys come first.

import { useEffect, useRef, useState, type MouseEvent as ReactMouseEvent } from 'react';
import type { AgentView } from '../api';
import { closePanel, getState, openPanel, useStore, useT, type Panel } from '../store';
import { IconEye, IconFiles, IconGrid, IconTerminal, IconX } from '../icons';
import { FilesTab } from './Files';
import { PreviewTab } from './Preview';
import { TerminalTab } from './Terminal';
import { TrialTab } from './Trial';

const WIDTH_KEY = 'spark.panelWidth';
const MIN_WIDTH = 300;

function keptWidth(): number {
  const kept = Number(localStorage.getItem(WIDTH_KEY));
  return Number.isFinite(kept) && kept >= MIN_WIDTH ? kept : 520;
}

const TABS: { panel: Panel; label: 'panelFiles' | 'panelPreview' | 'panelTerminal' | 'panelApp'; icon: typeof IconFiles }[] = [
  { panel: 'files', label: 'panelFiles', icon: IconFiles },
  { panel: 'preview', label: 'panelPreview', icon: IconEye },
  { panel: 'terminal', label: 'panelTerminal', icon: IconTerminal },
  { panel: 'app', label: 'panelApp', icon: IconGrid },
];

export function SidePanel({ agent }: { agent: AgentView }) {
  const t = useT();
  const shown = useStore((s) => s.panel);
  // The App tab is there beside the conversation of the assistant whose app is tried.
  const trying = useStore((s) => s.trial?.agent === agent.name);
  const panel = shown === 'app' && !trying ? null : shown;
  const tabs = TABS.filter((x) => x.panel !== 'app' || trying);
  const [width, setWidth] = useState(keptWidth);
  const aside = useRef<HTMLElement>(null);
  // The terminal stays drawn while another tab is shown, so that a program
  // full-screen in it (an editor, top) is as it was on coming back.
  const [terminalOpen, setTerminalOpen] = useState(false);
  useEffect(() => {
    if (panel === 'terminal') setTerminalOpen(true);
    if (!panel) setTerminalOpen(false);
  }, [panel]);

  useEffect(() => {
    if (!panel) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape' || e.defaultPrevented || getState().dialog || document.querySelector('.menu')) return;
      const at = document.activeElement;
      if (!aside.current?.contains(at) || at?.closest('.term-host') || at?.closest('.trial textarea')) return;
      e.preventDefault();
      closePanel();
    };
    document.addEventListener('keydown', onKey);
    return () => document.removeEventListener('keydown', onKey);
  }, [panel]);

  if (!panel) return null;

  const drag = (e: ReactMouseEvent) => {
    e.preventDefault();
    const startX = e.clientX;
    const startWidth = aside.current?.offsetWidth ?? width;
    const room = (aside.current?.parentElement?.clientWidth ?? 1200) - 320;
    let latest = startWidth;
    const move = (m: MouseEvent) => {
      latest = Math.max(MIN_WIDTH, Math.min(room, startWidth + startX - m.clientX));
      setWidth(latest);
    };
    const up = () => {
      document.removeEventListener('mousemove', move);
      document.removeEventListener('mouseup', up);
      document.body.classList.remove('resizing');
      localStorage.setItem(WIDTH_KEY, String(Math.round(latest)));
    };
    document.body.classList.add('resizing');
    document.addEventListener('mousemove', move);
    document.addEventListener('mouseup', up);
  };

  return (
    <aside ref={aside} className="side-panel" style={{ width }} aria-label={t(TABS.find((x) => x.panel === panel)!.label)}>
      <div className="panel-resize" title={t('panelResize')} onMouseDown={drag} />
      <div className="panel-tabs" role="tablist">
        {tabs.map(({ panel: tab, label, icon: Icon }) => (
          <button
            key={tab} type="button" role="tab" aria-selected={panel === tab} className={`panel-tab${panel === tab ? ' on' : ''}`}
            data-panel={tab} onClick={() => openPanel(tab)}
          >
            <Icon size={14} />
            <span>{t(label)}</span>
          </button>
        ))}
        <span className="grow" />
        <button type="button" className="icon-btn" title={t('panelClose')} aria-label={t('panelClose')} data-action="panel-close" onClick={closePanel}>
          <IconX size={15} />
        </button>
      </div>
      <div className="panel-body">
        {panel === 'files' && <FilesTab key={`files:${agent.name}`} agent={agent} />}
        {panel === 'preview' && <PreviewTab />}
        {(terminalOpen || panel === 'terminal') && <TerminalTab key={`terminal:${agent.name}`} agent={agent} shown={panel === 'terminal'} />}
        {panel === 'app' && <TrialTab />}
      </div>
    </aside>
  );
}
