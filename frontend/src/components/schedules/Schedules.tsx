// The Scheduled view: prompts Spark sends to an assistant by itself, each run
// in a new conversation or in the one it was set up from, at the times the
// member set (or the first time each day they are at the computer), proposed
// by the assistant from the chat or made here, or a watch that asks
// again every few minutes in one conversation until the assistant says what
// it watches is over, or a task an app offers, done with no one watching
// (internal/desktop/schedules.go, schedules_app.go). Times are Hong Kong time.

import { useEffect, useState, type ReactNode } from 'react';
import {
  api, errorText, type Model, type Models, type PresenceView, type RunOutcome, type ScheduleApp, type ScheduleInput, type ScheduleKind,
  type ScheduleRule, type ScheduleRun, type ScheduleView, type ScheduleWhen, type WakeView,
} from '../../api';
import {
  effortLabel, fail, loadSchedules, openDialog, openRun, openSchedule, runScheduleNow, saveSchedule, useStore, useT,
} from '../../store';
import type { Key, Lang } from '../../i18n';
import { IconChevron, IconClock, IconPlus } from '../../icons';
import { Problem, Spinner } from '../Common';
import { nameAmong } from '../../names';
import { Header } from '../chat/Chat';
import { ComposerFile } from '../chat/Images';
import { confirmSchedule } from '../../store/schedules';
import { dayName, hkOffset, ruleText, shown, week, type T } from './when';

// --- Hong Kong time ---

/** The wall clock in Hong Kong as 2006-01-02T15:04, some minutes from now. */
function hkClock(minutesAhead = 0): string {
  return new Date(Date.now() + hkOffset + minutesAhead * 60000).toISOString().slice(0, 16);
}

/** The next full hour in Hong Kong, as a once rule's date and time. */
function nextHour(): string {
  const hour = 3600 * 1000;
  // A minute on, so a time right on the hour moves to the next one.
  return new Date(Math.ceil((Date.now() + hkOffset + 60000) / hour) * hour).toISOString().slice(0, 16);
}

function todayHK(): number {
  return new Date(Date.now() + hkOffset).getUTCDay();
}

// --- reading a schedule ---

const kinds: Array<{ kind: ScheduleKind; label: Key }> = [
  { kind: 'once', label: 'ruleKindOnce' },
  { kind: 'daily', label: 'ruleKindDaily' },
  { kind: 'weekdays', label: 'ruleKindWeekdays' },
  { kind: 'weekly', label: 'ruleKindWeekly' },
  { kind: 'firstuse', label: 'ruleKindFirstUse' },
  { kind: 'hourly', label: 'ruleKindHourly' },
  { kind: 'cron', label: 'ruleKindCron' },
  { kind: 'watch', label: 'ruleKindWatch' },
];

const busy = (s: ScheduleView) => s.runs[0]?.outcome === 'running' || s.runs[0]?.outcome === 'waiting';

/** The dot a schedule gets in the list and on its page. */
function scheduleDot(s: ScheduleView): string {
  const last = s.runs[0];
  if (last?.outcome === 'running') return 'starting';
  if (last?.outcome === 'waiting') return 'starting still';
  if (s.proposed) return 'starting still';
  if (!s.on) return 'stopped';
  return last?.outcome === 'failed' ? 'error' : 'ready';
}

/** Where the schedule stands, in a few words. */
function standing(t: T, lang: Lang, s: ScheduleView): string {
  const last = s.runs[0];
  const watch = s.rule.kind === 'watch';
  if (last?.outcome === 'waiting') return t('scheduleWaiting');
  if (last?.outcome === 'running') {
    if (!watch) return t('scheduleRunning');
    return last.nextCheck ? t('scheduleWatchNext', { at: shown(lang, last.nextCheck, false) }) : t('scheduleWatchChecking');
  }
  if (s.proposed) return t('scheduleProposed');
  if (!s.on) return t('scheduleOff');
  // Due already, it waits for the member to be at the computer.
  if (s.rule.kind === 'firstuse' && s.next && Date.parse(s.next) <= Date.now()) return t('scheduleFirstUseDue');
  return s.next ? t('scheduleNext', { at: shown(lang, s.next) }) : t('scheduleOn');
}

const outcomes: Record<RunOutcome, { label: Key; dot: string }> = {
  running: { label: 'runRunning', dot: 'starting' },
  waiting: { label: 'runWaiting', dot: 'starting still' },
  done: { label: 'runDone', dot: 'ready' },
  failed: { label: 'runFailed', dot: 'error' },
  stopped: { label: 'runStopped', dot: 'stopped' },
  skipped: { label: 'runSkipped', dot: 'stopped' },
  missed: { label: 'runMissed', dot: 'stopped' },
};

const reasons: Record<string, Key> = {
  here: 'whyHere', away: 'whyAway', unknown: 'whyUnknown', busy: 'whyBusy', limit: 'whyLimit', closed: 'whyClosed', gaveup: 'whyGaveUp', off: 'whyOff', chat: 'whyChat',
};

/** The schedule shown: the one picked, else the first, else the form of a new one. */
function shownId(picked: string, list: ScheduleView[]): string {
  if (picked === 'new' || list.some((s) => s.id === picked)) return picked;
  return list[0]?.id ?? 'new';
}

// --- the list column ---

