import { useState } from 'react';
import type { Message } from '../../api';
import { eventState, type ErrandEvent } from '../../errandEvents';
import { IconAlert, IconCheck, IconChevron, IconStop } from '../../icons';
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

/** The heading over errand events that came one after another. */
export function ErrandEventsHead({ count }: { count: number }) {
  const t = useT();
  return <div className="event-run-head">{t('errandEventsCame', { count: String(count) })}</div>;
}
