import { useEffect, useRef, useState, type DragEvent } from 'react';
import type { AgentView, Session } from '../api';
import { api } from '../api';
import {
  chatKey, connect, fail, inOrder, moveSession, newChat, openDialog, openSession, openWindow, orderByTime, refreshAgents, renameSession,
  selectAgent, sessionTitle, stopAgent, useStore, useT, type Chat, type SessionsOf,
} from '../store';
import type { Key } from '../i18n';
import {
  IconBox, IconEdit, IconFolder, IconMore, IconPlay, IconPlus, IconPower, IconRefresh, IconSearch, IconShare, IconTrash, IconWindow, IconX,
} from '../icons';
import { Menu, Spinner, type MenuItem } from './Common';

type Activity = 'waiting' | 'busy' | 'unread' | '';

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
    const rank = { waiting: 3, busy: 2, unread: 1, '': 0 };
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

/** The list column of the Agents view: the agents and, under the selected one, its conversations. */
export function AgentsPane() {
  const t = useT();
  const agents = useStore((s) => s.agents);
  const agentsError = useStore((s) => s.agentsError);
  const selected = useStore((s) => s.agent);
  const env = useStore((s) => s.env);
  const managed = agents.filter((a) => a.managed);
  const others = agents.filter((a) => !a.managed);
  const usable = !!env && (!!env.lorPath || env.settings.demo);
  const [query, setQuery] = useState('');
  const sessions = useStore((s) => s.sessions[s.agent]);
  const kept = useStore((s) => s.order[s.agent]);
  const found = query.trim() ? matching(inOrder(sessions?.list ?? [], kept), query) : [];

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
      {/* The selected agent's conversations, by their titles. */}
      <label className="side-search">
        <IconSearch size={14} />
        <input
          value={query} placeholder={t('searchChats')} aria-label={t('searchChats')} spellCheck={false} data-search disabled={!selected}
          onChange={(e) => setQuery(e.target.value)}
          onKeyDown={(e) => {
            if (e.nativeEvent.isComposing || e.keyCode === 229) return;
            if (e.key === 'Escape') {
              setQuery('');
              e.currentTarget.blur();
            } else if (e.key === 'Enter' && found[0]) {
              openSession(selected, found[0].id);
              setQuery('');
            }
          }}
        />
        {query && <button type="button" className="chip-x" aria-label={t('clear')} onClick={() => setQuery('')}><IconX size={12} /></button>}
      </label>

      <div className="side-scroll">
        {managed.map((agent) => (
          <AgentItem key={agent.name} agent={agent} selected={agent.name === selected} query={query} />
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

/** Conversations whose titles have the words of the query in them, in any order. */
function matching(list: Session[], query: string): Session[] {
  const words = query.toLocaleLowerCase().split(/\s+/).filter(Boolean);
  return list.filter((s) => {
    const title = sessionTitle(s, '').toLocaleLowerCase();
    return words.every((w) => title.includes(w));
  });
}

function AgentItem({ agent, selected, query }: { agent: AgentView; selected: boolean; query: string }) {
  const t = useT();
  const sessions = useStore((s) => s.sessions[agent.name]);
  const activity = useAgentActivity(agent.name);
  const active = agent.state === 'ready' || agent.state === 'starting';
  const items: MenuItem[] = [
    active
      ? { label: t('stop'), icon: <IconPower size={16} />, onSelect: () => void stopAgent(agent.name) }
      : { label: agent.state === 'error' ? t('reconnect') : t('start'), icon: <IconPlay size={16} />, onSelect: () => void connect(agent.name),
          disabled: agent.sandbox === 'missing' },
    { label: t('openFolder'), icon: <IconFolder size={16} />, onSelect: () => void api.OpenWorkspace(agent.name).catch(fail) },
    { label: t('kitMenu'), icon: <IconBox size={16} />, onSelect: () => openDialog({ kind: 'kit', name: agent.name }) },
    { label: t('removeAgent'), icon: <IconTrash size={16} />, danger: true,
      onSelect: () => openDialog({ kind: 'remove-agent', name: agent.name, sandbox: agent.sandbox }) },
  ];
  return (
    <div className={`agent${selected ? ' selected' : ''}`}>
      <div className="agent-row" onClick={() => selectAgent(agent.name)} title={`${agent.name}\n${agent.workspace}\n${t(stateLabel(agent))}`}>
        <span className={`dot ${agent.state}${agent.state === 'stopped' && agent.sandbox === 'missing' ? ' error' : ''}`} />
        <span className="agent-name">{agent.name}</span>
        {/* Its conversations are listed under it when it is selected, each with its own mark. */}
        {!selected && <ActivityMark activity={activity} />}
        <Menu items={items} className="icon-btn sm row-more" align="left" title={agent.name}><IconMore size={16} /></Menu>
      </div>
      {selected && <SessionList agent={agent.name} sessions={sessions} query={query} />}
    </div>
  );
}

function groupOf(updated: number, now: number): Key {
  const day = 24 * 3600 * 1000;
  const startOfToday = new Date(now).setHours(0, 0, 0, 0);
  if (updated >= startOfToday) return 'today';
  if (updated >= startOfToday - day) return 'yesterday';
  if (updated >= startOfToday - 7 * day) return 'last7';
  return 'earlier';
}

const sessionType = 'application/x-efp-session';

/**
 * An agent's conversations: by their latest activity under Today, Yesterday
 * and so on, until the member drags one to another place. From then on the
 * list is in the member's order (new ones on top) until they ask for the
 * order by time again.
 */
function SessionList({ agent, sessions, query }: { agent: string; sessions: SessionsOf | undefined; query: string }) {
  const t = useT();
  const open = useStore((s) => s.session);
  const chats = useStore((s) => s.chats);
  const unread = useStore((s) => s.unread);
  const elsewhere = useStore((s) => s.elsewhere);
  const member = useStore((s) => s.tools?.signedIn === true);
  const kept = useStore((s) => s.order[agent]);
  const [renaming, setRenaming] = useState('');
  const [dragged, setDragged] = useState('');
  const [slot, setSlot] = useState(-1); // where the dragged one would land: before row `slot`, or after the last
  if (!sessions?.loaded) return null;
  if (sessions.list.length === 0) return <div className="session-empty">{t('noSessions')}</div>;
  const all = inOrder(sessions.list, kept);
  const searching = query.trim() !== '';
  const list = searching ? matching(all, query) : all;
  if (list.length === 0) return <div className="session-empty">{t('searchNone')}</div>;

  // Only the whole list can be put in another order, not what a search found.
  const movable = !searching && list.length > 1;
  const from = list.findIndex((s) => s.id === dragged);
  const ours = (e: DragEvent<HTMLDivElement>) => from >= 0 && e.dataTransfer.types.includes(sessionType);
  // Where a drop at the pointer's height puts the dragged row, worked out from
  // the rows as they are now (one may have come or gone since the drag began):
  // before the first row whose middle is below the pointer, else after the last.
  // A heading or the space below the last row is a place to drop as well.
  const slotAt = (e: DragEvent<HTMLDivElement>) => {
    for (const row of e.currentTarget.querySelectorAll<HTMLElement>('[data-slot]')) {
      const box = row.getBoundingClientRect();
      if (e.clientY < box.top + box.height / 2) return Number(row.dataset.slot);
    }
    return list.length;
  };
  const end = () => {
    setDragged('');
    setSlot(-1);
  };
  // A slot right before or after the dragged row would leave it where it is.
  const shows = (s: number) => from >= 0 && slot === s && s !== from && s !== from + 1;

  // One flat run of headings and rows: a row whose conversation moves under
  // another heading while it is dragged is moved, not made anew, so the end
  // of the drag still reaches it.
  const now = Date.now();
  let heading: Key | '' = '';
  const headingOf = (s: Session): Key | '' => {
    if (kept) return '';
    const key = groupOf(s.updated, now);
    if (key === heading) return '';
    heading = key;
    return key;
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
        moveSession(agent, dragged, at > from ? at - 1 : at);
        end();
      }}
    >
      {kept && (
        <div className="session-group own">
          <span>{t('orderOwn')}</span>
          <button type="button" className="link-btn" title={t('orderByTimeHint')} onClick={() => orderByTime(agent)}>{t('orderByTime')}</button>
        </div>
      )}
      {list.flatMap((s, i) => {
        const group = headingOf(s);
        const row = renaming === s.id ? (
          <RenameBox key={s.id} initial={sessionTitle(s, '')} onDone={(title) => {
            setRenaming('');
            if (title !== null) void renameSession(agent, s, title);
          }} />
        ) : (
          <div
            key={s.id} data-slot={i} draggable={movable}
            className={`session${open === s.id ? ' open' : ''}${s.id === dragged ? ' dragging' : ''}${i === 0 && shows(0) ? ' drop-before' : ''}${shows(i + 1) ? ' drop-after' : ''}`}
            onClick={() => openSession(agent, s.id)}
            onDragStart={(e) => {
              e.dataTransfer.setData(sessionType, s.id);
              e.dataTransfer.effectAllowed = 'move';
              setDragged(s.id);
            }}
            onDragEnd={end}
          >
            <span className="session-title">{sessionTitle(s, t('untitled'))}</span>
            {elsewhere[chatKey(agent, s.id)] && (
              <span className="session-elsewhere" title={t('inOwnWindow')}><IconWindow size={13} /></span>
            )}
            <ActivityMark activity={activityOf(chats[chatKey(agent, s.id)], !!unread[chatKey(agent, s.id)])} />
            <Menu
              className="icon-btn sm row-more" align="left" title={t('rename')}
              items={[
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
        return group ? [<div key={`group-${group}`} className="session-group">{t(group)}</div>, row] : [row];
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
