// Scheduled conversations in the stand-in: kept in memory, due times worked
// out roughly as the Go side does (internal/schedule), and a run that opens a
// conversation of its own. Nothing comes due by the clock here: Run now and
// Start watching show a run. ?schedules=none starts with none, ?presence=unknown
// stands for a computer that cannot tell whether its member is there.

import type { PresenceView, ScheduleInput, ScheduleList, ScheduleRule, ScheduleRun, ScheduleView } from '../api';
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
  /** A conversation made when the stand-in started, by its title. */
  seeded(agent: string, title: string): string | undefined;
}

const hour = 3600 * 1000;
const hkOffset = 8 * hour;
const iso = (ms: number) => new Date(ms).toISOString();
/** Hong Kong's wall clock as 2006-01-02T15:04. */
const hkClock = (ms: number) => new Date(ms + hkOffset).toISOString().slice(0, 16);
const fromHK = (clock: string) => Date.parse(`${clock}:00+08:00`);

function nextOf(rule: ScheduleRule, after: number): number {
  if (rule.kind === 'watch') return 0;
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
    const at = fromHK(`${hkClock(after + d * 24 * hour).slice(0, 10)}T${rule.at}`);
    const day = new Date(at + hkOffset).getUTCDay();
    const fits = rule.kind === 'daily' || (rule.kind === 'weekdays' && day >= 1 && day <= 5) || (rule.kind === 'weekly' && !!rule.days?.includes(day));
    if (at > after && fits) return at;
  }
  return 0;
}

const going = (s: ScheduleView) => s.runs[0]?.outcome === 'running' || s.runs[0]?.outcome === 'waiting';

export function demoSchedules(host: ScheduleHost) {
  const now = Date.now();
  const ago = (hours: number) => iso(now - hours * hour);
  let schedules: ScheduleView[] = query.get('schedules') === 'none' ? [] : [
    {
      id: 'sch_builds', name: '每天早上汇总构建', agent: 'opencode-lor-work', prompt: '汇总昨天失败的构建，每个失败写一行原因。',
      rule: { kind: 'weekdays', at: '09:00' }, on: true, when: '', idleMinutes: 10, missed: '', asks: '', notify: true, limitMinutes: 60,
      created: ago(24 * 9), last: ago(5), runs: [
        { id: 'run_3', due: ago(5), started: ago(5), ended: ago(4.9), outcome: 'done', session: host.seeded('opencode-lor-work', '整理上周的构建失败') },
        { id: 'run_2', due: ago(29), started: ago(29), ended: ago(29), outcome: 'missed' },
        { id: 'run_1', due: ago(53), started: ago(53), ended: ago(52.8), outcome: 'failed', error: 'the assistant did not start within 5 minutes' },
      ],
    },
    {
      id: 'sch_watch', name: 'release-build #482', agent: 'opencode-lor-work',
      prompt: 'Check whether build #482 of the Jenkins job release-build has finished, and tell me the result once it has.',
      rule: { kind: 'watch', at: '', every: 10, for: 12 }, on: false, when: '', idleMinutes: 10, missed: '', asks: '', notify: false, limitMinutes: 60,
      created: ago(30), last: ago(30), runs: [
        { id: 'run_w1', started: ago(28), ended: ago(26.5), outcome: 'done', checks: 9, status: 'Build #482 passed: 1,204 tests, 0 failures.' },
      ],
    },
    {
      id: 'sch_away', name: 'Nightly dependency check', agent: 'opencode-billing-service',
      prompt: 'List the dependencies with a newer release and say which updates look safe.',
      rule: { kind: 'weekly', at: '22:30', days: [1, 3, 5] }, on: true, when: 'away', idleMinutes: 15, missed: 'skip', asks: 'refuse', notify: false, limitMinutes: 30,
      created: ago(24 * 4), last: ago(20), runs: [
        { id: 'run_a1', due: ago(20), started: ago(20), ended: ago(20), outcome: 'skipped', why: 'here' },
      ],
    },
  ];

  const view = (s: ScheduleView): ScheduleView => {
    const next = s.on ? nextOf(s.rule, Math.max(Date.parse(s.last), Date.now() - 60000)) : 0;
    const out: ScheduleView = { ...structuredClone(s) };
    delete out.next;
    return next ? { ...out, next: iso(next) } : out;
  };
  const list = (): ScheduleList => ({ schedules: schedules.map(view), background: query.get('os') !== 'mac' });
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
      const { model, effort } = await host.ready(s.agent);
      const title = `${s.name} · ${hkClock(Date.now()).slice(5).replace('T', ' ')}`;
      const session = await host.open(s.agent, title);
      change({ session });
      const watch = s.rule.kind === 'watch';
      const text = watch
        ? `${s.prompt}\n\n---\nSpark asks this again every ${s.rule.every} minutes, in this conversation, until you say it is over.`
        : s.prompt;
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
    if (going(s)) throw 'its run before is still going';
    if (s.rule.kind === 'watch') s.on = true;
    const run: ScheduleRun = { id: id('run'), started: iso(Date.now()), outcome: 'running' };
    s.runs = [run, ...s.runs].slice(0, 20);
    tell();
    void follow(s, run);
  }

  return {
    async ListSchedules() {
      await sleep(120);
      return list();
    },
    async SaveSchedule(input: ScheduleInput) {
      await sleep(250);
      if (!host.agents().includes(input.agent)) throw `no assistant named "${input.agent}"`;
      if (!input.prompt.trim()) throw 'write what to ask';
      const name = input.name.trim() || input.prompt.trim().split('\n')[0].slice(0, 80);
      const stamp = iso(Date.now());
      let s: ScheduleView;
      let startWatch: boolean;
      if (!input.id) {
        s = { ...structuredClone(input), id: id('sch'), name, created: stamp, last: stamp, runs: [] };
        if (s.on && s.rule.kind !== 'watch' && !nextOf(s.rule, Date.now())) throw 'that time has passed';
        schedules = [...schedules, s];
        startWatch = s.rule.kind === 'watch' && s.on;
      } else {
        const old = find(input.id);
        const moved = JSON.stringify(old.rule) !== JSON.stringify(input.rule) || (input.on && !old.on);
        s = { ...old, ...structuredClone(input), id: old.id, name, last: moved ? stamp : old.last };
        if (moved && s.on && s.rule.kind !== 'watch' && !nextOf(s.rule, Date.now())) throw 'that time has passed';
        startWatch = s.rule.kind === 'watch' && s.on && !going(old);
        schedules = schedules.map((x) => (x.id === s.id ? s : x));
      }
      if (startWatch) start(s);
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
    async ComputerPresence(): Promise<PresenceView> {
      if (query.get('presence') === 'unknown') return { known: false, locked: false, idleSeconds: 0 };
      return { known: true, locked: document.visibilityState === 'hidden', idleSeconds: Math.floor((Date.now() - lastInput) / 1000) };
    },
    async UseLanguage() { /* the stand-in shows no notifications */ },
  };
}
