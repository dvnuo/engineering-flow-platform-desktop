import { memo, useEffect, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent as KeyEvent, type MouseEvent } from 'react';
import { api, type AgentView, type Attachment, type Command, type Errand, type Message, type Part, type Permission, type QuestionRequest, type Session } from '../../api';
import {
  abort, againOf, agentOf, asSent, asTyped, asWritten, chatOf, clearFind, connect, dropPending, effortLabel, fail, forkChat, getState, loadTranscript, mainShown,
  openDialog, openErrand, openWindow, redoChat, rejectQuestion,
  replyPermission, replyQuestion, resend, resendFrom, sessionTitle, showPreview, shownMessages, shownOf, splitAttachments, togglePanel, useStore, useT, viewAlongside,
  type Chat,
  type Pending,
} from '../../store';
import {
  IconAlert, IconArrowDown, IconCheck, IconChevron, IconCopy, IconEdit, IconEye, IconFiles, IconFolder, IconFork, IconHelp, IconPlus, IconRefresh, IconShare,
  IconShield, IconGlobe, IconGrid, IconPhone, IconSparkles, IconTerminal, IconWindow,
} from '../../icons';
import { planArtifactOfTurn } from '../../chatMode';
import { Mark, type MarkState } from '../../brand';
import { isMac } from '../../platform';
import { useChatLook } from '../../chatlook';
import { copyText, Spinner } from '../Common';
import { Composer } from './Composer';
import { Quoted, QuoteSelection } from './Quote';
import { PasteChip } from './PastedText';
import { withoutFrames } from '../../pastedText';
import { mergeQuotes } from '../../quotes';
import { FindBar, type FindStart } from './Find';
import { Attached, FileChip } from './Images';
import { SidePanel } from '../panel/Panel';
import { useMobileOn } from '../panel/Mobile';
import { Starters, useStarters, Welcome } from './Starters';
import { previewClick } from '../panel/Preview';
import { stateLabel } from '../agents/Sidebar';
import { shownName, whoIs } from '../../names';
import { DiffView, Markdown, Reasoning, TodoCard, ToolRow, useToolLabel, WorkGroup } from './Tools';
import { ProposalCard, ScheduleEndedRow, ScheduleNote, useProposals } from '../schedules/Proposal';
import { endNotes, planTurns, withoutMarker, type RunEvent } from '../../scheduleNotes';
import { ConnectorNote, ConnectorProposalCard, useConnectorProposals } from '../connectors/Proposal';
import { errandEvent, errandRuns } from '../../errandEvents';
import { errandDoing } from '../../errandDoing';
import { ErrandEventRow, ErrandEventsHead, ScheduleFold, ScheduleRunRow } from './ErrandEvent';

export function ChatView() {
  const t = useT();
  const agentName = useStore((s) => s.agent);
  const session = useStore((s) => s.session);
  const agent = useStore((s) => agentOf(s, s.agent));
  const chat = useStore((s) => chatOf(s, s.agent, s.session));
  const sessions = useStore((s) => s.sessions[s.agent]);
  const starters = useStarters(agent?.managed ? agentName : '');

  if (!agent || !agent.managed) {
    return (
      <>
        <Header title="" />
        <NoAgent />
      </>
    );
  }
  const current = sessions?.list.find((s) => s.id === session);
  // The main assistant has one conversation, which is never a new one beside others.
  const title = current ? sessionTitle(current, t('untitled')) : session ? '' : t(agent.main ? 'mainAssistant' : 'newChat');
  const empty = chat.messages.length === 0 && chat.pending.length === 0;
  const fresh = !session && empty;

  return (
    <>
      <Header title={title} agent={agent} session={current} />
      <div className="chat-body">
        <div className="chat-col">
          {fresh ? (
            <div className="home">
              <div className="home-inner">
                <div className="home-mark"><Mark size={48} state={agent.state === 'starting' ? 'thinking' : agent.state === 'stopped' ? 'sleep' : 'idle'} /></div>
                <h1>{t('greeting')}</h1>
                {starters.welcome && <Welcome agent={agent.name} text={starters.welcome} />}
                {agent.main && <p className="home-sub">{t('mainGreeting')}</p>}
                <p className="home-sub">{t('greetingSub', { agent: shownName(agent), folder: agent.workspace })}</p>
                <Composer key={`${agentName}\n`} agent={agent} chat={chat} session="" />
                <Starters key={agentName} agent={agent} cards={starters.cards} />
              </div>
            </div>
          ) : (
            <>
              <Thread key={`${agentName}\n${session}`} chat={chat} agent={agent} revert={current?.revert} />
              <div className="dock">
                <div className="column">
                  <Composer key={`${agentName}\n${session}`} agent={agent} chat={chat} session={session} />
                </div>
              </div>
            </>
          )}
        </div>
        <SidePanel agent={agent} />
      </div>
    </>
  );
}

export function Header({ title, agent, session }: { title: string; agent?: AgentView; session?: Session }) {
  const t = useT();
  // Sharing is the Portal's: it is offered to a member signed in to it.
  const member = useStore((s) => s.tools?.signedIn === true);
  const single = useStore((s) => s.single !== null);
  const panel = useStore((s) => s.panel);
  const trying = useStore((s) => s.trial?.agent ?? '');
  const browsing = useStore((s) => s.env?.browser === true);
  const mobile = useMobileOn();
  return (
    <header className="topbar">
      <div className="topbar-title" title={title}>{title}</div>
      <span className="grow" />
      {agent && (
        <>
          <div className={`pill ${agent.state}`} title={agent.state === 'error' ? agent.detail : `${whoIs(agent)}\n${agent.workspace}`}>
            <span className={`dot ${agent.state}`} />
            <span className="pill-name" data-agent={agent.name}>{shownName(agent)}</span>
            <span className="pill-state">{t(stateLabel(agent))}</span>
          </div>
          {(agent.state === 'stopped' || agent.state === 'error') && agent.sandbox !== 'missing' && (
            <button type="button" className="btn small" onClick={() => void connect(agent.name)}>
              {agent.state === 'error' ? t('reconnect') : agent.sandbox === 'running' ? t('connect') : t('start')}
            </button>
          )}
          {member && session && (
            <button
              type="button" className="icon-btn" title={t('shareMenu')} data-action="share"
              onClick={() => openDialog({ kind: 'share', agent: agent.name, session })}
            >
              <IconShare />
            </button>
          )}
          {session && !single && (
            <button
              type="button" className="icon-btn" title={t('openWindow')} data-action="open-window"
              onClick={() => void openWindow(agent.name, session.id)}
            >
              <IconWindow />
            </button>
          )}
          <button
            type="button" className={`icon-btn${panel === 'files' ? ' on' : ''}`} title={t('filesButton')} aria-pressed={panel === 'files'}
            data-action="files" onClick={() => togglePanel('files')}
          >
            <IconFiles />
          </button>
          <button
            type="button" className={`icon-btn${panel === 'terminal' ? ' on' : ''}`} title={t('terminalButton')} aria-pressed={panel === 'terminal'}
            data-action="terminal" onClick={() => togglePanel('terminal')}
          >
            <IconTerminal />
          </button>
          {browsing && !single && (
            <button
              type="button" className={`icon-btn${panel === 'browser' ? ' on' : ''}`} title={t('browserButton')} aria-pressed={panel === 'browser'}
              data-action="browser" onClick={() => togglePanel('browser')}
            >
              <IconGlobe />
            </button>
          )}
          {mobile && (
            <button
              type="button" className={`icon-btn${panel === 'mobile' ? ' on' : ''}`} title={t('mobileButton')} aria-pressed={panel === 'mobile'}
              data-action="mobile" onClick={() => togglePanel('mobile')}
            >
              <IconPhone />
            </button>
          )}
          {trying === agent.name && !single && (
            <button
              type="button" className={`icon-btn${panel === 'app' ? ' on' : ''}`} title={t('trialButton')} aria-pressed={panel === 'app'}
              data-action="trial" onClick={() => togglePanel('app')}
            >
              <IconGrid />
            </button>
          )}
          <button type="button" className="icon-btn" title={t('openFolder')} onClick={() => void api.OpenWorkspace(agent.name).catch(fail)}>
            <IconFolder />
          </button>
        </>
      )}
    </header>
  );
}