export function SchedulesPane() {
  const t = useT();
  const lang = useStore((s) => s.lang);
  const listing = useStore((s) => s.schedules);
  const picked = useStore((s) => s.schedule);
  const list = listing.data?.schedules ?? [];
  const open = shownId(picked, list);
  return (
    <aside className="pane">
      <div className="pane-head">
        <span className="pane-title">{t('schedules')}</span>
        <span className="grow" />
        <button type="button" className="icon-btn sm" title={t('scheduleNew')} data-action="schedule-new" onClick={() => openSchedule('new')}>
          <IconPlus size={14} />
        </button>
      </div>
      <div className="side-scroll padded">
        {list.map((s) => (
          <div key={s.id} className={`nav-row${open === s.id ? ' open' : ''}`} data-schedule={s.id} onClick={() => openSchedule(s.id)}>
            <span className={`dot ${scheduleDot(s)}`} />
            <span className="agent-name" title={s.name}>{s.name}</span>
            {s.next && !busy(s) && <span className="nav-meta">{shown(lang, s.next)}</span>}
          </div>
        ))}
        {open === 'new' && (
          <div className="nav-row open" data-schedule="new">
            <IconPlus size={14} />
            <span className="agent-name">{t('scheduleNew')}</span>
          </div>
        )}
        {listing.data && list.length === 0 && <div className="session-empty flat">{t('schedulesNone')}</div>}
      </div>
    </aside>
  );
}

// --- the page ---

export function SchedulesView() {
  const t = useT();
  const listing = useStore((s) => s.schedules);
  const picked = useStore((s) => s.schedule);
  const list = listing.data?.schedules ?? [];
  const open = shownId(picked, list);
  const schedule = list.find((s) => s.id === open);
  return (
    <>
      <Header title={schedule ? schedule.name : t('scheduleNew')} />
      <div className="page">
        <div className="page-inner">
          {listing.error && <Problem text={listing.error} retry={() => void loadSchedules()} />}
          {!listing.data && listing.loading && <Spinner />}
          {listing.data && (
            <>
              {schedule ? <ScheduleHead schedule={schedule} /> : <p className="lead schedule-intro">{t('scheduleIntro')}</p>}
              <ScheduleForm key={schedule?.id ?? 'new'} schedule={schedule} />
              {schedule && <Runs schedule={schedule} />}
              <p className="page-note">{t(listing.data.background ? 'scheduleBackgroundWindows' : 'scheduleBackgroundMac')}</p>
            </>
          )}
        </div>
      </div>
    </>
  );
}

function ScheduleHead({ schedule: s }: { schedule: ScheduleView }) {
  const t = useT();
  const lang = useStore((x) => x.lang);
  const who = useStore((x) => nameAmong(x.agents, s.agent));
  const [switching, setSwitching] = useState(false);
  const watch = s.rule.kind === 'watch';
  const going = busy(s);
  const last = s.runs[0];
  const flip = async () => {
    setSwitching(true);
    await saveSchedule({ ...inputOf(s), on: !s.on });
    setSwitching(false);
  };
  const confirm = async () => {
    setSwitching(true);
    await confirmSchedule(s.id);
    setSwitching(false);
  };
  return (
    <section className="panel" data-panel={`schedule:${s.id}`} data-on={s.on}>
      <div className="panel-head">
        <span className="panel-icon"><IconClock size={18} /></span>
        <div className="panel-title">
          <h1 title={s.name}>{s.name}</h1>
          <div className="panel-sub">
            <span className={`dot ${scheduleDot(s)}`} />
            <span>{standing(t, lang, s)}</span>
            <span className="row-fact">{ruleText(t, lang, s.rule)}</span>
          </div>
        </div>
        <span className="grow" />
        {switching && <Spinner />}
        {s.proposed ? (
          <button type="button" className="btn small primary" data-action="schedule-confirm" disabled={switching} onClick={() => void confirm()}>
            {t('scheduleConfirm')}
          </button>
        ) : (
          <>
            <button
              type="button" className="btn small" data-action="schedule-run" disabled={going}
              title={going ? t('scheduleRunGoing') : undefined} onClick={() => void runScheduleNow(s.id)}
            >
              {t(watch ? 'scheduleWatchStart' : 'scheduleRunNow')}
            </button>
            <button
              type="button" role="switch" aria-checked={s.on} aria-label={t('enabled')} className="toggle" data-action="schedule-switch"
              disabled={switching} onClick={() => void flip()}
            />
          </>
        )}
      </div>
      {s.proposed && <p className="panel-text" data-proposed>{t('scheduleProposedHint', { agent: who })}</p>}
      {watch && going && last?.status && <p className="panel-text" data-watch-status>{last.status}</p>}
    </section>
  );
}

// --- the form ---

/** The fields of a schedule the form edits, in the order the Go side gives them. */
export function inputOf(s: ScheduleView): ScheduleInput {
  return {
    id: s.id, name: s.name, agent: s.agent, prompt: s.prompt, model: s.model, effort: s.effort, files: s.files ?? [],
    app: s.app, task: s.task, session: s.session ?? '', rule: cleanRule(s.rule), on: s.on, wake: s.wake, when: s.when,
    idleMinutes: s.idleMinutes, missed: s.missed, asks: s.asks, notify: s.notify, limitMinutes: s.limitMinutes,
  };
}

function fresh(agent: string): ScheduleInput {
  return {
    name: '', agent, prompt: '', model: '', effort: '', files: [], app: '', task: '', session: '', rule: { kind: 'daily', at: '09:00' },
    on: true, wake: false, when: '', idleMinutes: 10, missed: '', asks: '', notify: true, limitMinutes: 60,
  };
}

