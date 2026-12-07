// Spark's flame and wordmark, from the Spark A08 brand package
// (../../brand/Spark/README.md). The flame is the package's own web component,
// <efp-flame>, which draws every state of it in one element: a state is an
// attribute, and changing it starts that state's motion over. The component
// stops its motion by itself while the window is hidden or the system asks
// for less motion, and then shows the state's pose standing still.
//
// The component changes a state at once, face and outline alike, so Mark
// never changes the state of a flame on screen: a new state is a new flame
// over the old one, fading in, while the old one goes on moving and fades out
// (FADE_OUT). With animation effects turned off the new one simply replaces it.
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
//
// A flame at rest (idle, or the welcome's wink) answers a pointer, with more
// of the package's own states, for a moment (useReaction):
//   curious   the pointer rests on it: it tilts its head and looks; after a
//             while it winks once
//   laugh     a click or a tap: a little hop with a laughing face
//   excited   a few quick taps: starry eyes and sparks
//   confused  many quick taps: a dizzy look, until the tapping stops
// Then it goes back to its own state. A flame at work, or showing an error,
// never answers, and with animation effects turned off none does.

import { useEffect, useRef, useState, type PointerEvent } from 'react';
import './assets/spark/efp-flame.js';
import wordmarkFile from './assets/spark/wordmark.svg?raw';

export type MarkState = 'idle' | 'wink' | 'thinking' | 'focus' | 'running' | 'waiting' | 'done' | 'error' | 'sleep';

/** The states a flame at rest plays when it is pointed at or tapped. */
type Reaction = 'curious' | 'wink' | 'laugh' | 'excited' | 'confused';

declare module 'react' {
  // eslint-disable-next-line @typescript-eslint/no-namespace
  namespace JSX {
    interface IntrinsicElements {
      'efp-flame': DetailedHTMLProps<HTMLAttributes<HTMLElement>, HTMLElement> & { state?: string; shape?: string; paused?: boolean };
    }
  }
}

export const reducedMotion = () => typeof matchMedia === 'function' && matchMedia('(prefers-reduced-motion: reduce)').matches;

// How long each reaction lasts, in milliseconds. A tap within TAP_GAP of the
// one before counts as one more quick tap.
const HOVER_WINK = 1600;
const WINK_FOR = 700;
const TAP_GAP = 450;
const LAUGH_FOR = 1000;
const EXCITED_TAPS = 3;
const EXCITED_FOR = 1500;
const DIZZY_TAPS = 7;
const DIZZY_FOR = 1800;

/**
 * What a flame in `state` plays while it is pointed at or tapped, and the
 * pointer handlers that start it. A mouse or a pen resting on the flame makes
 * it curious; a touch has no resting, so only its tap counts. A tap's
 * reaction plays out even if the pointer leaves; the flame then goes back to
 * curious if the pointer is still on it, else to its own state.
 */
function useReaction(state: MarkState) {
  const [shown, setShown] = useState<Reaction | null>(null);
  const live = useRef({ over: false, tapping: false, winked: false, taps: 0, last: -Infinity, timer: 0 });
  const calm = state === 'idle' || state === 'wink';

  useEffect(() => () => clearTimeout(live.current.timer), []);
  // Work outranks play: a flame that starts working drops what it plays.
  useEffect(() => {
    if (calm) return;
    const s = live.current;
    clearTimeout(s.timer);
    s.tapping = false;
    setShown(null);
  }, [calm]);

  const after = (ms: number, then: () => void) => {
    clearTimeout(live.current.timer);
    live.current.timer = window.setTimeout(then, ms);
  };
  // The flame with no tap playing: curious while the pointer rests on it
  // (winking once, a while in), else its own state.
  const rest = () => {
    const s = live.current;
    s.tapping = false;
    if (!s.over) {
      clearTimeout(s.timer);
      setShown(null);
      return;
    }
    setShown('curious');
    if (s.winked) {
      clearTimeout(s.timer);
      return;
    }
    after(HOVER_WINK, () => {
      s.winked = true;
      setShown('wink');
      after(WINK_FOR, rest);
    });
  };
  const playful = () => calm && !reducedMotion();

  return {
    shown: calm ? shown : null,
    onPointerEnter: (e: PointerEvent) => {
      if (e.pointerType === 'touch') return;
      const s = live.current;
      s.over = true;
      s.winked = false;
      if (playful() && !s.tapping) rest();
    },
    onPointerLeave: () => {
      const s = live.current;
      s.over = false;
      if (!s.tapping) rest();
    },
    onPointerDown: (e: PointerEvent) => {
      if (e.button !== 0 || !playful()) return;
      // No text is selected and nothing loses its focus to a tap on the flame.
      e.preventDefault();
      const s = live.current;
      s.taps = e.timeStamp - s.last < TAP_GAP ? s.taps + 1 : 1;
      s.last = e.timeStamp;
      s.tapping = true;
      const [play, ms]: [Reaction, number] =
        s.taps >= DIZZY_TAPS ? ['confused', DIZZY_FOR] : s.taps >= EXCITED_TAPS ? ['excited', EXCITED_FOR] : ['laugh', LAUGH_FOR];
      setShown(play);
      after(ms, rest);
    },
  };
}

