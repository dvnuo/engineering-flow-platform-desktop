import { useEffect, useMemo, useRef, useState, type DragEvent, type ReactNode } from 'react';
import type { AgentView, Errand, Note, SearchHit, SearchResult, Session } from '../../api';
import { api } from '../../api';
import {
  addNote, agentOf, chatKey, connect, fail, forgetNote, inOrder, mainShown, moveSession, newChat, openDialog, openErrand, openFound, openMain, openSession, openWindow, orderByTime,
  pinSession, refreshAgents, renameSession, selectAgent, sessionTitle, shownOf, splitPinned, stopAgent, toggleFold, unpinSession, useStore, useT, type Chat, type SessionsOf,
} from '../../store';
import { shownName, whoIs } from '../../names';
import type { Key } from '../../i18n';
import {
  IconAlert, IconBox, IconCheck, IconChevron, IconClock, IconEdit, IconFolder, IconMore, IconPlay, IconPlus, IconPower, IconPushpin, IconRefresh, IconSearch,
  IconShare, IconSparkles, IconStop, IconTrash, IconWindow, IconX,
} from '../../icons';
import { Menu, Spinner, type MenuItem } from '../Common';
import { errandOver, groupEnded, groupOf } from './errandHistory';

type Activity = 'waiting' | 'busy' | 'unread' | '';

const rank: Record<Activity, number> = { waiting: 3, busy: 2, unread: 1, '': 0 };

/** The most pressing of some conversations' activities: waiting for the user, then working, then unread. */
function mostPressing(activities: Activity[]): Activity {
  return activities.reduce<Activity>((found, a) => (rank[a] > rank[found] ? a : found), '');
}

/** How many rows a part of the list shows before a line that shows the others. */
const shownAtFirst = 20;

/** What a conversation is doing, for its row: waiting for the user, working, or done with a reply not read yet. */
function activityOf(chat: Chat | undefined, unread: boolean): Activity {
  if (chat && (chat.questions.length > 0 || chat.permissions.length > 0)) return 'waiting';
  if (chat?.busy) return 'busy';
  return unread ? 'unread' : '';
}

function ActivityMark({ activity }: { activity: Activity }) {
  const t = useT();
  if (activity === 'busy') return <span className="activity"><Spinner size={11} /></span>;
  if (activity === 'waiting') return <span className="activity" title={t('needsYou')}><span className="activity-dot waiting" /></span>;
  if (activity === 'unread') return <span className="activity" title={t('unreadReply')}><span className="activity-dot unread" /></span>;
  return null;
}

/** The most pressing activity among an agent's conversations, for its row when they are not listed. */
function useAgentActivity(agent: string): Activity {
  return useStore((s) => {
    let found: Activity = '';
    for (const key of Object.keys(s.chats)) {
      if (!key.startsWith(agent + '\n')) continue;
      const a = activityOf(s.chats[key], !!s.unread[key]);
      if (rank[a] > rank[found]) found = a;
    }
    return found;
  });
}

export function stateLabel(agent: AgentView): Key {
  if (agent.state === 'ready') return 'stateReady';
  if (agent.state === 'starting') {
    return agent.detail === 'server' ? 'startingServer' : agent.detail === 'kit' ? 'startingKit' : 'startingSandbox';
  }
  if (agent.state === 'error') return 'stateError';
  return agent.sandbox === 'missing' ? 'sandboxMissing' : 'stateStopped';
}

/**
 * The list column of the Agents view: the assistants and, under the selected
 * one, its conversations. While the main assistant's conversation is open it
 * shows that assistant and what it handed to the others instead; the main
 * assistant is not among the assistants listed here.
 */
export function AgentsPane() {
  const main = useStore(mainShown);
  return main ? <MainPane name={main} /> : <AssistantsPane />;
}

/**
 * The search of an assistant's conversations, by their titles and by what
 * was said in them: the box, what it found, and which hit the arrow keys are on.
 */
function useSearch(agent: string) {
  const [query, setQuery] = useState('');
  const [cursor, setCursor] = useState(0);
  const found = useFound(agent, query);
  const hits = found?.hits ?? [];
  const at = Math.min(cursor, hits.length - 1);
  useEffect(() => setCursor(0), [query, agent]);
  return { query, setQuery, found, hits, at, setCursor };
}