/** The rule with only what its kind uses, in one order: two rules compare by their text. */
function cleanRule(r: ScheduleRule): ScheduleRule {
  const out: ScheduleRule = { kind: r.kind, at: r.kind === 'watch' || r.kind === 'cron' ? '' : r.at };
  if (r.kind === 'cron') out.cron = (r.cron ?? '').trim().split(/\s+/).filter(Boolean).join(' ');
  if (r.kind === 'weekly') out.days = week.filter((d) => r.days?.includes(d)).sort((a, b) => a - b);
  // The first use comes round every day unless some are picked: all seven are every day.
  if (r.kind === 'firstuse' && r.days?.length && r.days.length < 7) out.days = week.filter((d) => r.days?.includes(d)).sort((a, b) => a - b);
  if (r.kind === 'hourly') out.hours = r.hours;
  if (r.kind === 'watch') {
    out.every = r.every;
    out.for = r.for;
  }
  return out;
}

/** The rule of another kind, keeping what it can of the one before. */
function ruleOfKind(kind: ScheduleKind, old: ScheduleRule): ScheduleRule {
  const time = /^\d\d:\d\d$/.test(old.at) ? old.at : old.kind === 'once' && old.at.length >= 16 ? old.at.slice(11, 16) : '09:00';
  switch (kind) {
    case 'once': return { kind, at: old.kind === 'once' ? old.at : nextHour() };
    case 'weekly': return { kind, at: time, days: old.days?.length ? old.days : [todayHK()] };
    case 'firstuse': return { kind, at: old.kind === 'daily' || old.kind === 'weekdays' || old.kind === 'weekly' ? time : '08:00', days: old.kind === 'weekdays' ? [1, 2, 3, 4, 5] : old.kind === 'weekly' ? old.days : undefined };
    case 'hourly': return { kind, at: time, hours: old.hours || 2 };
    case 'watch': return { kind, at: '', every: old.every || 10, for: old.for || 12 };
    case 'cron': return { kind, at: '', cron: old.cron || `${Number(time.slice(3, 5))} ${Number(time.slice(0, 2))} * * 1-5` };
    default: return { kind, at: time };
  }
}

const within = (n: number | undefined, low: number, high: number) => Number.isInteger(n) && n! >= low && n! <= high;

/** What stops the form from being saved, as the Go side would refuse it; '' when nothing does. */
function problemOf(d: ScheduleInput, agents: string[], forApp: boolean): Key | '' {
  const r = d.rule;
  if (forApp) {
    if (!d.app || !d.task) return 'schedulePickTask';
    if (r.kind === 'watch') return 'scheduleAppNoWatch';
  } else {
    if (!d.agent || !agents.includes(d.agent)) return 'schedulePickAgent';
    if (!d.prompt.trim()) return 'scheduleWritePrompt';
  }
  switch (r.kind) {
    case 'cron':
      if ((r.cron ?? '').trim().split(/\s+/).filter(Boolean).length !== 5) return 'scheduleCronFields';
      break;
    case 'once':
      if (!/^\d{4}-\d\d-\d\dT\d\d:\d\d$/.test(r.at)) return 'schedulePickDate';
      if (d.on && r.at <= hkClock()) return 'schedulePassed';
      break;
    case 'watch':
      if (!within(r.every, 5, 120)) return 'scheduleEveryRange';
      if (!within(r.for, 1, 72)) return 'scheduleForRange';
      break;
    default:
      if (!/^\d\d:\d\d$/.test(r.at)) return 'schedulePickTime';
      if (r.kind === 'weekly' && !r.days?.length) return 'schedulePickDays';
      if (r.kind === 'hourly' && !within(r.hours, 1, 24)) return 'scheduleHoursRange';
  }
  if (d.when && !within(d.idleMinutes, 1, 1440)) return 'scheduleIdleRange';
  if (!within(d.limitMinutes, 1, 1440)) return 'scheduleLimitRange';
  return '';
}

const number = (text: string) => (text.trim() === '' ? NaN : Number(text));

/** The most files a schedule sends, as the Go side allows (schedule.MaxFiles). */
const maxFiles = 20;

/** Something read from the Go side for the form: what it gave, or why it could not. */
interface Loaded<T> {
  data?: T;
  error?: string;
}

/** The apps the member may schedule, read while the form shows them. */
function useScheduleApps(on: boolean) {
  const [apps, setApps] = useState<Loaded<ScheduleApp[]>>({});
  const [asked, setAsked] = useState(0);
  useEffect(() => {
    if (!on) return;
    let live = true;
    setApps({});
    api.ScheduleApps().then(
      (data) => live && setApps({ data }),
      (e) => live && setApps({ error: errorText(e) }),
    );
    return () => {
      live = false;
    };
  }, [on, asked]);
  return { ...apps, retry: () => setAsked((n) => n + 1) };
}

/** The models of an assistant: those its menu has, else asked for once (only an assistant that is running has them). */
function useModels(agent: string): Models | undefined {
  const known = useStore((s) => s.models[agent]);
  const [asked, setAsked] = useState<Record<string, Models>>({});
  useEffect(() => {
    if (!agent || known || asked[agent]) return;
    let live = true;
    api.ListModels(agent).then((m) => live && setAsked((x) => ({ ...x, [agent]: m })), () => undefined);
    return () => {
      live = false;
    };
  }, [agent, known]); // eslint-disable-line react-hooks/exhaustive-deps
  return known ?? asked[agent];
}

