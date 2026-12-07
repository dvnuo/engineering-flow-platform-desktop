// The app being made, tried in the App tab of the panel beside its
// assistant's conversation (trial.ts). TrialHost keeps its frame on the page
// for as long as it is open and lays it over the tab when that is shown, so
// that the assistant's `efp app` works whatever the member looks at. TrialTab
// is the tab: the app's bar, what it asks for, what went wrong in it, and the
// marks the member puts on it for the assistant.

import { useEffect, useRef, useState, useSyncExternalStore } from 'react';
import { useAppHost } from '../../apphost';
import { errorText, type AppOpening } from '../../api';
import { addToComposer, fail, toast, useStore, useT } from '../../store';
import {
  allowTrial, clearMarks, clearTrialLogs, dropMark, endTrial, marksPicture, noteMark, setMarking, setTrialFrame, setTrialSlot, trialLogs, trialSlot, trustTrial,
  tryApp, watchTrialLogs, type TrialLog,
} from '../../trial';
import { IconAlert, IconPin, IconRefresh, IconShield, IconX } from '../../icons';
import { Menu, Spinner } from '../Common';

/** The tried app's frame, on the page while the app is open. */
export function TrialHost() {
  const opening = useStore((s) => s.trial?.opening ?? null);
  const name = useStore((s) => s.trial?.name ?? '');
  if (!opening) return null;
  return <TrialFrame key={opening.session} opening={opening} name={name} />;
}

function TrialFrame({ opening, name }: { opening: AppOpening; name: string }) {
  const frame = useRef<HTMLIFrameElement>(null);
  const box = useRef<HTMLDivElement>(null);
  useAppHost(frame, opening, true);
  useEffect(() => {
    setTrialFrame(frame.current);
    return () => setTrialFrame(null);
  }, []);
  // Over the App tab while it is shown, out of sight otherwise: the frame is
  // never taken off the page, so the app goes on as it was.
  useEffect(() => {
    let raf = 0;
    let last = '';
    const follow = () => {
      const el = box.current;
      const slot = trialSlot();
      if (el) {
        if (slot?.isConnected) {
          const r = slot.getBoundingClientRect();
          const at = `${r.left},${r.top},${r.width},${r.height}`;
          if (at !== last) {
            last = at;
            el.style.left = `${r.left}px`;
            el.style.top = `${r.top}px`;
            el.style.width = `${r.width}px`;
            el.style.height = `${r.height}px`;
            el.style.visibility = 'visible';
          }
        } else if (last !== 'away') {
          last = 'away';
          el.style.left = '-30000px';
          el.style.visibility = 'hidden';
        }
      }
      raf = requestAnimationFrame(follow);
    };
    raf = requestAnimationFrame(follow);
    return () => cancelAnimationFrame(raf);
  }, []);
  return (
    <div ref={box} className="trial-host" style={{ left: -30000, visibility: 'hidden' }}>
      {/* No allow-same-origin: the app's pages have no origin, and reach nothing of Spark's. */}
      <iframe ref={frame} className="app-frame" title={name} src={opening.url} sandbox="allow-scripts allow-forms" referrerPolicy="no-referrer" />
    </div>
  );
}

function useTrialLogs(): TrialLog[] {
  return useSyncExternalStore(watchTrialLogs, trialLogs);
}

const errorLevels = new Set(['error', 'call']);

/** The App tab: the tried app, its errors and the member's marks. */
export function TrialTab() {
  const t = useT();
  const trial = useStore((s) => s.trial)!;
  const slot = useRef<HTMLDivElement>(null);
  useEffect(() => {
    setTrialSlot(slot.current);
    return () => setTrialSlot(null);
  }, []);
  const reload = () => void tryApp(trial.agent, trial.folder, trial.path, 'member').catch(fail);
  const reaches = (trial.opening?.app.permissions ?? trial.asking?.permissions ?? []).some((p) => p === 'files' || p === 'device' || p === 'model' || p.startsWith('connector:'));
  const items = [
    { label: t('trialTrust'), checked: trial.trusted, onSelect: () => trustTrial(!trial.trusted), name: 'trial-trust' },
    { label: t('trialClose'), onSelect: () => endTrial(), name: 'trial-close' },
  ];
  return (
    <div className="trial" data-trial={trial.folder}>
      <div className="preview-head trial-head">
        <div className="preview-name" title={trial.path}>
          <span>{trial.name || trial.path}</span>
          <span className="preview-size">{trial.path}</span>
        </div>
        <span className="grow" />
        {trial.busy && <Spinner size={13} />}
        <button
          type="button" className={`icon-btn sm${trial.marking ? ' on' : ''}`} title={t('trialMark')} aria-pressed={trial.marking}
          data-action="trial-mark" disabled={!trial.opening} onClick={() => void setMarking(!trial.marking)}
        >
          <IconPin size={15} />
        </button>
        <button type="button" className="icon-btn sm" title={t('appReload')} data-action="trial-reload" disabled={trial.busy} onClick={reload}>
          <IconRefresh size={14} />
        </button>
        <Menu items={items} className="icon-btn sm" title={t('appMenu')} align="right" data={{ 'data-action': 'trial-menu' }}>
          <span aria-hidden="true">⋯</span>
        </Menu>
      </div>
      {trial.asking && (
        <div className="notice trial-note" data-note="asks">
          <span>{t('trialAsks', { name: trial.asking.name, what: trial.asking.permissions.join(', ') })}</span>
          <span className="grow" />
          <button type="button" className="btn small primary" data-action="trial-allow" onClick={() => void allowTrial()}>{t('trialAllow')}</button>
        </div>
      )}
      {trial.error && <div className="notice bad trial-note"><IconAlert size={13} /> <span>{trial.error}</span></div>}
      {trial.opening && trial.guarded && reaches && (
        <div className={`trial-guard${trial.trusted ? ' open' : ''}`} data-note="guard">
          <IconShield size={13} />
          <span>{trial.trusted ? t('trialTrusted') : t('trialGuarded')}{!trial.trusted && trial.held > 0 ? ` ${t('trialHeld', { n: String(trial.held) })}` : ''}</span>
          <span className="grow" />
          <button type="button" className="link-btn" data-action="trial-trust" onClick={() => trustTrial(!trial.trusted)}>
            {trial.trusted ? t('trialHoldBack') : t('trialAllow')}
          </button>
        </div>
      )}
      <div ref={slot} className="trial-slot">
        {!trial.opening && !trial.asking && !trial.error && <div className="panel-note">{t('trialOpening')}</div>}
      </div>
      <TrialErrors />
      {(trial.marking || trial.marks.length > 0) && <TrialMarks />}
    </div>
  );
}