function SearchBox({ agent, search }: { agent: string; search: ReturnType<typeof useSearch> }) {
  const t = useT();
  const { query, setQuery, hits, at, setCursor } = search;
  return (
    <label className="side-search">
      <IconSearch size={14} />
      <input
        value={query} placeholder={t('searchChats')} aria-label={t('searchChats')} spellCheck={false} data-search disabled={!agent}
        onChange={(e) => setQuery(e.target.value)}
        onKeyDown={(e) => {
          if (e.nativeEvent.isComposing || e.keyCode === 229) return;
          if (e.key === 'Escape') {
            setQuery('');
            e.currentTarget.blur();
          } else if (e.key === 'Enter' && hits[at]) {
            openFound(agent, hits[at], query);
          } else if ((e.key === 'ArrowDown' || e.key === 'ArrowUp') && hits.length > 0) {
            e.preventDefault();
            setCursor((at + (e.key === 'ArrowDown' ? 1 : hits.length - 1)) % hits.length);
          }
        }}
      />
      {query && <button type="button" className="chip-x" aria-label={t('clear')} onClick={() => setQuery('')}><IconX size={12} /></button>}
    </label>
  );
}

function AssistantsPane() {
  const t = useT();
  const agents = useStore((s) => s.agents);
  const agentsError = useStore((s) => s.agentsError);
  const selected = useStore((s) => s.agent);
  const env = useStore((s) => s.env);
  const managed = agents.filter((a) => a.managed && !a.main);
  const others = agents.filter((a) => !a.managed);
  const usable = !!env && (!!env.lorPath || env.settings.demo);
  const search = useSearch(selected);
  const { found, at } = search;

  return (
    <aside className="pane">
      <div className="pane-head">
        <span className="pane-title">{t('agents')}</span>
        {env?.settings.demo && <span className="badge">{t('demoBadge')}</span>}
        <span className="grow" />
        <button type="button" className="icon-btn sm" onClick={() => void refreshAgents()} title={t('refresh')}><IconRefresh size={14} /></button>
        <button type="button" className="icon-btn sm" onClick={() => openDialog({ kind: 'new-agent' })} title={t('newAgent')} disabled={!usable}>
          <IconPlus size={15} />
        </button>
      </div>

      <button type="button" className="side-new" onClick={newChat} disabled={!selected}>
        <IconEdit size={16} />
        <span>{t('newChat')}</span>
      </button>
      {/* The selected agent's conversations, by their titles and by what was said in them. */}
      <SearchBox agent={selected} search={search} />

      <div className="side-scroll">
        {managed.map((agent) => (
          <AgentItem key={agent.name} agent={agent} selected={agent.name === selected} found={found} cursor={at} />
        ))}
        {managed.length === 0 && usable && (
          <button type="button" className="side-empty" onClick={() => openDialog({ kind: 'new-agent' })}>
            <IconPlus size={15} /> {t('newAgent')}
          </button>
        )}

        {others.length > 0 && (
          <>
            <div className="side-label"><span>{t('unmanaged')}</span></div>
            {others.map((agent) => (
              <div key={agent.name} className="agent-row other">
                <span className={`dot ${agent.sandbox === 'running' ? 'idle-running' : 'stopped'}`} />
                <span className="agent-name" title={agent.name}>{agent.name}</span>
                <button type="button" className="link-btn" onClick={() => openDialog({ kind: 'adopt', name: agent.name, fields: agent.fields })}>
                  {t('adopt')}
                </button>
              </div>
            ))}
          </>
        )}
        {agentsError && usable && (
          <div className="side-error" title={agentsError}>{t('lsFailed')}: {agentsError}</div>
        )}
      </div>
    </aside>
  );
}

const errandLabel: Record<Errand['state'], Key> = {
  starting: 'errandStarting', working: 'errandWorking', waiting: 'errandWaiting', done: 'errandDone', failed: 'errandFailed', stopped: 'errandStopped',
};

function ErrandMark({ state }: { state: Errand['state'] }) {
  if (state === 'starting' || state === 'working') return <span className="activity"><Spinner size={11} /></span>;
  if (state === 'waiting') return <span className="activity"><span className="activity-dot waiting" /></span>;
  if (state === 'failed') return <span className="activity bad"><IconAlert size={13} /></span>;
  if (state === 'stopped') return <span className="activity"><IconStop size={13} /></span>;
  return <span className="activity"><IconCheck size={13} /></span>;
}

/**
 * A piece of work handed over, as a row of the list. While the model of the
 * assistant that works on it is being retried, the row says so on hover, in
 * the words its conversation shows.
 */