/** The next times of a cron rule as the Go side reads it, or why it refuses it; asked a moment after the typing stops. */
function useCronTimes(cron: string): Loaded<string[]> & { for: string } {
  const [times, setTimes] = useState<Loaded<string[]> & { for: string }>({ for: '' });
  useEffect(() => {
    if (!cron) return;
    let live = true;
    const timer = setTimeout(() => {
      api.ScheduleTimes({ kind: 'cron', at: '', cron }).then(
        (data) => live && setTimes({ for: cron, data }),
        (e) => live && setTimes({ for: cron, error: errorText(e) }),
      );
    }, 300);
    return () => {
      live = false;
      clearTimeout(timer);
    };
  }, [cron]);
  return times;
}

/** What Windows' power plan says of wake timers, read while the switch shows. */
function useWake(on: boolean): WakeView | null {
  const [wake, setWake] = useState<WakeView | null>(null);
  useEffect(() => {
    if (!on) return;
    let live = true;
    api.ComputerWake().then((w) => live && setWake(w), () => undefined);
    return () => {
      live = false;
    };
  }, [on]);
  return wake;
}

function ScheduleForm({ schedule }: { schedule?: ScheduleView }) {
  const t = useT();
  const lang = useStore((s) => s.lang);
  const agents = useStore((s) => s.agents);
  const current = useStore((s) => s.agent);
  const canWake = useStore((s) => !!s.schedules.data?.wake);
  const managed = agents.filter((a) => a.managed).map((a) => a.name);
  const [draft, setDraft] = useState<ScheduleInput>(() =>
    schedule ? inputOf(schedule) : fresh(managed.includes(current) ? current : managed[0] ?? ''),
  );
  const [forApp, setForApp] = useState(() => !!schedule?.app);
  const [more, setMore] = useState(false);
  const [saving, setSaving] = useState(false);
  const [attaching, setAttaching] = useState(false);
  const change = (patch: Partial<ScheduleInput>) => setDraft((d) => ({ ...d, ...patch }));
  const rule = (patch: Partial<ScheduleRule>) => setDraft((d) => ({ ...d, rule: { ...d.rule, ...patch } }));
  const r = draft.rule;
  const watch = r.kind === 'watch';
  // The first time each day the member is at the computer: being there is its condition, and a time passed is what it waits out.
  const firstUse = r.kind === 'firstuse';
  // The conversation the runs can reply in: the one it replies in, or the one the assistant proposed it from.
  const home = schedule?.session || schedule?.origin || '';
  const apps = useScheduleApps(forApp);
  const models = useModels(forApp ? '' : draft.agent);
  const cron = r.kind === 'cron' ? cleanRule(r).cron ?? '' : '';
  const times = useCronTimes(cron);
  const cronError = cron && times.for === cron && times.error ? cronProblem(t, times.error) : '';
  const wake = useWake(canWake && draft.wake);
  // The switch of a saved schedule is on its head and takes effect at once: the form leaves it be.
  const same = (a: ScheduleInput) => JSON.stringify({ ...a, on: false, rule: cleanRule(a.rule) });
  const edited = !!schedule && same(draft) !== same(inputOf(schedule));
  // A proposal saved from the form is confirmed as it reads there.
  const changed = !schedule || schedule.proposed || edited;
  const problem = problemOf(schedule ? { ...draft, on: schedule.on } : draft, managed, forApp);
  const agentList = schedule && schedule.agent && !managed.includes(schedule.agent) ? [...managed, schedule.agent] : managed;
  const app = apps.data?.find((a) => a.id === draft.app);
  const task = app?.tasks.find((x) => x.id === draft.task);
  const modelList = models?.items ?? [];
  const levels = modelList.find((m) => m.id === draft.model)?.variants ?? [];
  const kindsShown = forApp ? kinds.filter((k) => k.kind !== 'watch') : kinds;

  // With no app picked yet, the first one offered and its first task are.
  const first = forApp && !draft.app ? apps.data?.[0] : undefined;
  useEffect(() => {
    if (first) setDraft((d) => (d.app ? d : { ...d, app: first.id, task: first.tasks[0]?.id ?? '' }));
  }, [first]);

  const save = async () => {
    if (problem || cronError || !changed || saving) return;
    setSaving(true);
    const saved = await saveSchedule({ ...draft, rule: cleanRule(draft.rule), on: schedule ? schedule.on || schedule.proposed : draft.on });
    setSaving(false);
    if (saved) setDraft(inputOf(saved));
  };

  // A conversation, or one of an app's tasks: an app has no watch.
  const runApp = (yes: boolean) => {
    setForApp(yes);
    setDraft((d) => (yes
      ? { ...d, rule: d.rule.kind === 'watch' ? ruleOfKind('daily', d.rule) : d.rule }
      : { ...d, app: '', task: '' }));
  };

  // Files go where the assistant can read them, so they belong to its project.
  const attach = async (folder: boolean) => {
    setAttaching(true);
    try {
      const picked = folder ? await api.AttachFolder(draft.agent, t('attachFolderTitle')) : await api.AttachFiles(draft.agent);
      setDraft((d) => {
        const files = [...d.files];
        for (const p of picked ?? []) if (!files.some((f) => f.path === p.path)) files.push({ name: p.name, path: p.path });
        return { ...d, files: files.slice(0, maxFiles) };
      });
    } catch (e) {
      fail(e);
    } finally {
      setAttaching(false);
    }
  };

  if (managed.length === 0 && !schedule && !forApp) {
    return (
      <>
        <div className="notice">{t('scheduleNoAgents')}</div>
        <button type="button" className="btn small schedule-app-instead" data-action="schedule-app" onClick={() => runApp(true)}>
          {t('scheduleAppInstead')}
        </button>
      </>
    );
  }

  return (
    <form
      className="schedule-form" data-kind={r.kind} data-for={forApp ? 'app' : 'chat'}
      onSubmit={(e) => {
        e.preventDefault();
        void save();
      }}
    >
      {schedule && <div className="page-section">{t('scheduleSettings')}</div>}
      <div className="field">
        <span>{t('scheduleWhat')}</span>
        <div className="segmented" role="radiogroup" aria-label={t('scheduleWhat')}>
          <button type="button" role="radio" aria-checked={!forApp} className={forApp ? '' : 'on'} data-what="chat" onClick={() => runApp(false)}>
            {t('scheduleWhatChat')}
          </button>
          <button type="button" role="radio" aria-checked={forApp} className={forApp ? 'on' : ''} data-what="app" onClick={() => runApp(true)}>
            {t('scheduleWhatApp')}
          </button>
        </div>
      </div>
      {forApp ? (
        <>
          {apps.error && <Problem text={apps.error} retry={apps.retry} />}
          {!apps.data && !apps.error && <Spinner />}
          {apps.data && apps.data.length === 0 && !draft.app && <div className="notice">{t('scheduleNoApps')}</div>}
          {(!!apps.data?.length || !!draft.app) && (
            <>
              <div className="grid2">
                <label className="field">
                  <span>{t('scheduleApp')}</span>
                  <select
                    value={draft.app} data-field="app"
                    onChange={(e) => {
                      const next = apps.data?.find((a) => a.id === e.target.value);
                      change({ app: e.target.value, task: next?.tasks[0]?.id ?? '' });
                    }}
                  >
                    {!draft.app && <option value="" />}
                    {apps.data?.map((a) => <option key={a.id} value={a.id}>{a.name}</option>)}
                    {draft.app && apps.data && !app && <option value={draft.app}>{t('scheduleAppGone', { name: draft.app })}</option>}
                    {draft.app && !apps.data && <option value={draft.app}>{draft.app}</option>}
                  </select>
                </label>
                <label className="field">
                  <span>{t('scheduleTask')}</span>
                  <select value={draft.task} data-field="task" onChange={(e) => change({ task: e.target.value })}>
                    {!draft.task && <option value="" />}
                    {app?.tasks.map((x) => <option key={x.id} value={x.id}>{x.name}</option>)}
                    {draft.task && !task && <option value={draft.task}>{draft.task}</option>}
                  </select>
                </label>
              </div>
              {task?.description && <p className="schedule-task-text" data-task-text>{task.description}</p>}
            </>
          )}
          <label className="field">
            <span>{t('scheduleName')}</span>
            <input
              value={draft.name} maxLength={80} placeholder={task?.name ?? ''} data-field="name"
              onChange={(e) => change({ name: e.target.value })}
            />
            <small>{t('scheduleAppHint')}</small>
          </label>
        </>
      ) : (
        <>
          <div className="grid2">
            <label className="field">
              <span>{t('scheduleAgent')}</span>
              <select value={draft.agent} data-field="agent" onChange={(e) => change({ agent: e.target.value, files: [], model: '', effort: '' })}>
                {!draft.agent && <option value="" />}
                {agentList.map((name) => (
                  <option key={name} value={name}>{managed.includes(name) ? nameAmong(agents, name) : t('scheduleAgentGone', { name })}</option>
                ))}
              </select>
            </label>
            <label className="field">
              <span>{t('scheduleName')}</span>
              <input value={draft.name} maxLength={80} placeholder={t('scheduleNameHint')} data-field="name" onChange={(e) => change({ name: e.target.value })} />
            </label>
          </div>
          <label className="field">
            <span>{t(watch ? 'scheduleWatchPrompt' : 'schedulePrompt')}</span>
            <textarea
              rows={5} value={draft.prompt} maxLength={20000} data-field="prompt"
              placeholder={t(watch ? 'scheduleWatchExample' : 'schedulePromptExample')} onChange={(e) => change({ prompt: e.target.value })}
            />
            <small>{t(watch ? 'scheduleWatchHint' : draft.session ? 'schedulePromptHintHere' : 'schedulePromptHint')}</small>
          </label>
          <div className="schedule-files" data-field="files">
            {draft.files.map((f) => (
              <ComposerFile
                key={f.path} agent={draft.agent} name={f.name} path={f.path}
                onRemove={() => change({ files: draft.files.filter((x) => x.path !== f.path) })}
              />
            ))}
            <button
              type="button" className="btn small" data-action="schedule-attach" title={t('scheduleFilesHint')}
              disabled={!managed.includes(draft.agent) || attaching || draft.files.length >= maxFiles} onClick={() => void attach(false)}
            >
              {t('attachFiles')}
            </button>
            <button
              type="button" className="btn small" data-action="schedule-attach-folder" title={t('scheduleFilesHint')}
              disabled={!managed.includes(draft.agent) || attaching || draft.files.length >= maxFiles} onClick={() => void attach(true)}
            >
              {t('attachFolder')}
            </button>
            {attaching && <Spinner />}
          </div>
        </>
      )}

      <div className="field">
        <span>{t('scheduleWhen')}</span>
        <div className="segmented" role="radiogroup" aria-label={t('scheduleWhen')}>
          {kindsShown.map((k) => (
            <button
              key={k.kind} type="button" role="radio" aria-checked={r.kind === k.kind} className={r.kind === k.kind ? 'on' : ''} data-rule={k.kind}
              onClick={() => change({ rule: ruleOfKind(k.kind, r) })}
            >
              {t(k.label)}
            </button>
          ))}
        </div>
      </div>
      <div className="schedule-rule">
        {r.kind === 'once' && (
          <label className="field inline">
            <span>{t('scheduleAtDate')}</span>
            <input type="datetime-local" value={r.at} min={hkClock()} data-field="at" onChange={(e) => rule({ at: e.target.value })} />
          </label>
        )}
        {(r.kind === 'weekly' || firstUse) && (
          <div className="field inline">
            <span>{t(firstUse ? 'scheduleDaysOptional' : 'scheduleDays')}</span>
            <div className="conn-choices" role="group" aria-label={t('scheduleDays')}>
              {week.map((d) => {
                const on = !!r.days?.includes(d);
                return (
                  <button
                    key={d} type="button" className={`conn-choice${on ? ' on' : ''}`} aria-pressed={on} data-day={d}
                    onClick={() => rule({ days: on ? (r.days ?? []).filter((x) => x !== d) : [...(r.days ?? []), d] })}
                  >
                    {dayName(lang, d)}
                  </button>
                );
              })}
            </div>
          </div>
        )}
        {r.kind === 'hourly' && (
          <label className="field inline">
            <span>{t('scheduleEveryHours')}</span>
            <input type="number" min={1} max={24} value={Number.isNaN(r.hours) ? '' : r.hours ?? ''} data-field="hours" onChange={(e) => rule({ hours: number(e.target.value) })} />
          </label>
        )}
        {r.kind === 'cron' && (
          <label className="field inline">
            <span>{t('scheduleCron')}</span>
            <input
              value={r.cron ?? ''} maxLength={200} spellCheck={false} autoComplete="off" placeholder="0 9 * * 1-5" data-field="cron"
              onChange={(e) => rule({ cron: e.target.value })}
            />
          </label>
        )}
        {r.kind !== 'once' && r.kind !== 'watch' && r.kind !== 'cron' && (
          <label className="field inline">
            <span>{t(r.kind === 'hourly' || firstUse ? 'scheduleFrom' : 'scheduleAt')}</span>
            <input type="time" value={r.at} data-field="at" onChange={(e) => rule({ at: e.target.value })} />
          </label>
        )}
        {watch && (
          <>
            <label className="field inline">
              <span>{t('scheduleEveryMinutes')}</span>
              <input type="number" min={5} max={120} value={Number.isNaN(r.every) ? '' : r.every ?? ''} data-field="every" onChange={(e) => rule({ every: number(e.target.value) })} />
            </label>
            <label className="field inline">
              <span>{t('scheduleForHours')}</span>
              <input type="number" min={1} max={72} value={Number.isNaN(r.for) ? '' : r.for ?? ''} data-field="for" onChange={(e) => rule({ for: number(e.target.value) })} />
            </label>
          </>
        )}
        {!watch && <small className="schedule-zone">{t('scheduleZone')}</small>}
      </div>
      {firstUse && <p className="schedule-times" data-firstuse-hint>{t('scheduleFirstUseHint')}</p>}
      {r.kind === 'cron' && (
        <div className="schedule-times" data-times>
          <span>{t('scheduleCronHint')}</span>{' '}
          {cronError ? (
            <span className="bad" data-problem="cron">{cronError}</span>
          ) : times.for === cron && times.data ? (
            <span>{t('scheduleCronNext', { times: times.data.map((x) => shown(lang, x)).join(t('effortSep')) })}</span>
          ) : null}
        </div>
      )}

      {!watch && !firstUse && <Condition draft={draft} change={change} />}

      {!forApp && home && (
        <Choice label={t('scheduleReply')} hint={t('scheduleReplyHint')}>
          <select value={draft.session ? 'here' : 'new'} data-field="reply" onChange={(e) => change({ session: e.target.value === 'here' ? home : '' })}>
            <option value="here">{t('scheduleReplyHere')}</option>
            <option value="new">{t('scheduleReplyNew')}</option>
          </select>
        </Choice>
      )}

      <button type="button" className={`disclosure${more ? ' open' : ''}`} aria-expanded={more} onClick={() => setMore(!more)}>
        <IconChevron size={14} />
        {t('scheduleMore')}
      </button>
      {more && (
        <div className="advanced">
          {!watch && !firstUse && (
            <Choice label={t('scheduleMissed')} hint={t('scheduleMissedHint')}>
              <select value={draft.missed} data-field="missed" onChange={(e) => change({ missed: e.target.value as ScheduleInput['missed'] })}>
                <option value="">{t('scheduleMissedRun')}</option>
                <option value="skip">{t('scheduleMissedSkip')}</option>
              </select>
            </Choice>
          )}
          {!forApp && (
            <Choice label={t('scheduleModel')} hint={t('scheduleModelHint')}>
              <select value={draft.model} data-field="model" onChange={(e) => change({ model: e.target.value, effort: '' })}>
                <option value="">{t('scheduleModelOwn')}</option>
                {providers(modelList).map(([provider, items]) => (
                  <optgroup key={provider} label={provider}>
                    {items.map((m) => <option key={m.id} value={m.id}>{m.name}</option>)}
                  </optgroup>
                ))}
                {draft.model && !modelList.some((m) => m.id === draft.model) && <option value={draft.model}>{draft.model}</option>}
              </select>
            </Choice>
          )}
          {!forApp && draft.model && (levels.length > 0 || draft.effort) && (
            <Choice label={t('scheduleEffort')} hint={t('scheduleEffortHint')}>
              <select value={draft.effort} data-field="effort" onChange={(e) => change({ effort: e.target.value })}>
                <option value="">{effortLabel('', t)}</option>
                {levels.map((v) => <option key={v} value={v}>{effortLabel(v, t)}</option>)}
                {draft.effort && !levels.includes(draft.effort) && <option value={draft.effort}>{effortLabel(draft.effort, t)}</option>}
              </select>
            </Choice>
          )}
          {!forApp && (
            <Choice label={t('scheduleAsks')} hint={t('scheduleAsksHint')}>
              <select value={draft.asks} data-field="asks" onChange={(e) => change({ asks: e.target.value as ScheduleInput['asks'] })}>
                <option value="">{t('scheduleAsksWait')}</option>
                <option value="refuse">{t('scheduleAsksRefuse')}</option>
              </select>
            </Choice>
          )}
          <Choice label={t('scheduleLimit')} hint={t('scheduleLimitHint')}>
            <input
              type="number" min={1} max={1440} value={Number.isNaN(draft.limitMinutes) ? '' : draft.limitMinutes} data-field="limit"
              onChange={(e) => change({ limitMinutes: number(e.target.value) })}
            />
          </Choice>
          {!watch && (
            <label className="switch" data-field="notify">
              <input type="checkbox" checked={draft.notify} onChange={(e) => change({ notify: e.target.checked })} />
              <span className="switch-track" />
              <span className="switch-text">
                <b>{t('scheduleNotify')}</b>
                <small>{t('scheduleNotifyHint')}</small>
              </span>
            </label>
          )}
          {(canWake || draft.wake) && !firstUse && (
            <>
              <label className="switch" data-field="wake">
                <input type="checkbox" checked={draft.wake} disabled={!canWake} onChange={(e) => change({ wake: e.target.checked })} />
                <span className="switch-track" />
                <span className="switch-text">
                  <b>{t('scheduleWake')}</b>
                  <small>{t('scheduleWakeHint')}</small>
                </span>
              </label>
              {draft.wake && wake && <WakeLine wake={wake} />}
            </>
          )}
        </div>
      )}

      {!schedule && (
        <label className="switch" data-field="on">
          <input type="checkbox" checked={draft.on} onChange={(e) => change({ on: e.target.checked })} />
          <span className="switch-track" />
          <span className="switch-text">
            <b>{t(watch ? 'scheduleStartNow' : 'scheduleOnNow')}</b>
            <small>{t(watch ? 'scheduleStartNowHint' : 'scheduleOnNowHint')}</small>
          </span>
        </label>
      )}

      <div className="panel-actions schedule-actions">
        <button type="submit" className="btn primary" data-action="schedule-save" disabled={!!problem || !!cronError || !changed || saving}>
          {t(schedule?.proposed ? (edited ? 'scheduleSaveConfirm' : 'scheduleConfirm') : schedule ? 'save' : watch && draft.on ? 'scheduleCreateWatch' : 'scheduleCreate')}
        </button>
        {schedule && edited && (
          <button type="button" className="btn ghost" onClick={() => setDraft(inputOf(schedule))}>{t('scheduleDiscard')}</button>
        )}
        {saving && <Spinner />}
        {problem && (edited || !schedule) && <span className="foot-note" data-problem={problem}>{t(problem)}</span>}
        <span className="grow" />
        {schedule && (
          <button type="button" className="btn danger-text" data-action="schedule-remove" onClick={() => openDialog({ kind: 'remove-schedule', id: schedule.id, name: schedule.name })}>
            {t('delete')}
          </button>
        )}
      </div>
    </form>
  );
}

