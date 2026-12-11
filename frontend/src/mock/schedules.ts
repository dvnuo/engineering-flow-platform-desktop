// Scheduled conversations in the stand-in: kept in memory, due times worked
// out roughly as the Go side does (internal/schedule), and a run that opens a
// conversation of its own or replies in the one it was set up in. The demo
// assistant proposes one when asked for something every day (proposeInDemo),
// and the card in its conversation confirms it. Nothing comes due by the clock here: Run now and
// Start watching show a run. ?schedules=none starts with none, ?presence=unknown
// stands for a computer that cannot tell whether its member is there. A
// scheduled app task loads a small page in the hidden frame, as Spark does,
// which ends the run with spark.schedule.done.

import type {
  AppCard, PresenceView, ScheduleApp, ScheduleInput, ScheduleList, ScheduleRule, ScheduleRun, ScheduledAppView, ScheduleView, WakeView,
} from '../api';
import { emit, id, query, sleep } from './core';

/** What a run needs of the rest of the stand-in. */
export interface ScheduleHost {
  /** The assistants with a project folder. */
  agents(): string[];
  /** Starts the assistant if it is not, and settles once it is connected, with its model and thinking level. */
  ready(agent: string): Promise<{ model: string; effort: string }>;
  /** A new conversation with that title, told to the page; its id. */
  open(agent: string, title: string): Promise<string>;
  send(agent: string, session: string, text: string, model: string, effort: string): Promise<void>;
  busy(agent: string, session: string): boolean;
  /** Whether the conversation is still there. */
  has(agent: string, session: string): boolean;
  /** A conversation made when the stand-in started, by its title. */
  seeded(agent: string, title: string): string | undefined;
  /** The apps from the Portal the member allowed, with the tasks they offer. */
  apps(): ScheduleApp[];
  /** The app's card and what it was allowed, for a run; throws when it is gone or not allowed. */
  app(appId: string): { card: AppCard; allowed: string[] };
}

const minute = 60 * 1000;
const hour = 60 * minute;
const day = 24 * hour;
const hkOffset = 8 * hour;
const iso = (ms: number) => new Date(ms).toISOString();
/** Hong Kong's wall clock as 2006-01-02T15:04. */
const hkClock = (ms: number) => new Date(ms + hkOffset).toISOString().slice(0, 16);
const fromHK = (clock: string) => Date.parse(`${clock}:00+08:00`);

// --- cron, as internal/schedule/cron.go reads it ---

const months = ['JAN', 'FEB', 'MAR', 'APR', 'MAY', 'JUN', 'JUL', 'AUG', 'SEP', 'OCT', 'NOV', 'DEC'];
const weekdays = ['SUN', 'MON', 'TUE', 'WED', 'THU', 'FRI', 'SAT'];
const bounds: Array<[number, number, string[]]> = [[0, 59, []], [0, 23, []], [1, 31, []], [1, 12, months], [0, 7, weekdays]];

interface Cron {
  sets: Array<Set<number>>;
  anyDay: boolean;
  anyWeekday: boolean;
}

function cronOf(expr: string): Cron {
  const fields = expr.trim().split(/\s+/).filter(Boolean);
  if (fields.length !== 5) throw 'a cron expression has 5 fields: minute hour day month weekday';
  const sets = fields.map((field, i) => {
    const [low, high, names] = bounds[i];
    const value = (text: string) => {
      const named = names.indexOf(text.toUpperCase());
      const n = named >= 0 ? named + (i === 3 ? 1 : 0) : /^\d+$/.test(text) ? Number(text) : NaN;
      if (!(n >= low && n <= high)) throw `${text} is not a value of field ${i + 1}`;
      return n;
    };
    const out = new Set<number>();
    for (const part of field.split(',')) {
      const [range, stepText] = part.split('/');
      const step = stepText === undefined ? 1 : Number(stepText);
      if (!Number.isInteger(step) || step < 1) throw `${part} has a bad step`;
      let from = low;
      let to = high;
      if (range !== '*') {
        const [a, b] = range.split('-');
        from = value(a);
        to = b === undefined ? (stepText === undefined ? from : high) : value(b);
      }
      if (from > to) throw `${part} runs backwards`;
      for (let n = from; n <= to; n += step) out.add(i === 4 && n === 7 ? 0 : n);
    }
    return out;
  });
  return { sets, anyDay: fields[2].startsWith('*'), anyWeekday: fields[4].startsWith('*') };
}