function ErrandRow({ e }: { e: Errand }) {
  const t = useT();
  const retry = useStore((s) => (e.state === 'working' && s.chats[chatKey(e.agent, e.session)]?.retry) || '');
  const who = useStore((s) => shownOf(s, e.agent));
  return (
    <button
      type="button" className="session errand" data-errand={e.id} data-state={e.state} onClick={() => openErrand(e)}
      title={`${e.title}\n${who} · ${retry ? t('retrying', { reason: retry }) : t(errandLabel[e.state])}${e.error ? `\n${e.error}` : ''}`}
    >
      <ErrandMark state={e.state} />
      <span className="session-title">{e.title}</span>
      <span className="errand-who">{who}</span>
    </button>
  );
}

/** Ended and Today start open. For older groups we keep the choice to open them instead. */
function ErrandGroup({ agent, label, count, children }: { agent: string; label: Key; count: number; children: ReactNode }) {
  const t = useT();
  const top = label === 'errandsEnded';
  const closedAtFirst = !top && label !== 'today';
  const part = `errands.${closedAtFirst ? 'open.' : ''}${label}`;
  const changed = useStore((s) => !!s.folded[agent]?.includes(part));
  const folded = closedAtFirst !== changed;
  return (
    <div className="errand-group">
      <button
        type="button" className={`session-group fold${top ? ' flat' : ''}`} aria-expanded={!folded}
        title={t(folded ? 'unfold' : 'fold')} onClick={() => toggleFold(agent, part)}
      >
        <span>{t(label)}</span>
        <span className="group-count">{count}</span>
        <span className={`fold-mark${folded ? '' : ' open'}`}><IconChevron size={12} /></span>
      </button>
      {!folded && children}
    </div>
  );
}

/** Folding a group puts it back to a short preview the next time it opens. */
function EndedRows({ rows }: { rows: Errand[] }) {
  const t = useT();
  const [limit, setLimit] = useState(5);
  const more = Math.min(10, rows.length - limit);
  return (
    <>
      {rows.slice(0, limit).map((e) => <ErrandRow key={e.id} e={e} />)}
      {more > 0 && (
        <button type="button" className="session-more" onClick={() => setLimit(limit + more)}>
          {t('showMore', { count: String(more) })}
        </button>
      )}
    </>
  );
}

function Errands({ name }: { name: string }) {
  const t = useT();
  const all = useStore((s) => s.errands);
  const errands = all.filter((e) => e.from === name);
  const going = errands.filter((e) => !errandOver(e));
  const ended = errands.length - going.length;
  return (
    <>
      <div className="side-label"><span>{t('errands')}</span></div>
      {errands.length === 0 && <div className="session-empty flat">{t('errandsNone')}</div>}
      {going.length > 0 && <div className="session-group flat">{t('errandsGoing')}</div>}
      {going.map((e) => <ErrandRow key={e.id} e={e} />)}
      {ended > 0 && (
        <ErrandGroup agent={name} label="errandsEnded" count={ended}>
          {groupEnded(errands, Date.now()).map(({ key, rows }) => (
            <ErrandGroup key={key} agent={name} label={key} count={rows.length}>
              <EndedRows rows={rows} />
            </ErrandGroup>
          ))}
        </ErrandGroup>
      )}
    </>
  );
}

/**
 * The member's notes: what they asked the main assistant to keep, which it
 * is shown on every turn. They are the member's to read, to write and to
 * forget here, whatever the assistant did with them.
 */
function Notes() {
  const t = useT();
  const notes = useStore((s) => s.notes);
  const [writing, setWriting] = useState(false);
  const [text, setText] = useState('');
  const [busy, setBusy] = useState(false);
  const keep = async () => {
    if (!text.trim() || busy) return;
    setBusy(true);
    const kept = await addNote(text.trim());
    setBusy(false);
    if (kept) {
      setText('');
      setWriting(false);
    }
  };
  const row = (n: Note) => (
    <div key={n.id} className="note" data-note={n.id} title={`${n.text}\n${t(n.by === 'member' ? 'notesByYou' : 'notesByAssistant')} · ${n.made.slice(0, 10)}`}>
      <span className="note-text">{n.text}</span>
      <button type="button" className="icon-btn sm note-forget" aria-label={t('notesForget')} title={t('notesForget')} onClick={() => void forgetNote(n.id)}>
        <IconX size={13} />
      </button>
    </div>
  );
  return (
    <>
      <div className="side-label">
        <span>{t('notes')}</span>
        <span className="grow" />
        <button type="button" className="icon-btn sm" aria-label={t('notesAdd')} title={t('notesAdd')} onClick={() => setWriting(!writing)}><IconPlus size={14} /></button>
      </div>
      {notes.length === 0 && !writing && <div className="session-empty flat">{t('notesNone')}</div>}
      {notes.map(row)}
      {writing && (
        <form className="note-write" onSubmit={(e) => { e.preventDefault(); void keep(); }}>
          <textarea
            autoFocus rows={2} value={text} maxLength={400} placeholder={t('notesAddHint')} aria-label={t('notesAdd')}
            onChange={(e) => setText(e.target.value)}
            onKeyDown={(e) => {
              if (e.nativeEvent.isComposing || e.keyCode === 229) return; // an input method is still composing
              if (e.key === 'Enter' && !e.shiftKey) {
                e.preventDefault();
                void keep();
              } else if (e.key === 'Escape') {
                setWriting(false);
              }
            }}
          />
          <button type="submit" className="btn sm primary" disabled={!text.trim() || busy}>{t('notesKeep')}</button>
        </form>
      )}
    </>
  );
}