/** Why the Go side refuses a cron expression (internal/schedule/cron.go), in the member's language; a field it cannot read, with Go's own words on which. */
function cronProblem(t: T, error: string): string {
  if (/minutes apart/.test(error)) return t('scheduleCronGap');
  if (/never comes due/.test(error)) return t('scheduleCronNever');
  return t('scheduleCronBad', { why: error });
}

/** The models by provider, as the model menu groups them, in the order of the list. */
function providers(models: Model[]): Array<[string, Model[]]> {
  const groups = new Map<string, Model[]>();
  for (const m of models) {
    const name = m.providerName || m.provider || '';
    groups.set(name, [...(groups.get(name) ?? []), m]);
  }
  return [...groups];
}

/** What stands in the way of waking the computer, or when Spark wakes it next. */
function WakeLine({ wake }: { wake: WakeView }) {
  const t = useT();
  const lang = useStore((s) => s.lang);
  const blocked = (v: string) => v === 'off' || v === 'important';
  if (wake.error) return <small className="schedule-wake" data-wake="error"><span className="bad">{wake.error}</span></small>;
  if (blocked(wake.timers.plugged)) return <small className="schedule-wake" data-wake="off"><span className="bad">{t('wakeTimersOff')}</span></small>;
  const battery = blocked(wake.timers.battery) ? t('wakeTimersBattery') : '';
  const next = wake.at ? t('wakeNext', { at: shown(lang, wake.at) }) : '';
  if (!battery && !next) return null;
  return <small className="schedule-wake" data-wake={battery ? 'battery' : 'on'}>{[next, battery].filter(Boolean).join(' ')}</small>;
}