function NoAgent() {
  const t = useT();
  const env = useStore((s) => s.env);
  const usable = !!env && (!!env.lorPath || env.settings.demo);
  return (
    <div className="home">
      <div className="home-inner narrow">
        <div className="home-mark"><Mark size={48} state="idle" /></div>
        <h1>{t('noAgentsTitle')}</h1>
        <p className="home-sub">{t('noAgentsBody')}</p>
        <button type="button" className="btn primary" disabled={!usable} onClick={() => openDialog({ kind: 'new-agent' })}>
          <IconPlus size={16} /> {t('newAgent')}
        </button>
      </div>
    </div>
  );
}

/** Leaves room above a message the view is moved to. */
const ABOVE = 12;

/** The room the find bar takes above the conversation: .thread.finding's padding over .thread's. */
const FIND_ROOM = 46;

/**
 * The cards of proposed changes to a connector that were shown between two
 * turns. A card comes once the turn that proposed it is over; from then on a
 * turn that begins (the member's next message, an errand's outcome, a
 * schedule's run) leaves it where it is, with what was typed in it and a save
 * on its way; Save and Decline wait for that turn to end.
 */
const cardsShown = new Set<string>();

function Thread({ chat, agent, revert }: { chat: Chat; agent: AgentView; revert: string | undefined }) {
  const t = useT();
  const scroller = useRef<HTMLDivElement>(null);
  const column = useRef<HTMLDivElement>(null);
  const room = useRef<HTMLDivElement>(null);
  // How the view moves as the conversation grows. Opened, it follows the end
  // while the user is there. Once the user sends a message, that message is
  // moved to the top and held there, and the reply is written below it
  // without moving the view; the room it needs below is left empty until the
  // reply fills it.
  // The first message of a new conversation goes out before the conversation
  // has its id, which rebuilds the thread; the message is held there as well.
  const [opening] = useState(() => chat.busy && chat.messages.filter((m) => m.role === 'user').length <= 1);
  const follow = useRef(!opening);
  const held = useRef(opening);
  const paused = useRef(false); // following the reply is set aside while words are selected
  const [away, setAway] = useState(false);
  // What is on screen when the conversation opens is there already; only
  // what comes after it comes in with a motion.
  const [settled, setSettled] = useState(false);

  const lastAsked = () => {
    const asked = column.current?.querySelectorAll<HTMLElement>('.msg.user');
    return asked?.[asked.length - 1];
  };
  // The room below the message held at the top: what the reply has not filled yet.
  const fit = () => {
    const el = scroller.current;
    const col = column.current;
    if (!el || !col || !room.current) return;
    const anchor = held.current ? lastAsked() : undefined;
    let height = 0;
    if (anchor) {
      const below = col.offsetTop + col.offsetHeight - anchor.offsetTop;
      height = Math.max(0, Math.round(el.clientHeight - ABOVE - below - parseFloat(getComputedStyle(el).paddingBottom)));
    }
    room.current.style.height = `${height}px`;
  };
  const look = () => {
    const el = scroller.current;
    if (el) setAway(el.scrollHeight - el.scrollTop - el.clientHeight > 90);
  };

  useEffect(() => {
    const frame = requestAnimationFrame(() => setSettled(true));
    // A step opened or closed changes the height without a new render here.
    const watch = new ResizeObserver(() => {
      fit();
      look();
    });
    if (scroller.current) watch.observe(scroller.current);
    if (column.current) watch.observe(column.current);
    return () => {
      cancelAnimationFrame(frame);
      watch.disconnect();
    };
  }, []); // eslint-disable-line react-hooks/exhaustive-deps

  // A message the user has just sent goes to the top.
  const sent = chat.pending[chat.pending.length - 1]?.id ?? '';
  useLayoutEffect(() => {
    if (!sent) return;
    held.current = true;
    follow.current = false;
    fit();
    const el = scroller.current;
    const anchor = lastAsked();
    if (!el || !anchor) return;
    const still = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
    el.scrollTo({ top: anchor.offsetTop - ABOVE, behavior: still ? 'auto' : 'smooth' });
  }, [sent]); // eslint-disable-line react-hooks/exhaustive-deps

  useLayoutEffect(() => {
    const el = scroller.current;
    if (!el) return;
    fit();
    if (follow.current) el.scrollTop = el.scrollHeight;
    look();
  }, [chat]); // eslint-disable-line react-hooks/exhaustive-deps

  // What the agent waits for is brought into view, from where the view is
  // going: the message held at the top, while one is.
  const proposals = useProposals(agent.name, useStore((s) => s.session));
  // Not known in a conversation's own window, which does not load them: it shows no notes, and folds no latest run.
  const schedules = useStore((s) => s.schedules.data?.schedules);
  const changes = useConnectorProposals(agent.name, useStore((s) => s.session));
  useEffect(() => {
    if (!chat.busy) for (const c of changes) if (c.state === 'proposed') cardsShown.add(c.id);
  });
  // In the main assistant's conversation, the errands of its that wait for the member are asked about here too.
  const main = useStore(mainShown) === agent.name;
  const errands = useStore((s) => s.errands);
  const errandsWaiting = main ? errands.filter((e) => e.from === agent.name && e.state === 'waiting' && e.session) : [];
  const waiting = [
    ...chat.permissions.map((p) => p.id), ...chat.questions.map((q) => q.id), ...proposals.filter((s) => s.proposed).map((s) => s.id),
    ...errandsWaiting.map((e) => e.id), ...changes.filter((c) => c.state === 'proposed').map((c) => c.id),
  ].join(' ');
  useLayoutEffect(() => {
    const el = scroller.current;
    const card = el?.querySelector<HTMLElement>('.question, .permission');
    if (!el || !card) return;
    const anchor = held.current ? lastAsked() : undefined;
    const from = anchor ? anchor.offsetTop - ABOVE : el.scrollTop;
    const showsEnd = card.offsetTop + card.offsetHeight + ABOVE - el.clientHeight;
    const to = Math.max(0, Math.min(Math.max(from, showsEnd), card.offsetTop - ABOVE));
    if (Math.abs(to - el.scrollTop) < 2) return;
    const still = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
    el.scrollTo({ top: to, behavior: still ? 'auto' : 'smooth' });
  }, [waiting]); // eslint-disable-line react-hooks/exhaustive-deps

  // Ctrl+F (⌘F on a Mac) finds in the conversation, from anywhere but the
  // terminal, whose shell has its own Ctrl+F; a few words selected are what
  // it looks for. A conversation opened from a search opens with the bar on
  // the search's words.
  const [finding, setFinding] = useState<FindStart | null>(null);
  const finds = useRef(0);
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (!(isMac ? e.metaKey : e.ctrlKey) || e.altKey || e.shiftKey || e.isComposing || (e.key.toLowerCase() !== 'f' && e.code !== 'KeyF')) return;
      if (getState().dialog || document.activeElement?.closest('.side-panel')) return;
      e.preventDefault();
      const picked = window.getSelection()?.toString().trim() ?? '';
      const query = picked.length <= 100 && !picked.includes('\n') ? picked : '';
      setFinding({ nonce: ++finds.current, query, message: '', focus: true });
    };
    document.addEventListener('keydown', onKey);
    return () => document.removeEventListener('keydown', onKey);
  }, []);
  const session = useStore((s) => s.session);
  const request = useStore((s) => s.find);
  useEffect(() => {
    if (!request || request.agent !== agent.name || request.session !== session) return;
    clearFind();
    setFinding({ nonce: ++finds.current, query: request.query, message: request.message, focus: false });
  }, [request]); // eslint-disable-line react-hooks/exhaustive-deps
  const jumped = () => {
    held.current = false;
    follow.current = false;
    fit();
  };
  // While the bar is open the conversation has room above it, so that its
  // first message is not under the bar; what is in view stays where it is.
  const barOpen = finding !== null;
  const wasOpen = useRef(barOpen);
  useLayoutEffect(() => {
    const el = scroller.current;
    if (wasOpen.current === barOpen || !el) return;
    wasOpen.current = barOpen;
    if (el.scrollTop > 0) el.scrollTop += barOpen ? FIND_ROOM : -FIND_ROOM;
  }, [barOpen]);

  const onScroll = () => {
    const el = scroller.current;
    if (!el) return;
    const atBottom = el.scrollHeight - el.scrollTop - el.clientHeight < 90;
    if (!held.current && !paused.current) follow.current = atBottom;
    setAway(!atBottom);
  };

  // Words of a reply being selected must not move under the pointer: the view
  // stops following the reply for as long as they are, and follows it again
  // after a click that selected nothing.
  const holdView = (on: boolean) => {
    if (on) {
      if (follow.current) paused.current = true;
      follow.current = false;
    } else if (paused.current) {
      paused.current = false;
      onScroll();
    }
  };

  const toEnd = () => {
    held.current = false;
    follow.current = true;
    fit();
    scroller.current?.scrollTo({ top: scroller.current.scrollHeight, behavior: 'smooth' });
  };

  // Escape stops the turn from anywhere in the conversation, as it does in
  // the composer; not while a dialog or a menu has it.
  useEffect(() => {
    if (!chat.busy) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape' || e.defaultPrevented || e.isComposing || getState().dialog || document.querySelector('.menu')) return;
      const at = document.activeElement;
      if (at && at !== document.body && !scroller.current?.contains(at)) return;
      e.preventDefault();
      void abort();
    };
    document.addEventListener('keydown', onKey);
    return () => document.removeEventListener('keydown', onKey);
  }, [chat.busy]);

  const onClick = (e: MouseEvent) => {
    const target = e.target as HTMLElement;
    const copy = target.closest<HTMLElement>('[data-copy]');
    if (copy) {
      const code = copy.closest('.code')?.querySelector('code')?.textContent ?? '';
      void copyText(code).then((ok) => {
        if (!ok) return;
        copy.classList.add('done');
        setTimeout(() => copy.classList.remove('done'), 1600);
      });
      return;
    }
    if (previewClick(e, agent.name)) return;
    const link = target.closest<HTMLAnchorElement>('a[href]');
    if (link) {
      e.preventDefault();
      void api.OpenExternal(link.href);
      return;
    }
    const picture = target.closest<HTMLImageElement>('.md img');
    if (picture?.currentSrc) openDialog({ kind: 'image', src: picture.currentSrc, name: picture.alt });
  };

  // After /undo the messages from the rolled-back one on are kept by the
  // server until the next message is sent; they are not shown.
  const shown = shownMessages(chat.messages, revert);
  const undone = chat.messages.slice(shown.length).filter((m) => m.role === 'user').length;
  const turns = turnsOf(shown);
  // What came of errands, sent by Spark, is drawn as events, those that come one after another under one heading.
  const runs = errandRuns(turns.map((turn) => ({ event: !!errandEvent(turn.user), replies: turn.replies.length })));
  const latestTurn = turns[turns.length - 1];
  const latestPlan = latestTurn ? planArtifactOfTurn(latestTurn.user, latestTurn.replies, session, chat.questions) : null;
  // A plan that comes while the conversation is open opens beside it; one it
  // had when it was opened does not. Until its messages are read, which plan
  // it had is not known (null).
  const openedPlanKey = useRef<string | null>(chat.loaded ? latestPlan?.key ?? '' : null);
  useEffect(() => {
    if (!chat.loaded) return;
    if (openedPlanKey.current === null) {
      openedPlanKey.current = latestPlan?.key ?? '';
      return;
    }
    if (!latestPlan || latestPlan.key === openedPlanKey.current) return;
    openedPlanKey.current = latestPlan.key;
    void showPreview({
      kind: 'plan',
      agent: agent.name,
      sessionId: session,
      path: latestPlan.path,
      fallbackText: latestPlan.fallbackText,
    });
  }, [agent.name, session, latestPlan?.key, chat.loaded]); // eslint-disable-line react-hooks/exhaustive-deps
  // A schedule proposed here that ended is a row at the time it ended, among the turns; a scheduled run's message is
  // an event, and a watch's checks that found it still waiting fold into one row.
  const plan = planTurns(turns, chat.loaded ? proposals : [], schedules?.filter((s) => s.agent === agent.name));
  const editable = agent.sandbox !== 'missing';
  // A copy from a reply holds its turn and ends before what came next: the
  // next message, shown or undone; none when the turn is the last.
  const place = new Map(chat.messages.map((m, i) => [m.id, i]));
  const after = (m: Message | undefined) => (m ? chat.messages[(place.get(m.id) ?? chat.messages.length) + 1]?.id ?? '' : '');
  const last = shown[shown.length - 1];
  const lastPart = last && last.role !== 'user' ? last.parts[last.parts.length - 1] : undefined;
  const writing = chat.busy && lastPart?.type === 'text' && !!lastPart.text && !last.completed;
  const failed = chat.error && !(last && last.role !== 'user' && last.error);
  const wentWrong = !!chat.error || !!(last && last.role !== 'user' && last.error);
  const stopped = !chat.error && !!last && last.role !== 'user' && last.error === 'aborted';

  return (
    <div className="thread-wrap">
      <div className={`thread${settled ? ' settled' : ''}${barOpen ? ' finding' : ''}`} ref={scroller} onScroll={onScroll} onClick={onClick}>
        <div className="column" ref={column}>
          {chat.loaded && !chat.live && chat.messages.length > 0 && (
            <div className="notice">
              <span>{t('offlineHistory')}</span>
              {agent.state !== 'starting' && agent.sandbox !== 'missing' && (
                <button type="button" className="link-btn" onClick={() => void connect(agent.name)}>{t('connect')}</button>
              )}
              {agent.state === 'starting' && <Spinner />}
            </div>
          )}
          {plan.items.map((item) => {
            if (item.kind === 'ended') return <ScheduleEndedRow key={`ended-${item.schedule.id}`} schedule={item.schedule} />;
            const turnView = (i: number) => {
              const turn = turns[i];
              // A message on its way starts a turn of its own; the one before it is over.
              const latest = i === turns.length - 1 && chat.pending.length === 0;
              return (
                <TurnView
                  key={turn.key} user={turn.user} replies={turn.replies} live={chat.busy && latest} run={runs[i]} sched={plan.events[i]}
                  again={latest && !chat.busy && editable && chat.pending.length === 0} editable={editable}
                  forkAt={editable && !agent.main ? after(turn.replies[turn.replies.length - 1]) : null}
                />
              );
            };
            if (item.kind === 'turn') return turnView(item.index);
            return (
              <ScheduleFold key={`fold-${turns[item.indexes[0]].key}`} count={item.indexes.length} latest={item.latest}>
                {item.indexes.map(turnView)}
              </ScheduleFold>
            );
          })}
          {undone > 0 && !chat.busy && (
            <div className="notice">
              <span>{t('undone', { count: String(undone) })}</span>
              <button type="button" className="link-btn" onClick={() => void redoChat()}>{t('redo')}</button>
            </div>
          )}
          {chat.pending.map((p) => <PendingView key={p.id} pending={p} />)}
          {failed && (
            <div className="callout error"><IconAlert size={16} /><div><b>{t('turnFailed')}</b><Failure error={chat.error} /></div></div>
          )}
          {/* What the agent waits for comes right after the step that asks it. */}
          {chat.questions.map((q) => <QuestionCard key={q.id} request={q} />)}
          {chat.permissions.map((p) => <PermissionCard key={p.id} permission={p} />)}
          {errandsWaiting.map((e) => <ErrandWaits key={e.id} errand={e} />)}
          {/* A schedule the assistant proposed here waits for the member too, once the turn is over. */}
          {!chat.busy && endNotes(proposals).map((s) => (s.proposed ? <ProposalCard key={s.id} schedule={s} /> : <ScheduleNote key={s.id} schedule={s} />))}
          {/* And a change to a connector that it proposed here; its card, once shown, stays while a turn runs. */}
          {changes.map((c) => (c.state === 'proposed'
            ? (!chat.busy || cardsShown.has(c.id)) && <ConnectorProposalCard key={c.id} proposal={c} turn={chat.busy} />
            : !chat.busy && <ConnectorNote key={c.id} proposal={c} />))}
          {(chat.busy || shown.length > 0) && (
            <Presence chat={chat} lastPart={lastPart} agent={agent} quiet={writing} wentWrong={wentWrong} stopped={stopped} />
          )}
        </div>
        <div ref={room} className="room" aria-hidden="true" />
      </div>
      {finding && (
        <FindBar
          start={finding} scroller={scroller} column={column} loaded={chat.loaded} onJump={jumped} onClose={() => setFinding(null)}
        />
      )}
      <QuoteSelection root={scroller} onHold={holdView} />
      {away && (
        <button type="button" className="jump" title={t('jumpToLatest')} onClick={toEnd}>
          <IconArrowDown size={16} />
        </button>
      )}
    </div>
  );
}