// How long the flame of the state before stays, in milliseconds: a little
// longer than styles.css takes to fade it out (0.25 s), so it is gone by then.
const FADE_OUT = 320;
// How long styles.css takes to fade a new flame in (0.18 s).
const FADE_IN = 180;

/**
 * A flame drawn for one state; `key` is new for every change of state, `born`
 * is when it came, and `paused` is how it was drawn when it stopped being the
 * current one (it fades out as it was).
 */
type Layer = { key: number; state: MarkState | Reaction; born: number; paused?: boolean };

/**
 * The flames that show `state`: the one for it, last, and for a moment after
 * a change the ones for the states before it, still fading out (two at most).
 * A change that comes while the current flame is still fading in changes that
 * flame instead: a burst of changes (quick tools, quick taps) then snaps as it
 * used to, rather than piling up half-faded flames that dim the mark.
 */
function useLayers(state: MarkState | Reaction, paused: boolean) {
  const [layers, setLayers] = useState<Layer[]>(() => [{ key: 0, state, born: -Infinity }]);
  const drawn = useRef(paused);
  useEffect(() => {
    drawn.current = paused;
  });
  const top = layers[layers.length - 1];
  // A change of state is seen while rendering, so the new flame is there in
  // the same frame as the change (React renders again before it shows this).
  if (top.state !== state) {
    const now = performance.now();
    if (layers.length > 1 && now - top.born < FADE_IN) setLayers([...layers.slice(0, -1), { ...top, state }]);
    else setLayers([...layers.slice(0, -1), { ...top, paused: drawn.current }, { key: top.key + 1, state, born: now }].slice(-3));
  }
  useEffect(() => {
    if (layers.length < 2) return;
    const timer = setTimeout(() => setLayers((now) => (now === layers ? now.slice(-1) : now)), FADE_OUT);
    return () => clearTimeout(timer);
  }, [layers]);
  return layers;
}

/**
 * The flame. `still` holds it in its pose for the state; it is also still
 * when the system asks for less motion. While it reacts to the pointer it
 * moves, still or not. The box takes the pointer; the flames in it do not,
 * so a flame coming or going under a resting pointer is not a move of it.
 */
export function Mark({ size = 24, state = 'idle', still = false }: { size?: number; state?: MarkState; still?: boolean }) {
  const { shown, ...handlers } = useReaction(state);
  const paused = still && !shown;
  const layers = useLayers(shown ?? state, paused);
  return (
    <span className={shown ? 'mark reacting' : 'mark'} style={{ width: size }} aria-hidden="true" {...handlers}>
      {layers.map((layer, i) => {
        const current = i === layers.length - 1;
        return (
          <efp-flame
            key={layer.key}
            className={current ? (layer.key ? 'flame-in' : undefined) : 'flame-out'}
            state={layer.state}
            paused={(current ? paused : layer.paused) || undefined}
          />
        );
      })}
    </span>
  );
}

// The wordmark's letters, drawn in the colour of the text around them.
const WORDMARK = wordmarkFile.replace(/fill="#[0-9A-Fa-f]{3,8}"/g, 'fill="currentColor"');

/** The name, Spark, in the brand's own letters. */
export function Wordmark({ className = '' }: { className?: string }) {
  return <span className={`wordmark ${className}`.trim()} role="img" aria-label="Spark" dangerouslySetInnerHTML={{ __html: WORDMARK }} />;
}
