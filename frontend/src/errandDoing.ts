// What an errand's assistant was doing when it stopped to ask the member,
// read from its conversation: the last thing it wrote and its last steps.
// The card of an errand that waits shows it in the main assistant's
// conversation, so that the member can answer without opening the errand's.

import type { Message } from './api';

export interface DoingStep {
  tool: string;
  title: string;
}

export interface Doing {
  /** The last text the assistant wrote, whole; empty when it wrote none. */
  text: string;
  /** The first characters of it on one line, for the folded line. */
  short: string;
  /** Its last steps, oldest first: the tool and what the step says it does. */
  steps: DoingStep[];
}

/** How much of the text the folded line shows. */
export const SHORT = 140;

/** How many steps the unfolded line shows. */
export const STEPS = 3;

/** What the assistant of a conversation was doing, or null when it has done nothing yet. */
export function errandDoing(messages: Message[]): Doing | null {
  let text = '';
  const steps: DoingStep[] = [];
  for (const m of messages) {
    if (m.role !== 'assistant') continue;
    for (const p of m.parts) {
      if (p.type === 'text' && p.text?.trim()) text = p.text.trim();
      else if (p.type === 'tool' && p.tool) steps.push({ tool: p.tool, title: (p.summary || p.title || '').trim() });
    }
  }
  if (!text && steps.length === 0) return null;
  return { text, short: shorten(text, SHORT), steps: steps.slice(-STEPS) };
}

/** The text on one line, cut at limit characters (not UTF-16 units) with an ellipsis. */
export function shorten(text: string, limit: number): string {
  const line = text.replace(/\s+/g, ' ').trim();
  const chars = Array.from(line);
  return chars.length > limit ? chars.slice(0, limit).join('').trimEnd() + '…' : line;
}