/** How long the flame shows a turn that ended well before it rests, in milliseconds. */
const DONE_FOR = 1600;

/** OpenCode's tools that only read: the flame focuses while one runs, and runs for the others. */
const READING_TOOLS = new Set(['read', 'grep', 'glob', 'list', 'ls', 'webfetch', 'websearch', 'codesearch', 'todoread']);

/**
 * The flame at the end of a conversation (brand.tsx has the states). While a
 * turn runs it thinks, focuses on a tool that reads, runs with one that does
 * something, and waits on a permission or a question. A turn that ends well
 * gets a moment of done; one that failed shows the error. Then the flame
 * stands still: only the conversation at work moves.
 */
function Presence(props: { chat: Chat; lastPart: Part | undefined; agent: AgentView; quiet: boolean; wentWrong: boolean; stopped: boolean }) {
  const t = useT();
  const toolLabel = useToolLabel();
  const { chat, lastPart, agent } = props;
  const [ended, setEnded] = useState(false); // a turn ended well a moment ago
  const was = useRef(chat.busy);

  useEffect(() => {
    if (was.current === chat.busy) return;
    was.current = chat.busy;
    if (chat.busy || props.wentWrong) {
      setEnded(false);
      return;
    }
    setEnded(true);
    const timer = setTimeout(() => setEnded(false), DONE_FOR);
    return () => clearTimeout(timer);
  }, [chat.busy]); // eslint-disable-line react-hooks/exhaustive-deps

  const toolRunning = lastPart?.type === 'tool' && lastPart.status !== 'completed' && lastPart.status !== 'error';
  let label = t('thinking');
  let state: MarkState = 'thinking';
  if (agent.state === 'starting') label = t(stateLabel(agent));
  else if (chat.retry) label = t('retrying', { reason: chat.retry });
  else if (chat.permissions.length > 0) {
    label = t('permTitle');
    state = 'waiting';
  } else if (chat.questions.length > 0) {
    label = t('questionWaiting');
    state = 'waiting';
  } else if (toolRunning) {
    label = t('running', { tool: toolLabel(lastPart.tool ?? '') });
    state = READING_TOOLS.has((lastPart.tool ?? '').toLowerCase()) ? 'focus' : 'running';
  }
  // What went wrong outranks the moment of done: the error, or the stop, may
  // be heard of just after the turn ended.
  const celebrating = ended && !props.wentWrong;
  if (!chat.busy) state = celebrating ? 'done' : props.wentWrong && !props.stopped ? 'error' : 'idle';
  return (
    // Not a div: the last message keeps its own row of actions in view (:last-of-type).
    <footer className={`presence${chat.busy || celebrating ? ' working' : ''}`}>
      <Mark size={20} state={state} still={!chat.busy && !celebrating} />
      {/* While the reply is being written the text itself shows the work. */}
      {chat.busy && !props.quiet && <span className="presence-label">{label}</span>}
    </footer>
  );
}

