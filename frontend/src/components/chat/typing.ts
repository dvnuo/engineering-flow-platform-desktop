// What a text box whose words are kept in the store needs once the store, not
// the engine, undoes them: steps that are whole, and the caret where the change was.

import { useRef } from 'react';

let compositions = 0;

/**
 * Names the undo step a change in a text box belongs to. What is typed joins
 * what was typed just before it. What an input method composes is one step
 * however long the member takes over it: an undo never gives back the letters
 * that were on their way to a word.
 */
export function useUndoStep(typing: string) {
  const composing = useRef(0);
  return {
    of: (): { group: string; within: number } =>
      composing.current ? { group: `${typing}:ime:${composing.current}`, within: Infinity } : { group: typing, within: 700 },
    onCompositionStart: () => {
      composing.current = ++compositions;
    },
    // The words an input method settles on may come in a change of their own, after the composition has ended.
    onCompositionEnd: () => {
      const mine = composing.current;
      setTimeout(() => {
        if (composing.current === mine) composing.current = 0;
      }, 0);
    },
  };
}

/**
 * Where the caret goes once an undo or a redo has changed a text box's text:
 * the end of what changed, as the box counts it (a line ends in one character).
 */
export function changedEnd(before: string, after: string): number {
  const was = before.replace(/\r\n?/g, '\n');
  const now = after.replace(/\r\n?/g, '\n');
  const most = Math.min(was.length, now.length);
  let head = 0;
  while (head < most && was[head] === now[head]) head++;
  let tail = 0;
  while (tail < most - head && was[was.length - 1 - tail] === now[now.length - 1 - tail]) tail++;
  return now.length - tail;
}
