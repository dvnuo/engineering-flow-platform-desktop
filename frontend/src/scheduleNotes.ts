// What a conversation shows of schedules. A proposal waits on its card, and
// a schedule that is on or paused keeps a line at the conversation's end.
// One that ended (internal/schedule: Ended) has nothing more to offer there:
// it is a quiet row among the messages, at the time it ended. The message a
// scheduled run sends is an event row, not the member's words, and a watch's
// checks that found it still waiting fold into one row.

import type { Message, ScheduleView } from './api';

export type ScheduleShown = 'proposed' | 'on' | 'paused' | 'ended';

export function shownAs(s: ScheduleView): ScheduleShown {
  if (s.proposed) return 'proposed';
  if (s.on) return 'on';
  return s.ended && s.endedWhy ? 'ended' : 'paused';
}

/** What stays at the conversation's end: proposals, and the schedules on or paused, in their order. */
export function endNotes(list: ScheduleView[]): ScheduleView[] {
  return list.filter((s) => shownAs(s) !== 'ended');
}

/**
 * The ended ones, placed among the turns by when they ended. starts are when
 * the turns began, in order, in milliseconds; slot i holds the rows that go
 * before turn i, the first that began after, and the last slot those after
 * every turn. A time that does not read goes last.
 */
export function placeEnded(list: ScheduleView[], starts: number[]): ScheduleView[][] {
  const slots = Array.from({ length: starts.length + 1 }, (): ScheduleView[] => []);
  const ended = list
    .filter((s) => shownAs(s) === 'ended')
    .map((s) => ({ s, at: Date.parse(s.ended ?? '') || Infinity }))
    .sort((a, b) => (a.at === b.at ? 0 : a.at < b.at ? -1 : 1));
  for (const { s, at } of ended) {
    const i = starts.findIndex((start) => start > at);
    slots[i < 0 ? starts.length : i].push(s);
  }
  return slots;
}

/** The words of an ended row, by why it ended. */
export const endedKey = {
  done: 'scheduleEndedDone',
  once: 'scheduleEndedOnce',
  limit: 'scheduleEndedLimit',
} as const;

// --- the messages of scheduled runs ---

/** A message Spark sent for a scheduled run, as the conversation draws it. */
export interface RunEvent {
  /** The schedule: its id, or its name for a message sent before Spark marked them. */
  key: string;
  name: string;
  /** Which of the schedule's messages in this conversation it is, from 1. */
  n: number;
  /** What was sent, whole. */
  text: string;
}

// As internal/schedule and internal/desktop/words.go write them.
const watchAgain = 'Check it again now, and end with the `[DONE]` or `[WAITING]` line as before.';
const stamp = String.raw`\d{4}-\d\d-\d\d \d\d:\d\d [A-Z][a-z]{2}`;
const brief = String.raw`(?:\n\n---\nSpark asks this again every \d+ minutes, in this conversation, until you say it is over\. [^\n]+)?`;
const files = String.raw`(?:\n\n(?:Attached files:|附带的文件：|附帶的檔案：)(?:\n- [^\n]+)+)?`;
const sentBy = [
  String.raw`\(Sent by the schedule “(.+)”, ${stamp}, Hong Kong time\.\)`,
  String.raw`（由定时任务「(.+)」发送，香港时间 ${stamp}。）`,
  String.raw`（由定時任務「(.+)」發送，香港時間 ${stamp}。）`,
].map((line) => new RegExp(String.raw`\n\n${line}${brief}${files}$`));

/**
 * The schedule a message sent before Spark marked them came from, by its
 * text: words, then the line under a scheduled prompt as a paragraph of its
 * own, then nothing but a watch's brief and the files, as Spark adds them.
 */
function sentByName(text: string): string | undefined {
  for (const line of sentBy) {
    const m = line.exec(text);
    if (m && text.slice(0, m.index).trim()) return m[1];
  }
  return undefined;
}

/**
 * The scheduled runs the messages are, in order: undefined for any other. A
 * message is one by its mark; one sent before the mark by the line under its
 * prompt, and a watch's next check by its fixed words, after another run.
 */
export function runEvents(users: (Message | undefined)[]): (RunEvent | undefined)[] {
  const counts = new Map<string, number>();
  let last: { key: string; name: string } | undefined;
  return users.map((m) => {
    if (!m || m.role !== 'user') return undefined;
    const part = m.parts.find((p) => p.type === 'text' && p.schedule) ?? m.parts.find((p) => p.type === 'text');
    const text = part?.text ?? '';
    let who: { key: string; name: string } | undefined;
    if (part?.schedule) who = { key: part.schedule.id, name: part.schedule.name };
    else if (part?.errand || m.parts.some((p) => p.type === 'note')) who = undefined;
    else if (text.trim() === watchAgain) who = last;
    else {
      const name = sentByName(text);
      if (name) who = { key: `name:${name}`, name };
    }
    if (!who) return undefined;
    last = who;
    const n = (counts.get(who.key) ?? 0) + 1;
    counts.set(who.key, n);
    return { ...who, n, text };
  });
}