/**
 * A turn: a message of the user and the replies that answer it. OpenCode
 * writes each step of a reply (one call of the model) as a message of its
 * own; they are drawn as one reply, with one row of actions at its end.
 */
interface Turn {
  key: string;
  user?: Message;
  replies: Message[];
}

export function turnsOf(messages: Message[]): Turn[] {
  const turns: Turn[] = [];
  for (const m of messages) {
    const current = turns[turns.length - 1];
    if (m.role === 'user') turns.push({ key: m.id, user: m, replies: [] });
    else if (current) current.replies.push(m);
    else turns.push({ key: m.id, replies: [m] }); // a reply with no question before it (a summary)
  }
  return turns;
}

/** What a reply is made of, in order: text, a run of work, the to-do list, a file, an error. */
type Piece =
  | { kind: 'text'; part: Part }
  | { kind: 'file'; part: Part }
  | { kind: 'work'; parts: Part[] }
  | { kind: 'todo'; part: Part }
  | { kind: 'error'; message: Message };

function piecesOf(replies: Message[]): Piece[] {
  // The to-do list is shown open once, as it stands last; earlier versions of it are steps.
  let lastTodo = '';
  for (const m of replies) for (const p of m.parts) if (p.type === 'tool' && p.todos?.length) lastTodo = p.id;
  const pieces: Piece[] = [];
  let run: Part[] = [];
  const flush = () => {
    if (run.length) pieces.push({ kind: 'work', parts: run });
    run = [];
  };
  for (const m of replies) {
    for (const p of m.parts) {
      if (p.type === 'text') {
        if (!p.text) continue;
        flush();
        pieces.push({ kind: 'text', part: p });
      } else if (p.type === 'reasoning') {
        if (p.text) run.push(p);
      } else if (p.type === 'tool') {
        if (p.id === lastTodo) {
          flush();
          pieces.push({ kind: 'todo', part: p });
        } else {
          run.push(p);
        }
      } else if (p.type === 'file') {
        flush();
        pieces.push({ kind: 'file', part: p });
      }
    }
    if (m.error) {
      flush();
      pieces.push({ kind: 'error', message: m });
    }
  }
  flush();
  return pieces;
}

