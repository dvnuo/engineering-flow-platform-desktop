// The EFP Desktop mark, a prompt `>_` whose chevron is an eye, and its four
// motions. The drawings are the brand package's own files (../../brand/
// EFP-Desktop, Motion/*-light.svg, copied to ./assets/motion); only the ink is
// replaced, by the theme's --mark, so one set serves the light and the dark
// theme.
//
// When to use which, from the package's README:
//   idle      waiting for input            6.4 s loop with natural pauses
//   wink      a request was received       0.52 s, once
//   thinking  the model or a tool works    6.4 s loop
//   success   the turn ended well          0.76 s, once, back to the outline
//   still     failed, cancelled, at rest   no motion
// With animation effects turned off in the system the mark is always still;
// the text next to it carries the state.

import { useEffect } from 'react';
import idle from './assets/motion/idle.svg?raw';
import wink from './assets/motion/wink.svg?raw';
import thinking from './assets/motion/thinking.svg?raw';
import success from './assets/motion/success.svg?raw';

export type MarkState = 'still' | 'idle' | 'wink' | 'thinking' | 'success';

/** What is between a file's outer tags, with the fixed ink handed to the theme. */
function drawing(file: string): string {
  return file
    .replace(/^[\s\S]*?<svg[^>]*>/, '')
    .replace(/<\/svg>\s*$/, '')
    .replace(/stroke="#[0-9A-Fa-f]{3,8}"/g, 'stroke="currentColor"');
}

const STILL =
  '<g fill="none" stroke="currentColor" stroke-linejoin="round" stroke-linecap="round">' +
  '<path d="M60 75Q91.5 101 123 127Q91.5 153 60 179" stroke-width="29"/><path stroke-width="23" d="M145 189H205"/></g>';

const DRAWINGS: Record<MarkState, string> = {
  still: STILL,
  idle: drawing(idle),
  wink: drawing(wink),
  thinking: drawing(thinking),
  success: drawing(success),
};

/** How long the motions that play once last, in milliseconds. */
const ONCE: Partial<Record<MarkState, number>> = { wink: 520, success: 760 };

export const reducedMotion = () => typeof matchMedia === 'function' && matchMedia('(prefers-reduced-motion: reduce)').matches;

/**
 * The mark. A motion starts from its beginning whenever `state` changes; to
 * replay the same one, give the element a new key. `onDone` is called when a
 * motion that plays once has ended (at once when motion is turned off).
 */
export function Mark({ size = 24, state = 'still', onDone }: { size?: number; state?: MarkState; onDone?: () => void }) {
  const shown: MarkState = reducedMotion() ? 'still' : state;
  const lasts = ONCE[state];

  useEffect(() => {
    if (lasts === undefined || !onDone) return;
    const timer = setTimeout(onDone, shown === 'still' ? 0 : lasts);
    return () => clearTimeout(timer);
  }, [state, shown, lasts]); // eslint-disable-line react-hooks/exhaustive-deps

  return (
    // A new element per state: an SVG's animations run on the clock of the
    // element they were inserted with.
    <svg
      key={shown} className="mark" width={size} height={size} viewBox="0 0 256 256" aria-hidden="true"
      dangerouslySetInnerHTML={{ __html: DRAWINGS[shown] }}
    />
  );
}
