import { memo, useEffect, useLayoutEffect, useRef, useState, type MouseEvent } from 'react';
import { api, type AgentView, type Message, type Part, type Permission, type QuestionRequest } from '../api';
import {
  agentOf, chatOf, connect, dropPending, fail, fillComposer, openDialog, redoChat, rejectQuestion, replyPermission, replyQuestion,
  resend, sessionTitle, shownMessages, useStore, useT, type Chat, type Pending,
} from '../store';
import { renderMarkdown } from '../markdown';
import {
  IconAlert, IconArrowDown, IconBox, IconBrain, IconCheck, IconChevron, IconCopy, IconFile, IconFolder, IconGlobe,
  IconHelp, IconPlug, IconPlus, IconSearch, IconShield, IconTerminal, IconTool, IconX,
} from '../icons';
import { Mark, type MarkState } from '../brand';
import { copyText, Spinner } from './Common';
import { Composer } from './Composer';
import { stateLabel } from './Sidebar';

export function ChatView() {
  const t = useT();
  const agentName = useStore((s) => s.agent);
  const session = useStore((s) => s.session);
  const agent = useStore((s) => agentOf(s, s.agent));
  const chat = useStore((s) => chatOf(s, s.agent, s.session));
  const sessions = useStore((s) => s.sessions[s.agent]);

  if (!agent || !agent.managed) {
    return (
      <>
        <Header title="" />
        <NoAgent />
      </>
    );
  }
  const current = sessions?.list.find((s) => s.id === session);
  const title = current ? sessionTitle(current, t('untitled')) : session ? '' : t('newChat');
  const empty = chat.messages.length === 0 && chat.pending.length === 0;
  const fresh = !session && empty;

  return (
    <>
      <Header title={title} agent={agent} />
      {fresh ? (
        <div className="home">
          <div className="home-inner">
            <div className="home-mark"><Mark size={40} state={agent.state === 'starting' ? 'thinking' : 'idle'} /></div>
            <h1>{t('greeting')}</h1>
            <p className="home-sub">{t('greetingSub', { agent: agent.name, folder: agent.workspace })}</p>
            <Composer key={`${agentName}\n`} agent={agent} chat={chat} />
            <div className="chips">
              {(['suggest1', 'suggest2', 'suggest3'] as const).map((key) => (
                <button key={key} type="button" className="chip" onClick={() => fillComposer(t(key))}>
                  {t(key)}
                </button>
              ))}
            </div>
          </div>
        </div>
      ) : (
        <>
          <Thread key={`${agentName}\n${session}`} chat={chat} agent={agent} revert={current?.revert} />
          <div className="dock">
            <div className="column">
              {chat.questions.map((q) => <QuestionCard key={q.id} request={q} />)}
              {chat.permissions.map((p) => <PermissionCard key={p.id} permission={p} />)}
              <Composer key={`${agentName}\n${session}`} agent={agent} chat={chat} />
            </div>
          </div>
        </>
      )}
    </>
  );
}