const sameList = (a: Message[], b: Message[]) => a.length === b.length && a.every((m, i) => m === b[i]);

export const TurnView = memo(
  function TurnView(props: {
    user?: Message; replies: Message[]; live: boolean; again: boolean; editable: boolean; forkAt: string | null; run: number; sched?: RunEvent;
  }) {
    // A turn Spark began with what came of an errand, or a scheduled run's message: the event, and no asking it again,
    // which would send Spark's words as the member's.
    const event = errandEvent(props.user);
    const sched = event ? undefined : props.sched;
    return (
      <>
        {props.run > 1 && <ErrandEventsHead count={props.run} />}
        {props.user && (event
          ? <ErrandEventRow message={props.user} event={event} />
          : sched ? <ScheduleRunRow message={props.user} event={sched} /> : <UserMessage message={props.user} editable={props.editable} />)}
        {props.replies.length > 0 && (
          <Reply
            user={props.user} replies={props.replies} live={props.live} again={props.again && !event && !sched} forkAt={props.forkAt} check={!!sched}
          />
        )}
      </>
    );
  },
  (a, b) => a.user === b.user && sameList(a.replies, b.replies) && a.live === b.live && a.again === b.again &&
    a.editable === b.editable && a.forkAt === b.forkAt && a.run === b.run &&
    a.sched?.key === b.sched?.key && a.sched?.n === b.sched?.n && a.sched?.name === b.sched?.name,
);

const textOf = (m: Message, join: string) => m.parts.filter((p) => p.type === 'text').map((p) => p.text ?? '').join(join);

const noCommands: Command[] = [];

function UserMessage({ message, editable }: { message: Message; editable: boolean }) {
  const t = useT();
  const agent = useStore((s) => s.agent);
  // A copy would be a second conversation with the main assistant.
  const main = useStore((s) => agentOf(s, s.agent)?.main === true);
  const commands = useStore((s) => s.commands[agent]) ?? noCommands;
  const [editing, setEditing] = useState(false);
  const [copied, setCopied] = useState(false);
  const [unfolded, setUnfolded] = useState(false);
  const { body, files } = splitAttachments(textOf(message, '\n'));
  const own = message.parts.filter((p) => p.type === 'file');
  // The skill the message called, sent with it unseen; or a command OpenCode
  // ran, whose message is the command's whole text: either shows folded.
  const skill = message.parts.find((p) => p.type === 'skill');
  // What Spark sent with a message of its own, such as what an assistant replied to work handed to it: folded as well.
  const note = message.parts.find((p) => p.type === 'note');
  const [noteOpen, setNoteOpen] = useState(false);
  // again is what to copy, change and send again: the command as typed, when it can be told.
  const { ran, typed, again } = skill ? { ran: undefined, typed: body, again: body } : asTyped(body, commands);
  // What was quoted and pasted beside the words shows beside them, not among them.
  const pasted = asWritten(typed);
  if (editing) {
    return (
      <EditBox
        agent={agent} initial={again} files={files} onClose={() => setEditing(false)} onSend={(text) => resendFrom(message.id, text, files)}
      />
    );
  }
  return (
    <div className="msg user" data-msg={message.id}>
      <div className="bubble">
        {pasted.quotes.map((q, i) => <Quoted key={i} text={q} />)}
        {pasted.text}
        {pasted.pastes.length > 0 && <div className="bubble-files">{pasted.pastes.map((p) => <PasteChip key={p.id} artifact={p} />)}</div>}
        {(files.length > 0 || own.length > 0) && (
          <div className="bubble-files">
            {files.map((f) => <Attached key={f.path} agent={agent} name={f.name} path={f.path} />)}
            {own.map((f) => <FileChip key={f.id} name={f.text ?? ''} />)}
          </div>
        )}
      </div>
      {(skill || ran) && (
        <div className={`msg-skill${unfolded ? ' open' : ''}`} data-skill={skill?.title ?? ran?.name}>
          <button type="button" className="msg-skill-head" aria-expanded={unfolded} data-action="message-skill" onClick={() => setUnfolded(!unfolded)}>
            <IconChevron size={12} />
            <span>{skill ? t('skillSent', { name: skill.title ?? '' }) : t('commandSent', { name: ran?.name ?? '' })}</span>
          </button>
          {unfolded && (
            <div className="msg-skill-text">
              <Markdown text={skill ? skill.text ?? '' : body} streaming={false} />
            </div>
          )}
        </div>
      )}
      {note && (
        <div className={`msg-skill${noteOpen ? ' open' : ''}`} data-note={note.title}>
          <button type="button" className="msg-skill-head" aria-expanded={noteOpen} data-action="message-note" onClick={() => setNoteOpen(!noteOpen)}>
            <IconChevron size={12} />
            <span>{note.title}</span>
          </button>
          {noteOpen && (
            <div className="msg-skill-text">
              <Markdown text={note.text ?? ''} streaming={false} />
            </div>
          )}
        </div>
      )}
      <div className="msg-actions">
        <button
          type="button" className="icon-btn sm" title={t('copy')}
          onClick={() => void copyText(withoutFrames(again)).then((ok) => {
            setCopied(ok);
            setTimeout(() => setCopied(false), 1600);
          })}
        >
          {copied ? <IconCheck size={15} /> : <IconCopy size={15} />}
        </button>
        {/* Files the message carries itself could not go with it again. */}
        {/* Nor is a message Spark sent the member's to write again. */}
        {editable && own.length === 0 && !note && (
          <button type="button" className="icon-btn sm" title={t('editMessage')} data-action="message-edit" onClick={() => setEditing(true)}>
            <IconEdit size={15} />
          </button>
        )}
        {editable && !main && !note && (
          <button
            type="button" className="icon-btn sm" title={t('forkMessage')} data-action="message-fork"
            onClick={() => { const parsed = asWritten(again); void forkChat(message.id, { text: parsed.text, files, quotes: mergeQuotes(parsed.quotes), pastes: parsed.pastes }); }}
          >
            <IconFork size={15} />
          </button>
        )}
      </div>
    </div>
  );
}

