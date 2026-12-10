// What came of an errand: the message Spark sends into the main assistant's
// conversation when another assistant's piece of work ends. It is an event
// in the conversation, drawn as one, and not words of the member's.

import type { ErrandMark, Message, Part } from './api';

export interface ErrandEvent {
  /** The errand, by the mark Spark puts on the message; missing on a message sent before Spark marked them. */
  mark?: ErrandMark;
  /** The message's first paragraph: what the row says when there is no mark. */
  line: string;
  /** What the other assistant replied, folded under the row. */
  reply?: Part;
}

/** How the errand a row tells of ended; old for a message sent before Spark marked them, which does not say. */
export type EventState = 'done' | 'failed' | 'stopped' | 'old';

export function eventState(event: ErrandEvent): EventState {
  const state = event.mark?.state;
  return !event.mark ? 'old' : state === 'failed' || state === 'stopped' ? state : 'done';
}

/** The errand event a message is, or undefined when it is not one (the member's own words, a reply). */
export function errandEvent(m: Message | undefined): ErrandEvent | undefined {
  if (!m || m.role !== 'user') return undefined;
  const mark = m.parts.find((p) => p.type === 'text' && p.errand)?.errand;
  // A message sent before Spark marked them is told by the reply folded under it: Spark folds one under no other message.
  const reply = m.parts.find((p) => p.type === 'note');
  if (!mark && !reply) return undefined;
  const text = m.parts.filter((p) => p.type === 'text').map((p) => p.text ?? '').join('\n');
  return { mark, line: text.split(/\n\s*\n/)[0].trim(), reply };
}

/**
 * Errand events that follow each other with nothing between them go under one
 * heading: for each turn, how many events the run it starts holds, when that
 * is two or more; 0 for every other turn.
 */
export function errandRuns(turns: { event: boolean; replies: number }[]): number[] {
  const runs = turns.map(() => 0);
  for (let i = 0; i < turns.length; ) {
    if (!turns[i].event) {
      i++;
      continue;
    }
    let j = i;
    while (j + 1 < turns.length && turns[j].replies === 0 && turns[j + 1].event) j++;
    if (j > i) runs[i] = j - i + 1;
    i = j + 1;
  }
  return runs;
}