/** The main assistant's conversation, its handed-over work and the member's notes. */
function MainPane({ name }: { name: string }) {
  const t = useT();
  const agent = useStore((s) => agentOf(s, name));
  const sessions = useStore((s) => s.sessions[name]);
  const demo = useStore((s) => s.env?.settings.demo === true);
  const activity = useAgentActivity(name);
  const search = useSearch(name);
  if (!agent) return null;
  const active = agent.state === 'ready' || agent.state === 'starting';
  const items: MenuItem[] = [
    active
      ? { label: t('stop'), icon: <IconPower size={16} />, onSelect: () => void stopAgent(name) }
      : { label: agent.state === 'error' ? t('reconnect') : t('start'), icon: <IconPlay size={16} />, onSelect: () => void connect(name),
          disabled: agent.sandbox === 'missing' },
    { label: t('openFolder'), icon: <IconFolder size={16} />, onSelect: () => void api.OpenWorkspace(name).catch(fail) },
    { label: t('kitMenu'), icon: <IconBox size={16} />, onSelect: () => openDialog({ kind: 'kit', name }) },
    { label: t('renameAgent'), icon: <IconEdit size={16} />, onSelect: () => openDialog({ kind: 'rename-agent', name }) },
    { label: t('mainLeave'), icon: <IconSparkles size={16} />, onSelect: () => openDialog({ kind: 'main-assistant', name, leave: true }) },
    { label: t('removeAgent'), icon: <IconTrash size={16} />, danger: true,
      onSelect: () => openDialog({ kind: 'remove-agent', name, sandbox: agent.sandbox }) },
  ];
  return (
    <aside className="pane" data-pane="main">
      <div className="pane-head">
        <span className="pane-title">{t('mainAssistant')}</span>
        {demo && <span className="badge">{t('demoBadge')}</span>}
        <span className="grow" />
      </div>
      <div className="agent selected main-row" data-agent={agent.name}>
        <div className="agent-row" onClick={openMain} title={`${whoIs(agent)}\n${agent.workspace}\n${t(stateLabel(agent))}`}>
          <span className={`dot ${agent.state}${agent.state === 'stopped' && agent.sandbox === 'missing' ? ' error' : ''}`} />
          <span className="agent-name">{shownName(agent)}</span>
          <ActivityMark activity={activity} />
          <Menu items={items} className="icon-btn sm row-more" align="left" title={shownName(agent)}><IconMore size={16} /></Menu>
        </div>
      </div>
      {/* Its one conversation, by what was said in it. */}
      <SearchBox agent={name} search={search} />

      <div className="side-scroll">
        {search.found ? (
          <FoundList agent={agent} sessions={sessions} found={search.found} cursor={search.at} />
        ) : (
          <>
            <Errands key={name} name={name} />
            <Notes />
          </>
        )}
      </div>
    </aside>
  );
}

/** What a search of the conversations found, as the list shows it. */
interface Found {
  query: string;
  words: string[];
  hits: SearchHit[];
  /** The search of what was said; null while it is on its way, when the hits are the titles that match. */
  result: SearchResult | null;
}

/**
 * Searches the agent's conversations as the member types. The titles of the
 * list are matched at once; the search of what was said in them runs on the
 * Go side, which reads the copies of the conversations on this computer, and
 * runs again when more of them have been fetched or the list changes.
 */
