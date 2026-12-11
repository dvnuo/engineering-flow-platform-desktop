import { useState, type ReactNode } from 'react';
import type { Message } from '../../api';
import { eventState, type ErrandEvent } from '../../errandEvents';
import type { RunEvent } from '../../scheduleNotes';
import { IconAlert, IconCheck, IconChevron, IconClock, IconStop } from '../../icons';
import { shownOf, useStore, useT } from '../../store';
import { shown, zone } from '../schedules/when';
import { Markdown } from './Tools';

/**
 * What came of an errand, in the main assistant's conversation: one line of
 * which assistant, which piece of work and how it ended, with what it replied
 * folded under it. It is Spark's message, so it is not drawn as the member's
 * and has none of their message's actions.
 */
export function ErrandEventRow({ message, event }: { message: Message; event: ErrandEvent }) {
  const t = useT();
  const lang = useStore((s) => s.lang);
  const [open, setOpen] = useState(false);
  const mark = event.mark;
  // Which assistant, as the member calls it; the mark keeps its fixed name.
  const who = useStore((s) => (mark ? shownOf(s, mark.agent) : ''));
  // A message sent before Spark marked them does not say how the errand ended: its row has no sign of it.
  const state = eventState(event);
  const vars = { name: who, title: mark?.title ?? '', error: mark?.error ?? '' };
  const line = !mark
    ? event.line
    : state === 'failed'
      ? t(mark.error ? 'errandEventFailed' : 'errandEventFailedPlain', vars)
      : t(state === 'stopped' ? 'errandEventStopped' : 'errandEventDone', vars);
  // The conversation goes on for days: an outcome of another day says which.
  const day = (at: number) => new Date(at).toLocaleDateString('en-CA', { timeZone: zone });
  const at = message.created ? shown(lang, new Date(message.created).toISOString(), day(message.created) !== day(Date.now())) : '';
  const Icon = state === 'failed' ? IconAlert : state === 'stopped' ? IconStop : state === 'done' ? IconCheck : null;
  return (
    <div className={`msg event event-${state}${open ? ' open' : ''}`} data-msg={message.id} data-errand={mark?.id ?? ''}>
      <button
        // Not disabled when nothing is folded under it: a disabled button shows no tooltip, and the tooltip is the whole line.
        type="button" className="event-head" aria-expanded={event.reply ? open : undefined} aria-disabled={!event.reply}
        data-action="errand-reply" onClick={() => event.reply && setOpen(!open)}
      >
        <span className="event-chevron">{event.reply && <IconChevron size={12} />}</span>
        {Icon && <span className="event-icon"><Icon size={14} /></span>}
        <span className="event-text" title={line}>{line}</span>
        {at && <span className="event-time">{at}</span>}
      </button>
      {open && event.reply && (
        <div className="event-body">
          <Markdown text={event.reply.text ?? ''} streaming={false} />
        </div>
      )}
    </div>
  );
}

/** A moment in Hong Kong time, with the day when it is not today. */
function when(lang: Parameters<typeof shown>[0], at: number): string {
  if (!at) return '';
  const day = (ms: number) => new Date(ms).toLocaleDateString('en-CA', { timeZone: zone });
  return shown(lang, new Date(at).toISOString(), day(at) !== day(Date.now()));
}

/**
 * The message Spark sent for a scheduled run: one line of which schedule,
 * which of its runs and when, with what was sent folded under it. It is
 * Spark's message, so it is not drawn as the member's.
 */
export function ScheduleRunRow({ message, event }: { message: Message; event: RunEvent }) {
  const t = useT();
  const lang = useStore((s) => s.lang);
  const [open, setOpen] = useState(false);
  const line = t('scheduleRunEvent', { name: event.name, n: String(event.n), at: when(lang, message.created) });
  return (
    <div className={`msg event event-done schedule-run${open ? ' open' : ''}`} data-msg={message.id} data-schedule-run={event.key}>
      <button type="button" className="event-head" aria-expanded={open} data-action="schedule-run-text" onClick={() => setOpen(!open)}>
        <span className="event-chevron"><IconChevron size={12} /></span>
        <span className="event-icon"><IconClock size={14} /></span>
        <span className="event-text" title={line}>{line}</span>
      </button>
      {open && (
        <div className="event-body">
          <Markdown text={event.text} streaming={false} />
        </div>
      )}
    </div>
  );
}

/** A watch's checks that found it still waiting, one after another: one row, which opens to each run and its reply. */
export function ScheduleFold({ count, latest, children }: { count: number; latest: number; children: ReactNode }) {
  const t = useT();
  const lang = useStore((s) => s.lang);
  const [open, setOpen] = useState(false);
  const line = t('scheduleRunsFolded', { count: String(count), at: when(lang, latest) });
  return (
    <div className={`schedule-fold${open ? ' open' : ''}`}>
      <div className="msg event event-done schedule-run">
        <button type="button" className="event-head" aria-expanded={open} data-action="schedule-fold" onClick={() => setOpen(!open)}>
          <span className="event-chevron"><IconChevron size={12} /></span>
          <span className="event-icon"><IconClock size={14} /></span>
          <span className="event-text" title={line}>{line}</span>
        </button>
      </div>
      {open && <div className="schedule-fold-body">{children}</div>}
    </div>
  );
}

/** The heading over errand events that came one after another. */
export function ErrandEventsHead({ count }: { count: number }) {
  const t = useT();
  return <div className="event-run-head">{t('errandEventsCame', { count: String(count) })}</div>;
}