/** The first time after `after` the rule matches, in Hong Kong time; 0 when none within five years. */
function cronNext(c: Cron, after: number): number {
  const [mins, hours, days, mons, wdays] = c.sets;
  let t = Math.floor((after + hkOffset) / minute) * minute + minute; // Hong Kong's wall clock, as UTC
  const end = t + 5 * 366 * day;
  while (t < end) {
    const d = new Date(t);
    const dayOk = days.has(d.getUTCDate());
    const weekdayOk = wdays.has(d.getUTCDay());
    const onDay = c.anyDay || c.anyWeekday ? dayOk && weekdayOk : dayOk || weekdayOk;
    if (!mons.has(d.getUTCMonth() + 1) || !onDay) {
      t = Date.UTC(d.getUTCFullYear(), d.getUTCMonth(), d.getUTCDate() + 1);
    } else if (!hours.has(d.getUTCHours())) {
      t = Date.UTC(d.getUTCFullYear(), d.getUTCMonth(), d.getUTCDate(), d.getUTCHours() + 1);
    } else if (!mins.has(d.getUTCMinutes())) {
      t += minute;
    } else {
      return t - hkOffset;
    }
  }
  return 0;
}

/** Refuses what the Go side refuses: a rule that never comes due, or runs closer than 5 minutes. */
function checkCron(c: Cron) {
  let t = cronNext(c, Date.UTC(2026, 0, 1));
  if (!t) throw 'the cron expression never comes due';
  for (let i = 0; i < 300; i++) {
    const next = cronNext(c, t);
    if (!next) return;
    if (next - t < 5 * minute) throw 'runs must be at least 5 minutes apart';
    t = next;
  }
}

function nextOf(rule: ScheduleRule, after: number): number {
  if (rule.kind === 'watch') return 0;
  if (rule.kind === 'cron') return cronNext(cronOf(rule.cron ?? ''), after);
  if (rule.kind === 'once') {
    const at = fromHK(rule.at);
    return at > after ? at : 0;
  }
  if (rule.kind === 'hourly') {
    const start = fromHK(`2026-01-01T${rule.at}`);
    const step = (rule.hours || 1) * hour;
    return after < start ? start : start + (Math.floor((after - start) / step) + 1) * step;
  }
  for (let d = 0; d < 8; d++) {
    const at = fromHK(`${hkClock(after + d * day).slice(0, 10)}T${rule.at}`);
    const weekday = new Date(at + hkOffset).getUTCDay();
    const fits = rule.kind === 'daily' || (rule.kind === 'weekdays' && weekday >= 1 && weekday <= 5) || (rule.kind === 'weekly' && !!rule.days?.includes(weekday))
      || (rule.kind === 'firstuse' && (!rule.days?.length || rule.days.includes(weekday)));
    if (at > after && fits) return at;
  }
  return 0;
}

// --- scheduled app runs ---

/** The page of a scheduled app run: it asks for its task, keeps a note, and says it is done. */
const taskPage = `<!doctype html><meta charset="utf-8"><script>
let n = 0; const waiting = new Map();
addEventListener('message', (e) => { const m = e.data; if (m && waiting.has(m.id)) { waiting.get(m.id)(m); waiting.delete(m.id); } });
const call = (method, params = {}) => new Promise((r) => { const id = ++n; waiting.set(id, r); parent.postMessage({ jsonrpc: '2.0', id, method, params }, '*'); });
(async () => {
  const info = (await call('spark.initialize')).result || {};
  const task = info.scheduled;
  const copy = await call('spark.ui.copy', { text: 'no one is watching' });
  await call('spark.storage.set', { key: 'daily-note', value: new Date().toISOString() });
  await call('spark.schedule.done', { text: 'Saved the daily note for ' + (task ? task.name : 'no task') + (copy.error ? ' (copy refused, as it should be)' : '') + '.' });
})();
</script>`;

/** The scheduled app runs going now, by session, and how each ends. */
const appRuns = new Map<string, { view: ScheduledAppView; finish: (ok: boolean, text: string) => void; started: () => void }>();