function useFound(agent: string, query: string): Found | null {
  const [result, setResult] = useState<SearchResult | null>(null);
  const indexed = useStore((s) => s.indexed[agent] ?? 0);
  const list = useStore((s) => s.sessions[agent]?.list);
  const kept = useStore((s) => s.order[agent]);
  const q = query.trim();
  useEffect(() => {
    if (!agent || !q) return;
    let live = true;
    const timer = setTimeout(() => {
      // A search that fails (no lor, say) leaves the titles found; it is asked again as the member types.
      api.SearchChats(agent, q).then((r) => live && setResult(r), () => undefined);
    }, 140);
    return () => {
      live = false;
      clearTimeout(timer);
    };
  }, [agent, q, indexed, list]);
  if (!agent || !q) return null;
  const words = q.split(/\s+/);
  if (result && result.agent === agent && result.query === q) return { query: q, words, hits: result.hits, result };
  const lowered = words.map((w) => w.toLocaleLowerCase());
  const titled = inOrder(list ?? [], kept).filter((s) => {
    const title = sessionTitle(s, '').toLocaleLowerCase();
    return lowered.every((w) => title.includes(w));
  });
  return { query: q, words, hits: titled.map((s) => ({ sessionId: s.id, title: s.title, updated: s.updated, matches: 0 })), result: null };
}

function AgentItem({ agent, selected, found, cursor }: { agent: AgentView; selected: boolean; found: Found | null; cursor: number }) {
  const t = useT();
  const sessions = useStore((s) => s.sessions[agent.name]);
  const activity = useAgentActivity(agent.name);
  // The selected one's conversations, folded away by clicking its row again.
  const folded = useStore((s) => !!s.folded[agent.name]?.includes('list'));
  const active = agent.state === 'ready' || agent.state === 'starting';
  const items: MenuItem[] = [
    active
      ? { label: t('stop'), icon: <IconPower size={16} />, onSelect: () => void stopAgent(agent.name) }
      : { label: agent.state === 'error' ? t('reconnect') : t('start'), icon: <IconPlay size={16} />, onSelect: () => void connect(agent.name),
          disabled: agent.sandbox === 'missing' },
    { label: t('openFolder'), icon: <IconFolder size={16} />, onSelect: () => void api.OpenWorkspace(agent.name).catch(fail) },
    { label: t('kitMenu'), icon: <IconBox size={16} />, onSelect: () => openDialog({ kind: 'kit', name: agent.name }) },
    { label: t('renameAgent'), icon: <IconEdit size={16} />, onSelect: () => openDialog({ kind: 'rename-agent', name: agent.name }) },
    { label: t('makeMain'), icon: <IconSparkles size={16} />, onSelect: () => openDialog({ kind: 'main-assistant', name: agent.name }) },
    { label: t('removeAgent'), icon: <IconTrash size={16} />, danger: true,
      onSelect: () => openDialog({ kind: 'remove-agent', name: agent.name, sandbox: agent.sandbox }) },
  ];
  return (
    <div className={`agent${selected ? ' selected' : ''}`} data-agent={agent.name}>
      <div
        className="agent-row" aria-expanded={selected ? !folded : undefined}
        onClick={() => {
          if (!selected) return selectAgent(agent.name);
          toggleFold(agent.name, 'list');
          // As selecting it did: a stopped one whose sandbox runs connects.
          if (agent.state === 'stopped' && agent.sandbox === 'running') void connect(agent.name);
        }}
        title={`${whoIs(agent)}\n${agent.workspace}\n${t(stateLabel(agent))}`}
      >
        <span className={`dot ${agent.state}${agent.state === 'stopped' && agent.sandbox === 'missing' ? ' error' : ''}`} />
        <span className="agent-name">{shownName(agent)}</span>
        {/* Its conversations are listed under it when it is selected and not folded, each with its own mark. */}
        {(!selected || folded) && <ActivityMark activity={activity} />}
        {selected && <span className={`fold-mark${folded ? '' : ' open'}`} title={t(folded ? 'unfold' : 'fold')}><IconChevron size={13} /></span>}
        <Menu items={items} className="icon-btn sm row-more" align="left" title={shownName(agent)}><IconMore size={16} /></Menu>
      </div>
      {/* A search shows what it found even in a folded list. */}
      {selected && (found
        ? <FoundList agent={agent} sessions={sessions} found={found} cursor={cursor} />
        : !folded && <SessionList agent={agent.name} sessions={sessions} />)}
    </div>
  );
}

const sessionType = 'application/x-efp-session';

/** The words of a search, marked where they are in a piece of text. */
function Marked({ text, words }: { text: string; words: string[] }) {
  const sorted = words.filter(Boolean).sort((a, b) => b.length - a.length);
  if (sorted.length === 0) return <>{text}</>;
  const pieces = text.split(new RegExp(`(${sorted.map((w) => w.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')).join('|')})`, 'giu'));
  return <>{pieces.map((piece, i) => (i % 2 === 1 ? <mark key={i}>{piece}</mark> : piece))}</>;
}

