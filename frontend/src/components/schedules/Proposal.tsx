// The card of a schedule the assistant proposed in this conversation
// (efp schedule add): it does nothing until the member confirms it here, or
// in the Scheduled view, where it can be changed first.

import { useState } from 'react';
import type { ScheduleView } from '../../api';
import { confirmSchedule, openSchedule, removeSchedule, saveSchedule, saveSettings, useStore, useT } from '../../store';
import { IconClock } from '../../icons';
import { Spinner } from '../Common';
import { endedKey } from '../../scheduleNotes';
import { inputOf } from './Schedules';
import { ruleText, shown } from './when';

/** The schedules the assistant proposed in this conversation, confirmed or not, oldest first. */
export function useProposals(agent: string, session: string): ScheduleView[] {
  const list = useStore((s) => s.schedules.data?.schedules);
  return (list ?? []).filter((s) => s.agent === agent && !!session && s.origin === session);
}

/** A confirmed one, on or paused: a line that says when it runs, and opens it; a paused one can be resumed here. */
export function ScheduleNote({ schedule: s }: { schedule: ScheduleView }) {
  const t = useT();
  const lang = useStore((x) => x.lang);
  const [busy, setBusy] = useState(false);
  const resume = async () => {
    setBusy(true);
    await saveSchedule({ ...inputOf(s), on: true });
    setBusy(false);
  };
  return (
    <div className="notice schedule-note" data-schedule-note={s.id}>
      <IconClock size={14} />
      <span>{t(s.on ? 'proposalOn' : 'schedulePaused', { name: s.name, when: ruleText(t, lang, s.rule) })}</span>
      {!s.on && (
        <button type="button" className="link-btn" data-action="schedule-resume" disabled={busy} onClick={() => void resume()}>
          {t('scheduleResume')}
        </button>
      )}
      <button type="button" className="link-btn" onClick={() => openSchedule(s.id)}>{t('proposalOpen')}</button>
      {busy && <Spinner />}
    </div>
  );
}

/** An ended one: a quiet row in the conversation, at the time it ended, drawn as an errand's event is. */
export function ScheduleEndedRow({ schedule: s }: { schedule: ScheduleView }) {
  const t = useT();
  const lang = useStore((x) => x.lang);
  const line = t(endedKey[s.endedWhy ?? 'done'], { name: s.name, at: shown(lang, s.ended) });
  return (
    <div className="msg event event-done schedule-ended" data-schedule-ended={s.id}>
      <div className="event-head" aria-disabled="true">
        <span className="event-chevron" />
        <span className="event-icon"><IconClock size={14} /></span>
        <span className="event-text" title={line}>{line}</span>
        <button type="button" className="link-btn" onClick={() => openSchedule(s.id)}>{t('proposalOpen')}</button>
      </div>
    </div>
  );
}

export function ProposalCard({ schedule: s }: { schedule: ScheduleView }) {
  const t = useT();
  const lang = useStore((x) => x.lang);
  const env = useStore((x) => x.env);
  const [busy, setBusy] = useState('');
  const replaced = useStore((x) => x.schedules.data?.schedules.find((o) => o.id === s.replaces));
  // The first time each day the member is at the computer needs Spark running then.
  const signInHint = s.rule.kind === 'firstuse' && !!env?.signIn && !env.settings.startAtSignIn;
  const act = async (what: string, run: () => Promise<unknown>) => {
    setBusy(what);
    await run();
    setBusy('');
  };
  return (
    <div className="permission proposal" role="group" aria-label={t('proposalTitle')} data-proposal={s.id}>
      <div className="permission-head">
        <IconClock size={16} />
        <b>{t('proposalTitle')}</b>
        <span className="permission-tool" title={s.name}>{s.name}</span>
      </div>
      <div className="permission-text">
        {ruleText(t, lang, s.rule)}
        {' · '}
        {t(s.session ? 'proposalReplyHere' : 'proposalReplyNew')}
        {replaced && <> · {t('proposalReplaces', { name: replaced.name })}</>}
      </div>
      <pre className="permission-detail proposal-prompt">{s.prompt}</pre>
      {s.files.length > 0 && <div className="proposal-files">{s.files.map((f) => f.path).join('  ')}</div>}
      {signInHint && (
        <div className="proposal-hint" data-proposal-hint>
          <span>{t('proposalSignInHint')}</span>
          <button
            type="button" className="link-btn" data-action="proposal-sign-in" disabled={!!busy}
            onClick={() => void act('sign-in', () => saveSettings({ ...env.settings, startAtSignIn: true }))}
          >
            {t('proposalSignInOn')}
          </button>
        </div>
      )}
      <div className="permission-actions">
        <button type="button" className="btn primary" data-action="proposal-confirm" disabled={!!busy} onClick={() => void act('confirm', () => confirmSchedule(s.id))}>
          {t('scheduleConfirm')}
        </button>
        <button type="button" className="btn" data-action="proposal-edit" disabled={!!busy} onClick={() => openSchedule(s.id)}>
          {t('proposalEdit')}
        </button>
        {busy && <Spinner />}
        <span className="grow" />
        <button type="button" className="btn ghost" data-action="proposal-decline" disabled={!!busy} onClick={() => void act('decline', () => removeSchedule(s.id))}>
          {t('proposalDecline')}
        </button>
      </div>
    </div>
  );
}
