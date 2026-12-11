// What a conversation shows of the schedules proposed from it. A proposal
// waits on its card, and a schedule that is on or paused keeps a line at the
// conversation's end. One that ended (internal/schedule: Ended) has nothing
// more to offer there: it is a quiet row among the messages, at the time it
// ended.

import type { ScheduleView } from './api';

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