/** A setting of the folded part: its name and what it means to the left, the choice to the right. */
function Choice({ label, hint, children }: { label: string; hint: string; children: ReactNode }) {
  return (
    <label className="setting schedule-choice">
      <span className="setting-main">
        <span className="setting-name">{label}</span>
        <span className="setting-hint">{hint}</span>
      </span>
      {children}
    </label>
  );
}

/** When a run may go ahead: read once when it is due, with what the computer says now beside it. */
function Condition({ draft, change }: { draft: ScheduleInput; change: (patch: Partial<ScheduleInput>) => void }) {
  const t = useT();
  const presence = usePresence(draft.when !== '');
  const options: Array<{ when: ScheduleWhen; label: Key; hint: Key }> = [
    { when: '', label: 'whenAnytime', hint: 'whenAnytimeHint' },
    { when: 'away', label: 'whenAway', hint: 'whenAwayHint' },
    { when: 'here', label: 'whenHere', hint: 'whenHereHint' },
  ];
  return (
    <div className="field" data-field="when">
      <span>{t('scheduleCondition')}</span>
      <div className="choices">
        {options.map((o) => (
          <label key={o.when || 'any'} className="choice">
            <input type="radio" name="schedule-when" checked={draft.when === o.when} onChange={() => change({ when: o.when })} />
            <span className="share-choice-text">
              <span>{t(o.label)}</span>
              <small>{t(o.hint, { minutes: String(Number.isNaN(draft.idleMinutes) ? 10 : draft.idleMinutes) })}</small>
            </span>
          </label>
        ))}
      </div>
      {draft.when !== '' && (
        <div className="schedule-idle">
          <label className="field inline">
            <span>{t('scheduleIdle')}</span>
            <input
              type="number" min={1} max={1440} value={Number.isNaN(draft.idleMinutes) ? '' : draft.idleMinutes} data-field="idle"
              onChange={(e) => change({ idleMinutes: number(e.target.value) })}
            />
          </label>
          <PresenceLine presence={presence} when={draft.when} idle={draft.idleMinutes} />
        </div>
      )}
    </div>
  );
}

