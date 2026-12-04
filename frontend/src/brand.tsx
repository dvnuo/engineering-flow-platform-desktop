// The EFP mark, drawn from the brand files in ../../brand (EFP-Mono): one node
// that flows into two, in a single ink. The geometry and timings are the ones
// in EFP-Mono.svg and EFP-Mono.html; the colours come from the theme (--mark
// and its companions in styles.css), so the mark is dark on the light theme and
// white on the dark one, as on the brand page.

const UP = 'M49 128C153 128 106 71 207 71';
const DOWN = 'M49 128C153 128 106 185 207 185';
const ENDS = [71, 185];

/** launch: the mark draws itself once. flow: work is moving through it. */
export type Motion = 'none' | 'launch' | 'flow';

// With animation effects turned off in the system, nothing moves: the launch
// is skipped, as on the brand page, and work in progress shows as the two end
// nodes slowly dimming, so that it still reads as alive.
const reducedMotion = () => typeof matchMedia === 'function' && matchMedia('(prefers-reduced-motion: reduce)').matches;

/** The mark on its own, with no tile behind it. */
export function Logo({ size = 24, motion = 'none' }: { size?: number; motion?: Motion }) {
  const calm = reducedMotion();
  const move = calm && motion === 'launch' ? 'none' : motion;
  return (
    // A new element per motion, so each animation starts from its beginning.
    <svg key={move + calm} className="logo" width={size} height={size} viewBox="0 0 256 256" aria-hidden="true">
      <g>
        {/* The brand page fades the ink in from a pale grey while it draws. */}
        {move === 'launch' && <animate attributeName="opacity" values=".26;1;1" keyTimes="0;.84;1" dur="1.6s" repeatCount="1" fill="freeze" />}
        {[UP, DOWN].map((d) => (
          <path key={d} d={d} stroke="currentColor" strokeWidth="24" strokeLinecap="round" fill="none" strokeDasharray={move === 'launch' ? 190 : undefined}>
            {move === 'launch' && (
              <>
                <animate attributeName="stroke-dashoffset" values="190;190;0;0" keyTimes="0;.12;.69;1" dur="1.6s" repeatCount="1" fill="freeze" />
                <animate attributeName="opacity" values="0;0;1;1" keyTimes="0;.115;.13;1" dur="1.6s" repeatCount="1" fill="freeze" />
              </>
            )}
          </path>
        ))}
        <circle cx="49" cy="128" r="23" fill="currentColor">
          {move === 'launch' && <animate attributeName="r" values="0;26;23;23" keyTimes="0;.17;.25;1" dur="1.6s" repeatCount="1" fill="freeze" />}
        </circle>
        {ENDS.map((cy) => (
          <circle key={cy} cx="207" cy={cy} r="23" fill="currentColor">
            {move === 'launch' && <animate attributeName="r" values="0;0;26;23;23" keyTimes="0;.60;.77;.86;1" dur="1.6s" repeatCount="1" fill="freeze" />}
          </circle>
        ))}
      </g>
      {move === 'flow' && (calm ? <Breath /> : <Flow small={size < 40} />)}
    </svg>
  );
}

// Light runs along both branches and the two end nodes answer with a pulse.
// At small sizes the brand's six fine sparks would be thinner than a pixel, so
// three wider ones stand in for them.
function Flow({ small }: { small: boolean }) {
  const sparks = small
    ? [{ r: 12, peak: 0.95 }, { r: 10, peak: 0.6 }, { r: 8, peak: 0.3 }]
    : [0, 1, 2, 3, 4, 5].map((i) => ({ r: 7 - 0.68 * i, peak: 0.95 - 0.14 * i }));
  const gap = small ? 0.04 : 0.018;
  const n = (v: number) => String(Math.round(v * 1000) / 1000);
  return (
    <>
      {[UP, DOWN].map((d) => sparks.map((s, i) => {
        const from = 0.08 + gap * i;
        const to = from + 0.74;
        return (
          <circle key={d + i} className="logo-spark" r={n(s.r)} opacity="0">
            <animateMotion path={d} dur="2s" calcMode="linear" keyPoints="0;0;1;1" keyTimes={`0;${n(from)};${n(to)};1`} repeatCount="indefinite" />
            <animate
              attributeName="opacity" dur="2s" repeatCount="indefinite"
              values={`0;0;${n(s.peak)};${n(s.peak)};0;0`}
              keyTimes={`0;${n(from)};${n(from + 0.12)};${n(to - 0.12)};${n(to)};1`}
            />
          </circle>
        );
      }))}
      {ENDS.map((cy) => (
        <g key={cy}>
          <circle className="logo-ring" cx="207" cy={cy} r="23" opacity="0" fill="none" strokeWidth={small ? 6 : 2.5}>
            <animate attributeName="opacity" values="0;0;.92;0" keyTimes="0;.76;.88;1" dur="2s" repeatCount="indefinite" />
            <animate attributeName="r" values="25;25;36;46" keyTimes="0;.76;.88;1" dur="2s" repeatCount="indefinite" />
          </circle>
          <circle className="logo-pulse" cx="207" cy={cy} r="23" opacity="0">
            <animate attributeName="opacity" values="0;0;.92;0" keyTimes="0;.76;.88;1" dur="2s" repeatCount="indefinite" />
          </circle>
        </g>
      ))}
    </>
  );
}

function Breath() {
  return (
    <>
      {ENDS.map((cy) => (
        <circle key={cy} className="logo-pulse" cx="207" cy={cy} r="23" opacity="0">
          <animate attributeName="opacity" values="0;.9;0" keyTimes="0;.5;1" dur="2.4s" repeatCount="indefinite" />
        </circle>
      ))}
    </>
  );
}