/** A message of the user, open to be changed and sent again. */
function EditBox(props: { agent: string; initial: string; files: Attachment[]; onClose: () => void; onSend: (text: string) => Promise<boolean> }) {
  const t = useT();
  const [original] = useState(() => asWritten(props.initial));
  const [text, setText] = useState(original.text);
  // A quote or a pasted text can be taken off before the message is sent again.
  const [quotes, setQuotes] = useState(original.quotes);
  const [pastes, setPastes] = useState(original.pastes);
  const [sending, setSending] = useState(false);
  const area = useRef<HTMLTextAreaElement>(null);
  const { zoom, width } = useChatLook();

  useEffect(() => {
    const el = area.current;
    el?.focus();
    el?.setSelectionRange(el.value.length, el.value.length);
  }, []);
  useLayoutEffect(() => {
    const el = area.current;
    if (!el) return;
    el.style.height = 'auto';
    el.style.height = `${Math.min(el.scrollHeight, 320)}px`;
  }, [text, zoom, width]);
  // As the message box does: wrap the text again when the column's width changes.
  useEffect(() => {
    const el = area.current;
    if (!el?.parentElement) return;
    let lastWidth = -1;
    const watch = new ResizeObserver(([entry]) => {
      if (entry.contentRect.width === lastWidth) return;
      lastWidth = entry.contentRect.width;
      el.style.height = 'auto';
      el.style.height = `${Math.min(el.scrollHeight, 320)}px`;
    });
    watch.observe(el.parentElement);
    return () => watch.disconnect();
  }, []);

  const canSend = (text.trim().length > 0 || props.files.length > 0 || pastes.length > 0 || quotes.length > 0) && !sending;
  const submit = async () => {
    if (!canSend) return;
    setSending(true);
    const sent = await props.onSend(asSent(text, quotes, pastes));
    setSending(false);
    if (sent) props.onClose();
  };
  return (
    <div className="msg user editing">
      <div className="edit-box">
        {quotes.length > 0 && (
          <div className="quotes" role="group" aria-label={t('quoted')}>
            {quotes.map((q, i) => <Quoted key={`${i} ${q}`} text={q} onRemove={sending ? undefined : () => setQuotes((list) => list.filter((_, at) => at !== i))} />)}
          </div>
        )}
        {pastes.length > 0 && (
          <div className="attachments">
            {pastes.map((p) => <PasteChip key={p.id} artifact={p} onRemove={sending ? undefined : () => setPastes((list) => list.filter((x) => x.id !== p.id))} />)}
          </div>
        )}
        <textarea
          ref={area} value={text} spellCheck={false} disabled={sending} aria-label={t('editMessage')}
          onChange={(e) => setText(e.target.value)}
          onKeyDown={(e) => {
            if (e.nativeEvent.isComposing || e.keyCode === 229) return;
            if (e.key === 'Escape') {
              e.preventDefault();
              props.onClose();
            } else if (e.key === 'Enter' && !e.shiftKey) {
              e.preventDefault();
              void submit();
            }
          }}
        />
        {props.files.length > 0 && (
          <div className="bubble-files">{props.files.map((f) => <Attached key={f.path} agent={props.agent} name={f.name} path={f.path} />)}</div>
        )}
        <div className="edit-foot">
          <span className="edit-hint">{t('editHint')}</span>
          <span className="grow" />
          <button type="button" className="btn small ghost" onClick={props.onClose} disabled={sending}>{t('cancel')}</button>
          <button type="button" className="btn small primary" data-action="edit-send" onClick={() => void submit()} disabled={!canSend}>
            {sending ? <Spinner size={12} /> : t('send')}
          </button>
        </div>
      </div>
    </div>
  );
}

/** A span of seconds as people say it: 12 s, 1 min 5 s. */
function duration(t: ReturnType<typeof useT>, seconds: number) {
  if (seconds < 60) return t('tookSeconds', { s: String(seconds) });
  return t('tookMinutes', { m: String(Math.floor(seconds / 60)), s: String(seconds % 60) });
}

/** The replies to one message of the user, drawn as one. */
function Reply(props: { user?: Message; replies: Message[]; live: boolean; again: boolean; forkAt: string | null; check?: boolean }) {
  const { user, replies, live, again, forkAt } = props;
  const t = useT();
  const models = useStore((s) => s.models[s.agent]);
  const [copied, setCopied] = useState(false);
  const pieces = piecesOf(replies);
  // The plan's conversation is the one its messages are in, whichever the window shows.
  const plan = planArtifactOfTurn(user, replies, replies[0].sessionId);
  const lastMessage = replies[replies.length - 1];
  const running = live && !lastMessage.completed;
  const text = replies.map((m) => textOf(m, '\n\n')).filter(Boolean).join('\n\n');
  const answered = [...replies].reverse().find((m) => m.model);
  const model = answered?.model ?? '';
  const modelName = models?.items.find((m) => m.id === model)?.name ?? model.split('/').pop();
  const level = answered?.variant ? effortLabel(answered.variant, t) : ''; // the model's default goes unsaid
  // How long the answer took, from the question to its last word, and what it used.
  const began = user?.created || replies[0].created;
  const took = lastMessage.completed && began ? Math.round((lastMessage.completed - began) / 1000) : 0;
  const tokens = replies.reduce((sum, m) => sum + (m.tokens ?? 0), 0);
  const cost = replies.reduce((sum, m) => sum + (m.cost ?? 0), 0);
  const usage = [
    tokens > 0 ? t('usageTokens', { count: tokens.toLocaleString() }) : '',
    cost > 0 ? t('usageCost', { cost: cost < 0.01 ? cost.toFixed(4) : cost.toFixed(2) }) : '',
  ].filter(Boolean).join(' · ');
  const meta = [modelName, level, took > 0 ? duration(t, took) : ''].filter(Boolean).join(' · ');
  // Files the message carries itself could not go with it again, nor what
  // Spark folded under a message of its own: such a message is not sent again.
  const sendable = !!user && !user.parts.some((p) => p.type === 'file' || p.type === 'note');

  const regenerate = () => {
    if (!user || !sendable) return;
    const { body, files } = splitAttachments(textOf(user, '\n'));
    // A command OpenCode ran goes again as the command, when it can be told.
    void resendFrom(user.id, againOf(getState().agent, body), files);
  };

  return (
    <div className="msg assistant" data-msg={replies.map((m) => m.id).join(' ')}>
      {pieces.map((piece, i) => {
        const lastOne = i === pieces.length - 1;
        switch (piece.kind) {
          case 'text':
            // A scheduled run's reply is drawn without the watch's [DONE] or [WAITING] mark.
            return (
              <Markdown key={piece.part.id} text={props.check ? withoutMarker(piece.part.text ?? '') : piece.part.text ?? ''} streaming={running && lastOne} />
            );
          case 'file':
            return <FileChip key={piece.part.id} name={piece.part.text ?? ''} />;
          case 'todo':
            return <TodoCard key={piece.part.id} part={piece.part} />;
          case 'error':
            return piece.message.error === 'aborted'
              ? <div key={`${piece.message.id}-error`} className="stopped">{t('stopped')}</div>
              : (
                <div key={`${piece.message.id}-error`} className="callout error">
                  <IconAlert size={16} /><div><b>{t('turnFailed')}</b><Failure error={piece.message.error} /></div>
                </div>
              );
          case 'work': {
            const first = piece.parts[0];
            if (piece.parts.length === 1) {
              return first.type === 'reasoning'
                ? <Reasoning key={first.id} text={first.text ?? ''} open={running && lastOne} />
                : <ToolRow key={first.id} part={first} stale={!live} />;
            }
            return <WorkGroup key={first.id} parts={piece.parts} active={running && lastOne} stale={!live} />;
          }
        }
        return null;
      })}
      {plan && (
        <div className="plan-card" data-plan={plan.path}>
          <div className="plan-card-info">
            <span className="plan-badge">{t('levelPlan')}</span>
            <b>{plan.title || t('levelPlan')}</b>
            {plan.lines > 0 && <span className="muted">{t('pastedLineCount', { count: String(plan.lines) })}</span>}
          </div>
          <button
            type="button" className="btn small" data-action="open-plan-review"
            onClick={() => void showPreview({
              kind: 'plan',
              agent: getState().agent,
              sessionId: replies[0].sessionId,
              path: plan.path,
              fallbackText: plan.fallbackText,
            })}
          >
            <IconEye size={14} />
            <span>{t('planOpenReview')}</span>
          </button>
        </div>
      )}
      {!live && (text || again || forkAt !== null) && (
        <div className="msg-foot">
          {text && (
            <button
              type="button" className="icon-btn sm" title={t('copy')}
              onClick={() => void copyText(text).then((ok) => {
                setCopied(ok);
                setTimeout(() => setCopied(false), 1600);
              })}
            >
              {copied ? <IconCheck size={15} /> : <IconCopy size={15} />}
            </button>
          )}
          {again && sendable && (
            <button type="button" className="icon-btn sm" title={t('regenerate')} data-action="regenerate" onClick={regenerate}>
              <IconRefresh size={15} />
            </button>
          )}
          {forkAt !== null && (
            <button type="button" className="icon-btn sm" title={t('forkReply')} data-action="reply-fork" onClick={() => void forkChat(forkAt)}>
              <IconFork size={15} />
            </button>
          )}
          {meta && <span className="msg-meta" title={usage || undefined}>{meta}</span>}
        </div>
      )}
    </div>
  );
}