/** What the computer says of the member, read every few seconds while it matters. */
function usePresence(on: boolean): PresenceView | null {
  const [presence, setPresence] = useState<PresenceView | null>(null);
  useEffect(() => {
    if (!on) return;
    let live = true;
    const read = () => void api.ComputerPresence().then((p) => live && setPresence(p)).catch(() => undefined);
    read();
    const timer = setInterval(read, 5000);
    return () => {
      live = false;
      clearInterval(timer);
    };
  }, [on]);
  return presence;
}

function PresenceLine({ presence: p, when, idle }: { presence: PresenceView | null; when: ScheduleWhen; idle: number }) {
  const t = useT();
  if (!p) return null;
  if (!p.known) return <small className="presence-now" data-presence="unknown"><span className="bad">{t('presenceUnknown')}</span></small>;
  const minutes = Math.floor(p.idleSeconds / 60);
  const away = p.locked || p.idleSeconds >= Math.max(Number.isNaN(idle) ? 10 : idle, 1) * 60;
  const now = p.locked ? t('presenceLocked') : minutes >= 1 ? t('presenceIdle', { minutes: String(minutes) }) : t('presenceActive');
  const goes = when === 'away' ? away : !away;
  return (
    <small className="presence-now" data-presence={away ? 'away' : 'here'}>
      {now} <span className={goes ? 'ok' : 'bad'}>{t(goes ? 'presenceGoes' : 'presenceSkips')}</span>
    </small>
  );
}