/**
 * What a search of an agent's conversations found, newest first: each with
 * its title and the first message that has the words, a piece of it around
 * them. Opening one goes to that message with the find bar on the words.
 */
function FoundList({ agent, sessions, found, cursor }: { agent: AgentView; sessions: SessionsOf | undefined; found: Found; cursor: number }) {
  const t = useT();
  const open = useStore((s) => s.session);
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => {
    box.current?.querySelector('.hit.cursor')?.scrollIntoView({ block: 'nearest' });
  }, [cursor]);
  if (!sessions?.loaded) return null;
  const { result } = found;
  const pending = result?.pending ?? 0;
  return (
    <div className="sessions found" ref={box}>
      {found.hits.length === 0 && result && !result.fetching && <div className="session-empty">{t('searchNone')}</div>}
      {found.hits.map((hit, i) => (
        <div
          key={hit.sessionId} className={`hit${open === hit.sessionId ? ' open' : ''}${i === cursor ? ' cursor' : ''}`}
          onClick={() => openFound(agent.name, hit, found.query)}
        >
          <div className="hit-head">
            <span className="hit-title">
              <Marked text={sessionTitle({ id: hit.sessionId, title: hit.title, created: 0, updated: hit.updated }, t('untitled'))} words={found.words} />
            </span>
            {hit.matches > 1 && <span className="hit-more">{t('searchMatches', { count: String(hit.matches - 1) })}</span>}
          </div>
          {hit.snippet && (
            <div className="hit-snippet">
              {hit.role === 'user' && <span className="hit-who">{t('you')}: </span>}
              <Marked text={hit.snippet} words={found.words} />
            </div>
          )}
        </div>
      ))}
      {pending > 0 && (
        <div className="hit-note">
          {result?.fetching && <Spinner size={11} />}
          <span>
            {t(result?.fetching || agent.state === 'starting' ? 'searchFetching' : agent.state === 'ready' ? 'searchUnread' : 'searchNotHere', { count: String(pending) })}
          </span>
        </div>
      )}
    </div>
  );
}

/** A part of an agent's list: the rows under one heading, or all of them in the member's order (key ''). */
interface Part {
  key: Key | '';
  rows: { s: Session; i: number | null }[]; // i: the row's place among the unpinned; null for a pinned one
}

/**
 * An agent's conversations: the ones the member pinned on top, the latest
 * pinned first; then the others by their latest activity under Today,
 * Yesterday and so on, until the member drags one to another place. From then
 * on they are in the member's order (new ones on top) until the member asks
 * for the order by time again. Pinned ones are not dragged; unpinned, one
 * goes back to its place.
 *
 * A heading folds its rows away when clicked, and the fold is kept on this
 * computer; a part longer than shownAtFirst shows that many, and a line that
 * shows the rest. The open conversation shows in either case, and what is
 * hidden carries the mark of the most pressing of its conversations.
 */