/** How a watch's check answered, by its last marked line: over, still waiting, or neither (news). */
export function verdict(reply: string): 'done' | 'waiting' | '' {
  const lines = reply.split('\n');
  for (let i = lines.length - 1; i >= 0; i--) {
    const line = lines[i].trim().replace(/^[*_`> ]+|[*_`> ]+$/g, '').toUpperCase();
    if (line.startsWith('[DONE]')) return 'done';
    if (line.startsWith('[WAITING]')) return 'waiting';
  }
  return '';
}

export interface TurnLike {
  user?: Message;
  replies: Message[];
}

/** What the conversation draws, in order: a turn, a row of a schedule that ended, or checks folded into one row. */
export type Item =
  | { kind: 'turn'; index: number }
  | { kind: 'ended'; schedule: ScheduleView }
  | { kind: 'fold'; indexes: number[]; latest: number };

/** A later skipped time can appear ahead of the run still in progress. */
export const activeRun = (s: ScheduleView) => s.runs.find((r) => r.outcome === 'running' || r.outcome === 'waiting');

const going = (s: ScheduleView) => !s.endedWhy && (s.on || !!activeRun(s));

/**
 * Lays the turns out with the rows of ended schedules (proposals: those
 * proposed here) and the runs of a schedule that found it still waiting,
 * folded when two or more come one after another. A run that said it is
 * over, one with news, the member's message, another schedule's run or an
 * ended row breaks a fold, and the latest run of a schedule still going
 * (schedules: the assistant's) stays shown. With the schedules not known
 * (undefined: a conversation in its own window, which does not load them),
 * the latest run of every schedule stays shown.
 */
export function planTurns(
  turns: TurnLike[], proposals: ScheduleView[], schedules: ScheduleView[] | undefined,
): { items: Item[]; events: (RunEvent | undefined)[] } {
  const events = runEvents(turns.map((t) => t.user));
  const slots = placeEnded(proposals, turns.map((t) => (t.user ?? t.replies[0])?.created ?? 0));
  const lastOf = new Map<string, number>();
  events.forEach((e, i) => e && lastOf.set(e.key, i));
  const goes = (key: string) => !schedules || schedules.some((s) => (s.id === key || `name:${s.name}` === key) && going(s));
  const said = (t: TurnLike) => t.replies.flatMap((m) => m.parts).filter((p) => p.type === 'text').map((p) => p.text ?? '').join('\n');
  const foldable = turns.map((t, i) => {
    const e = events[i];
    return !!e && verdict(said(t)) === 'waiting' && !(lastOf.get(e.key) === i && goes(e.key));
  });
  const items: Item[] = [];
  for (let i = 0; i < turns.length; ) {
    for (const s of slots[i]) items.push({ kind: 'ended', schedule: s });
    let j = i + 1;
    if (foldable[i]) while (j < turns.length && foldable[j] && events[j]?.key === events[i]?.key && slots[j].length === 0) j++;
    if (j - i >= 2) {
      const indexes = Array.from({ length: j - i }, (_, k) => i + k);
      items.push({ kind: 'fold', indexes, latest: turns[j - 1].user?.created ?? 0 });
    } else {
      items.push({ kind: 'turn', index: i });
      j = i + 1;
    }
    i = j;
  }
  for (const s of slots[turns.length]) items.push({ kind: 'ended', schedule: s });
  return { items, events };
}

const lead = /^(\s*(?:>\s*)?)([*_`]*)\[(?:DONE|WAITING)\]([*_`]*)[ \t]*[:：-]?[ \t]*/i;
const tail = /[ \t]*([*_`]*)\[(?:DONE|WAITING)\]([*_`]*)\s*$/i;

/**
 * A reply of a watch's check as the conversation shows it: the [DONE] or
 * [WAITING] mark at the start or end of its first and last lines left out.
 * Only what is drawn changes: the stored text, and what the model reads,
 * keep the mark.
 */
export function withoutMarker(text: string): string {
  const lines = text.split('\n');
  const shown = (i: number) => {
    lines[i] = lines[i]
      .replace(lead, (_, quote: string, open: string, close: string) => quote + (open === close ? '' : open))
      .replace(tail, (_, open: string, close: string) => (open === close ? '' : close));
  };
  const filled = lines.flatMap((line, i) => (line.trim() ? [i] : []));
  if (!filled.length) return text;
  shown(filled[0]);
  if (filled[filled.length - 1] !== filled[0]) shown(filled[filled.length - 1]);
  return lines.filter((line, i) => line.trim() || !filled.includes(i)).join('\n').replace(/\n+$/, '');
}
