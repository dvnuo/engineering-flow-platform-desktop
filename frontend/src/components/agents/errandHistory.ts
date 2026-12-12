import type { Errand } from '../../api';

type Period = 'today' | 'yesterday' | 'last7' | 'earlier';

/** The same local calendar days for conversations and the work the main assistant handed over. */
export function groupOf(updated: number, now: number): Period {
  const date = new Date(now);
  if (updated >= date.setHours(0, 0, 0, 0)) return 'today';
  if (updated >= date.setDate(date.getDate() - 1)) return 'yesterday';
  if (updated >= date.setDate(date.getDate() - 6)) return 'last7';
  return 'earlier';
}

export const errandOver = (e: Errand) => e.state === 'done' || e.state === 'failed' || e.state === 'stopped';

function finishedAt(e: Errand) {
  for (const time of [e.ended, e.sent, e.started]) {
    if (!time) continue;
    const at = Date.parse(time);
    if (Number.isFinite(at)) return at;
  }
  return -Infinity;
}

/** Spark lists errands by when they were sent. Long-running ones can finish in a different order. */
export function groupEnded(errands: Errand[], now: number) {
  const ended = errands.filter(errandOver).map((e) => ({ e, at: finishedAt(e) }));
  ended.sort((a, b) => b.at - a.at);
  const groups: { key: Period; rows: Errand[] }[] = [];
  for (const { e, at } of ended) {
    const key = groupOf(at, now);
    const last = groups.at(-1);
    if (last?.key === key) last.rows.push(e);
    else groups.push({ key, rows: [e] });
  }
  return groups;
}