export function Header({ title, agent }: { title: string; agent?: AgentView }) {
  const t = useT();
  return (
    <header className="topbar">
      <div className="topbar-title" title={title}>{title}</div>
      <span className="grow" />
      {agent && (
        <>
          <div className={`pill ${agent.state}`} title={agent.state === 'error' ? agent.detail : agent.workspace}>
            <span className={`dot ${agent.state}`} />
            <span className="pill-name">{agent.name}</span>
            <span className="pill-state">{t(stateLabel(agent))}</span>
          </div>
          {(agent.state === 'stopped' || agent.state === 'error') && agent.sandbox !== 'missing' && (
            <button type="button" className="btn small" onClick={() => void connect(agent.name)}>
              {agent.state === 'error' ? t('reconnect') : agent.sandbox === 'running' ? t('connect') : t('start')}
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
        <div className="home-mark"><Mark size={40} state="idle" /></div>
        <h1>{t('noAgentsTitle')}</h1>
        <p className="home-sub">{t('noAgentsBody')}</p>
        <button type="button" className="btn primary" disabled={!usable} onClick={() => openDialog({ kind: 'new-agent' })}>
          <IconPlus size={16} /> {t('newAgent')}
        </button>
      </div>
    </div>
  );
}

function Thread({ chat, agent, revert }: { chat: Chat; agent: AgentView; revert: string | undefined }) {
  const t = useT();
  const scroller = useRef<HTMLDivElement>(null);
  const stick = useRef(true);
  const [away, setAway] = useState(false);

  // Follow the reply while the user is at the bottom; leave them alone once they scroll up.
  useLayoutEffect(() => {
    const el = scroller.current;
    if (el && stick.current) el.scrollTop = el.scrollHeight;
  }, [chat]);

  const onScroll = () => {
    const el = scroller.current;
    if (!el) return;
    const atBottom = el.scrollHeight - el.scrollTop - el.clientHeight < 90;
    stick.current = atBottom;
    setAway(!atBottom);
  };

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
    const link = target.closest<HTMLAnchorElement>('a[href]');
    if (link) {
      e.preventDefault();
      void api.OpenExternal(link.href);
    }
  };

  // After /undo the messages from the rolled-back one on are kept by the
  // server until the next message is sent; they are not shown.
  const shown = shownMessages(chat.messages, revert);
  const undone = chat.messages.slice(shown.length).filter((m) => m.role === 'user').length;
  const last = shown[shown.length - 1];
  const lastPart = last && last.role !== 'user' ? last.parts[last.parts.length - 1] : undefined;
  const writing = chat.busy && lastPart?.type === 'text' && !!lastPart.text && !last.completed;
  const failed = chat.error && !(last && last.role !== 'user' && last.error);
  const wentWrong = !!chat.error || !!(last && last.role !== 'user' && last.error);

  return (
    <div className="thread" ref={scroller} onScroll={onScroll} onClick={onClick}>
      <div className="column">
        {chat.loaded && !chat.live && chat.messages.length > 0 && (
          <div className="notice">
            <span>{t('offlineHistory')}</span>
            {agent.state !== 'starting' && agent.sandbox !== 'missing' && (
              <button type="button" className="link-btn" onClick={() => void connect(agent.name)}>{t('connect')}</button>
            )}
            {agent.state === 'starting' && <Spinner />}
          </div>
        )}
        {shown.map((m, i) => (
          <MessageView key={m.id} message={m} live={chat.busy && i === shown.length - 1} />
        ))}
        {undone > 0 && !chat.busy && (
          <div className="notice">
            <span>{t('undone', { count: String(undone) })}</span>
            <button type="button" className="link-btn" onClick={() => void redoChat()}>{t('redo')}</button>
          </div>
        )}
        {chat.pending.map((p) => <PendingView key={p.id} pending={p} />)}
        {failed && (
          <div className="callout error"><IconAlert size={16} /><div><b>{t('turnFailed')}</b><div>{chat.error}</div></div></div>
        )}
        {(chat.busy || shown.length > 0) && (
          <Presence chat={chat} lastPart={lastPart} agent={agent} quiet={writing} wentWrong={wentWrong} sent={chat.pending.length > 0} />
        )}
      </div>
      {away && (
        <button
          type="button" className="jump" title={t('jumpToLatest')}
          onClick={() => {
            stick.current = true;
            scroller.current?.scrollTo({ top: scroller.current.scrollHeight, behavior: 'smooth' });
          }}
        >
          <IconArrowDown size={16} />
        </button>
      )}
    </div>
  );
}

/**
 * When the latest turn was seen to begin. A new conversation gets its id just
 * after its first message goes out, which rebuilds the thread; the wink is
 * carried over that.
 */
let turnBegan = 0;
const WINK = 520;

/**
 * The mark at the end of a conversation. It winks when a request goes out,
 * thinks while the model or a tool works, nods once when the turn ends well,
 * and otherwise rests. A turn that failed or was stopped leaves it still; the
 * reason is in the thread above it.
 */
function Presence(props: { chat: Chat; lastPart: Part | undefined; agent: AgentView; quiet: boolean; wentWrong: boolean; sent: boolean }) {
  const t = useT();
  const { chat, lastPart, agent } = props;
  // Opened on a turn that is already running, it goes straight to thinking.
  const [motion, setMotion] = useState<MarkState>(() => {
    if (!chat.busy) return 'still';
    return props.sent || Date.now() - turnBegan < WINK ? 'wink' : 'thinking';
  });
  const was = useRef(chat.busy);

  useEffect(() => {
    if (chat.busy && props.sent) turnBegan = Date.now();
  }, []); // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    if (was.current === chat.busy) return;
    was.current = chat.busy;
    if (chat.busy) turnBegan = Date.now();
    setMotion(chat.busy ? 'wink' : props.wentWrong ? 'still' : 'success');
  }, [chat.busy]); // eslint-disable-line react-hooks/exhaustive-deps

  let label = t('thinking');
  if (agent.state === 'starting') label = t(stateLabel(agent));
  else if (chat.retry) label = t('retrying', { reason: chat.retry });
  else if (chat.permissions.length > 0) label = t('permTitle');
  else if (chat.questions.length > 0) label = t('questionWaiting');
  else if (lastPart?.type === 'tool' && lastPart.status !== 'completed' && lastPart.status !== 'error') {
    label = t('running', { tool: lastPart.tool ?? '' });
  }
  return (
    // Not a div: the last message keeps its own row of actions in view (:last-of-type).
    <footer className={`presence${chat.busy ? ' working' : ''}`}>
      <Mark size={20} state={motion} onDone={() => setMotion(was.current ? 'thinking' : 'still')} />
      {/* While the reply is being written the text itself shows the work. */}
      {chat.busy && !props.quiet && <span>{label}</span>}
    </footer>
  );
}

const Markdown = memo(function Markdown({ text, streaming }: { text: string; streaming: boolean }) {
  return <div className={`md${streaming ? ' streaming' : ''}`} dangerouslySetInnerHTML={{ __html: renderMarkdown(text) }} />;
});

const MessageView = memo(function MessageView({ message, live }: { message: Message; live: boolean }) {
  const t = useT();
  const [copied, setCopied] = useState(false);
  if (message.role === 'user') {
    const text = message.parts.filter((p) => p.type === 'text').map((p) => p.text ?? '').join('\n');
    const files = message.parts.filter((p) => p.type === 'file');
    return (
      <div className="msg user">
        <div className="bubble">
          {text}
          {files.map((f) => <span key={f.id} className="file-chip"><IconFile size={14} />{f.text}</span>)}
        </div>
      </div>
    );
  }
  const text = message.parts.filter((p) => p.type === 'text').map((p) => p.text ?? '').join('\n\n');
  const running = live && !message.completed;
  return (
    <div className="msg assistant">
      {message.parts.map((p, i) => {
        const lastOne = i === message.parts.length - 1;
        if (p.type === 'text') return p.text ? <Markdown key={p.id} text={p.text} streaming={running && lastOne} /> : null;
        if (p.type === 'reasoning') return p.text ? <Reasoning key={p.id} text={p.text} open={running && lastOne} /> : null;
        if (p.type === 'tool') return <ToolCard key={p.id} part={p} stale={!running} />;
        if (p.type === 'file') return <span key={p.id} className="file-chip"><IconFile size={14} />{p.text}</span>;
        return null;
      })}
      {message.error === 'aborted' && <div className="stopped">{t('stopped')}</div>}
      {message.error && message.error !== 'aborted' && (
        <div className="callout error"><IconAlert size={16} /><div><b>{t('turnFailed')}</b><div>{message.error}</div></div></div>
      )}
      {!running && text && (
        <div className="msg-foot">
          <button
            type="button" className="icon-btn sm" title={t('copy')}
            onClick={() => void copyText(text).then((ok) => {
              setCopied(ok);
              setTimeout(() => setCopied(false), 1600);
            })}
          >
            {copied ? <IconCheck size={15} /> : <IconCopy size={15} />}
          </button>
          {message.model && <span className="msg-meta">{message.model.split('/').pop()}</span>}
        </div>
      )}
    </div>
  );
});

function Reasoning({ text, open }: { text: string; open: boolean }) {
  const t = useT();
  const [shown, setShown] = useState<boolean | null>(null); // null: follow `open`
  const visible = shown ?? open;
  return (
    <div className={`reasoning${visible ? ' open' : ''}`}>
      <button type="button" className="reasoning-head" onClick={() => setShown(!visible)}>
        <IconBrain size={15} />
        <span>{t('reasoning')}</span>
        <span className="chev"><IconChevron size={14} /></span>
      </button>
      {visible && <div className="reasoning-body">{text}</div>}
    </div>
  );
}

function toolIcon(tool: string) {
  const name = tool.toLowerCase();
  if (name === 'bash' || name === 'shell') return <IconTerminal size={15} />;
  if (/^(read|write|edit|patch|multiedit|apply_patch)$/.test(name)) return <IconFile size={15} />;
  if (/^(grep|glob|list|ls|codesearch)$/.test(name) || name.includes('search')) return <IconSearch size={15} />;
  if (name.includes('fetch') || name.includes('web')) return <IconGlobe size={15} />;
  if (name === 'skill' || name === 'task') return <IconBox size={15} />;
  if (name === 'question') return <IconHelp size={15} />;
  if (name.includes('mcp') || name.includes('jira') || name.includes('confluence')) return <IconPlug size={15} />;
  return <IconTool size={15} />;
}

function ToolCard({ part, stale }: { part: Part; stale: boolean }) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const active = part.status === 'pending' || part.status === 'running';
  const summary = part.summary || part.title || '';
  return (
    <div className={`tool${open ? ' open' : ''}${part.status === 'error' ? ' failed' : ''}`}>
      <button type="button" className="tool-head" onClick={() => setOpen(!open)}>
        <span className="tool-icon">{toolIcon(part.tool ?? '')}</span>
        <span className="tool-name">{part.tool}</span>
        <span className="tool-summary">{summary}</span>
        <span className="tool-state">
          {/* A call left pending by a turn that is over will never finish. */}
          {active && !stale && <Spinner />}
          {part.status === 'completed' && <IconCheck size={15} />}
          {part.status === 'error' && <IconX size={15} />}
        </span>
        <span className="chev"><IconChevron size={14} /></span>
      </button>
      {open && (
        <div className="tool-body">
          {part.input && (
            <>
              <div className="tool-label">{t('toolInput')}</div>
              <pre>{part.input}</pre>
            </>
          )}
          <div className="tool-label">{t('toolOutput')}</div>
          <pre>{part.output || (active && !stale ? '…' : t('noOutput'))}</pre>
        </div>
      )}
    </div>
  );
}