function logLine(l: TrialLog) {
  return `${(l.at / 1000).toFixed(1).padStart(6)}s ${l.level.padEnd(5)} ${l.text}`;
}

/** What went wrong in the app since it was loaded, and a way to tell the assistant. */
function TrialErrors() {
  const t = useT();
  const trial = useStore((s) => s.trial)!;
  const logs = useTrialLogs();
  const [open, setOpen] = useState(false);
  const errors = logs.filter((l) => errorLevels.has(l.level));
  if (errors.length === 0) return null;
  const send = () => {
    const text = `${t('trialErrorsPrompt', { name: trial.name, path: trial.path })}\n\n\`\`\`\n${errors.slice(-30).map(logLine).join('\n')}\n\`\`\``;
    addToComposer(trial.agent, text);
  };
  return (
    <div className="trial-errors" data-errors={errors.length}>
      <div className="trial-errors-bar">
        <IconAlert size={13} />
        <span>{errors.length === 1 ? t('trialErrorOne') : t('trialErrors', { n: String(errors.length) })}</span>
        <span className="trial-errors-last" title={errors[errors.length - 1].text}>{errors[errors.length - 1].text}</span>
        <span className="grow" />
        <button type="button" className="link-btn" data-action="trial-errors-show" onClick={() => setOpen(!open)}>{open ? t('trialHideLog') : t('trialShowLog')}</button>
        <button type="button" className="btn small" data-action="trial-errors-send" onClick={send}>{t('trialSend')}</button>
        <button type="button" className="icon-btn sm" title={t('trialClearLog')} data-action="trial-errors-clear" onClick={clearTrialLogs}>
          <IconX size={13} />
        </button>
      </div>
      {open && <pre className="trial-log">{logs.slice(-80).map(logLine).join('\n')}</pre>}
    </div>
  );
}

/** The member's marks: each with what should change there, sent to the assistant with a picture. */
function TrialMarks() {
  const t = useT();
  const trial = useStore((s) => s.trial)!;
  const [busy, setBusy] = useState(false);
  const send = async () => {
    setBusy(true);
    try {
      const lines = trial.marks.map((m) => {
        const what = m.describe || `<${m.tag}>${m.text ? ` "${m.text.slice(0, 120)}"` : ''}`;
        const where = m.area ? `${t('trialMarkArea')}, ${t('trialMarkAround')} ${what}` : what;
        return `${m.n}. ${where} — \`${m.selector}\`\n   ${m.note.trim() || t('trialMarkEmpty')}`;
      });
      let files: Awaited<ReturnType<typeof marksPicture>>[] = [];
      let note = t('trialMarksPicture');
      try {
        files = [await marksPicture()];
      } catch (e) {
        note = '';
        toast(`${t('trialNoPicture')} ${errorText(e)}`, 'error');
      }
      const text = `${t('trialMarksPrompt', { name: trial.name, path: trial.path })}\n\n${lines.join('\n')}${note ? `\n\n${note}` : ''}`;
      addToComposer(trial.agent, text, files);
      await clearMarks();
      await setMarking(false);
    } finally {
      setBusy(false);
    }
  };
  return (
    <div className="trial-marks" data-marks={trial.marks.length}>
      <div className="trial-marks-head">
        <IconPin size={13} />
        <span>{trial.marking ? t('trialMarking') : t('trialMarksTitle')}</span>
        <span className="grow" />
        {trial.marks.length > 0 && (
          <button type="button" className="link-btn" data-action="trial-marks-clear" onClick={() => void clearMarks()}>{t('trialClearLog')}</button>
        )}
        <button
          type="button" className="btn small primary" data-action="trial-marks-send" disabled={busy || trial.marks.length === 0} onClick={() => void send()}
        >
          {busy ? <Spinner /> : null} {t('trialSend')}
        </button>
      </div>
      {trial.marks.length === 0 && <div className="trial-marks-none">{t('trialMarksNone')}</div>}
      <ol className="trial-mark-list">
        {trial.marks.map((m) => (
          <li key={m.n} className="trial-mark" data-mark={m.n}>
            <span className="trial-mark-n">{m.n}</span>
            <div className="trial-mark-main">
              <div className="trial-mark-what" title={m.selector}>
                {m.area && <span className="tag">{t('trialMarkArea')}</span>} {m.describe || `<${m.tag}> ${m.text}`}
              </div>
              <textarea
                rows={2} value={m.note} placeholder={t('trialMarkNote')} data-mark-note={m.n}
                onChange={(e) => noteMark(m.n, e.target.value)}
              />
            </div>
            <button type="button" className="icon-btn sm" title={t('trialMarkDrop')} data-action="trial-mark-drop" onClick={() => void dropMark(m.n)}>
              <IconX size={13} />
            </button>
          </li>
        ))}
      </ol>
    </div>
  );
}