/** What a scheduled run's page calls of its own: undefined for any other call. */
export function scheduledCall(session: string, method: string, params: Record<string, unknown>): unknown {
  const run = appRuns.get(session);
  if (!run || !method.startsWith('spark.schedule.')) return undefined;
  const text = String(params.text ?? '').slice(0, 500);
  if (method === 'spark.schedule.started') run.started();
  else if (method === 'spark.schedule.done') run.finish(true, text);
  else if (method === 'spark.schedule.fail') run.finish(false, text);
  else return undefined;
  return {};
}

const going = (s: ScheduleView) => s.runs[0]?.outcome === 'running' || s.runs[0]?.outcome === 'waiting';

const blank = { model: '', effort: '', files: [], app: '', task: '', wake: false, session: '', origin: '', chat: false, proposed: false, replaces: '' };

/** The line under a scheduled prompt, in the member's language, as internal/desktop/words.go words it. */
function sentBy(name: string): string {
  const at = hkClock(Date.now()).replace('T', ' ');
  const lang = document.documentElement.lang;
  if (lang === 'zh-Hans') return `（由定时任务「${name}」发送，香港时间 ${at}。）`;
  if (lang.startsWith('zh')) return `（由定時任務「${name}」發送，香港時間 ${at}。）`;
  return `(Sent by the schedule “${name}”, ${at}, Hong Kong time.)`;
}

/** What the demo assistant's efp schedule add does: a proposal from that conversation, replying in it. */
export let proposeInDemo: ((agent: string, session: string, prompt: string, name: string, rule: ScheduleRule) => ScheduleView) | null = null;