function PendingView({ pending }: { pending: Pending }) {
  const t = useT();
  return (
    <div className="msg user">
      <div className={`bubble${pending.error ? ' failed' : ' sending'}`}>{pending.text}</div>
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
 * answered by the click itself. Dismissing ends the turn.
 */
function QuestionCard({ request }: { request: QuestionRequest }) {
  const t = useT();
  const [picked, setPicked] = useState<string[][]>(() => request.questions.map(() => []));
  const [own, setOwn] = useState<string[]>(() => request.questions.map(() => ''));
  const [sent, setSent] = useState(false);
  const quick = request.questions.length === 1 && !request.questions[0].multiple;
  const answers = request.questions.map((_, i) => [...(picked[i] ?? []), ...(own[i]?.trim() ? [own[i].trim()] : [])]);
  const complete = answers.every((list) => list.length > 0);

  const submit = (list: string[][]) => {
    setSent(true);
    void replyQuestion(request.id, list).finally(() => setSent(false));
  };
  const dismiss = () => {
    setSent(true);
    void rejectQuestion(request.id).finally(() => setSent(false));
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
    <div className="question" role="group" aria-label={t('questionTitle')} data-question={request.id}>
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

function PermissionCard({ permission }: { permission: Permission }) {
  const t = useT();
  const [sent, setSent] = useState('');
  const detail = permission.detail || permission.patterns.join('\n');
  const answer = (response: 'once' | 'always' | 'reject') => {
    setSent(response);
    void replyPermission(permission.id, response).finally(() => setSent(''));
  };
  useEffect(() => setSent(''), [permission.id]);
  return (
    <div className="permission" role="alertdialog" aria-label={t('permTitle')}>
      <div className="permission-head">
        <IconShield size={16} />
        <b>{t('permTitle')}</b>
        <span className="permission-tool">{permission.tool}</span>
      </div>
      <div className="permission-text">{t('permBody')}</div>
      {detail && <pre className="permission-detail">{detail}</pre>}
      <div className="permission-actions">
        <button type="button" className="btn primary" disabled={!!sent} onClick={() => answer('once')}>{t('permOnce')}</button>
        <button type="button" className="btn" disabled={!!sent} onClick={() => answer('always')}>{t('permAlways')}</button>
        <span className="grow" />
        <button type="button" className="btn ghost" disabled={!!sent} onClick={() => answer('reject')}>{t('permReject')}</button>
      </div>
    </div>
  );
}
