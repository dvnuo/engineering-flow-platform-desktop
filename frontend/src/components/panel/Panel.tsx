// The panel beside a conversation, in four tabs: the files of the
// assistant's project, a preview of a file or of a block of a reply, a
// terminal in the assistant's sandbox, and the assistant's browser (in the
// main window, on a computer that has its engine); a fifth, App, while an app
// the assistant makes is tried beside it (Trial.tsx), and Mobile while the
// BrowserStack connector is on (Mobile.tsx), in the main window; Errand beside
// the main assistant's conversation, read only, once the member asked to see
// an errand's conversation there (Alongside.tsx). Its width is kept.
// Escape closes it, but not from the terminal, which takes Escape itself, nor
// from the app, whose own keys come first.

import { useEffect, useRef, useState, type MouseEvent as ReactMouseEvent } from 'react';
import type { AgentView } from '../../api';
import { closePanel, getState, openPanel, useStore, useT, type Panel } from '../../store';
import { IconEye, IconFiles, IconGlobe, IconGrid, IconPhone, IconSparkles, IconTerminal, IconX } from '../../icons';
import { AlongsideTab } from './Alongside';
import { BrowserTab } from './Browser';
import { FilesTab } from './Files';
import { MobileTab, useMobileOn } from './Mobile';
import { PreviewTab } from './Preview';
import { TerminalTab } from './Terminal';
import { TrialTab } from './Trial';

const WIDTH_KEY = 'spark.panelWidth';
const MIN_WIDTH = 300;

function keptWidth(): number {
  const kept = Number(localStorage.getItem(WIDTH_KEY));
  return Number.isFinite(kept) && kept >= MIN_WIDTH ? kept : 520;
}

const TABS: { panel: Panel; label: 'panelFiles' | 'panelPreview' | 'panelTerminal' | 'panelBrowser' | 'panelApp' | 'panelMobile' | 'panelErrand'; icon: typeof IconFiles }[] = [
  { panel: 'files', label: 'panelFiles', icon: IconFiles },
  { panel: 'preview', label: 'panelPreview', icon: IconEye },
  { panel: 'terminal', label: 'panelTerminal', icon: IconTerminal },
  { panel: 'browser', label: 'panelBrowser', icon: IconGlobe },
  { panel: 'mobile', label: 'panelMobile', icon: IconPhone },
  { panel: 'app', label: 'panelApp', icon: IconGrid },
  { panel: 'errand', label: 'panelErrand', icon: IconSparkles },
];

export function SidePanel({ agent }: { agent: AgentView }) {
  const t = useT();
  const shown = useStore((s) => s.panel);
  // The App tab is there beside the conversation of the assistant whose app is tried.
  const trying = useStore((s) => s.trial?.agent === agent.name);
  // The browser's page is a window of the main window's alone.
  const browsing = useStore((s) => s.env?.browser === true && !s.single);
  // The Mobile tab, while the BrowserStack connector is on: its Inspector is served to the main window.
  const mobile = useMobileOn();
  // The Errand tab, beside the conversation of the main assistant that handed the errand over.
  const alongside = useStore((s) => s.alongside?.from === agent.name);
  const panel = (shown === 'app' && !trying) || (shown === 'browser' && !browsing) || (shown === 'mobile' && !mobile) || (shown === 'errand' && !alongside)
    ? null : shown;
  const tabs = TABS.filter((x) => (x.panel !== 'app' || trying) && (x.panel !== 'browser' || browsing) && (x.panel !== 'mobile' || mobile) &&
    (x.panel !== 'errand' || alongside));
  const [width, setWidth] = useState(keptWidth);
  const aside = useRef<HTMLElement>(null);
  // The terminal stays drawn while another tab is shown, so that a program
  // full-screen in it (an editor, top) is as it was on coming back.
  const [terminalOpen, setTerminalOpen] = useState(false);
  // So does the Mobile tab, so that the Inspector keeps where it was.
  const [mobileOpen, setMobileOpen] = useState(false);
  useEffect(() => {
    if (panel === 'terminal') setTerminalOpen(true);
    if (panel === 'mobile') setMobileOpen(true);
    if (!panel) {
      setTerminalOpen(false);
      setMobileOpen(false);
    }
  }, [panel]);

  useEffect(() => {
    if (!panel) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape' || e.defaultPrevented || getState().dialog || document.querySelector('.menu')) return;
      const at = document.activeElement;
      if (!aside.current?.contains(at) || at?.closest('.term-host') || at?.closest('.trial textarea') || at?.closest('.mobile-inspector')) return;
      e.preventDefault();
      closePanel();
    };
    document.addEventListener('keydown', onKey);
    return () => document.removeEventListener('keydown', onKey);
  }, [panel]);

  // A narrow panel names only the tab it shows: five or six do not fit with their names.
  const [narrow, setNarrow] = useState(false);
  useEffect(() => {
    const el = aside.current;
    if (!el) return;
    const seen = new ResizeObserver(() => setNarrow(el.offsetWidth < 480));
    seen.observe(el);
    return () => seen.disconnect();
  }, [panel !== null]);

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
    <aside ref={aside} className={`side-panel${narrow ? ' narrow' : ''}`} style={{ width }} aria-label={t(TABS.find((x) => x.panel === panel)!.label)}>
      <div className="panel-resize" title={t('panelResize')} onMouseDown={drag} />
      <div className="panel-tabs" role="tablist">
        {tabs.map(({ panel: tab, label, icon: Icon }) => (
          <button
            key={tab} type="button" role="tab" aria-selected={panel === tab} className={`panel-tab${panel === tab ? ' on' : ''}`}
            data-panel={tab} title={t(label)} onClick={() => openPanel(tab)}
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
        {panel === 'browser' && <BrowserTab key={`browser:${agent.name}`} agent={agent} />}
        {mobile && (mobileOpen || panel === 'mobile') && <MobileTab key={`mobile:${agent.name}`} agent={agent} shown={panel === 'mobile'} />}
        {panel === 'app' && <TrialTab />}
        {panel === 'errand' && <AlongsideTab />}
      </div>
    </aside>
  );
}
