// Spark's flame and wordmark, from the Spark A08 brand package
// (../../brand/Spark/README.md). The flame is the package's own web component,
// <efp-flame>, which draws every state of it in one element: a state is an
// attribute, and changing it starts that state's motion over. The component
// stops its motion by itself while the window is hidden or the system asks
// for less motion, and then shows the state's pose standing still.
//
// The states the app uses, and when (the package's own event names in
// brackets):
//   idle      waiting for the member                  [ready]
//   wink      the app starts, now and then
//   thinking  a request went out, the model works     [request_started]
//   focus     a tool reads the project                [context_reading]
//   running   a tool changes something or runs        [tool_running]
//   waiting   a permission or a question is open      [approval_required]
//   done      the turn ended well, once               [task_succeeded]
//   error     the turn failed, or the app could not start [task_failed]
//   sleep     the agent is stopped                    [inactive]
// A turn that was stopped goes back to idle. Only one flame moves at a time:
// the one at the end of a conversation stands still once the turn is over.
// The text next to a flame always says the state; the face alone never does.

import './assets/spark/efp-flame.js';
import wordmarkFile from './assets/spark/wordmark.svg?raw';

export type MarkState = 'idle' | 'wink' | 'thinking' | 'focus' | 'running' | 'waiting' | 'done' | 'error' | 'sleep';

declare module 'react' {
  // eslint-disable-next-line @typescript-eslint/no-namespace
  namespace JSX {
    interface IntrinsicElements {
      'efp-flame': HTMLAttributes<HTMLElement> & { state?: string; shape?: string; paused?: boolean };
    }
  }
}

export const reducedMotion = () => typeof matchMedia === 'function' && matchMedia('(prefers-reduced-motion: reduce)').matches;

/**
 * The flame. `still` holds it in its pose for the state; it is also still
 * when the system asks for less motion.
 */
export function Mark({ size = 24, state = 'idle', still = false }: { size?: number; state?: MarkState; still?: boolean }) {
  return <efp-flame className="mark" state={state} paused={still || undefined} style={{ width: size }} aria-hidden="true" />;
}

// The wordmark's letters, drawn in the colour of the text around them.
const WORDMARK = wordmarkFile.replace(/fill="#[0-9A-Fa-f]{3,8}"/g, 'fill="currentColor"');

/** The name, Spark, in the brand's own letters. */
export function Wordmark({ className = '' }: { className?: string }) {
  return <span className={`wordmark ${className}`.trim()} role="img" aria-label="Spark" dangerouslySetInnerHTML={{ __html: WORDMARK }} />;
}
