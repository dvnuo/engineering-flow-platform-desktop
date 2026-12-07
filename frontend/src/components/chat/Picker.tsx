import { useEffect, useLayoutEffect, useMemo, useRef, useState, type CSSProperties, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { api, type StarterAsk, type StarterCard, type StarterGroup, type StarterItem, type StarterList, type StarterSource } from '../../api';
import type { Key } from '../../i18n';
import { useStore, useT } from '../../store';

// The lists a starter card's text field picks from, as the Portal's chat has
// them (its static/js/card_picker.js): the member's recent work from a source
// the card names (jira.issues, github.pull_requests...), which the Portal reads
// with their own connector settings, and the values they used with the field
// before. The list never stands between the member and the text box: while it
// loads, when the connector is off, when the system does not answer, the box
// takes whatever is typed or pasted, as it did before there were lists.
//
// What a picked row puts into the prompt is its value only (an issue key, a
// pull request's address); titles and summaries are shown and never sent,
// being words other people wrote into the system.

const HISTORY_KEY = 'efp.cards.recent:v1';
const HISTORY_PER_FIELD = 5;
const HISTORY_MAX_FIELDS = 60;
const HISTORY_MAX_CHARS = 500;
const SEARCH_DEBOUNCE_MS = 250;
const MIN_SEARCH_CHARS = 2;
// A hover warms the lists and the click a moment later opens them: one request.
const MEMO_MS = 30000;
const PLACEHOLDER = /\{\{\s*([a-z][a-z0-9_]*)\s*\}\}/g;

// --- the values used before, on this computer ---

type History = Record<string, { at: number; values: string[] }>;

function readHistory(): History {
  try {
    const parsed: unknown = JSON.parse(localStorage.getItem(HISTORY_KEY) ?? '{}');
    return parsed && typeof parsed === 'object' && !Array.isArray(parsed) ? (parsed as History) : {};
  } catch {
    return {};
  }
}

export const usedBefore = {
  get(key: string): string[] {
    const entry = readHistory()[key];
    return entry && Array.isArray(entry.values) ? entry.values.filter((v) => typeof v === 'string') : [];
  },
  add(key: string, value: string) {
    const text = value.trim();
    if (!key || !text || text.length > HISTORY_MAX_CHARS) return;
    const data = readHistory();
    const before = Array.isArray(data[key]?.values) ? data[key].values : [];
    data[key] = { at: Date.now(), values: [text, ...before.filter((v) => v !== text)].slice(0, HISTORY_PER_FIELD) };
    const keys = Object.keys(data);
    if (keys.length > HISTORY_MAX_FIELDS) {
      keys.sort((a, b) => (data[a].at || 0) - (data[b].at || 0)).slice(0, keys.length - HISTORY_MAX_FIELDS).forEach((old) => delete data[old]);
    }
    try {
      localStorage.setItem(HISTORY_KEY, JSON.stringify(data));
    } catch {
      /* the history is a convenience */
    }
  },
};

export const historyKeyFor = (card: StarterCard, field: string) => `${card.title.trim()}::${field || 'input'}`;

// --- pure helpers, as the Portal's ---

/** A source's params with the {{field}} references filled from the form; an entry that comes out empty is left out. */
export function resolveParams(params: Record<string, unknown> | undefined, values: Record<string, string>): Record<string, string[]> {
  const out: Record<string, string[]> = {};
  const fill = (text: unknown) => String(text).replace(PLACEHOLDER, (_m, name: string) => values[name] ?? '').trim();
  for (const [name, raw] of Object.entries(params ?? {})) {
    if (Array.isArray(raw)) {
      const list = raw.map(fill).filter(Boolean);
      if (list.length) out[name] = list;
    } else if (raw !== null && raw !== undefined && raw !== false) {
      const text = fill(raw === true ? 'true' : raw);
      if (text) out[name] = [text];
    }
  }
  return out;
}

/** The fields a source's params read from: a change of one of them asks for the list again. */
export function paramDependencies(params: Record<string, unknown> | undefined): string[] {
  const names = new Set<string>();
  for (const raw of Object.values(params ?? {})) {
    for (const value of Array.isArray(raw) ? raw : [raw]) {
      for (const match of String(value ?? '').matchAll(PLACEHOLDER)) names.add(match[1]);
    }
  }
  return [...names];
}

/**
 * Whether a row picked in one field may answer another: only an empty one, or
 * one an earlier pick filled. What the member typed, or a default the card came
 * with, is left alone.
 */
export function mayFill(state: { touched: boolean; current: string; filled: string }, offered: string | undefined): boolean {
  if (!offered || state.touched) return false;
  const current = state.current.trim();
  return !current || current === state.filled;
}

function matches(item: StarterItem, needle: string) {
  if (!needle) return true;
  const hay = `${item.title || ''} ${item.subtitle || ''} ${item.value || ''} ${item.badge || ''}`.toLowerCase();
  return needle.split(/\s+/).every((word) => hay.includes(word));
}

/** The groups with only the rows that match what is typed; empty groups go. */
export function filterGroups(groups: StarterGroup[], query: string): StarterGroup[] {
  const needle = query.trim().toLowerCase();
  return groups.map((g) => ({ id: g.id, items: g.items.filter((item) => matches(item, needle)) })).filter((g) => g.items.length);
}

/** The values used before as a group, without those the list has already: its row says more of the same thing. */
function historyGroup(values: string[], groups: StarterGroup[]): StarterGroup | null {
  const listed = new Set(groups.flatMap((g) => g.items.map((item) => item.value)));
  const items = values.filter((v) => v && !listed.has(v)).map((value) => ({ value, title: value }));
  return items.length ? { id: 'history', items } : null;
}

export const flatItems = (groups: StarterGroup[]) => groups.flatMap((g) => g.items);

// --- asking the Portal ---

let sources: { signin: string; at: number; none: boolean; promise: Promise<Map<string, StarterSource>> } | null = null;
// A Portal that offered no list (one from before it had them) is asked again after a while: it may have been upgraded.
const NONE_OFFERED_MS = 5 * 60000;
const memo = new Map<string, { at: number; promise: Promise<StarterList> }>();

/** Who is signed in to which Portal: the lists are theirs, and asked again for another. '' while nobody is. */
export function useSignin(): string {
  return useStore((s) => (s.tools?.signedIn ? `${s.tools.portal}|${s.tools.user}` : ''));
}

/** The lists the Portal offers, by id. Without a sign-in none: every field is a plain text box. */
function loadSources(signin: string): Promise<Map<string, StarterSource>> {
  if (!signin) return Promise.resolve(new Map());
  if (sources?.signin !== signin || (sources.none && Date.now() - sources.at > NONE_OFFERED_MS)) {
    memo.clear();
    const mine: NonNullable<typeof sources> = {
      signin,
      at: Date.now(),
      none: false,
      promise: api
        .StarterSources()
        .then((list) => {
          mine.none = !list?.length;
          return new Map((list ?? []).map((s) => [s.id, s] as const));
        })
        .catch(() => {
          // Asked again next time: one failure must not leave every card a plain box.
          if (sources === mine) sources = null;
          return new Map<string, StarterSource>();
        }),
    };
    sources = mine;
  }
  return sources.promise;
}

const unavailable = (source: string): StarterList => ({ source, state: 'unavailable', groups: [], connector: '', reason: 'error', identity: '' });

function fetchList(signin: string, source: string, ask: StarterAsk): Promise<StarterList> {
  const key = JSON.stringify([signin, source, ask.q, Object.entries(ask.params).sort(), ask.recent]);
  const now = Date.now();
  const kept = memo.get(key);
  if (kept && now - kept.at < MEMO_MS) return kept.promise;
  const promise = api
    .StarterSuggestions(source, ask)
    .then((list) => {
      const result: StarterList = { ...list, groups: Array.isArray(list?.groups) ? list.groups : [], state: list?.state || 'ok' };
      // Only a list is worth keeping: a connector set up a moment ago should show on the next look.
      if (result.state !== 'ok') memo.delete(key);
      return result;
    })
    .catch(() => {
      memo.delete(key);
      return unavailable(source);
    });
  memo.set(key, { at: now, promise });
  if (memo.size > 200) memo.delete(memo.keys().next().value!);
  return promise;
}

/** The values used before tell ci.failed_builds which jobs to look at. */
const recentFor = (source: string, history: string[]) => (source === 'ci.failed_builds' ? history : []);

/** Warms a card's lists before it is opened (on hover and focus), so the dialog opens with them. */
export async function prefetchCard(signin: string, card: StarterCard) {
  if (!signin) return;
  const offered = await loadSources(signin);
  const wanted: Array<[string, Record<string, unknown> | undefined, string]> = [];
  if (card.input?.source && !(card.fields?.length && card.template)) wanted.push([card.input.source, card.input.params, 'input']);
  for (const f of card.fields?.length && card.template ? card.fields : []) {
    // A list that waits on another field cannot be asked for yet.
    if (f.source && !paramDependencies(f.params).length) wanted.push([f.source, f.params, f.name]);
  }
  for (const [source, params, name] of wanted) {
    if (offered.has(source)) void fetchList(signin, source, { q: '', params: resolveParams(params, {}), recent: recentFor(source, usedBefore.get(historyKeyFor(card, name))) });
  }
}

// --- one field's list ---

export interface Listing {
  /** What is shown: the source's groups (filtered by what is typed, unless the Portal searched) and the values used before. */
  groups: StarterGroup[];
  rows: StarterItem[];
  loading: boolean;
  /** Why there is no list, or what to know about it. */
  note: string;
  /** The connector to set up for the list, when that is why there is none. */
  setUp: string;
  /** The Portal offers this field's source: the list has a place of its own, even when empty. */
  offered: boolean;
}

const connectorNames: Record<string, string> = { github: 'GitHub', jira: 'Jira', confluence: 'Confluence', jenkins: 'Jenkins', aws: 'AWS' };
export const connectorName = (id: string) => connectorNames[id] ?? id;

/**
 * The list of one field: asked for as the dialog opens and when what its params
 * read from changes, filtered here as the member types, and asked again for a
 * searchable source once two characters are typed.
 */
export function useListing(signin: string, source: string, params: Record<string, string[]>, query: string, historyKey: string): Listing {
  const t = useT();
  const paramsKey = JSON.stringify(params);
  const history = useMemo(() => (historyKey ? usedBefore.get(historyKey) : []), [historyKey]);
  // undefined: not known yet; null: no source, or one the Portal does not offer.
  const [spec, setSpec] = useState<StarterSource | null | undefined>(source ? undefined : null);
  const [initial, setInitial] = useState<StarterList | null>(null);
  const [searched, setSearched] = useState<{ q: string; key: string; result: StarterList } | null>(null);
  const q = query.trim();

  useEffect(() => {
    let live = true;
    setInitial(null);
    void (async () => {
      const offered = source ? await loadSources(signin) : new Map<string, StarterSource>();
      if (!live) return;
      const found = offered.get(source) ?? null;
      setSpec(found);
      const empty: StarterList = { source, state: 'ok', groups: [], connector: '', reason: '', identity: '' };
      const result = found ? await fetchList(signin, source, { q: '', params: JSON.parse(paramsKey), recent: recentFor(source, history) }) : empty;
      if (live) setInitial(result);
    })();
    return () => {
      live = false;
    };
  }, [signin, source, paramsKey, history]);

  useEffect(() => {
    if (!spec?.searchable || !initial || q.length < MIN_SEARCH_CHARS) return;
    let live = true;
    const timer = setTimeout(() => {
      void fetchList(signin, source, { q, params: JSON.parse(paramsKey), recent: recentFor(source, history) }).then((result) => {
        if (live) setSearched({ q, key: paramsKey, result });
      });
    }, SEARCH_DEBOUNCE_MS);
    return () => {
      live = false;
      clearTimeout(timer);
    };
  }, [q, spec, initial, signin, source, paramsKey, history]);

  // What the Portal found for what is typed now; a search that finds nothing
  // keeps what matched here (a pasted link finds nothing, and that is no error).
  const found = searched && searched.q === q && searched.key === paramsKey && q.length >= MIN_SEARCH_CHARS ? searched.result : null;
  const remote = found && !(found.state === 'ok' && flatItems(found.groups).length === 0) ? found : null;
  const base = remote ?? initial;
  // Kept between renders: the field takes a new list for a changed one and
  // forgets the row the arrow keys marked.
  const shown = useMemo(() => {
    const groups = base ? (remote ? base.groups : filterGroups(base.groups, q)) : [];
    const past = historyGroup(history, groups);
    const pastShown = past ? filterGroups([past], q)[0] : undefined;
    return pastShown ? [...groups, pastShown] : groups;
  }, [base, remote, q, history]);
  const rows = useMemo(() => flatItems(shown), [shown]);

  let note = '';
  let setUp = '';
  if (base && base.state !== 'ok') {
    const named = connectorName(base.connector);
    if (base.state === 'not_configured') {
      note = named ? t('pickSetUp', { connector: named }) : t('pickSetUpAny');
      setUp = base.connector;
    } else if (base.reason === 'timeout') note = t('pickTimeout');
    else if (base.reason === 'unauthorized' && named) note = t('pickRefused', { connector: named });
    else if (base.reason === 'rate_limited' && named) note = t('pickLimited', { connector: named });
    else note = named ? t('pickUnreachable', { connector: named }) : t('pickUnreachableAny');
  } else if (base?.identity === 'shared' && shown.length) {
    note = t('pickShared');
  } else if (base?.identity === 'unknown' && !q && spec?.searchable) {
    note = t('pickUnknown');
  }
  return {
    groups: shown,
    rows,
    loading: spec === undefined || (spec !== null && initial === null),
    note,
    setUp,
    offered: Boolean(spec),
  };
}

// --- words ---

const groupWords: Record<string, Key> = {
  history: 'pickUsedBefore', viewed: 'pickViewed', assigned: 'pickAssigned', reported: 'pickReported', edited: 'pickEdited',
  review_requested: 'pickReview', mine: 'pickMine', no_pr: 'pickNoPr', has_pr: 'pickHasPr', pushed: 'pickPushed', recent: 'pickRecent',
  all: 'pickAll', accounts: 'pickAccounts', pr_checks: 'pickPrChecks', jenkins: 'pickJenkins', failed: 'pickWithFailures', results: 'pickResults',
};

const statusWords: Record<string, Key> = {
  open: 'pickOpen', draft: 'pickDraft', unstable: 'pickUnstable', uncommitted: 'pickUncommitted', folder: 'pickFolder', queued: 'pickQueued',
  running: 'pickRunning', done: 'pickDone', blocked: 'pickBlocked', stale: 'pickStale', cancelled: 'pickCancelled', pending_restart: 'pickRestart',
};

function statusLabel(t: ReturnType<typeof useT>, item: StarterItem): string {
  const status = item.status ?? '';
  const count = Number.isFinite(item.count) ? Number(item.count) : 0;
  if (!status) return '';
  if (status === 'failed') return count ? t('pickFailedN', { n: String(count) }) : t('pickFailed');
  if (status === 'ahead') return count === 1 ? t('pickAheadOne') : count ? t('pickAheadN', { n: String(count) }) : t('pickAhead');
  if (status === 'scenarios') return count === 1 ? t('pickScenarioOne') : t('pickScenarioN', { n: String(count) });
  return statusWords[status] ? t(statusWords[status]) : status;
}

function statusTone(status: string | undefined): string {
  if (status === 'failed') return ' bad';
  if (status === 'unstable' || status === 'uncommitted' || status === 'blocked') return ' warn';
  if (status === 'open' || status === 'ahead' || status === 'running') return ' accent';
  return '';
}

/** "2 hours ago" in the app's language, or '' for anything unreadable. */
function relativeTime(value: string | undefined, lang: string): string {
  const then = Date.parse(value ?? '');
  if (!Number.isFinite(then)) return '';
  const seconds = Math.round((then - Date.now()) / 1000);
  let format: Intl.RelativeTimeFormat;
  try {
    format = new Intl.RelativeTimeFormat(lang, { numeric: 'auto' });
  } catch {
    format = new Intl.RelativeTimeFormat('en', { numeric: 'auto' });
  }
  for (const [unit, size] of [['year', 31536000], ['month', 2592000], ['day', 86400], ['hour', 3600], ['minute', 60]] as const) {
    if (Math.abs(seconds) >= size) return format.format(Math.trunc(seconds / size), unit);
  }
  return format.format(0, 'minute');
}

// --- drawing it ---

/** The rows of a list, in their groups. The input keeps the focus whatever is pressed here. */
export function PickRows(props: {
  id: string; listing: Listing; active: number; onActive: (at: number) => void; onPick: (item: StarterItem) => void; empty: string;
}) {
  const t = useT();
  const lang = useStore((s) => s.lang);
  const { id, listing, active } = props;
  useEffect(() => {
    if (active >= 0) document.getElementById(`${id}-row-${active}`)?.scrollIntoView({ block: 'nearest' });
  }, [id, active]);
  let at = 0;
  return (
    <div className="pick-list" id={id} role="listbox" aria-busy={listing.loading} onMouseDown={(e) => e.preventDefault()}>
      {listing.groups.map((g) => {
        const label = groupWords[g.id] ? t(groupWords[g.id]) : '';
        return (
          <div key={g.id} className="pick-group" role="group" aria-label={label || undefined} data-pick-group={g.id}>
            {label && <div className="pick-group-label">{label}</div>}
            {g.items.map((item) => {
              const n = at++;
              const status = statusLabel(t, item);
              const when = relativeTime(item.meta, lang);
              return (
                <div
                  key={n} id={`${id}-row-${n}`} role="option" aria-selected={n === active} className={`pick-row${n === active ? ' on' : ''}`} data-pick-row={n}
                  onMouseMove={() => n !== active && props.onActive(n)}
                  onMouseDown={(e) => {
                    e.preventDefault();
                    props.onPick(item);
                  }}
                >
                  <span className="pick-main">
                    <span className="pick-title" title={item.title || item.value}>{item.title || item.value}</span>
                    {item.subtitle && <span className="pick-sub" title={item.subtitle}>{item.subtitle}</span>}
                  </span>
                  <span className="pick-side">
                    {item.badge && <span className="pick-badge">{item.badge}</span>}
                    {status && <span className={`pick-badge${statusTone(item.status)}`}>{status}</span>}
                    {when && <span className="pick-when">{when}</span>}
                  </span>
                </div>
              );
            })}
          </div>
        );
      })}
      {listing.loading && <div className="pick-loading" aria-hidden="true"><span /><span /><span /></div>}
      {!listing.loading && !listing.rows.length && props.empty && <div className="pick-empty">{props.empty}</div>}
    </div>
  );
}

/** Why there is no list, with the way to the connector when setting it up is the answer. */
export function PickNote({ listing, onSetUp }: { listing: Listing; onSetUp: (connector: string) => void }) {
  const t = useT();
  if (!listing.note) return null;
  return (
    <p className="pick-note" data-pick-note>
      {listing.note}
      {listing.setUp && (
        <button type="button" className="link-btn" onMouseDown={(e) => e.preventDefault()} onClick={() => onSetUp(listing.setUp)}>
          {t('pickOpenConnectors')}
        </button>
      )}
    </p>
  );
}

// The tallest a field's list gets, and the least room it opens in.
const POP_MAX = 280;
const POP_MIN = 120;
const POP_GAP = 4;
const POP_EDGE = 12;

/** Where a field's list goes: under its input, or over it when there is too little room below and more above. */
function placement(rect: DOMRect): CSSProperties {
  const below = window.innerHeight - rect.bottom - POP_GAP - POP_EDGE;
  const above = rect.top - POP_GAP - POP_EDGE;
  const up = below < POP_MIN && above > below;
  const room = Math.max(POP_MIN, Math.min(POP_MAX, up ? above : below));
  return {
    left: Math.round(rect.left), width: Math.round(rect.width), maxHeight: Math.round(room),
    top: up ? 'auto' : Math.round(rect.bottom + POP_GAP), bottom: up ? Math.round(window.innerHeight - rect.top + POP_GAP) : 'auto',
  };
}

/**
 * A field's list over the dialog, under its input: nothing in the form moves
 * when it opens, and the form's own scrolling cannot cut it off.
 */
export function PickPop({ anchor, children }: { anchor: HTMLElement | null; children: ReactNode }) {
  const [style, setStyle] = useState<CSSProperties | null>(null);
  const box = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    if (!anchor) return;
    const place = () => setStyle(placement(anchor.getBoundingClientRect()));
    place();
    window.addEventListener('resize', place);
    window.addEventListener('scroll', place, true); // the dialog's body scrolls, not the window
    return () => {
      window.removeEventListener('resize', place);
      window.removeEventListener('scroll', place, true);
    };
  }, [anchor]);
  if (!anchor || !style) return null;
  return createPortal(
    <div ref={box} className="pick-pop" style={style} data-pick-pop onMouseDown={(e) => e.preventDefault()}>
      {children}
    </div>,
    document.body,
  );
}