// --- runs ---

function Runs({ schedule }: { schedule: ScheduleView }) {
  const t = useT();
  return (
    <>
      <div className="page-section">{t('scheduleRuns')}</div>
      {schedule.runs.length === 0 ? (
        <div className="notice">{t('scheduleRunsNone')}</div>
      ) : (
        <div className="rows">{schedule.runs.map((run, i) => <RunRow key={run.id} run={run} schedule={schedule} first={i === 0} />)}</div>
      )}
    </>
  );
}

function RunRow({ run, schedule, first }: { run: ScheduleRun; schedule: ScheduleView; first: boolean }) {
  const t = useT();
  const lang = useStore((s) => s.lang);
  const o = outcomes[run.outcome] ?? { label: 'runStopped', dot: 'stopped' };
  const why = run.error || (run.why && reasons[run.why] ? t(reasons[run.why]) : '');
  const watch = schedule.rule.kind === 'watch';
  // A watch says where it stands; an app's task, what it did.
  const said = watch || !!schedule.app;
  const open = run.session && schedule.agent ? () => openRun(schedule.agent, run.session!) : undefined;
  return (
    <section
      className={`row-item run${open ? '' : ' still'}`} data-run={run.id} data-outcome={run.outcome}
      onClick={open}
    >
      <div className="row-main">
        <h1>
          {shown(lang, run.due || run.started)}
          {!run.due && !watch && <span className="tag run-hand">{t('runByHand')}</span>}
        </h1>
        <div className="panel-sub">
          <span className={`dot ${o.dot}`} />
          <span>{t(o.label)}</span>
          {why && <span className="row-fact run-why" title={why}>{why}</span>}
          {watch && !!run.checks && <span className="row-fact">{t('runChecks', { count: String(run.checks) })}</span>}
          {watch && first && run.nextCheck && <span className="row-fact">{t('runNextCheck', { at: shown(lang, run.nextCheck, false) })}</span>}
        </div>
        {said && run.status && <div className="run-status" title={run.status}>{run.status}</div>}
      </div>
      {open && (
        <button
          type="button" className="btn small" data-action="run-open"
          onClick={(e) => {
            e.stopPropagation();
            open();
          }}
        >
          {t('runOpen')}
        </button>
      )}
    </section>
  );
}