function PendingView({ pending }: { pending: Pending }) {
  const t = useT();
  const agent = useStore((s) => s.agent);
  const { body, files } = splitAttachments(pending.text);
  const pasted = asWritten(body);
  return (
    <div className="msg user pending">
      <div className={`bubble${pending.error ? ' failed' : ' sending'}`}>
        {pasted.quotes.map((q, i) => <Quoted key={i} text={q} />)}
        {pasted.text}
        {pasted.pastes.length > 0 && <div className="bubble-files">{pasted.pastes.map((p) => <PasteChip key={p.id} artifact={p} />)}</div>}
        {files.length > 0 && (
          <div className="bubble-files">{files.map((f) => <Attached key={f.path} agent={agent} name={f.name} path={f.path} />)}</div>
        )}
      </div>
      {pending.error && (
        <div className="send-error">
          <span>{t('failedToSend', { error: pending.error })}</span>
          <button type="button" className="link-btn" onClick={() => void resend(pending)}>{t('retry')}</button>
          <button type="button" className="link-btn" onClick={() => dropPending(pending.id)}>{t('delete')}</button>
        </div>
      )}
    </div>
  );
}

/**
 * What the agent asks in the middle of a turn: one question or a few, each
 * with answers to pick from and, unless the agent ruled it out, room for an
 * answer of the user's own. A single question with one answer to pick is
 * answered by the click itself. Dismissing ends the turn. at names the
 * conversation that asks when it is not the one shown (an errand's).
 */
function QuestionCard({ request, at }: { request: QuestionRequest; at?: { agent: string; session: string } }) {
  const t = useT();
  const [picked, setPicked] = useState<string[][]>(() => request.questions.map(() => []));
  const [own, setOwn] = useState<string[]>(() => request.questions.map(() => ''));
  const [sent, setSent] = useState(false);
  const card = useRef<HTMLDivElement>(null);
  useClaim(() => card.current?.querySelector<HTMLElement>('.question-option, .question-own'), request.id);
  const quick = request.questions.length === 1 && !request.questions[0].multiple;
  const answers = request.questions.map((_, i) => [...(picked[i] ?? []), ...(own[i]?.trim() ? [own[i].trim()] : [])]);
  const complete = answers.every((list) => list.length > 0);

  const submit = (list: string[][]) => {
    setSent(true);
    void replyQuestion(request.id, list, at).finally(() => setSent(false));
  };
  const dismiss = () => {
    setSent(true);
    void rejectQuestion(request.id, at).finally(() => setSent(false));
  };
  const choose = (at: number, label: string) => {
    if (quick) {
      submit([[label]]);
      return;
    }
    const several = !!request.questions[at].multiple;
    setPicked(picked.map((list, i) => {
      if (i !== at) return list;
      if (list.includes(label)) return list.filter((x) => x !== label);
      return several ? [...list, label] : [label];
    }));
    // One answer per question: picking one takes the place of what was typed.
    if (!several) setOwn(own.map((text, i) => (i === at ? '' : text)));
  };
  const type = (at: number, text: string) => {
    setOwn(own.map((old, i) => (i === at ? text : old)));
    if (!request.questions[at].multiple) setPicked(picked.map((list, i) => (i === at ? [] : list)));
  };

  return (
    <div
      ref={card} className="question" role="group" aria-label={t('questionTitle')} data-question={request.id}
      // Escape leaves a question waiting; dismissing it is a button.
      onKeyDown={(e) => cardKeys(e, () => (e.target as HTMLElement).blur())}
    >
      <div className="question-head">
        <IconHelp size={16} />
        <b>{t('questionTitle')}</b>
      </div>
      {/* What is asked scrolls; the buttons under it stay in sight. */}
      <div className="question-body">
        {request.questions.map((q, at) => (
          <div key={at} className="question-item">
            <div className="question-text">
              {q.header && <span className="tag">{q.header}</span>}
              <span>{q.text}</span>
            </div>
            {q.multiple && q.options.length > 0 && <div className="question-hint">{t('questionMultiple')}</div>}
            {q.options.length > 0 && (
              <div className="question-options">
                {q.options.map((o) => {
                  const on = (picked[at] ?? []).includes(o.label);
                  return (
                    <button
                      key={o.label} type="button" className={`question-option${on ? ' on' : ''}`} aria-pressed={quick ? undefined : on}
                      disabled={sent} onClick={() => choose(at, o.label)}
                    >
                      {!quick && <span className={`question-mark${q.multiple ? '' : ' one'}`}>{on && <IconCheck size={12} />}</span>}
                      <span className="question-label">{o.label}</span>
                      {o.description && <span className="question-desc">{o.description}</span>}
                    </button>
                  );
                })}
              </div>
            )}
            {(q.custom || q.options.length === 0) && (
              <input
                className="question-own" value={own[at] ?? ''} disabled={sent} spellCheck={false}
                placeholder={t(q.options.length > 0 ? 'questionOwn' : 'questionType')} aria-label={t('questionOwn')}
                onChange={(e) => type(at, e.target.value)}
                onKeyDown={(e) => {
                  if (e.nativeEvent.isComposing || e.keyCode === 229) return; // an input method is still composing
                  if (e.key === 'Enter' && complete) submit(answers);
                }}
              />
            )}
          </div>
        ))}
      </div>
      <div className="permission-actions">
        {(!quick || request.questions[0].custom || request.questions[0].options.length === 0) && (
          <button type="button" className="btn primary" data-action="question-answer" disabled={sent || !complete} onClick={() => submit(answers)}>
            {t('questionSubmit')}
          </button>
        )}
        <span className="grow" />
        <button type="button" className="btn ghost" data-action="question-dismiss" disabled={sent} onClick={dismiss}>{t('questionDismiss')}</button>
      </div>
    </div>
  );
}

/**
 * Gives what the agent waits for the keys, unless the user is in the middle
 * of writing something or a dialog is open. The thread brings it into view.
 */
function useClaim(first: () => HTMLElement | null | undefined, id: string) {
  useEffect(() => {
    if (getState().dialog) return;
    const at = document.activeElement;
    if ((at instanceof HTMLTextAreaElement || at instanceof HTMLInputElement) && at.value.trim() !== '') return;
    first()?.focus({ preventScroll: true });
  }, [id]); // eslint-disable-line react-hooks/exhaustive-deps
}

/**
 * The keys of a card that waits for the user. Typing that was meant for the
 * message box goes there, not to a button of the card that took the keys (a
 * space would press it, and the Enter after it answer). Escape stays with the
 * card: it does not stop the turn, as it does elsewhere in the conversation.
 */
