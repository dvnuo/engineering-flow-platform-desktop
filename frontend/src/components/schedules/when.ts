// How a schedule's times read: in the Scheduled view and on the card of a
// schedule an assistant proposed in a conversation. Times are Hong Kong time.

import type { ScheduleRule } from '../../api';
import type { Lang } from '../../i18n';
import type { useT } from '../../store';

export type T = ReturnType<typeof useT>;

export const zone = 'Asia/Hong_Kong';
export const hkOffset = 8 * 3600 * 1000;

/** A moment the Go side gave, as the month, day and time in Hong Kong. */
export function shown(lang: Lang, iso: string | undefined, withDate = true): string {
  if (!iso) return '';
  const at = new Date(iso);
  if (Number.isNaN(at.getTime())) return iso;
  return at.toLocaleString(lang, {
    timeZone: zone, hourCycle: 'h23', hour: '2-digit', minute: '2-digit', ...(withDate ? { month: 'numeric', day: 'numeric' } : {}),
  });
}

/** The name of a day of the week, 0 for Sunday. 2026-01-04 was a Sunday. */
export const dayName = (lang: Lang, day: number) => new Date(Date.UTC(2026, 0, 4 + day)).toLocaleDateString(lang, { weekday: 'short', timeZone: 'UTC' });

/** The week as the form lays it out: Monday first. */
export const week = [1, 2, 3, 4, 5, 6, 0];

const days = (lang: Lang, list: number[] | undefined) => week.filter((d) => list?.includes(d)).map((d) => dayName(lang, d)).join(' ');

/** How the rule reads in a line. */
export function ruleText(t: T, lang: Lang, r: ScheduleRule): string {
  switch (r.kind) {
    case 'once': return t('ruleOnce', { at: r.at.replace('T', ' ') });
    case 'daily': return t('ruleDaily', { at: r.at });
    case 'weekdays': return t('ruleWeekdays', { at: r.at });
    case 'weekly': return t('ruleWeekly', { days: days(lang, r.days), at: r.at });
    case 'hourly': return t('ruleHourly', { hours: String(r.hours ?? 1), at: r.at });
    case 'cron': return t('ruleCron', { cron: r.cron ?? '' });
    case 'watch': return t('ruleWatch', { every: String(r.every ?? 10), hours: String(r.for ?? 12) });
    case 'firstuse': {
      if (!r.days?.length) return t('ruleFirstUse', { at: r.at });
      const weekdays = r.days.length === 5 && [1, 2, 3, 4, 5].every((d) => r.days?.includes(d));
      return t('ruleFirstUseOn', { days: weekdays ? t('ruleKindWeekdays') : days(lang, r.days), at: r.at });
    }
  }
}