export function demoSchedules(host: ScheduleHost) {
  const now = Date.now();
  const ago = (hours: number) => iso(now - hours * hour);
  const mac = query.get('os') === 'mac';
  let schedules: ScheduleView[] = query.get('schedules') === 'none' ? [] : [
    {
      id: 'sch_builds', name: '每天早上汇总构建', agent: 'opencode-lor-work', prompt: '汇总昨天失败的构建，每个失败写一行原因。',
      ...blank, model: 'github-copilot/gpt-5.5', effort: 'high', files: [{ name: 'build-owners.md', path: '/workspace/uploads/build-owners.md' }], wake: !mac,
      rule: { kind: 'weekdays', at: '09:00' }, on: true, when: '', idleMinutes: 10, missed: '', asks: '', notify: true, limitMinutes: 60,
      created: ago(24 * 9), last: ago(5), runs: [
        { id: 'run_3', due: ago(5), started: ago(5), ended: ago(4.9), outcome: 'done', session: host.seeded('opencode-lor-work', '整理上周的构建失败') },
        { id: 'run_2', due: ago(29), started: ago(29), ended: ago(29), outcome: 'missed' },
        { id: 'run_1', due: ago(53), started: ago(53), ended: ago(52.8), outcome: 'failed', error: 'the assistant did not start within 5 minutes' },
      ],
    },
    {
      id: 'sch_watch', name: 'release-build #482', agent: 'opencode-lor-work', ...blank,
      prompt: 'Check whether build #482 of the Jenkins job release-build has finished, and tell me the result once it has.',
      rule: { kind: 'watch', at: '', every: 10, for: 12 }, on: false, when: '', idleMinutes: 10, missed: '', asks: '', notify: false, limitMinutes: 60,
      created: ago(30), last: ago(30), runs: [
        { id: 'run_w1', started: ago(28), ended: ago(26.5), outcome: 'done', checks: 9, status: 'Build #482 passed: 1,204 tests, 0 failures.' },
      ],
    },
    {
      id: 'sch_away', name: 'Nightly dependency check', agent: 'opencode-billing-service', ...blank,
      prompt: 'List the dependencies with a newer release and say which updates look safe.',
      rule: { kind: 'cron', at: '', cron: '30 22 * * MON,WED,FRI' }, on: true, when: 'away', idleMinutes: 15, missed: 'skip', asks: 'refuse', notify: false, limitMinutes: 30,
      created: ago(24 * 4), last: ago(20), runs: [
        { id: 'run_a1', due: ago(20), started: ago(20), ended: ago(20), outcome: 'skipped', why: 'here' },
      ],
    },
  ];
  // Set up from one conversation: on, paused, and a watch that replied there and ended before its last turn (mock/index.ts).
  const followUps = host.seeded('opencode-lor-work', 'Release 4.2 follow-ups');
  if (followUps && query.get('schedules') !== 'none') {
    const from = { ...blank, agent: 'opencode-lor-work', origin: followUps, chat: true, when: '' as const, idleMinutes: 10, missed: '' as const, asks: '' as const, notify: true, limitMinutes: 60 };
    schedules.push(
      {
        ...from, id: 'sch_notes', name: 'Release notes reminder', prompt: 'Remind me to write the release notes for this week.',
        rule: { kind: 'weekly', at: '10:00', days: [1] }, on: true, created: ago(48), last: ago(48), runs: [],
      },
      {
        ...from, id: 'sch_smoke', name: 'Staging smoke check', prompt: 'Run the smoke checks on staging and list what failed.',
        rule: { kind: 'daily', at: '08:30' }, on: false, created: ago(48), last: ago(48), runs: [],
      },
      {
        ...from, id: 'sch_490', name: 'release-build #490', prompt: 'Check whether build #490 of release-build has finished.',
        rule: { kind: 'watch', at: '', every: 10, for: 12 }, on: false, ended: ago(48 - 56 / 60), endedWhy: 'done', created: ago(48), last: ago(48), runs: [
          { id: 'run_490', started: ago(48 - 5 / 60), ended: ago(48 - 56 / 60), outcome: 'done', checks: 6, status: 'Build #490 passed.' },
        ],
      },
    );
  }

  proposeInDemo = (agent, session, prompt, name, rule) => {
    const stamp = iso(Date.now());
    const s: ScheduleView = {
      ...blank, id: id('sch'), name, agent, prompt, rule, on: false, when: '', idleMinutes: 10, missed: '', asks: '', notify: true,
      limitMinutes: 60, session, origin: session, chat: true, proposed: true, created: stamp, last: stamp, runs: [],
    };
    schedules = [...schedules, s];
    tell();
    emit('schedules:proposed', { agent, session, id: s.id });
    return view(s);
  };

  const view = (s: ScheduleView): ScheduleView => {
    const next = s.on ? nextOf(s.rule, Math.max(Date.parse(s.last), Date.now() - 60000)) : 0;
    const out: ScheduleView = { ...structuredClone(s) };
    delete out.next;
    return next ? { ...out, next: iso(next) } : out;
  };
  const list = (): ScheduleList => ({ schedules: schedules.map(view), background: !mac, wake: !mac });
  const tell = () => emit('schedules:changed', list());
  const find = (sid: string) => {
    const s = schedules.find((x) => x.id === sid);
    if (!s) throw 'this schedule is no longer there';
    return s;
  };

  // The member's last keyboard or mouse use, as the page sees it.
  let lastInput = Date.now();
  for (const event of ['pointermove', 'pointerdown', 'keydown', 'wheel']) {
    window.addEventListener(event, () => (lastInput = Date.now()), { passive: true, capture: true });
  }

  /** One run of an app's task: its page loads out of sight and ends the run itself. */
  async function runApp(s: ScheduleView, run: ScheduleRun): Promise<{ ok: boolean; text: string }> {
    const task = host.apps().find((a) => a.id === s.app)?.tasks.find((x) => x.id === s.task);
    if (!task) throw `the app no longer offers the task "${s.task}"`;
    const { card, allowed } = host.app(s.app);
    const session = id('sched');
    const url = `data:text/html;charset=utf-8,${encodeURIComponent(taskPage)}`;
    const view: ScheduledAppView = { session, url, app: card, allowed, task, ...(run.due ? { due: run.due } : {}) };
    let started = false;
    const ended = new Promise<{ ok: boolean; text: string }>((resolve) => {
      appRuns.set(session, { view, started: () => (started = true), finish: (ok, text) => resolve({ ok, text }) });
    });
    emit('schedules:app', view);
    const late = sleep(2 * 60000).then(() => ({ ok: false, text: started ? 'it ran past its longest time' : "the app's page did not start within 2 minutes" }));
    try {
      return await Promise.race([ended, late]);
    } finally {
      appRuns.delete(session);
      emit('schedules:app-end', { session });
    }
  }

  async function follow(s: ScheduleView, run: ScheduleRun) {
    const change = (patch: Partial<ScheduleRun>) => {
      Object.assign(run, patch);
      tell();
    };
    const end = (patch: Partial<ScheduleRun>) => {
      if (s.rule.kind === 'watch') s.on = false;
      change({ ...patch, ended: iso(Date.now()), nextCheck: undefined });
    };
    try {
      if (s.app) {
        const f = await runApp(s, run);
        end(f.ok ? { outcome: 'done', status: f.text } : { outcome: 'failed', error: f.text || 'the app said its task failed' });
        return;
      }
      const own = await host.ready(s.agent);
      const model = s.model || own.model;
      const effort = s.model ? s.effort : own.effort;
      if (s.session && !host.has(s.agent, s.session)) s.session = ''; // the member deleted it: the runs start their own
      let session = s.session;
      if (session) {
        // A run waits while the member is working in that conversation.
        while (host.busy(s.agent, session)) await sleep(400);
      } else {
        const title = `${s.name} · ${hkClock(Date.now()).slice(5).replace('T', ' ')}`;
        session = await host.open(s.agent, title);
      }
      change({ session });
      const watch = s.rule.kind === 'watch';
      let text = watch
        ? `${s.prompt}\n\n---\nSpark asks this again every ${s.rule.every} minutes, in this conversation, until you say it is over.`
        : `${s.prompt}\n\n${sentBy(s.name)}`;
      if (s.files.length) text += `\n\nAttached files:\n${s.files.map((f) => `- ${f.path}`).join('\n')}`;
      await host.send(s.agent, session, text, model, effort);
      await sleep(400);
      while (host.busy(s.agent, session)) await sleep(400);
      if (!watch) {
        end({ outcome: 'done' });
        return;
      }
      // The stand-in's assistant answers no [DONE] or [WAITING]: two checks stand for a watch.
      change({ checks: 1, status: 'Build #483 is at 40% (stage: integration tests).', nextCheck: iso(Date.now() + 6000) });
      await sleep(6000);
      if (!s.on) {
        end({ outcome: 'stopped', why: 'off' });
        return;
      }
      change({ nextCheck: undefined });
      await host.send(s.agent, session, 'Check it again now, and end with the `[DONE]` or `[WAITING]` line as before.', model, effort);
      await sleep(400);
      while (host.busy(s.agent, session)) await sleep(400);
      end({ outcome: 'done', checks: 2, status: 'Build #483 passed: 1,207 tests, 0 failures.' });
    } catch (e) {
      end({ outcome: 'failed', error: String(e) });
    }
  }

  function start(s: ScheduleView) {
    if (s.proposed) throw 'the assistant proposed it and you have not confirmed it yet: confirm it first';
    if (going(s)) throw 'its run before is still going';
    if (s.rule.kind === 'watch') s.on = true;
    const run: ScheduleRun = { id: id('run'), started: iso(Date.now()), outcome: 'running' };
    s.runs = [run, ...s.runs].slice(0, 20);
    tell();
    void follow(s, run);
  }

  /** The input as the Go side keeps it (schedule.Clean), or why it is refused. */
  function clean(input: ScheduleInput): ScheduleInput {
    const out = structuredClone(input);
    if (out.rule.kind === 'cron') {
      out.rule = { kind: 'cron', at: '', cron: (out.rule.cron ?? '').trim().split(/\s+/).join(' ') };
      checkCron(cronOf(out.rule.cron ?? ''));
    }
    if (mac) out.wake = false;
    if (out.rule.kind === 'firstuse') {
      // Being at the computer is its condition, and a time passed is what it waits out.
      out.when = '';
      out.missed = '';
      out.wake = false;
      if (out.rule.days?.length === 7) delete out.rule.days;
    }
    if (out.app) {
      if (!out.task) throw 'pick one of the app\'s tasks';
      if (out.rule.kind === 'watch') throw 'an app\'s task cannot be watched until done';
      const task = host.apps().find((a) => a.id === out.app)?.tasks.find((x) => x.id === out.task);
      if (!task) throw 'the app does not offer that task, or you have not allowed it';
      return { ...out, agent: '', prompt: '', model: '', effort: '', files: [], asks: '', session: '', name: out.name.trim() || task.name };
    }
    if (!host.agents().includes(out.agent)) throw `no assistant named "${out.agent}"`;
    if (!out.prompt.trim()) throw 'write what to ask';
    if (out.model && !out.model.includes('/')) throw 'the model is named provider/model';
    if (!out.model) out.effort = '';
    if (out.files.some((f) => !f.path.startsWith('/workspace/') || f.path.includes('..'))) throw 'attached files must be in the project folder';
    return { ...out, name: out.name.trim() || out.prompt.trim().split('\n')[0].slice(0, 80) };
  }

  return {
    async ListSchedules() {
      await sleep(120);
      return list();
    },
    async SaveSchedule(input: ScheduleInput) {
      await sleep(250);
      const tidy = clean(input);
      const stamp = iso(Date.now());
      let s: ScheduleView;
      let startWatch: boolean;
      if (!tidy.id) {
        s = { ...tidy, id: id('sch'), created: stamp, last: stamp, runs: [], origin: '', chat: false, proposed: false, replaces: '' };
        if (s.on && s.rule.kind !== 'watch' && !nextOf(s.rule, Date.now())) throw 'that time has passed';
        schedules = [...schedules, s];
        startWatch = s.rule.kind === 'watch' && s.on;
      } else {
        const old = find(tidy.id);
        const moved = JSON.stringify(old.rule) !== JSON.stringify(tidy.rule) || (tidy.on && !old.on);
        // Saved from the form, a proposal is the member's own: what it replaces goes.
        s = { ...old, ...tidy, id: old.id, last: moved ? stamp : old.last, proposed: false, replaces: '' };
        if (s.on) {
          // Switched on: it has not ended.
          delete s.ended;
          delete s.endedWhy;
        }
        if (moved && s.on && s.rule.kind !== 'watch' && !nextOf(s.rule, Date.now())) throw 'that time has passed';
        startWatch = s.rule.kind === 'watch' && s.on && !going(old);
        schedules = schedules.map((x) => (x.id === s.id ? s : x)).filter((x) => !(old.proposed && x.id === old.replaces));
      }
      if (startWatch) start(s);
      else tell();
      return view(s);
    },
    async ConfirmSchedule(sid: string) {
      await sleep(200);
      const s = find(sid);
      if (!s.proposed) throw 'it is not waiting to be confirmed';
      const gone = s.replaces;
      Object.assign(s, { proposed: false, on: true, replaces: '', last: iso(Date.now()) });
      delete s.ended;
      delete s.endedWhy;
      schedules = schedules.filter((x) => x.id !== gone);
      if (s.rule.kind === 'watch') start(s);
      else tell();
      return view(s);
    },
    async RemoveSchedule(sid: string) {
      schedules = schedules.filter((s) => s.id !== sid);
      tell();
    },
    async RunScheduleNow(sid: string) {
      start(find(sid));
    },
    async ScheduleTimes(rule: ScheduleRule): Promise<string[]> {
      if (rule.kind === 'cron') checkCron(cronOf(rule.cron ?? ''));
      const out: string[] = [];
      for (let t = Date.now(); out.length < 3;) {
        t = nextOf(rule, t);
        if (!t) break;
        out.push(iso(t));
      }
      return out;
    },
    async ScheduleApps(): Promise<ScheduleApp[]> {
      await sleep(300);
      return host.apps();
    },
    async ScheduledAppRuns(): Promise<ScheduledAppView[]> {
      return [...appRuns.values()].map((r) => r.view);
    },
    async ComputerWake(): Promise<WakeView> {
      if (mac) return { can: false, timers: { plugged: '', battery: '' }, error: '' };
      const due = schedules.filter((s) => s.on && s.wake).map((s) => nextOf(s.rule, Date.now())).filter(Boolean);
      const at = due.length ? iso(Math.min(...due) - minute) : undefined;
      return { can: true, timers: { plugged: 'on', battery: query.get('wake') === 'off' ? 'off' : 'on' }, ...(at ? { at } : {}), error: '' };
    },
    async ComputerPresence(): Promise<PresenceView> {
      if (query.get('presence') === 'unknown') return { known: false, locked: false, idleSeconds: 0 };
      return { known: true, locked: document.visibilityState === 'hidden', idleSeconds: Math.floor((Date.now() - lastInput) / 1000) };
    },
    async UseLanguage() { /* the stand-in shows no notifications */ },
  };
}