function SessionList({ agent, sessions }: { agent: string; sessions: SessionsOf | undefined }) {
  const t = useT();
  const open = useStore((s) => s.session);
  const chats = useStore((s) => s.chats);
  const unread = useStore((s) => s.unread);
  const elsewhere = useStore((s) => s.elsewhere);
  const member = useStore((s) => s.tools?.signedIn === true);
  const kept = useStore((s) => s.order[agent]);
  const pins = useStore((s) => s.pinned[agent]);
  const folds = useStore((s) => s.folded[agent]);
  const schedules = useStore((s) => s.schedules.data);
  // The conversations scheduled runs opened, with the schedule's name.
  const scheduled = useMemo(() => {
    const names = new Map<string, string>();
    for (const s of schedules?.schedules ?? []) {
      if (s.agent !== agent) continue;
      for (const run of s.runs) if (run.session) names.set(run.session, s.name);
    }
    return names;
  }, [schedules, agent]);
  const errands = useStore((s) => s.errands);
  // The conversations the main assistant handed work over in, with what the work is called.
  const handed = useMemo(() => {
    const titles = new Map<string, string>();
    for (const e of errands) if (e.agent === agent && e.session) titles.set(e.session, e.title);
    return titles;
  }, [errands, agent]);
  const [renaming, setRenaming] = useState('');
  const [dragged, setDragged] = useState('');
  const [slot, setSlot] = useState(-1); // where the dragged one would land: before row `slot` of the unpinned, or after the last
  const [whole, setWhole] = useState<string[]>([]); // the parts the member asked to see all of, until folded
  if (!sessions?.loaded) return null;
  if (sessions.list.length === 0) return <div className="session-empty">{t('noSessions')}</div>;
  const { pinned, rest: list } = splitPinned(sessions.list, pins, kept);
  const movable = list.length > 1;
  const from = list.findIndex((s) => s.id === dragged);
  const ours = (e: DragEvent<HTMLDivElement>) => from >= 0 && e.dataTransfer.types.includes(sessionType);
  // Where a drop at the pointer's height puts the dragged row, worked out from
  // the rows as they are shown now (one may have come or gone since the drag
  // began): before the first row whose middle is below the pointer, else after
  // the last. Between two rows with hidden ones in between (a folded heading,
  // a line that shows more), it goes right after the row above. A heading or
  // the space below the last row is a place to drop as well; the pinned rows
  // above are not.
  const slotAt = (e: DragEvent<HTMLDivElement>) => {
    const shown = [...e.currentTarget.querySelectorAll<HTMLElement>('[data-slot]')];
    let above = -1;
    for (const row of shown) {
      const box = row.getBoundingClientRect();
      const at = Number(row.dataset.slot);
      if (e.clientY < box.top + box.height / 2) return above >= 0 && above + 1 !== at && e.clientY < box.top ? above + 1 : at;
      above = at;
    }
    return above >= 0 ? above + 1 : list.length;
  };
  const end = () => {
    setDragged('');
    setSlot(-1);
  };
  // A slot right before or after the dragged row would leave it where it is.
  const shows = (s: number) => from >= 0 && slot === s && s !== from && s !== from + 1;

  // The parts of the list, and the rows each shows.
  const now = Date.now();
  const parts: Part[] = pinned.length > 0 ? [{ key: 'pinnedChats', rows: pinned.map((s) => ({ s, i: null })) }] : [];
  list.forEach((s, i) => {
    const key = kept ? '' : groupOf(s.updated, now);
    const last = parts[parts.length - 1];
    if (last?.key === key) last.rows.push({ s, i });
    else parts.push({ key, rows: [{ s, i }] });
  });
  const activity = (s: Session) => activityOf(chats[chatKey(agent, s.id)], !!unread[chatKey(agent, s.id)]);
  const visible = new Set<number>(); // the unpinned rows shown, by their place
  const laid = parts.map((part) => {
    const folded = part.key !== '' && !!folds?.includes(part.key);
    // One row more than shownAtFirst is shown rather than a line for it.
    const all = !folded && (part.rows.length <= shownAtFirst + 1 || whole.includes(part.key));
    const rows = all ? part.rows : part.rows.filter((r, n) => (!folded && n < shownAtFirst) || r.s.id === open || r.s.id === dragged);
    const shown = new Set(rows);
    for (const r of rows) if (r.i !== null) visible.add(r.i);
    return { part, folded, rows, hidden: part.rows.filter((r) => !shown.has(r)) };
  });
  const fold = (key: Key) => {
    toggleFold(agent, key);
    setWhole((keys) => keys.filter((k) => k !== key));
  };

  const row = (s: Session, i: number | null) => {
    const on = i === null;
    if (renaming === s.id) {
      return (
        <RenameBox key={s.id} initial={sessionTitle(s, '')} onDone={(title) => {
          setRenaming('');
          if (title !== null) void renameSession(agent, s, title);
        }} />
      );
    }
    return (
      <div
        key={s.id} data-slot={on ? undefined : i} draggable={!on && movable} data-pinned={on || undefined}
        className={`session${open === s.id ? ' open' : ''}${s.id === dragged ? ' dragging' : ''}${i !== null && shows(i) && !visible.has(i - 1) ? ' drop-before' : ''}${i !== null && shows(i + 1) ? ' drop-after' : ''}`}
        onClick={() => openSession(agent, s.id)}
        onDragStart={on ? undefined : (e) => {
          e.dataTransfer.setData(sessionType, s.id);
          e.dataTransfer.effectAllowed = 'move';
          setDragged(s.id);
        }}
        onDragEnd={on ? undefined : end}
      >
        <span className="session-title">{sessionTitle(s, t('untitled'))}</span>
        {scheduled.has(s.id) && (
          <span className="session-elsewhere" data-scheduled title={t('scheduledChat', { name: scheduled.get(s.id)! })}><IconClock size={13} /></span>
        )}
        {handed.has(s.id) && (
          <span className="session-elsewhere" data-errand title={t('errandChat', { title: handed.get(s.id)! })}><IconSparkles size={13} /></span>
        )}
        {elsewhere[chatKey(agent, s.id)] && (
          <span className="session-elsewhere" title={t('inOwnWindow')}><IconWindow size={13} /></span>
        )}
        <ActivityMark activity={activityOf(chats[chatKey(agent, s.id)], !!unread[chatKey(agent, s.id)])} />
        <Menu
          className="icon-btn sm row-more" align="left" title={t('rename')}
          items={[
            on
              ? { label: t('unpinChat'), icon: <IconPushpin size={16} />, onSelect: () => unpinSession(agent, s.id) }
              : { label: t('pinChat'), icon: <IconPushpin size={16} />, onSelect: () => pinSession(agent, s.id) },
            { label: t('openWindow'), icon: <IconWindow size={16} />, onSelect: () => void openWindow(agent, s.id) },
            { label: t('rename'), icon: <IconEdit size={16} />, onSelect: () => setRenaming(s.id), disabled: !sessions.live },
            ...(member ? [{ label: t('shareMenu'), icon: <IconShare size={16} />, onSelect: () => openDialog({ kind: 'share', agent, session: s }) }] : []),
            { label: t('delete'), icon: <IconTrash size={16} />, danger: true, disabled: !sessions.live,
              onSelect: () => openDialog({ kind: 'delete-session', agent, session: s }) },
          ]}
        >
          <IconMore size={16} />
        </Menu>
      </div>
    );
  };
  return (
    <div
      className="sessions"
      onDragOver={(e) => {
        if (!ours(e)) return;
        e.preventDefault();
        e.dataTransfer.dropEffect = 'move';
        setSlot(slotAt(e));
      }}
      onDragLeave={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setSlot(-1);
      }}
      onDrop={(e) => {
        if (!ours(e)) return;
        e.preventDefault();
        const at = slotAt(e);
        if (at !== from && at !== from + 1) moveSession(agent, dragged, list[at]?.id ?? '');
        end();
      }}
    >
      {/* One flat run of headings and rows: a row whose conversation moves under
          another heading while it is dragged is moved, not made anew, so the end
          of the drag still reaches it. */}
      {laid.flatMap(({ part, folded, rows, hidden }) => {
        const out: ReactNode[] = [];
        const key = part.key;
        if (key === '') {
          out.push(
            <div key="own" className="session-group own">
              <span>{t('orderOwn')}</span>
              <button type="button" className="link-btn" title={t('orderByTimeHint')} onClick={() => orderByTime(agent)}>{t('orderByTime')}</button>
            </div>,
          );
        } else {
          out.push(
            <button
              key={`group-${key}`} type="button" className={`session-group fold${key === 'pinnedChats' ? ' pinned-group' : ''}`}
              aria-expanded={!folded} title={t(folded ? 'unfold' : 'fold')} onClick={() => fold(key)}
            >
              {key === 'pinnedChats' && <IconPushpin size={12} />}
              <span>{t(key)}</span>
              {folded && <span className="group-count">{part.rows.length}</span>}
              <span className={`fold-mark${folded ? '' : ' open'}`}><IconChevron size={12} /></span>
              <span className="grow" />
              {folded && <ActivityMark activity={mostPressing(hidden.map((r) => activity(r.s)))} />}
            </button>,
          );
        }
        out.push(...rows.map((r) => row(r.s, r.i)));
        if (!folded && hidden.length > 0) {
          out.push(
            <button key={`more-${key}`} type="button" className="session-more" onClick={() => setWhole((keys) => [...keys, key])}>
              <span>{t('showMore', { count: String(hidden.length) })}</span>
              <ActivityMark activity={mostPressing(hidden.map((r) => activity(r.s)))} />
            </button>,
          );
        }
        return out;
      })}
    </div>
  );
}

function RenameBox({ initial, onDone }: { initial: string; onDone: (title: string | null) => void }) {
  const [value, setValue] = useState(initial);
  const input = useRef<HTMLInputElement>(null);
  const finished = useRef(false);
  useEffect(() => {
    input.current?.focus();
    input.current?.select();
  }, []);
  // Leaving the box in any way ends the edit once; Escape must not be followed by the blur's save.
  const finish = (title: string | null) => {
    if (finished.current) return;
    finished.current = true;
    onDone(title);
  };
  return (
    <input
      ref={input} className="session-rename" value={value} maxLength={120}
      onChange={(e) => setValue(e.target.value)}
      onBlur={() => finish(value)}
      onKeyDown={(e) => {
        if (e.key === 'Enter' && !e.nativeEvent.isComposing) finish(value);
        if (e.key === 'Escape') finish(null);
      }}
    />
  );
}