function cardKeys(e: KeyEvent<HTMLElement>, escape: () => void) {
  if (e.nativeEvent.isComposing || e.keyCode === 229) return;
  if (e.key === 'Escape') {
    e.preventDefault();
    escape();
    return;
  }
  const target = e.target as HTMLElement;
  if (e.key.length !== 1 || e.ctrlKey || e.metaKey || e.altKey) return;
  if (target instanceof HTMLInputElement || target instanceof HTMLTextAreaElement) return;
  // Moved before the key is taken in, the text lands in the box.
  document.querySelector<HTMLTextAreaElement>('.composer textarea')?.focus({ preventScroll: true });
}

/**
 * An errand that waits for the member, shown in the main assistant's
 * conversation: the member talks there, and the assistant that asks is in a
 * conversation of its own. What it asks, a permission or a question, is
 * answered here and goes to that conversation; what it was doing is told
 * under the card's head, and its conversation can be read beside this one.
 */
function ErrandWaits({ errand }: { errand: Errand }) {
  const t = useT();
  const chat = useStore((s) => chatOf(s, errand.agent, errand.session));
  const who = useStore((s) => shownOf(s, errand.agent));
  const [sent, setSent] = useState('');
  const [unfolded, setUnfolded] = useState(false);
  const label = useToolLabel();
  const doing = useMemo(() => errandDoing(chat.messages), [chat.messages]);
  const lastStep = doing?.steps[doing.steps.length - 1];
  const at = { agent: errand.agent, session: errand.session };
  // What it asks is in its conversation: read, when this window has not yet.
  useEffect(() => {
    if (!chat.loaded) void loadTranscript(errand.agent, errand.session);
  }, [errand.agent, errand.session, chat.loaded]);
  const answer = (id: string, response: 'once' | 'reject') => {
    setSent(id);
    void replyPermission(id, response, errand).finally(() => setSent(''));
  };
  return (
    <div className="permission errand-waits" role="group" aria-label={t('errandWaits', { name: who })} data-errand={errand.id}>
      <div className="permission-head">
        <IconSparkles size={16} />
        <b>{t('errandWaits', { name: who })}</b>
      </div>
      {doing && (
        <div className={`errand-doing${unfolded ? ' open' : ''}`} data-errand-doing="">
          <button type="button" className="errand-doing-head" aria-expanded={unfolded} data-action="errand-doing" onClick={() => setUnfolded(!unfolded)}>
            <IconChevron size={12} />
            {/* Unfolded, the words are under it in full. */}
            <span>{t('errandDoing', { text: unfolded ? '' : doing.short || (lastStep ? `${label(lastStep.tool)} ${lastStep.title}`.trim() : '') }).trim()}</span>
          </button>
          {unfolded && (
            <div className="errand-doing-body">
              {doing.text && <Markdown text={doing.text} streaming={false} />}
              {doing.steps.length > 0 && (
                <ul className="errand-doing-steps">
                  {doing.steps.map((step, i) => <li key={i}><span className="tool-name">{label(step.tool)}</span><span>{step.title}</span></li>)}
                </ul>
              )}
            </div>
          )}
        </div>
      )}
      <div className="permission-text">{t('errandWaitsFor', { title: errand.title })}</div>
      {chat.permissions.map((p) => (
        <div key={p.id} className="errand-ask" data-permission={p.id}>
          {p.tool && <div className="errand-ask-tool"><span className="permission-tool">{p.tool}</span></div>}
          <PermissionAsked permission={p} />
          <div className="permission-actions">
            <button type="button" className="btn primary" disabled={!!sent} onClick={() => answer(p.id, 'once')}>{t('permOnce')}</button>
            <button type="button" className="btn ghost" disabled={!!sent} onClick={() => answer(p.id, 'reject')}>{t('permReject')}</button>
          </div>
        </div>
      ))}
      {chat.questions.map((q) => <QuestionCard key={q.id} request={q} at={at} />)}
      <div className="permission-actions">
        <button type="button" className="btn" onClick={() => openErrand(errand)}>{t('errandWaitsOpen')}</button>
        <button
          type="button" className="btn ghost" data-action="errand-alongside"
          onClick={() => viewAlongside({ from: errand.from, agent: errand.agent, session: errand.session, title: errand.title })}
        >
          {t('errandAlongside')}
        </button>
      </div>
    </div>
  );
}

/** What a permission asks for: the change it would make, or else the command or the file. */
function PermissionAsked({ permission }: { permission: Permission }) {
  const detail = permission.detail || permission.patterns.join('\n');
  if (permission.diff) {
    return <div className="permission-diff"><DiffView text={permission.diff} title={permission.detail || permission.patterns.join(', ')} /></div>;
  }
  return detail ? <pre className="permission-detail">{detail}</pre> : null;
}

function PermissionCard({ permission }: { permission: Permission }) {
  const t = useT();
  const [sent, setSent] = useState('');
  const allow = useRef<HTMLButtonElement>(null);
  const answer = (response: 'once' | 'always' | 'reject') => {
    setSent(response);
    void replyPermission(permission.id, response).finally(() => setSent(''));
  };
  useEffect(() => setSent(''), [permission.id]);
  useClaim(() => allow.current, permission.id);
  return (
    <div
      className="permission" role="alertdialog" aria-label={t('permTitle')}
      // Enter answers with the button that has the keys; Escape says no.
      onKeyDown={(e) => cardKeys(e, () => !sent && answer('reject'))}
    >
      <div className="permission-head">
        <IconShield size={16} />
        <b>{t('permTitle')}</b>
        <span className="permission-tool">{permission.tool}</span>
      </div>
      <div className="permission-text">{t('permBody')}</div>
      {permission.byBase && <div className="permission-note" data-note="company">{t('permCompany')}</div>}
      {permission.note && <div className="permission-note" data-note="judge">{t(permission.verdict === 'block' ? 'permJudgeBlock' : permission.verdict === 'error' ? 'permJudgeError' : 'permJudge', { note: permission.note })}</div>}
      <PermissionAsked permission={permission} />
      <div
        className="permission-actions"
        // A press on a button leaves the keys where they are: the key shown in
        // the button that has them takes room, and a button that got them at
        // the press would move from under the pointer before the click.
        onMouseDown={(e) => { if ((e.target as HTMLElement).closest('button')) e.preventDefault(); }}
      >
        <button ref={allow} type="button" className="btn primary" disabled={!!sent} onClick={() => answer('once')}>
          {t('permOnce')}<kbd className="key-hint enter">Enter</kbd>
        </button>
        {!permission.once && (
          <button type="button" className="btn" disabled={!!sent} title={t('permAlwaysHint')} onClick={() => answer('always')}>{t('permAlways')}</button>
        )}
        <span className="grow" />
        <button type="button" className="btn ghost" disabled={!!sent} onClick={() => answer('reject')}>
          {t('permReject')}<kbd className="key-hint esc">Esc</kbd>
        </button>
      </div>
    </div>
  );
}

/** GitHub Copilot's answer when a conversation holds a picture (internal/chat/pictures.go). */
const noPictures = /vision (has been |is )?disabled/i;

/** Why a turn failed, and what to do when GitHub Copilot turned down a picture. */
function Failure({ error }: { error?: string }) {
  const t = useT();
  return (
    <>
      <div>{error}</div>
      {error && noPictures.test(error) && <div className="callout-note" data-hint="no-pictures">{t('noPicturesHint')}</div>}
    </>
  );
}
