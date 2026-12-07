// A scripted stand-in for the Go side, used only by `npm run dev` in a plain
// browser. It is not part of the built app: the app's own demo mode runs the
// real Go code against a fake OpenCode server.
//
// URL switches: ?lor=missing shows the first-run screen, ?empty=1 starts with
// no agents, ?update=1 offers a newer build of the app (?update=manual: one
// this build cannot install by itself, as when its folder cannot be written
// to, ?update=must: this build is too old for the Portal), ?portal=in starts signed in to the Portal (?portal=none:
// no Portal is set), ?apps=none|off|fail and ?tasks=none|fail change what the
// Portal's lists hold, ?kit=error|pending shows an agent's instructions and
// skills in those states, ?boot=<ms> holds the start that long to show the
// splash (?boot=fail: the start fails). An app being made is tried beside its
// assistant's conversation with Spark's real helper in it; window.mockAppDev(op,
// args) asks of it what the assistant's efp app would, and window.mockAppTouch()
// stands for a change of its files.

import type {
  AgentChoice, AgentKitView, AgentView, Api, AssistantType, Attachment, Environment, KitChoice, KitStatus, McpServer, Message, Part, Permission,
  AppCard, AppDraft, AppList, AppOpening, AppRelease, AppVisibility, ManagedApp, ManagedView, PortalTasks, Published, PublishReady, PublishStep, QuestionRequest, SearchHit, SearchResult, Session, Settings, ShareScope, ShareState, ToolConnector, ToolsStatus, Transcript, UpdateState,
  WindowTarget, BrowserBox, BrowserState, ConnectorBody, ConnectorForm, FormField, FormItem, FormRows, FormValue, StarterAsk, StarterCard,
  StarterGroup, StarterItem, StarterList, StarterSource,
} from './api';
import { demoFolder, demoPreviewFile, demoPreviewPage, demoStamp, endDemoPreview, writeDemoReport } from './mockfiles';
import { demoTerminals } from './mockterm';
import devHelper from '../../internal/apps/sdk/dev.js?raw';

type Handler = (payload: unknown) => void;

const handlers = new Map<string, Set<Handler>>();
const emit = (event: string, payload: unknown) => handlers.get(event)?.forEach((h) => h(structuredClone(payload)));
const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

const query = new URLSearchParams(location.search);
const lorAt = query.get('os') === 'mac' ? '/usr/local/bin/lor' : 'C:\\Program Files\\Lorica\\lor.exe';
let seq = 0;
const id = (prefix: string) => `${prefix}_${Date.now().toString(16).padStart(12, '0')}${String(++seq).padStart(5, '0')}`;

let settings: Settings = {
  lorPath: query.get('lor') === 'missing' ? '' : lorAt,
  workspaceRoot: 'C:\\workspace', demo: false, language: query.get('lang') ?? '', theme: query.get('theme') ?? '',
  portalUrl: '', noBrowser: false,
};

let appVersion = '0.27.8';

const environment = (): Environment => ({
  version: appVersion, settings, portalDefault: query.get('portal') === 'none' ? '' : 'https://portal.demo.example', lorPath: settings.demo ? 'demo' : settings.lorPath,
  lorVersion: settings.lorPath || settings.demo ? 'lor 0.28.0 (mock)' : '', lorError: settings.lorPath || settings.demo ? '' : 'lor was not found',
  workspaceRoot: settings.demo ? 'C:\\Users\\me\\AppData\\Roaming\\Spark\\demo\\workspace' : settings.workspaceRoot,
  browser: query.get('browser') !== 'none',
});

const none: KitChoice = { kind: '' };

let agents: AgentView[] = query.get('empty') ? [] : [
  { name: 'opencode-lor-work', workspace: 'C:\\workspace\\lor-work', model: '', effort: '', kit: { kind: 'folder', folder: 'C:\\workspace\\team-kit' }, managed: true, sandbox: 'running', state: 'stopped', detail: '', fields: {} },
  { name: 'opencode-billing-service', workspace: 'C:\\workspace\\billing-service', model: '', effort: '', kit: none, managed: true, sandbox: 'stopped', state: 'stopped', detail: '', fields: {} },
  { name: 'scratch-sandbox', workspace: '', model: '', effort: '', kit: none, managed: false, sandbox: 'stopped', state: 'stopped', detail: '', fields: { workspace: 'C:\\workspace\\scratch' } },
];

interface Conversation {
  session: Session;
  messages: Message[];
  busy: boolean;
  stop: boolean;
  waiting: Map<string, (answer: string) => void>;
  permissions: Permission[];
  asking: Map<string, (answers: string[][] | null) => void>;
  questions: QuestionRequest[];
  /** What the user sent while the turn ran: OpenCode answers it before the turn ends. */
  steer?: string[];
}

/** What a reply took of the context window: grows with the conversation, as a real one does. */
function contextOf(c: Conversation): number {
  const said = c.messages.reduce((n, m) => n + m.parts.reduce((k, p) => k + (p.text?.length ?? 0) + (p.output?.length ?? 0), 0), 0);
  return 14200 + Math.round(said * 0.6) + c.messages.length * 900;
}

const store = new Map<string, Map<string, Conversation>>();

function conversations(agent: string) {
  let map = store.get(agent);
  if (!map) store.set(agent, (map = new Map()));
  return map;
}

function seed() {
  const day = 24 * 3600 * 1000;
  const make = (agent: string, title: string, age: number, question: string, answer: string) => {
    const at = Date.now() - age;
    const sid = id('ses');
    const user: Message = { id: id('msg'), sessionId: sid, role: 'user', created: at, completed: 0, parts: [{ id: id('prt'), type: 'text', text: question }] };
    const reply: Message = {
      id: id('msg'), sessionId: sid, role: 'assistant', created: at, completed: at + 4000, model: 'google-vertex/gemini-3.7-flash',
      tokens: 1620, context: 15800 + answer.length * 8,
      parts: [
        { id: id('prt'), type: 'reasoning', text: '先看一下目录结构，再读入口文件。' },
        { id: id('prt'), type: 'tool', tool: 'bash', status: 'completed', summary: 'ls -la', input: '{\n  "command": "ls -la"\n}', output: 'README.md\nsrc\ngo.mod\n' },
        { id: id('prt'), type: 'text', text: answer },
      ],
    };
    conversations(agent).set(sid, {
      session: { id: sid, title, created: at, updated: at }, messages: [user, reply], busy: false, stop: false, waiting: new Map(), permissions: [],
      asking: new Map(), questions: [],
    });
  };
  make('opencode-lor-work', '登录页在代理后超时的原因', 2 * 3600 * 1000, '登录页在代理后面为什么会超时？',
    '**结论：**代理把空闲连接在 30 秒后断开，而登录接口的重试间隔是 45 秒。\n\n## 证据\n\n- `src/server.go` 里 `IdleTimeout` 用的是默认值\n- 代理日志里每次超时前都有一次 `idle close`\n\n```go\nsrv := &http.Server{\n\tAddr:        addr,\n\tIdleTimeout: 120 * time.Second, // 比代理的 30 秒长\n}\n```\n\n| 位置 | 现在 | 建议 |\n|---|---|---|\n| 代理空闲超时 | 30 秒 | 不变 |\n| 客户端重试间隔 | 45 秒 | 20 秒 |\n');
  make('opencode-lor-work', 'Explain the retry middleware', 26 * 3600 * 1000, 'What does the retry middleware do?',
    'It wraps the handler and retries **idempotent** requests up to three times with exponential backoff.\n\n1. `GET`, `HEAD` and `PUT` are retried\n2. `POST` is passed through once\n\nSee [the RFC](https://www.rfc-editor.org/rfc/rfc9110) for which methods are idempotent.');
  make('opencode-lor-work', '整理上周的构建失败', 5 * day, '上周构建失败了几次？', '一共 **4 次**，其中 3 次是同一个不稳定的测试。');
  make('opencode-billing-service', '账单导出漏掉最后一小时', 9 * day, '夜间导出为什么漏掉最后一小时？', '导出任务用的是本地时间，查询条件却按 UTC 截断。');

  // Conversations of several turns, with words worth searching for.
  const talk = (agent: string, title: string, age: number, turns: Array<[string, string]>) => {
    const sid = id('ses');
    let at = Date.now() - age;
    const messages: Message[] = [];
    for (const [question, answer] of turns) {
      messages.push({ id: id('msg'), sessionId: sid, role: 'user', created: at, completed: 0, parts: [{ id: id('prt'), type: 'text', text: question }] });
      messages.push({
        id: id('msg'), sessionId: sid, role: 'assistant', created: at, completed: at + 6000, model: 'google-vertex/gemini-3.7-flash', tokens: 2100,
        context: 18000 + messages.length * 1500, parts: [{ id: id('prt'), type: 'text', text: answer }],
      });
      at += 60_000;
    }
    conversations(agent).set(sid, {
      session: { id: sid, title, created: Date.now() - age, updated: at }, messages, busy: false, stop: false, waiting: new Map(), permissions: [],
      asking: new Map(), questions: [],
    });
    return sid;
  };
  talk('opencode-lor-work', 'Nginx 反向代理与 WebSocket', 3 * day, [
    ['帮我看看 nginx 的反向代理配置，WebSocket 一直连不上。',
      '问题在于没有转发 `Upgrade` 和 `Connection` 头。在 `location /ws/` 里加上：\n\n```nginx\nproxy_http_version 1.1;\nproxy_set_header Upgrade $http_upgrade;\nproxy_set_header Connection "upgrade";\nproxy_read_timeout 3600s;\n```\n\n改完后执行 `nginx -s reload`。'],
    ['proxy_read_timeout 设成多少合适？',
      '如果连接上有心跳（比如每 30 秒一次 ping），`proxy_read_timeout` 设成心跳间隔的两倍左右就够了，例如 **60s**。没有心跳的话才需要设得很长。'],
    ['那 HTTP/2 下面也要这样配吗？', 'HTTP/2 的 WebSocket（RFC 8441）在 nginx 里还不支持，`/ws/` 这一段仍然走 HTTP/1.1，所以上面的配置照旧。'],
  ]);
  talk('opencode-lor-work', 'Pod keeps restarting after deploy', 4 * day, [
    ['The pod restarts every few minutes after deploy. Can you check the readiness probe?',
      'The **liveness** probe hits `/healthz` with `initialDelaySeconds: 5`, but the service needs about 40 seconds to warm its cache, so Kubernetes kills it before it is ready.\n\nChange the probes like this:\n\n```yaml\nreadinessProbe:\n  httpGet:\n    path: /ready\n    port: 8080\n  periodSeconds: 5\nlivenessProbe:\n  httpGet:\n    path: /healthz\n    port: 8080\n  initialDelaySeconds: 60\n```\n\nA `startupProbe` would be even better: it holds the liveness probe back until the first success.'],
    ['Use a startupProbe then, with failureThreshold 30.',
      'Done: `deploy/api.yaml` now has a `startupProbe` on `/healthz` with `failureThreshold: 30` and `periodSeconds: 2`, which allows up to a minute to start. The liveness probe keeps its 10 second period.'],
    ['Why 2 seconds and not 1?', 'Each probe opens a connection and logs a line; at 1 second the start would write twice as many lines to the log for no gain. Two seconds still notices a ready service quickly.'],
    ['What about the cache warm-up itself, can it be faster?',
      'Most of the 40 seconds go to loading the price table row by row. Loading it in one `COPY` and building the index afterwards brings the warm-up to about 8 seconds in my test on the staging data.\n\n| Step | Before | After |\n|---|---|---|\n| Load price table | 31 s | 4 s |\n| Build index | 6 s | 3 s |\n| Other | 3 s | 1 s |'],
    ['Great, keep the startupProbe anyway.', 'Kept. With the faster warm-up the startup probe passes on its fourth or fifth try, well inside the 30 allowed.'],
  ]);
  // Two conversations whose copies are not on this computer yet: a search
  // finds them by their titles until the assistant is connected and they are read.
  notHere.add(talk('opencode-billing-service', '对账任务的重试策略', 12 * day, [
    ['对账任务失败后重试会不会重复记账？', '会。现在的重试没有带幂等键（idempotency key），同一笔流水可能被写两次。建议用流水号加对账日期作为幂等键，写入前先查一次。'],
  ]));
  notHere.add(talk('opencode-billing-service', 'Invoice PDF fonts', 15 * day, [
    ['Chinese names show as boxes in the invoice PDF.', 'The PDF renderer embeds only Helvetica. Add Noto Sans CJK SC as a fallback font in `invoice/fonts.go` and embed a subset of it, so names in Chinese print correctly.'],
  ]));
}

/** Conversations with no copy on this computer yet, as the real app may have: only their titles are searched. */
const notHere = new Set<string>();
/** The agents whose missing conversations are being read for the search. */
const reading = new Set<string>();

seed();

/** What a message says that a search looks at, on one line without markdown's marks, as the Go side has it. */
function searchText(m: Message): string {
  const text = m.parts.filter((p) => (p.type === 'text' || p.type === 'file') && p.text).map((p) => p.text).join('\n');
  return text.split('\n').map((l) => l.trim())
    .filter((l) => !/^(```|~~~)/.test(l) && !/^[|:\s*_-]{3,}$/.test(l))
    .map((l) => l.replace(/^#+(\s|$)/, '').replace(/^(>\s*)+/, ''))
    .join(' ').replace(/\*\*|__|`/g, '').split(/\s+/).filter(Boolean).join(' ');
}

/** A piece of a message around the first word found, by the Go side's rule (internal/chat/search.go). */
function snippetOf(text: string, words: string[]): string {
  const low = text.toLocaleLowerCase();
  const at = Math.min(...words.map((w) => low.indexOf(w)).filter((i) => i >= 0));
  const chars = [...text];
  const pos = [...text.slice(0, at)].length;
  const wide = (c: string) => /[ᄀ-ᇿ⺀-鿿가-힯豈-﫿＀-￯]/.test(c);
  let start = pos;
  for (let width = 0; start > 0; start--) {
    const w = wide(chars[start - 1]) ? 2 : 1;
    if (width + w > 28) break;
    width += w;
  }
  if (start > 0 && !/\s/.test(chars[start - 1]) && !wide(chars[start - 1])) {
    const space = chars.slice(start, pos).findIndex((c) => /\s/.test(c));
    if (space >= 0) start += space + 1;
  }
  const end = Math.min(chars.length, start + 150);
  return (start > 0 ? '…' : '') + chars.slice(start, end).join('').trim() + (end < chars.length ? '…' : '');
}

// The thinking levels are OpenCode's variants of each model, as the stand-in
// OpenCode in internal/demo/fakeopencode lists them.
const models = {
  default: 'google-vertex/gemini-3.7-flash',
  // latest: the newest of its family, which Spark works out from OpenCode's family and release_date.
  // In the order Spark gives them: by provider, then family, the newest first.
  items: [
    // Auto picks a model per request, so it has no window of its own.
    { id: 'github-copilot/auto', name: 'Auto', provider: 'github-copilot', providerName: 'GitHub Copilot', variants: [], latest: true },
    // A name Google Vertex AI uses too.
    { id: 'github-copilot/gemini-3.7-pro', name: 'Gemini 3.7 Pro', provider: 'github-copilot', providerName: 'GitHub Copilot', variants: [], latest: true, context: 128000 },
    { id: 'github-copilot/gpt-5.5', name: 'GPT-5.5', provider: 'github-copilot', providerName: 'GitHub Copilot', variants: ['none', 'low', 'medium', 'high', 'xhigh'], latest: true, context: 272000 },
    // One model under two ids, as Copilot lists some.
    { id: 'github-copilot/gpt-5.2-2025-12-11', name: 'GPT-5.2', provider: 'github-copilot', providerName: 'GitHub Copilot', variants: ['none', 'low', 'medium', 'high'], latest: false, context: 128000 },
    { id: 'github-copilot/gpt-5.2', name: 'GPT-5.2', provider: 'github-copilot', providerName: 'GitHub Copilot', variants: ['none', 'low', 'medium', 'high'], latest: false, context: 128000 },
    { id: 'google-vertex/gemini-3.5-flash-lite', name: 'Gemini 3.5 Flash Lite', provider: 'google-vertex', providerName: 'Google Vertex AI', variants: [], latest: true, context: 1048576 },
    { id: 'google-vertex/gemini-3.7-flash', name: 'Gemini 3.7 Flash', provider: 'google-vertex', providerName: 'Google Vertex AI', variants: ['minimal', 'low', 'medium', 'high'], latest: true, context: 1048576 },
    { id: 'google-vertex/gemini-3.5-flash', name: 'Gemini 3.5 Flash', provider: 'google-vertex', providerName: 'Google Vertex AI', variants: ['low', 'medium', 'high'], latest: false, context: 1048576 },
    { id: 'google-vertex/gemini-3.7-pro', name: 'Gemini 3.7 Pro', provider: 'google-vertex', providerName: 'Google Vertex AI', variants: ['low', 'medium', 'high'], latest: true, context: 1048576 },
    { id: 'google-vertex/gemini-3.5-pro', name: 'Gemini 3.5 Pro', provider: 'google-vertex', providerName: 'Google Vertex AI', variants: ['low', 'high'], latest: false, context: 1048576 },
  ],
};

/** A skill's text as OpenCode lists it: its SKILL.md without the front matter, and its folder. */
const demoSkill = (name: string, title: string, what: string) =>
  `# ${title}\n\n${what}\n\n## Steps\n\n1. Read what the member asked for.\n2. Look at the files it concerns.\n3. Do the work, and say what you did.\n\n` +
  `Base directory for this skill: /workspace/.skills/${name}\nRelative paths in this skill (e.g., scripts/, references/) are relative to this base directory.`;

const templates: Record<string, string> = {
  'explain-code': demoSkill('explain-code', 'Explain code', 'Read the file or function the member names, then explain what it does step by step, in the member\'s language.'),
  init: 'Please analyze this codebase and create an AGENTS.md file containing the build, lint and test commands and the code style guidelines.\n\n$ARGUMENTS',
  review: 'You are a code reviewer. Review the uncommitted changes in this project for bugs, then for style. Focus on: $ARGUMENTS',
  'summarize-ticket': demoSkill('summarize-ticket', 'Summarize a ticket', 'Read the Jira ticket the member names and the Confluence pages it links to, then summarize them.'),
  'write-tests': demoSkill('write-tests', 'Write tests', 'Find the code the member points at, write unit tests for it in the project\'s own test style, and run them.'),
};

// The lead is the template up to where the words go in, as the Go side makes
// it; words, that they go in at its end. These templates have no $1 or !`…`.
const leadOf = (template: string) => {
  const at = template.indexOf('$ARGUMENTS');
  const lead = (at < 0 ? template : template.slice(0, at)).trim().slice(0, 300);
  if (lead.length < 40) return {};
  return { lead, words: at < 0 || template.slice(at + '$ARGUMENTS'.length).trim() === '' };
};

const commands = [
  { name: 'explain-code', description: '逐步解释一个文件或函数做了什么', source: 'skill' },
  { name: 'init', description: 'Guided AGENTS.md setup', source: 'command' },
  { name: 'review', description: '评审这个项目里未提交的改动', source: 'command' },
  { name: 'summarize-ticket', description: '总结一个 Jira 工单和它关联的 Confluence 页面', source: 'skill' },
  { name: 'write-tests', description: '给指定的代码写单元测试', source: 'skill' },
].map((c) => ({ ...c, ...leadOf(templates[c.name]) }));

/**
 * A user's message as it comes back: a skill goes with what was typed, in a
 * part of its own (as Spark sends it); another command's message is its
 * whole template with the words put in (as OpenCode runs it).
 */
function userParts(text: string): Part[] {
  const m = /^\/([\w.:-]+)(?:\s+([\s\S]*))?$/.exec(text.trim());
  const c = m ? commands.find((x) => x.name === m[1]) : undefined;
  if (!m || !c) return [{ id: id('prt'), type: 'text', text }];
  if (c.source === 'skill') return [{ id: id('prt'), type: 'skill', title: c.name, text: templates[c.name] }, { id: id('prt'), type: 'text', text: text.trim() }];
  return [{ id: id('prt'), type: 'text', text: templates[c.name].replace('$ARGUMENTS', (m[2] ?? '').trim()).trim() }];
}

let mcp: McpServer[] = [
  { name: 'mcp-confluence', status: 'connected' },
  { name: 'mcp-jira', status: 'connected' },
  { name: 'mcp-sharepoint', status: 'failed', error: 'connect ECONNREFUSED 127.0.0.1:2048' },
];

/** Drops what a rollback has hidden, as the server does when the next message arrives. */
function dropReverted(agent: string, c: Conversation) {
  if (!c.session.revert) return;
  const at = c.messages.findIndex((m) => m.id === c.session.revert);
  if (at >= 0) c.messages.splice(at);
  c.session = { ...c.session, revert: undefined };
  emit('chat:session', { agent, session: c.session, removed: false });
  // The app reloads the conversation when the server says messages were removed.
  emit('chat:snapshot', transcript(agent, c));
}

function setAgent(name: string, patch: Partial<AgentView>) {
  agents = agents.map((a) => (a.name === name ? { ...a, ...patch } : a));
  const a = agents.find((x) => x.name === name)!;
  emit('agent:status', { name, state: a.state, detail: a.detail });
}

async function startAgent(name: string) {
  const a = agents.find((x) => x.name === name);
  if (!a || a.state === 'ready' || a.state === 'starting') return;
  const cold = a.sandbox !== 'running';
  if (a.kit.kind) {
    setAgent(name, { state: 'starting', detail: 'kit' });
    await sleep(700);
    emit('agent:kit', kitStatus(name));
  }
  setAgent(name, { state: 'starting', detail: 'sandbox' });
  await sleep(cold ? 2200 : 500);
  setAgent(name, { state: 'starting', detail: 'server', sandbox: 'running' });
  await sleep(cold ? 1500 : 500);
  setAgent(name, { state: 'ready', detail: '' });
}

function transcript(agent: string, c: Conversation): Transcript {
  return { agent, sessionId: c.session.id, messages: c.messages, busy: c.busy, permissions: c.permissions, questions: c.questions, live: true };
}

// --- instructions and skills: a folder of the member's own, or an assistant type of the Portal ---

const assistantTypes: AssistantType[] = [
  { id: 'type-developer', name: 'Developer', description: 'Code, reviews and pull requests', icon: 'code' },
  {
    id: 'type-analyst', name: 'Business analyst', icon: 'briefcase',
    description: 'Requirements, stories and roadmaps: turns interview notes and meeting transcripts into product requirements, '
      + 'breaks them down into user stories with acceptance criteria, and keeps the roadmap page on Confluence up to date with what Jira says.',
  },
];

// What a skill says it is for is written for the model, to pick it by, and can run long.
const pptxSkill = {
  name: 'pptx',
  description: 'Use this skill any time a .pptx file is involved in any way: as input, output, or both. This includes creating slide decks, '
    + 'pitch decks, or presentations; reading, parsing, or extracting text from any .pptx file; editing, modifying, or updating existing '
    + 'presentations; combining or splitting slide files; working with templates, layouts, speaker notes, or comments. Reply in the member’s language.',
};

// What the agents repository's portal/ folder gives a conversation to start with, shaped as Spark reads it.
const starterWelcome = '👋 I can work across Jira, Confluence, GitHub, and your repositories.\n\n'
  + 'Pick a starting point below, or just describe what you need. If I\'m missing\nsomething I need to do the job properly, I\'ll ask before I guess.';

const starterCards: StarterCard[] = [
  {
    title: 'Summarize a requirement', description: 'Turn an epic and its linked pages into a short, scoped brief.', icon: 'file-text',
    prompt: 'Summarize the requirement in {{input}}.\nInclude the scope, the acceptance criteria, and anything still ambiguous.',
    input: { label: 'Jira epic', placeholder: 'ABC-1000', source: 'jira.issues', params: { types: ['Epic'] } },
  },
  {
    title: 'Review a pull request', description: 'High-signal review feedback on an open pull request.', icon: 'git-pull-request',
    prompt: 'Review the pull request at {{input}}.\nFocus on correctness first, then on anything that will be hard to maintain.',
    input: { label: 'Pull request', placeholder: 'https://github.com/org/repo/pull/123', source: 'github.pull_requests' },
  },
  {
    title: 'Troubleshoot a service', description: 'Read-only root cause from the cluster, events, logs, and AWS evidence.', icon: 'stethoscope',
    prompt: 'Troubleshoot {{input}}.\nStay read-only.',
    input: { label: 'Service and environment', placeholder: 'payments-api in cps-dev' },
    fields: [
      { name: 'service', label: 'Service', type: 'text', placeholder: 'payments-api', required: true },
      { name: 'environment', label: 'Environment', type: 'text', placeholder: 'cps-dev', required: true, source: 'aws.accounts' },
      { name: 'symptom', label: 'What is wrong', type: 'textarea', placeholder: 'Pods restart every few minutes since this morning', required: false },
    ],
    template: 'Troubleshoot {{service}} in {{environment}}.\nWhat was reported: {{symptom}}\n'
      + 'Stay read-only: identify the account and cluster, check the running version, pod state,\n'
      + 'events, and logs for the failure window, then report the evidence and the most likely cause.',
  },
  {
    title: 'Search service logs', description: 'A bounded Splunk search summarized into first error, count, and signatures.', icon: 'scroll-text',
    prompt: 'Search the logs for {{input}}.', input: { label: 'Service and time window', placeholder: 'payments-api, last 2 hours' },
    fields: [
      { name: 'service', label: 'Service', type: 'text', placeholder: 'payments-api', required: true },
      {
        name: 'window', label: 'Time window', type: 'choice', placeholder: '', required: true, default: 'the last hour',
        options: ['the last hour', 'the last 2 hours', 'the last 24 hours', 'the last 7 days'].map((v) => ({ value: v, label: v })),
      },
      { name: 'look_for', label: 'What to look for', type: 'text', placeholder: 'errors, an exception, a request id', required: false },
    ],
    template: 'Search the logs for {{service}} over {{window}} with the search-service-logs skill.\nLook for: {{look_for}}\n'
      + 'Report the first error, the count, the top signatures, and the exact query used.',
  },
  {
    title: 'Run mobile scenarios', description: 'Pick the story and where to run it.', icon: 'smartphone', prompt: '',
    fields: [
      { name: 'story', label: 'Jira story', type: 'text', placeholder: 'FX-12', required: true, source: 'mobile.stories', params: { types: ['Story'] } },
      {
        name: 'platforms', label: 'Platforms', type: 'choice', placeholder: '', required: true, multiple: true, default: ['android', 'ios'],
        options: [{ value: 'android', label: 'Android' }, { value: 'ios', label: 'iOS' }],
      },
      { name: 'csv', label: 'CSV file', type: 'file', placeholder: '', required: false, accept: ['.csv'] },
    ],
    template: 'Run the mobile scenarios of {{story}} on {{platforms}}.',
  },
  {
    title: 'Open a pull request', description: 'Raise a PR from one of your recent branches.', icon: 'git-branch', prompt: '',
    fields: [
      { name: 'branch', label: 'Branch', type: 'text', placeholder: 'org/repo and branch', required: true, source: 'github.branches' },
      { name: 'base', label: 'Merge into', type: 'text', placeholder: "The repository's default branch", required: false },
    ],
    template: 'Open a pull request for {{branch}}.\nMerge it into {{base}}.',
  },
  {
    title: 'Explain unfamiliar code', description: 'How a file or subsystem actually works.', icon: 'search', prompt: '',
    fields: [
      { name: 'repo', label: 'Repository', type: 'text', placeholder: 'org/repo', required: true, source: 'github.repos' },
      { name: 'path', label: 'File or folder', type: 'text', placeholder: 'src/payments/client.py', required: true, source: 'github.paths', params: { repo: '{{repo}}' } },
    ],
    template: 'Explain how {{path}} in the repository {{repo}} works.',
  },
  {
    title: 'Ask the knowledge sources', description: 'Answer from the current Confluence, Jira, and repository sources on the knowledge map.', icon: 'book-open',
    prompt: '{{input}}\nAnswer from the knowledge sources listed in the instructions. Fetch them first and cite what you read.',
    input: { label: 'Your question', placeholder: 'How does a refund reach the ledger?', multiline: true },
  },
  {
    title: 'Draw a diagram', description: 'A Mermaid flow, sequence, or state diagram you can paste into a README or Confluence.', icon: 'workflow',
    prompt: 'Draw {{input}} as a Mermaid diagram.\nSay in one sentence what the diagram shows, and keep it to one screen.',
    input: { label: 'What to draw', placeholder: 'The release process', multiline: true },
  },
  {
    title: 'What changed this week', description: 'The commits and pull requests of the last seven days, in a few lines.', icon: 'git-branch',
    prompt: 'Tell me what changed in this project over the last seven days, from its commits and pull requests, in a few lines.',
  },
];

function kitStatus(name: string): KitStatus {
  const choice = agents.find((a) => a.name === name)?.kit ?? none;
  const status: KitStatus = {
    agent: name, agents: false, instructions: [], skills: [], skipped: [], error: '', pending: false, welcome: '', cards: [],
  };
  if (choice.kind === 'folder') {
    Object.assign(status, {
      welcome: starterWelcome, cards: starterCards,
      agents: true, instructions: ['git.instructions.md', 'review.instructions.md'],
      skills: [
        { name: 'review-pull-request', description: 'Review a pull request and list what should change before it is merged' },
        { name: 'write-tests', description: 'Write unit tests for the code the member points at' },
        pptxSkill,
      ],
      skipped: ['old-notes: it does not start with front matter (a block between --- lines)'],
    });
  } else if (choice.typeId === 'type-analyst') {
    Object.assign(status, {
      agents: true,
      skills: [
        { name: 'write-product-requirements', description: 'Write a product requirements document from notes and interviews' },
        { name: 'break-down-user-stories', description: 'Break a requirement down into user stories with acceptance criteria' },
      ],
    });
  } else if (choice.kind === 'type') {
    Object.assign(status, {
      agents: true, instructions: ['git.instructions.md', 'review.instructions.md'],
      skills: [
        { name: 'review-pull-request', description: 'Review a pull request and list what should change before it is merged' },
        { name: 'write-tests', description: 'Write unit tests for the code the member points at' },
        pptxSkill,
      ],
    });
  }
  if (choice.kind && query.get('kit') === 'error') {
    status.error = choice.kind === 'folder'
      ? `open ${choice.folder}: The system cannot find the path specified.`
      : 'the EFP Portal cannot be reached: dial tcp: lookup portal.demo.example: no such host';
  }
  if (choice.kind && query.get('kit') === 'pending') status.pending = true;
  return status;
}

const kitView = (name: string): AgentKitView => ({ choice: agents.find((a) => a.name === name)?.kit ?? none, status: kitStatus(name) });

function checkKit(choice: KitChoice): KitChoice {
  if (choice.kind === 'folder') {
    if (!/^([A-Za-z]:[\\/]|\/)/.test(choice.folder ?? '')) throw `${choice.folder} is not a folder`;
    return { kind: 'folder', folder: choice.folder };
  }
  if (choice.kind === 'type') {
    const found = assistantTypes.find((x) => x.id === choice.typeId);
    if (!found || !portalSignedIn) throw 'the EFP Portal does not offer that assistant type. Sign in to the Portal to see the ones it has';
    return { kind: 'type', typeId: found.id, typeName: found.name };
  }
  return none;
}

async function turn(agent: string, c: Conversation, text: string, model: string, effort = '') {
  const sessionId = c.session.id;
  c.busy = true;
  c.stop = false;
  dropReverted(agent, c);
  const first = c.messages.length === 0;
  const variant = effort || undefined; // OpenCode records the level on both messages
  const user: Message = { id: id('msg'), sessionId, role: 'user', created: Date.now(), completed: 0, variant, parts: userParts(text) };
  c.messages.push(user);
  emit('chat:message', { agent, sessionId, message: user, order: user.parts.map((p) => p.id) });
  emit('chat:status', { agent, sessionId, busy: true });

  const newReply = (): Message => ({ id: id('msg'), sessionId, role: 'assistant', created: Date.now(), completed: 0, model: model || models.default, variant, parts: [] });
  let reply = newReply();
  c.messages.push(reply);
  const push = (changed: Part[]) =>
    emit('chat:message', { agent, sessionId, message: { ...reply, parts: changed }, order: reply.parts.map((p) => p.id) });
  push([]);
  // OpenCode writes each step of a turn (one call of the model) as a message of its own.
  const nextStep = () => {
    reply.completed = Date.now();
    reply.tokens = 1830;
    reply.cost = 0.0021;
    reply.context = contextOf(c);
    push([]);
    reply = newReply();
    c.messages.push(reply);
    push([]);
  };

  const stream = async (type: string, full: string) => {
    const part: Part = { id: id('prt'), type, text: '' };
    reply.parts.push(part);
    for (let i = 0; i < full.length && !c.stop; i += 3) {
      part.text = full.slice(0, i + 3);
      push([part]);
      await sleep(22);
    }
  };
  const tool = async (name: string, summary: string, output: string, ask?: () => Promise<boolean>, extra: Partial<Part> = {}) => {
    const part: Part = {
      id: id('prt'), type: 'tool', tool: name, status: 'pending', summary, input: JSON.stringify({ command: summary }, null, 2), ...extra,
    };
    const late = { diff: part.diff, steps: part.steps };
    delete part.diff; // what the tool did is known once it has done it
    if (part.steps) part.steps = [];
    reply.parts.push(part);
    push([part]);
    await sleep(350);
    if (c.stop) return true;
    part.status = 'running';
    push([part]);
    if (ask && !(await ask())) {
      part.status = 'error';
      part.output = 'The user rejected permission to use this specific tool call.';
      push([part]);
      return false;
    }
    for (const step of late.steps ?? []) {
      await sleep(450);
      if (c.stop) return true;
      part.steps = [...(part.steps ?? []), step];
      push([part]);
    }
    await sleep(700);
    part.status = 'completed';
    part.output = output;
    if (late.diff) part.diff = late.diff;
    push([part]);
    return true;
  };

  await sleep(500);
  if (/模拟错误|simulate error/i.test(text)) {
    await stream('reasoning', '用户想看出错时的样子。');
    reply.error = '模型服务返回 503：上游暂时不可用（预设的错误）。';
    emit('chat:error', { agent, sessionId, message: reply.error });
  } else if (/报告|report|图表|chart/i.test(text)) {
    // A deliverable written in two goes: the panel shows the draft, then reads the whole of it again by itself.
    await stream('reasoning', '先写出报告的草稿，再补齐后两个季度。');
    const write = (path: string) => ({ input: JSON.stringify({ filePath: path, content: '…' }, null, 2) });
    writeDemoReport(false);
    await tool('write', 'output/report.html', 'Wrote file successfully.', undefined, write('/workspace/output/report.html'));
    await tool('write', 'output/sales.csv', 'Wrote file successfully.', undefined, write('/workspace/output/sales.csv'));
    setTimeout(() => writeDemoReport(true), 6000);
    if (!c.stop) {
      await stream('text', [
        '报告已写好：[report.html](workspace:output/report.html)，数据在 `output/sales.csv` 和 `output/sales.xlsx`，备忘录在 [memo.docx](workspace:output/memo.docx)。',
        '',
        '## 流程',
        '',
        '```mermaid',
        'flowchart LR',
        '  A[收集数据] --> B{数据干净?}',
        '  B -- 是 --> C[分析]',
        '  B -- 否 --> D[清洗] --> B',
        '  C --> E[报告]',
        '```',
        '',
        '## 增长',
        '',
        '全年增长率 $g = \\frac{73 - 42}{42} \\approx 73.8\\%$，按季度复合：',
        '',
        '$$',
        '\\bar{r} = \\left(\\frac{S_{Q4}}{S_{Q1}}\\right)^{1/3} - 1',
        '$$',
        '',
        '价格不会被当成公式：本季 $5 起，下季 $10 起。',
        '',
        '```csv',
        'Quarter,Region,Sales,Growth',
        'Q1,East,42,',
        'Q2,East,55,31%',
        'Q3,"West, coast",61,11%',
        'Q4,West,73,20%',
        '```',
        '',
        '```html',
        '<h2 style="font-family:sans-serif">Hello from a reply</h2><p id="t"></p>',
        '<script>document.getElementById("t").textContent = "Scripts run, sandboxed: " + (typeof fetch)</script>',
        '```',
        '',
        '其他文件：`output/flow.mmd`、`output/summary.md`、`output/chart.svg`、`output/deck.pptx`、`src/server.go:5`。',
      ].join('\n'));
    }
  } else if (/push|commit|提交|推送/i.test(text)) {
    await stream('reasoning', '推送会改动远端仓库，按策略要先问用户。');
    await tool('bash', 'git status --short', ' M src/server.go\n M src/server_test.go\n');
    const allowed = await tool('bash', 'git push origin HEAD', 'To github.example.com:demo/project.git\n   3f2a1c9..8d4e7b0  HEAD -> feature/demo\n', () =>
      new Promise<boolean>((resolve) => {
        const permission: Permission = {
          id: id('per'), sessionId, tool: 'bash', title: 'bash', patterns: ['git push origin HEAD'], detail: 'git push origin HEAD',
        };
        c.permissions.push(permission);
        c.waiting.set(permission.id, (answer) => resolve(answer !== 'reject'));
        emit('chat:permission', { agent, sessionId, permission });
      }));
    if (!c.stop) await stream('text', allowed ? '已推送当前分支。\n\n- 改动文件：`src/server.go`、`src/server_test.go`\n- 远端分支：`feature/demo`\n' : '好的，没有推送。改动还留在本地。');
  } else if (/改端口|change the port/i.test(text)) {
    const diff = 'Index: /workspace/src/config.go\n===================================================================\n--- /workspace/src/config.go\n+++ /workspace/src/config.go\n'
      + '@@ -3,5 +3,5 @@\n type Config struct {\n \tName string\n-\tPort int `default:"8080"`\n+\tPort int `default:"9090"`\n }\n';
    const allowed = await tool('edit', '/workspace/src/config.go', '', () =>
      new Promise<boolean>((resolve) => {
        const permission: Permission = {
          id: id('per'), sessionId, tool: 'edit', title: 'Edit src/config.go', patterns: ['src/config.go'],
          detail: '/workspace/src/config.go', diff,
        };
        c.permissions.push(permission);
        c.waiting.set(permission.id, (answer) => resolve(answer !== 'reject'));
        emit('chat:permission', { agent, sessionId, permission });
      }), { diff });
    if (!c.stop) await stream('text', allowed ? '端口改成了 `9090`。' : '好的，没有改。');
  } else if (/修复|修復|fix/i.test(text)) {
    const todos = (done: number) => ['找到设置空闲超时的地方', '把 IdleTimeout 调到 120 秒', '跑测试确认'].map((content, i) => ({
      content, status: i < done ? 'completed' : i === done ? 'in_progress' : 'pending', priority: 'high',
    }));
    const todo = (done: number) => tool('todowrite', '', '[]', undefined, {
      input: JSON.stringify({ todos: todos(done) }, null, 2), todos: todos(done),
    });
    await stream('reasoning', '先列个计划，再去找空闲超时是在哪里设的。');
    if (!c.stop) await todo(0);
    if (!c.stop) nextStep();
    if (!c.stop) await tool('grep', 'IdleTimeout', 'src/server.go:\n  Line 14: \t\tAddr: addr,\n', undefined, {
      input: JSON.stringify({ pattern: 'IdleTimeout', path: '/workspace/src' }, null, 2),
    });
    if (!c.stop) await tool('task', '找出所有创建 http.Server 的地方', 'Only `src/server.go` creates an `http.Server`; `cmd/main.go` calls `newServer`.', undefined, {
      input: JSON.stringify({ description: '找出所有创建 http.Server 的地方', prompt: 'Find every place that builds an http.Server.', subagent_type: 'explore' }, null, 2),
      steps: [
        { tool: 'grep', title: 'http.Server', status: 'completed' },
        { tool: 'read', title: 'src/server.go', status: 'completed' },
        { tool: 'read', title: 'cmd/main.go', status: 'completed' },
      ],
    });
    if (!c.stop) nextStep();
    if (!c.stop) await stream('text', '只有 `src/server.go` 建了服务器，`IdleTimeout` 没有设，用的是默认值。我来改。');
    if (!c.stop) await todo(1);
    if (!c.stop) nextStep();
    if (!c.stop) await tool('edit', '/workspace/src/server.go', '', undefined, {
      input: JSON.stringify({ filePath: '/workspace/src/server.go', oldString: '\t\tAddr: addr,', newString: '\t\tAddr:        addr,\n\t\tIdleTimeout: 120 * time.Second,' }, null, 2),
      diff: 'Index: /workspace/src/server.go\n===================================================================\n--- /workspace/src/server.go\n+++ /workspace/src/server.go\n'
        + '@@ -12,7 +12,8 @@\n func newServer(addr string) *http.Server {\n \treturn &http.Server{\n-\t\tAddr: addr,\n+\t\tAddr:        addr,\n+\t\tIdleTimeout: 120 * time.Second,\n \t}\n }\n \n',
    });
    if (!c.stop) await todo(2);
    if (!c.stop) nextStep();
    if (!c.stop) await tool('bash', 'go test ./src/...', 'ok  \tdemo/project/src\t0.412s\n');
    if (!c.stop) await todo(3);
    if (!c.stop) nextStep();
    if (!c.stop) await stream('text', '改好了：`IdleTimeout` 现在是 **120 秒**，比代理的 30 秒长，测试也通过了。');
  } else if (/问我|問我|ask me/i.test(text)) {
    await stream('reasoning', '动手之前有两件事要先问清楚。');
    const several = /几个|幾個|several/i.test(text);
    const request: QuestionRequest = {
      id: id('que'), sessionId,
      questions: [
        {
          text: 'Which environment should the release notes be written for?', header: 'Environment', custom: true,
          options: [
            { label: 'Staging', description: 'What is on staging now, not yet released' },
            { label: 'Production', description: 'What members can use today' },
          ],
        },
        ...(several ? [{
          text: 'Which parts should they cover?', header: 'Scope', multiple: true, custom: false,
          options: [{ label: 'New features' }, { label: 'Fixes' }, { label: 'Breaking changes', description: 'Anything a member has to act on' }],
        }] : []),
      ],
    };
    const part: Part = { id: id('prt'), type: 'tool', tool: 'question', status: 'running', summary: request.questions[0].text };
    reply.parts.push(part);
    push([part]);
    const answers = await new Promise<string[][] | null>((resolve) => {
      c.questions.push(request);
      c.asking.set(request.id, resolve);
      emit('chat:question', { agent, sessionId, question: request });
    });
    c.questions = c.questions.filter((q) => q.id !== request.id);
    emit('chat:question-resolved', { agent, sessionId, id: request.id });
    if (answers) {
      part.status = 'completed';
      part.output = answers.map((list, i) => `"${request.questions[i].text}"="${list.join(', ')}"`).join(', ');
      push([part]);
      if (!c.stop) await stream('text', `好的，按 **${answers.map((list) => list.join('、')).join('；')}** 来写。`);
    } else {
      part.status = 'error';
      part.output = 'The user dismissed this question';
      push([part]);
    }
  } else {
    await stream('reasoning', '先看一下项目里有什么，再回答。');
    if (!c.stop) await tool('bash', 'ls -la', 'total 24\n-rw-r--r-- 1 agent agent  812 Dec  3 09:10 README.md\ndrwxr-xr-x 3 agent agent 4096 Dec  3 09:10 src\n');
    if (!c.stop) await tool('read', '/workspace/README.md', '# Demo project\n');
    if (!c.stop) {
      await stream('text', `你问的是：**${text.slice(0, 60)}**\n\n## 我做了什么\n\n- 列出了项目目录\n- 读了 \`README.md\`\n\n## 示例代码\n\n\`\`\`go\nfunc Health(w http.ResponseWriter, r *http.Request) {\n\tw.WriteHeader(http.StatusOK)\n\tfmt.Fprintln(w, "ok")\n}\n\`\`\`\n\n**注意：**加粗后面紧跟中文也能正常显示。\n\n| 文件 | 行数 | 说明 |\n|---|---|---|\n| \`src/server.go\` | 212 | HTTP 入口 |\n| \`src/store.go\` | 148 | 存储层 |\n\n> 这是浏览器预览用的模拟回答。\n`);
    }
  }
  // What the user added meanwhile is answered in the same turn, at its next step.
  while (!c.stop && c.steer?.length) {
    const said = c.steer.splice(0).join('\n');
    nextStep();
    await stream('text', `收到补充：**${said.slice(0, 60)}**\n\n我把它加进正在做的事里，接着处理。`);
  }
  c.steer = [];
  if (c.stop) reply.error = 'aborted';
  reply.completed = Date.now();
  reply.tokens = 2410;
  reply.cost = 0.0034;
  reply.context = contextOf(c);
  c.busy = false;
  c.permissions = [];
  c.questions = [];
  if (first) {
    c.session = { ...c.session, title: text.slice(0, 36), updated: Date.now() };
    emit('chat:session', { agent, session: c.session, removed: false });
  }
  emit('chat:snapshot', transcript(agent, c));
  emit('chat:status', { agent, sessionId, busy: false });
}

const find = (agent: string, sessionId: string) => {
  const c = conversations(agent).get(sessionId);
  if (!c) throw 'OpenCode answered 404: Session not found';
  return c;
};

// --- tools on this PC: a Portal that is signed in to with ?portal=in ---

const toolRow = (id: string, title: string, about: string, source: string, state: string, tools: string[], size: number): ToolConnector => ({
  id, title, about, source, on: state === 'ready', state, progress: 0, error: '', size: state === 'ready' ? 0 : size,
  tools: tools.map((name) => ({ name, command: name === 'aws' ? 'efp aws' : name, about: '', size: size / tools.length, installed: state === 'ready' })),
});

let toolRows: ToolConnector[] = [
  toolRow('image_analysis', 'Image analysis', 'Screenshots, photos and diagrams, read through AI Platform', 'member', 'off', ['inspect-image'], 11.4 * (1 << 20)),
  toolRow('jira', 'Jira', 'Issues and projects', 'member', 'ready', ['jira'], 14.2 * (1 << 20)),
  toolRow('confluence', 'Confluence', 'Pages and spaces', 'group', 'off', ['confluence'], 13.8 * (1 << 20)),
  toolRow('github', 'GitHub', 'Repositories, issues and pull requests', 'member', 'off', ['gh'], 14.5 * (1 << 20)),
  toolRow('jenkins', 'Jenkins', 'Jobs, builds and logs', 'platform', 'off', ['jenkins'], 13.1 * (1 << 20)),
  toolRow('heet', 'HEET', 'HEET requests', 'member', 'off', ['heet'], 12.6 * (1 << 20)),
  toolRow('browserstack', 'BrowserStack', 'Real mobile devices for app tests', 'member', 'off', ['mobile-auto'], 19.7 * (1 << 20)),
  toolRow('nexus', 'Nexus', 'Components and artifacts', '', 'not_set_up', ['nexus'], 12.9 * (1 << 20)),
  toolRow('splunk', 'Splunk', 'Log searches', '', 'not_set_up', ['splunk'], 14 * (1 << 20)),
  toolRow('pgsql', 'PostgreSQL', 'Database queries', '', 'not_set_up', ['pgsql'], 15.3 * (1 << 20)),
  toolRow('aws', 'AWS', 'Accounts and EKS clusters', '', 'not_set_up', ['aws-auth', 'aws', 'kubectl'], 96 * (1 << 20)),
];
let portalSignedIn = query.get('portal') === 'in';
let portalSigningIn = false;

const toolsStatus = (): ToolsStatus => ({
  portal: settings.portalUrl || environment().portalDefault, signedIn: portalSignedIn, signingIn: portalSigningIn,
  user: portalSignedIn ? 'Demo Member' : '', error: '', outdated: false, checked: portalSignedIn ? Math.floor(Date.now() / 1000) : 0,
  settingsUrl: 'https://portal.demo.example/app/settings', connectors: portalSignedIn ? toolRows : [],
  assistantTypes: portalSignedIn ? assistantTypes : [],
});

// --- what the Portal lists for a member: their apps and tasks ---

const portalAt = 'https://portal.demo.example';

const sampleApps: AppCard[] = [
  { id: 'app-1', name: 'Hello Spark', description: 'A note, a folder and a Jira issue', owner: 'Demo Member', mine: true,
    version: '1a2b3c4d5e6f', permissions: ['files', 'connector:jira'], hasIcon: false, page: `${portalAt}/app#/apps/app-1`,
    allowed: false, local: false, folder: '' },
  { id: 'app-3', name: 'Team checklist', description: 'The same example, shared by a colleague', owner: 'Chan Tai Man', mine: false,
    version: '1a2b3c4d5e6f', permissions: [], hasIcon: false, page: `${portalAt}/app#/apps/app-3`,
    allowed: false, local: false, folder: '' },
];
const allowedApps = new Set<string>();
const appStorage = new Map<string, unknown>();

function appList(): AppList {
  if (!portalSignedIn) throw 'sign in to the EFP Portal first';
  const kind = query.get('apps');
  if (kind === 'fail') throw 'the EFP Portal cannot be reached: dial tcp: lookup portal.demo.example: no such host';
  if (kind === 'off') return { enabled: false, page: '', apps: [] };
  return {
    enabled: true, page: `${portalAt}/app#/apps`,
    apps: kind === 'none' ? [] : sampleApps.map((a) => ({ ...a, allowed: allowedApps.has(a.id) })),
  };
}

// The preview's app: a page of its own that speaks to the page as the SDK does.
const samplePage = `<!doctype html><html><head><meta charset="utf-8"><style>
body{font:14px 'Segoe UI',system-ui,sans-serif;margin:24px;color:#212121;background:#fff}
:root[data-theme=dark] body{color:#f5f5f5;background:#191919}
button{font:inherit;padding:4px 12px;margin-right:6px}pre{background:rgba(127,127,127,.12);padding:8px;border-radius:6px}
</style></head><body><h2>Hello Spark (preview)</h2>
<button id="a">Save a note</button><button id="b">Pick a folder</button><button id="c">Run jira</button><button id="d">Open a link</button>
<pre id="out">…</pre><script>
var n=1,w={};addEventListener('message',function(e){if(e.source!==parent)return;var m=e.data;
if(m.method==='spark.context'){document.documentElement.dataset.theme=m.params.theme;return}
if(w[m.id]){w[m.id](m.error?{error:m.error}:m.result);delete w[m.id]}});
function call(method,params){return new Promise(function(r){var id=n++;w[id]=r;parent.postMessage({jsonrpc:'2.0',id:id,method:method,params:params||{}},'*')})}
function show(x){document.getElementById('out').textContent=JSON.stringify(x,null,2)}
call('spark.initialize').then(function(i){document.documentElement.dataset.theme=i.context.theme;show(i)});
document.getElementById('a').onclick=function(){call('spark.storage.set',{key:'note',value:new Date().toISOString()}).then(function(){return call('spark.storage.get',{key:'note'})}).then(show)};
document.getElementById('b').onclick=function(){call('spark.files.pickFolder').then(show)};
document.getElementById('c').onclick=function(){call('spark.connector.run',{connector:'jira',args:['issue','view','DEMO-1','--json']}).then(show)};
document.getElementById('d').onclick=function(){call('spark.ui.openLink',{url:'https://jira.demo.example/browse/DEMO-1'}).then(show)};
<\/script></body></html>`;

let appSessions = 0;

// --- an app being made, tried beside its assistant's conversation (trial.ts) ---

/** The page of the app being made: Spark's helper first, as the app server puts it, and a bug to find. */
const trialPage = () => `<!doctype html><html><head><meta charset="utf-8"><script>${devHelper}<\/script><style>
body{font:14px 'Segoe UI',system-ui,sans-serif;margin:20px;color:#212121;background:#fff}
:root[data-theme=dark] body{color:#f5f5f5;background:#191919}
h2{margin:0 0 12px}label{display:block;margin:10px 0}input{font:inherit;padding:4px 8px;margin-left:6px}
button{font:inherit;padding:5px 12px;margin:0 6px 6px 0}.note{color:#777;font-size:12px}
</style></head><body><h2>Release notes</h2>
<p class="note">Drafts the notes of a release from its Jira issues.</p>
<label>Version <input id="version" placeholder="2.4.0"></label>
<button id="draft">Draft the notes</button><button id="jira">Fetch issues</button>
<ul id="notes"></ul><script>
var n=1,w={};addEventListener('message',function(e){if(e.source!==parent)return;var m=e.data;
if(m&&m.method==='spark.context'){document.documentElement.dataset.theme=m.params.theme;return}
if(m&&w[m.id]){w[m.id](m.error?{error:m.error}:m.result);delete w[m.id]}});
function call(method,params){return new Promise(function(r){var id=n++;w[id]=r;parent.postMessage({jsonrpc:'2.0',id:id,method:method,params:params||{}},'*')})}
call('spark.initialize').then(function(i){document.documentElement.dataset.theme=i.context.theme;console.log('release notes ready for', i.app.name)});
document.getElementById('draft').onclick=function(){var v=document.getElementById('version').value;
var li=document.createElement('li');li.textContent='Release '+v.trim()+': '+v.lenght.toFixed(0)+' changes';document.getElementById('notes').appendChild(li)};
document.getElementById('jira').onclick=function(){call('spark.connector.run',{connector:'jira',args:['issue','list']}).then(function(r){
var li=document.createElement('li');li.textContent=r&&r.error?'Jira: '+r.error.message:'Jira answered';document.getElementById('notes').appendChild(li)})};
<\/script></body></html>`;

let trialStamp = 1;
const trialAsks = new Map<string, (answer: { result: unknown; problem: string }) => void>();
let trialAsked = 0;
Object.assign(window, {
  /** Asks the app tried beside a conversation what efp app would ask, and gives the answer. */
  mockAppDev(op: string, args: Record<string, unknown> = {}, agent = 'opencode-lor-work') {
    const id = `ask-${++trialAsked}`;
    return new Promise((resolve) => {
      trialAsks.set(id, resolve);
      emit('appdev:command', { id, agent, op, args });
    });
  },
  /** Stands for a change of the tried app's files. */
  mockAppTouch() {
    trialStamp++;
  },
});

function openSample(card: AppCard): AppOpening {
  if (!allowedApps.has(card.id)) return { ask: true, app: card, session: '', url: '', allowed: [] };
  return {
    ask: false, app: { ...card, allowed: true }, session: `s${++appSessions}`, url: `data:text/html;charset=utf-8,${encodeURIComponent(samplePage)}`,
    allowed: card.permissions,
  };
}

function appCall(method: string, params: Record<string, unknown>): unknown {
  switch (method) {
    case 'spark.storage.get': return { value: appStorage.get(String(params.key)) ?? null };
    case 'spark.storage.set': appStorage.set(String(params.key), params.value); return {};
    case 'spark.storage.delete': appStorage.delete(String(params.key)); return {};
    case 'spark.storage.keys': return { keys: [...appStorage.keys()].sort() };
    case 'spark.files.pickFolder': return { folder: { id: 'f1', name: 'evidence', path: 'C:\\Users\\demo\\evidence' } };
    case 'spark.files.folders': return { folders: [{ id: 'f1', name: 'evidence', path: 'C:\\Users\\demo\\evidence' }] };
    case 'spark.connector.run':
      return { out: JSON.stringify({ key: 'DEMO-1', summary: 'Login fails on the second try', status: 'In Progress' }, null, 2), err: '', exit: 0, truncated: false };
  }
  throw { code: -32601, message: `Spark has no method ${method}` };
}

// --- apps made here and published from Spark (internal/desktop/appmake.go) ---
// ?publish=fail: the Portal cannot deploy; ?publish=nogithub: no GitHub connector is set up.

const utc = (ms: number) => new Date(ms).toISOString().replace(/\.\d+Z$/, 'Z');
const minutesAgo = (minutes: number) => Date.now() - minutes * 60000;
const slugOf = (name: string) => name.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-+|-+$/g, '').slice(0, 40) || 'app';
const newCommit = () => Array.from({ length: 40 }, () => '0123456789abcdef'[Math.floor(Math.random() * 16)]).join('');
const githubAt = 'github.example.com';

let drafts: AppDraft[] = query.get('apps') === 'none' ? [] : [
  {
    id: 'draft-2', agent: 'opencode-lor-work', folder: 'C:\\workspace\\lor-work\\apps\\release-notes', path: '/workspace/apps/release-notes',
    name: 'Release notes', description: 'Drafts the notes of a release from its Jira issues', problem: '', missing: false, repo: '', appId: '',
    created: minutesAgo(40), published: 0,
  },
  {
    id: 'draft-1', agent: 'opencode-lor-work', folder: 'C:\\workspace\\lor-work\\apps\\hello-spark', path: '/workspace/apps/hello-spark',
    name: 'Hello Spark', description: 'A note, a folder and a Jira issue', problem: '', missing: false, repo: 'demo-member/spark-app-hello-spark', appId: 'app-1',
    created: minutesAgo(4 * 24 * 60), published: minutesAgo(60),
  },
];

interface Made { app: ManagedApp; releases: AppRelease[] }
const made = new Map<string, Made>();

function releaseOf(kind: AppRelease['kind'], commit: string, message: string, at: number, status: AppRelease['status'] = 'succeeded'): AppRelease {
  return {
    id: id('rel'), kind, status, commit, message, by: 'Demo Member', started: utc(at), finished: status === 'succeeded' ? utc(at + 50000) : '',
    current: false, error: '', steps: [],
  };
}

{
  const before = releaseOf('deploy', '9f8e7d6c5b4a39281706f5e4d3c2b1a098765432', 'Publish Hello Spark from Spark', minutesAgo(3 * 24 * 60));
  const now = releaseOf('deploy', '1a2b3c4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b', 'Publish Hello Spark from Spark', minutesAgo(60));
  now.current = true;
  made.set('app-1', {
    app: {
      id: 'app-1', name: 'Hello Spark', description: 'A note, a folder and a Jira issue', visibility: 'public',
      repo: `https://${githubAt}/demo-member/spark-app-hello-spark`, ref: 'main', enabled: true, deployed: true, commit: now.commit, deploying: '', canRollBack: true,
    },
    releases: [now, before],
  });
}

const copy = <T,>(x: T): T => JSON.parse(JSON.stringify(x)) as T;

function managed(appId: string): Made {
  const m = made.get(appId);
  if (!m) throw 'that app is no longer on the EFP Portal';
  return m;
}

/** A release ends: the app runs it, or it failed and the app runs what it ran before. */
function settle(m: Made, r: AppRelease) {
  m.app.deploying = '';
  r.finished = utc(Date.now());
  if (query.get('publish') === 'fail') {
    r.status = 'failed';
    r.error = 'the build failed: efp-app.json names an entry, index.htm, that is not there';
    return;
  }
  r.status = 'succeeded';
  m.releases.forEach((x) => { x.current = x === r; });
  m.app.commit = r.commit;
  m.app.deployed = true;
  m.app.canRollBack = m.releases.some((x) => x.status === 'succeeded' && x.commit !== r.commit);
  const card = sampleApps.find((a) => a.id === m.app.id);
  if (card) card.version = r.commit.slice(0, 12);
}

async function release(appId: string, kind: AppRelease['kind']): Promise<ManagedView> {
  const m = managed(appId);
  if (m.app.deploying) throw 'a deployment of this app is under way already';
  let commit = m.releases.find((x) => x.kind === 'deploy')?.commit ?? m.app.commit;
  if (kind === 'rollback') {
    const back = m.releases.find((x) => x.status === 'succeeded' && x.commit !== m.app.commit);
    if (!back) throw 'there is no version before this one to go back to';
    commit = back.commit;
  }
  const r = releaseOf(kind, commit, m.releases.find((x) => x.commit === commit)?.message ?? '', Date.now(), 'running');
  m.releases.unshift(r);
  m.app.deploying = r.id;
  await sleep(1400);
  settle(m, r);
  if (r.status === 'failed') throw `the EFP Portal could not deploy it: ${r.error}`;
  return copy(m);
}

const publishReady = (): PublishReady => {
  if (!portalSignedIn) return { ready: false, problem: 'sign in to the EFP Portal first', githubHost: '', account: '', serviceAccount: '', visibilities: [] };
  if (query.get('publish') === 'nogithub') {
    return {
      ready: false, problem: `set up the GitHub connector for ${githubAt} first: apps are published through your GitHub account`,
      githubHost: githubAt, account: '', serviceAccount: '', visibilities: [],
    };
  }
  return { ready: true, problem: '', githubHost: githubAt, account: 'demo-member', serviceAccount: 'efp-bot', visibilities: ['private', 'public', 'platform'] };
};

async function publishMock(draftId: string, visibility: AppVisibility | ''): Promise<Published> {
  const d = drafts.find((x) => x.id === draftId);
  if (!d) throw 'that app is not among the apps being made here';
  const tell = (step: PublishStep['step'], state: PublishStep['state'], note = '') => emit('apps:publish', { draft: d.id, step, state, note });
  const run = async (step: PublishStep['step'], ms: number, note: string) => {
    tell(step, 'running');
    await sleep(ms);
    tell(step, 'done', note);
  };
  await run('check', 300, '4 files');
  const repo = d.repo || `demo-member/spark-app-${slugOf(d.name)}`;
  await run('repository', 600, repo);
  d.repo = repo;
  await run('push', 700, d.appId ? '1' : '4');
  await run('invite', 400, 'efp-bot');
  let m = d.appId ? made.get(d.appId) : undefined;
  tell('register', 'running');
  await sleep(500);
  if (!m) {
    const appId = `app-${10 + made.size}`;
    m = {
      app: {
        id: appId, name: d.name, description: d.description, visibility: visibility || 'private', repo: `https://${githubAt}/${repo}`, ref: 'main',
        enabled: true, deployed: false, commit: '', deploying: '', canRollBack: false,
      },
      releases: [],
    };
    made.set(appId, m);
    sampleApps.push({
      id: appId, name: d.name, description: d.description, owner: 'Demo Member', mine: true, version: '', permissions: [], hasIcon: false,
      page: `${portalAt}/app#/apps/${appId}`, allowed: false, local: false, folder: '',
    });
    d.appId = appId;
  }
  tell('register', 'done', m.app.id);
  const r = releaseOf('deploy', newCommit(), `Publish ${d.name} from Spark`, Date.now(), 'running');
  m.releases.unshift(r);
  m.app.deploying = r.id;
  tell('deploy', 'running', 'build');
  await sleep(1400);
  settle(m, r);
  if (r.status === 'failed') {
    tell('deploy', 'failed', r.error);
    throw `the EFP Portal could not deploy it: ${r.error}`;
  }
  tell('deploy', 'done', r.commit.slice(0, 7));
  d.published = Date.now();
  return copy({ app: m.app, release: r });
}

// The lists a starter card's field picks from, as the stand-in Portal gives
// them (internal/demo/fakeportal/suggestions.go). ?lists=slow makes them slow,
// ?lists=fail makes them fail; Confluence is not set up.
const mockSources: StarterSource[] = [
  { id: 'jira.issues', connector: 'jira', searchable: true },
  { id: 'mobile.stories', connector: 'jira', searchable: true },
  { id: 'github.pull_requests', connector: 'github', searchable: true },
  { id: 'github.branches', connector: 'github', searchable: true },
  { id: 'github.repos', connector: 'github', searchable: true },
  { id: 'github.paths', connector: 'github', searchable: true },
  { id: 'confluence.pages', connector: 'confluence', searchable: true },
  { id: 'ci.failed_builds', connector: 'jenkins', searchable: true },
  { id: 'aws.accounts', connector: 'aws', searchable: false },
];

function mockList(source: string, ask: StarterAsk): StarterList {
  if (!portalSignedIn) throw 'sign in to the EFP Portal first';
  if (query.get('lists') === 'fail') return { source, state: 'unavailable', groups: [], connector: source.split('.')[0], reason: 'timeout', identity: '' };
  const ago = (hours: number) => new Date(Date.now() - hours * 3600000).toISOString().replace(/\.\d+Z$/, 'Z');
  const item = (value: string, title: string, subtitle = '', more: Partial<StarterItem> = {}): StarterItem => ({ value, title, subtitle, ...more });
  const words = ask.q.trim().toLowerCase().split(/\s+/).filter(Boolean);
  const find = (items: StarterItem[]) => items.filter((i) => words.every((w) => `${i.value} ${i.title} ${i.subtitle}`.toLowerCase().includes(w)));
  const answer = (...groups: StarterGroup[]): StarterList => ({ source, state: 'ok', groups: groups.filter((g) => g.items.length), connector: source.split('.')[0], reason: '', identity: 'personal' });
  const listed = (groups: StarterGroup[]) => (ask.q.trim().length >= 2 ? answer({ id: 'results', items: find(groups.flatMap((g) => g.items)) }) : answer(...groups));
  switch (source) {
    case 'jira.issues':
    case 'mobile.stories':
      return listed([
        { id: 'viewed', items: [
          item('PAY-412', 'PAY-412', 'Payments API returns 502 after the 4.2 release', { meta: ago(2), badge: 'In Progress', fields: { key: 'PAY-412' } }),
          item('FX-12', 'FX-12', 'Pay a bill from the home screen', { meta: ago(30), badge: 'To Do', fields: { key: 'FX-12' } }),
        ] },
        { id: 'assigned', items: [item('WEB-77', 'WEB-77', 'The login page forgets the language', { meta: ago(72), badge: 'To Do', fields: { key: 'WEB-77' } })] },
      ]);
    case 'github.pull_requests':
      return listed([
        { id: 'review_requested', items: [
          item('https://github.example/example/payments/pull/7', 'Retry the card authorisation once', 'example/payments', { meta: ago(0.7), badge: '#7', status: 'open' }),
          item('https://github.example/example/web/pull/31', 'Keep the language on the login page', 'example/web', { meta: ago(5), badge: '#31', status: 'open' }),
        ] },
        { id: 'mine', items: [item('https://github.example/example/payments/pull/9', 'Log the gateway\'s answer on a 502', 'example/payments', { meta: ago(26), badge: '#9', status: 'draft' })] },
      ]);
    case 'github.branches':
      return listed([
        { id: 'no_pr', items: [item('branch feat/retry-timeout of example/payments (default branch main)', 'feat/retry-timeout', 'example/payments',
          { meta: ago(3), status: 'ahead', count: 2, fields: { repo: 'example/payments', branch: 'feat/retry-timeout', base: 'main' } })] },
        { id: 'has_pr', items: [item('branch fix/login-language of example/web (default branch develop)', 'fix/login-language', 'example/web',
          { meta: ago(5), badge: '#31', status: 'open', fields: { repo: 'example/web', branch: 'fix/login-language', base: 'develop' } })] },
      ]);
    case 'github.repos':
      return listed([{ id: 'recent', items: [
        item('example/payments', 'example/payments', 'The payments service', { meta: ago(3), fields: { repo: 'example/payments', base: 'main' } }),
        item('example/web', 'example/web', 'The member-facing web app', { meta: ago(5), fields: { repo: 'example/web', base: 'develop' } }),
      ] }]);
    case 'github.paths': {
      const trees: Record<string, StarterItem[]> = {
        'example/payments': [item('src/payments/client.py', 'src/payments/client.py'), item('src/payments/retry.py', 'src/payments/retry.py'), item('src/payments', 'src/payments', '', { status: 'folder' })],
        'example/web': [item('src/login/LoginPage.tsx', 'src/login/LoginPage.tsx'), item('src/i18n', 'src/i18n', '', { status: 'folder' })],
      };
      return answer({ id: 'all', items: find(trees[ask.params.repo?.[0] ?? ''] ?? []) });
    }
    case 'ci.failed_builds':
      return listed([
        { id: 'pr_checks', items: [item('https://github.example/example/payments/pull/7/checks', 'unit-tests on #7', 'example/payments', { meta: ago(0.6), status: 'failed', count: 3 })] },
        { id: 'jenkins', items: ask.recent.some((v) => v.startsWith('https://jenkins.example/job/'))
          ? [item('https://jenkins.example/job/payments-deploy/42/', 'payments-deploy #42', 'Jenkins', { meta: ago(2), status: 'failed' })] : [] },
      ]);
    case 'aws.accounts':
      return answer({ id: 'accounts', items: find([
        item('cps-dev', 'cps-dev', '111111111111 ap-east-1', { fields: { account: 'cps-dev', account_id: '111111111111', region: 'ap-east-1' } }),
        item('cps-prod', 'cps-prod', '222222222222 ap-east-1', { fields: { account: 'cps-prod', account_id: '222222222222', region: 'ap-east-1' } }),
      ]) });
    case 'confluence.pages':
      return { source, state: 'not_configured', groups: [], connector: 'confluence', reason: '', identity: '' };
  }
  throw 'this EFP Portal does not offer that to Spark yet (it answered 404)';
}

function portalTasks(): PortalTasks {
  if (!portalSignedIn) throw 'sign in to the EFP Portal first';
  const kind = query.get('tasks');
  if (kind === 'fail') throw 'this EFP Portal does not offer that to Spark yet (it answered 404)';
  const at = (minutes: number) => new Date(Date.now() - minutes * 60000).toISOString().replace(/\.\d+Z$/, 'Z');
  const task = (n: number, title: string, status: string, assistant: string, created: number, updated: number) =>
    ({ id: `task-${n}`, title, status, assistant, created: at(created), updated: at(updated), page: `${portalAt}/app#/tasks/task-${n}` });
  return {
    page: `${portalAt}/app#/tasks`,
    tasks: kind === 'none' ? [] : [
      task(5, 'Review the login change', 'running', 'Reviewer', 6, 1),
      task(4, 'Summarise this week\'s incidents', 'queued', 'Ops helper', 25, 25),
      task(3, 'Draft the release notes for 4.2', 'done', 'Writer', 26 * 60, 25 * 60),
      task(2, 'Migrate the nightly export job', 'failed', 'Reviewer', 3 * 24 * 60, 3 * 24 * 60 - 20),
      task(1, 'Re-index the knowledge base', 'paused_by_admin', 'Ops helper', 5 * 24 * 60, 5 * 24 * 60),
    ],
  };
}

// --- a connector's settings, changed from the app: the forms the Portal lays out ---

const field = (kind: FormField['kind'], name: string, label: string, more: Partial<FormField> = {}): FormField => ({ kind, name, label, ...more });
const instances = (name: string, product: string, placeholder: string): FormRows => ({
  kind: 'rows', name, title: '实例', add: `+ 添加 ${product} 实例`, rows: [], fields: [
    field('toggle', 'enabled', '启用'), field('text', 'name', '名称'), field('text', 'url', 'URL', { placeholder }),
    field('text', 'username', '邮箱'), field('secret', 'token', 'API Token'),
  ],
});
const regions = ['ap-east-1', 'ap-southeast-1', 'eu-west-1', 'us-east-1'].map((r) => ({ value: r, label: r }));

type MockForm = { managed: boolean; mode: 'custom' | 'system'; items: FormItem[]; own: ConnectorBody; group: ConnectorBody };

const mockForms: Record<string, MockForm> = {
  image_analysis: {
    managed: true, mode: 'custom',
    items: [
      field('toggle', 'image_analysis_enabled', '启用'), field('text', 'image_analysis_ai_platform_username', '用户名'),
      field('secret', 'image_analysis_ai_platform_password', '密码'), field('text', 'image_analysis_ai_platform_usercase', 'Usercase'),
      field('select', 'image_analysis_model', '模型', { options: ['gpt-5.4', 'gpt-6-luna'].map((m) => ({ value: m, label: m })) }),
      { kind: 'note', label: '这个 AI Platform 账号只用于图片分析；模型提供方连接器用它自己的账号。' },
    ],
    own: { values: { image_analysis_enabled: true, image_analysis_ai_platform_username: 'demo', image_analysis_ai_platform_password: 'made-up-ai-platform-password', image_analysis_ai_platform_usercase: 'efp-demo', image_analysis_model: 'gpt-5.4' }, rows: {} },
    group: { values: {}, rows: {} },
  },
  jira: {
    managed: true, mode: 'custom', items: [field('toggle', 'jira_enabled', '启用'), instances('jira', 'Jira', 'https://yourcompany.atlassian.net')],
    own: { values: { jira_enabled: true }, rows: { jira: [{ key: { name: 'main', url: 'https://jira.demo.example' }, values: { enabled: true, name: 'main', url: 'https://jira.demo.example', username: 'demo@demo.example', token: 'made-up-jira-token' } }] } },
    group: { values: {}, rows: {} },
  },
  confluence: {
    managed: true, mode: 'system', items: [field('toggle', 'confluence_enabled', '启用'), instances('confluence', 'Confluence', 'https://yourcompany.atlassian.net/wiki')],
    own: { values: {}, rows: {} },
    group: { values: { confluence_enabled: true }, rows: { confluence: [{ key: { name: 'wiki', url: 'https://wiki.demo.example' }, values: { enabled: true, name: 'wiki', url: 'https://wiki.demo.example', username: '', token: 'made-up-confluence-token' } }] } },
  },
  aws: {
    managed: true, mode: 'custom',
    items: [
      field('toggle', 'aws_enabled', '启用'), field('text', 'aws_username', '用户名'), field('secret', 'aws_password', '密码'),
      field('select', 'aws_default_region', '默认区域', { options: [{ value: '', label: '不设置' }, ...regions] }),
      { kind: 'rows', name: 'aws_accounts', title: '账号', add: '+ 添加 AWS 账号', rows: [], fields: [
        field('toggle', 'enabled', '启用'), field('text', 'name', '账号名称，例如 cps-dev'), field('text', 'account_id', '12 位 AWS 账号 ID'),
        field('multiselect', 'regions', '区域', { options: regions }),
      ] },
      { kind: 'note', label: '通过私有端点访问的集群，每行一个；账号是上面某一行的名称。' },
      { kind: 'rows', name: 'aws_eks_clusters', title: 'EKS 集群', add: '+ 添加 EKS 集群', rows: [], fields: [
        field('toggle', 'enabled', '启用'), field('select', 'account', '账号', { options: [{ value: '', label: '选择账号' }], choices_from: 'aws_accounts' }),
        field('text', 'cluster', 'EKS 集群名称'),
      ] },
    ],
    own: { values: { aws_enabled: false, aws_username: '', aws_password: '', aws_default_region: '' }, rows: { aws_accounts: [], aws_eks_clusters: [] } },
    group: { values: {}, rows: {} },
  },
};

function describeMock(id: string): ConnectorForm {
  const f = mockForms[id];
  const shown = f.managed && f.mode === 'system' ? f.group : f.own;
  const editable = !f.managed || f.mode === 'custom';
  const hide = (fields: FormField[], values: Record<string, FormValue>) =>
    Object.fromEntries(Object.entries(values).map(([k, v]) => [k, !editable && fields.find((x) => x.name === k)?.kind === 'secret' ? '' : v]));
  const items = f.items.map((item): FormItem => {
    if (item.kind === 'rows') return { ...item, rows: (shown.rows[item.name] ?? []).map((r) => ({ key: r.key, values: hide(item.fields, r.values) })) };
    if (item.kind === 'note' || item.kind === 'heading') return item;
    return { ...item, value: hide([item], { [item.name]: shown.values[item.name] ?? '' })[item.name] };
  });
  const row = toolRows.find((c) => c.id === id);
  return { id, title: row?.title ?? id, about: '', mode: f.mode, managed: f.managed, editable, group: 'Demo team', defaults: f.managed, items };
}

function mockConnectorChanged(id: string) {
  const f = mockForms[id];
  const shown = f.mode === 'system' ? f.group : f.own;
  const configured = shown.values[`${id}_enabled`] === true;
  toolRows = toolRows.map((c) => (c.id !== id ? c : {
    ...c, source: f.mode === 'system' ? 'group' : 'member',
    state: configured ? (c.state === 'not_set_up' ? 'off' : c.state) : c.on ? c.state : 'not_set_up',
  }));
  emit('tools:status', toolsStatus());
}

async function mockDownload(id: string) {
  for (let step = 1; step <= 10; step++) {
    await sleep(220);
    toolRows = toolRows.map((c) => (c.id === id ? { ...c, progress: step / 10 } : c));
    emit('tools:status', toolsStatus());
  }
  toolRows = toolRows.map((c) => (c.id === id
    ? { ...c, state: 'ready', progress: 0, size: 0, tools: c.tools.map((x) => ({ ...x, installed: true })) } : c));
  emit('tools:status', toolsStatus());
}

// --- the app's own version ---

const offered = query.get('update');
let update: UpdateState = {
  version: appVersion, available: offered ? '0.28.0' : '', size: offered ? 16.4 * (1 << 20) : 0, required: offered === 'must',
  blocked: offered === 'manual' ? 'folder' : '', page: 'https://portal.demo.example/desktop/download', phase: '', progress: 0, error: '',
  checked: Math.floor(Date.now() / 1000),
};

function putUpdate(patch: Partial<UpdateState>) {
  update = { ...update, ...patch };
  emit('update:state', update);
}

const mock: Api = {
  async Environment() {
    const boot = query.get('boot');
    if (boot === 'fail') throw new Error('the settings file could not be read (mock)');
    if (boot) await sleep(Number(boot) || 0);
    return environment();
  },
  async UpdateState() { return update; },
  async CheckForUpdate() {
    await sleep(500);
    return update;
  },
  async InstallUpdate() {
    if (!update.available || update.blocked) throw 'there is no newer build of Spark to install';
    putUpdate({ phase: 'downloading', progress: 0, error: '' });
    for (let step = 1; step <= 20; step++) {
      await sleep(120);
      putUpdate({ progress: step / 20 });
    }
    putUpdate({ phase: 'installing' });
    await sleep(700);
    putUpdate({ phase: 'restarting' });
    // The real app closes here and the new build opens; the page stands for both.
    setTimeout(() => {
      appVersion = update.available;
      putUpdate({ version: appVersion, available: '', size: 0, required: false, phase: '', progress: 0 });
    }, 1200);
    return update;
  },
  async ToolsStatus() { return toolsStatus(); },
  async RefreshTools() {
    await sleep(400);
    return toolsStatus();
  },
  async PortalSignIn() {
    portalSigningIn = true;
    emit('tools:status', toolsStatus());
    await sleep(1600);
    if (!portalSigningIn) throw 'context canceled';
    portalSigningIn = false;
    portalSignedIn = true;
    return toolsStatus();
  },
  async PortalCancelSignIn() {
    portalSigningIn = false;
    return toolsStatus();
  },
  async PortalSignOut() {
    portalSignedIn = false;
    return toolsStatus();
  },
  async SetToolConnector(id, on) {
    const row = toolRows.find((c) => c.id === id);
    if (!row) throw `the EFP Portal lists no connector "${id}"`;
    if (on && row.state === 'not_set_up') throw `${row.title} is not set up on the EFP Portal yet`;
    const installed = row.tools.every((x) => x.installed);
    toolRows = toolRows.map((c) => (c.id === id ? { ...c, on, state: !on ? 'off' : installed ? 'ready' : 'downloading' } : c));
    if (on && !installed) void mockDownload(id);
    return toolsStatus();
  },
  async ConnectorForm(id) {
    await sleep(350);
    if (!portalSignedIn) throw 'sign in to the EFP Portal first';
    if (!mockForms[id]) throw 'this EFP Portal does not let Spark change this connector; change it on the Portal\'s Connectors page';
    return describeMock(id);
  },
  async SaveConnector(id, body) {
    await sleep(700);
    const f = mockForms[id];
    // The Portal's refusals reach the page in its own words.
    if (f.managed && f.mode === 'system') throw 'This connector follows your group\'s Default connectors. Choose Customize to edit it.';
    for (const [kind, cards] of Object.entries(body.rows)) {
      const at = cards.findIndex((c) => !String(c.values.name ?? '').trim());
      if (at >= 0) throw `${kind[0].toUpperCase()}${kind.slice(1)} instance ${at + 1} needs a name.`;
    }
    f.own = {
      values: { ...f.own.values, ...body.values },
      rows: { ...f.own.rows, ...Object.fromEntries(Object.entries(body.rows).map(([k, cards]) => [k, cards.map((c) => ({ key: { name: String(c.values.name ?? ''), url: String(c.values.url ?? '') }, values: c.values }))])) },
    };
    mockConnectorChanged(id);
    return { level: 'success', message: 'Saved.', connector: describeMock(id) };
  },
  async SetConnectorMode(id, mode) {
    await sleep(500);
    const f = mockForms[id];
    if (mode === 'custom' && Object.keys(f.own.values).length === 0) f.own = structuredClone(f.group);
    f.mode = mode;
    mockConnectorChanged(id);
    return { level: 'success', message: 'Done.', connector: describeMock(id) };
  },
  async SaveSettings(s) {
    if (s.lorPath && !/(\.exe|\/lor)$/i.test(s.lorPath)) throw `${s.lorPath} is not a file`;
    settings = { ...s };
    return environment();
  },
  async PickLor() { return lorAt; },
  async PickFolder(_title, start) { return `${start || 'C:\\workspace'}\\picked-project`; },
  async ListAgents() { return { agents, error: '' }; },
  async CreateCommand(name, workspace) { return `lor run opencode -w ${workspace} --name ${name}`; },
  async CreateAgent(name, workspace, kit) {
    const choice = checkKit(kit);
    await sleep(1800);
    if (/fail/.test(name)) throw 'lor run: exit status 1: this command needs an interactive terminal';
    const view: AgentView = { name, workspace, model: '', effort: '', kit: choice, managed: true, sandbox: 'running', state: 'stopped', detail: '', fields: {} };
    agents = [...agents, view];
    void startAgent(name);
    return view;
  },
  async CheckAgentKit(kit) {
    await sleep(150);
    try {
      checkKit(kit);
      return '';
    } catch (e) {
      return String(e);
    }
  },
  async AgentKit(name) {
    await sleep(200);
    return kitView(name);
  },
  async SetAgentKit(name, kit) {
    const choice = checkKit(kit);
    await sleep(900);
    const live = agents.find((a) => a.name === name)?.state === 'ready';
    agents = agents.map((a) => (a.name === name ? { ...a, kit: choice } : a));
    if (live) {
      // A connected agent starts again, so that its server reads the new set.
      setAgent(name, { state: 'stopped', detail: '' });
      void startAgent(name);
    }
    return kitView(name);
  },
  async AppList() {
    await sleep(350);
    return appList();
  },
  async AppIcon() {
    return '';
  },
  async AppOpen(appId) {
    await sleep(400);
    const card = appList().apps.find((a) => a.id === appId);
    if (!card) throw 'this app is no longer available to you on the EFP Portal';
    return openSample(card);
  },
  async AppOpenFolder(folder) {
    const d = drafts.find((x) => x.folder === folder);
    if (!d) return { ask: false, app: { ...sampleApps[0], id: '' }, session: '', url: '', allowed: [] };
    await sleep(300);
    const card: AppCard = {
      id: `folder:${d.folder}`, name: d.name, description: d.description, owner: '', mine: true, version: 'local', permissions: [], hasIcon: false,
      page: '', allowed: true, local: true, folder: d.folder,
    };
    return { ask: false, app: card, session: `s${++appSessions}`, url: `data:text/html;charset=utf-8,${encodeURIComponent(samplePage)}`, allowed: [] };
  },
  async AppAllow(appId) {
    allowedApps.add(appId);
  },
  async AppCall(_session, method, params) {
    await sleep(method === 'spark.connector.run' ? 700 : 60);
    try {
      return { result: appCall(method, JSON.parse(params) as Record<string, unknown>) };
    } catch (e) {
      return { error: e as { code: number; message: string } };
    }
  },
  async AppClose() {},
  async AppGrants(appId) {
    const card = sampleApps.find((a) => a.id === appId);
    return { allowed: allowedApps.has(appId), permissions: allowedApps.has(appId) ? card?.permissions ?? [] : [], folders: [] };
  },
  async AppForget(appId) {
    allowedApps.delete(appId);
  },
  async AppTry(_agent, folder) {
    const d = drafts.find((x) => x.folder === folder);
    if (!d) throw `${folder} is not inside the project folder`;
    await sleep(250);
    const card: AppCard = {
      id: `dev-${d.id}`, name: d.name, description: d.description, owner: 'this computer', mine: true, version: 'local',
      permissions: d.name === 'Release notes' ? ['connector:jira'] : [], hasIcon: false, page: '', allowed: true, local: true, folder: d.folder,
    };
    // A blob: page, whose short address reads in a stack trace as an app's own does.
    const url = URL.createObjectURL(new Blob([trialPage()], { type: 'text/html' }));
    return { ask: false, app: card, session: `s${++appSessions}`, url, allowed: card.permissions };
  },
  async AppFolderStamp() {
    return `stamp-${trialStamp}`;
  },
  async AppDevAnswer(id, result, problem) {
    const answer = trialAsks.get(id);
    trialAsks.delete(id);
    answer?.({ result: result ? JSON.parse(result) : null, problem });
  },
  async AppTrialPicture(_agent, box) {
    await sleep(200);
    const name = `app-marks-${Math.round(box.width)}x${Math.round(box.height)}.png`;
    pasted.set(`/workspace/uploads/${name}`, placeholderPicture('The app with its marks'));
    return { name, path: `/workspace/uploads/${name}` };
  },
  async AppDrafts() {
    return copy(drafts);
  },
  async AppNew(agent, name, description) {
    await sleep(400);
    const a = agents.find((x) => x.name === agent && x.managed);
    if (!a) throw `there is no assistant ${agent}`;
    if (!name.trim()) throw 'an app needs a name';
    let slug = slugOf(name);
    for (let n = 2; drafts.some((d) => d.agent === agent && d.path === `/workspace/apps/${slug}`); n++) slug = `${slugOf(name)}-${n}`;
    const d: AppDraft = {
      id: id('draft'), agent, folder: `${a.workspace}\\apps\\${slug}`, path: `/workspace/apps/${slug}`, name: name.trim(), description: description.trim(),
      problem: '', missing: false, repo: '', appId: '', created: Date.now(), published: 0,
    };
    drafts = [d, ...drafts];
    return copy(d);
  },
  async AppDraftForget(draftId) {
    drafts = drafts.filter((d) => d.id !== draftId);
  },
  async AppPublishReady() {
    await sleep(300);
    return publishReady();
  },
  async AppPublish(draftId, visibility) {
    return publishMock(draftId, visibility);
  },
  async AppMine() {
    return [...made.values()].map((m) => copy(m.app));
  },
  async AppManage(appId) {
    await sleep(300);
    return copy(managed(appId));
  },
  async AppSetVisibility(appId, visibility) {
    await sleep(400);
    const m = managed(appId);
    m.app.visibility = visibility;
    return copy(m.app);
  },
  async AppDeploy(appId) {
    return release(appId, 'deploy');
  },
  async AppRollBack(appId) {
    return release(appId, 'rollback');
  },
  async AppDelete(appId) {
    await sleep(500);
    managed(appId);
    made.delete(appId);
    const at = sampleApps.findIndex((a) => a.id === appId);
    if (at >= 0) sampleApps.splice(at, 1);
    drafts.forEach((d) => {
      if (d.appId === appId) {
        d.appId = '';
        d.published = 0;
      }
    });
  },
  async PortalTasks() {
    await sleep(350);
    return portalTasks();
  },
  async StarterSources() {
    await sleep(150);
    return portalSignedIn ? mockSources : [];
  },
  async StarterSuggestions(source, ask) {
    await sleep(query.get('lists') === 'slow' ? 2500 : 300);
    return mockList(source, ask);
  },
  async AdoptAgent(name, workspace) {
    await sleep(900);
    if (!/scratch/.test(workspace)) throw `${workspace} is not the project folder of sandbox ${name}`;
    agents = agents.map((a) => (a.name === name ? { ...a, managed: true, workspace } : a));
    void startAgent(name);
    return agents.find((a) => a.name === name)!;
  },
  async StartAgent(name) { void startAgent(name); },
  async StopAgent(name) { await sleep(400); setAgent(name, { state: 'stopped', detail: '', sandbox: 'stopped' }); },
  async RemoveAgent(name) { agents = agents.filter((a) => a.name !== name); },
  async SetAgentModel(name, model) { setChoice({ name, model }); },
  async SetAgentEffort(name, effort) { setChoice({ name, effort: effort.trim() }); },
  async ListSessions(agent) {
    const list = [...conversations(agent).values()].map((c) => c.session).sort((a, b) => b.updated - a.updated);
    return { sessions: list, live: agents.find((a) => a.name === agent)?.state === 'ready' };
  },
  async CreateSession(agent) {
    await sleep(400); // as long as the sandbox takes, so a second message can come in meanwhile
    const session: Session = { id: id('ses'), title: 'New session - ' + new Date().toISOString(), created: Date.now(), updated: Date.now() };
    conversations(agent).set(session.id, {
      session, messages: [], busy: false, stop: false, waiting: new Map(), permissions: [], asking: new Map(), questions: [],
    });
    return session;
  },
  async RenameSession(agent, sessionId, title) { find(agent, sessionId).session.title = title; },
  async DeleteSession(agent, sessionId) { conversations(agent).delete(sessionId); },
  async SearchChats(agent, q) {
    await sleep(90);
    const result: SearchResult = { agent, query: q, hits: [], pending: 0, fetching: false };
    const words = q.toLocaleLowerCase().split(/\s+/).filter(Boolean);
    if (!words.length) return result;
    const has = (text: string) => words.every((w) => text.toLocaleLowerCase().includes(w));
    const list = [...conversations(agent).values()].sort((a, b) => b.session.updated - a.session.updated);
    for (const c of list) {
      const hit: SearchHit = { sessionId: c.session.id, title: c.session.title, updated: c.session.updated, matches: 0 };
      if (notHere.has(c.session.id)) {
        result.pending++;
      } else {
        const at = c.session.revert ? c.messages.findIndex((m) => m.id === c.session.revert) : -1;
        for (const m of at >= 0 ? c.messages.slice(0, at) : c.messages) {
          const text = searchText(m);
          if (!text || !has(text)) continue;
          if (hit.matches === 0) Object.assign(hit, { messageId: m.id, role: m.role, snippet: snippetOf(text, words) });
          hit.matches++;
        }
      }
      if (hit.matches > 0 || has(/^New session - /.test(c.session.title) ? '' : c.session.title)) result.hits.push(hit);
    }
    // Connected, the missing ones are read in the background, as the Go side does.
    if (result.pending > 0 && agents.find((a) => a.name === agent)?.state === 'ready') {
      result.fetching = true;
      if (!reading.has(agent)) {
        reading.add(agent);
        setTimeout(() => {
          for (const c of conversations(agent).values()) notHere.delete(c.session.id);
          reading.delete(agent);
          emit('chat:indexed', { agent });
        }, 1800);
      }
    }
    return result;
  },
  async GetTranscript(agent, sessionId) {
    const c = find(agent, sessionId);
    if (agents.find((a) => a.name === agent)?.state === 'ready') notHere.delete(sessionId);
    return { ...transcript(agent, c), live: agents.find((a) => a.name === agent)?.state === 'ready' };
  },
  async SendMessage(agent, sessionId, text, model, effort) {
    if (agents.find((a) => a.name === agent)?.state !== 'ready') throw 'the assistant is not connected';
    const c = find(agent, sessionId);
    if (c.busy) {
      // As OpenCode does: the message is kept at once and joins the running turn.
      const user: Message = { id: id('msg'), sessionId, role: 'user', created: Date.now(), completed: 0, variant: effort || undefined, parts: userParts(text) };
      c.messages.push(user);
      emit('chat:message', { agent, sessionId, message: user, order: user.parts.map((p) => p.id) });
      c.steer = [...(c.steer ?? []), text];
      return;
    }
    void turn(agent, c, text, model, effort);
  },
  async Abort(agent, sessionId) {
    const c = find(agent, sessionId);
    c.stop = true;
    c.waiting.forEach((answer) => answer('reject'));
    c.waiting.clear();
    c.asking.forEach((answer) => answer(null));
    c.asking.clear();
  },
  async ReplyQuestion(agent, questionId, answers) {
    for (const c of conversations(agent).values()) {
      const answer = c.asking.get(questionId);
      if (answer) {
        c.asking.delete(questionId);
        answer(answers);
        return;
      }
    }
    throw 'this is no longer waiting for an answer';
  },
  async RejectQuestion(agent, questionId) {
    for (const c of conversations(agent).values()) {
      const answer = c.asking.get(questionId);
      if (answer) {
        c.asking.delete(questionId);
        answer(null);
        return;
      }
    }
    throw 'this is no longer waiting for an answer';
  },
  async ReplyPermission(agent, permissionId, response) {
    for (const c of conversations(agent).values()) {
      const answer = c.waiting.get(permissionId);
      if (answer) {
        c.waiting.delete(permissionId);
        c.permissions = c.permissions.filter((p) => p.id !== permissionId);
        emit('chat:permission-resolved', { agent, sessionId: c.session.id, id: permissionId });
        answer(response);
        return;
      }
    }
    throw 'this request is no longer waiting';
  },
  async ListModels() { return models; },
  async ListCommands() { return commands; },
  async McpStatus() {
    await sleep(300);
    return mcp;
  },
  async SetMcpEnabled(_agent, name, on) {
    await sleep(350);
    mcp = mcp.map((m) => (m.name === name ? { name, status: on ? 'connected' : 'disabled' } : m));
    return mcp;
  },
  async CompactSession(agent, sessionId, model) {
    const c = find(agent, sessionId);
    c.busy = true;
    emit('chat:status', { agent, sessionId, busy: true });
    await sleep(1600);
    c.messages.push({
      id: id('msg'), sessionId, role: 'assistant', created: Date.now(), completed: Date.now(), model: model || models.default,
      parts: [{ id: id('prt'), type: 'text', text: '## 到目前为止\n\n这是预览用的摘要：目标、已完成的工作和下一步会写在这里。' }],
    });
    c.busy = false;
    emit('chat:snapshot', transcript(agent, c));
    emit('chat:status', { agent, sessionId, busy: false });
  },
  async UndoSession(agent, sessionId) {
    const c = find(agent, sessionId);
    const end = c.session.revert ? c.messages.findIndex((m) => m.id === c.session.revert) : c.messages.length;
    const last = c.messages.slice(0, end).reverse().find((m) => m.role === 'user');
    if (!last) return '';
    c.session = { ...c.session, revert: last.id };
    emit('chat:session', { agent, session: c.session, removed: false });
    return last.parts.filter((p) => p.type === 'text').map((p) => p.text ?? '').join('\n');
  },
  async RedoSession(agent, sessionId) {
    const c = find(agent, sessionId);
    if (!c.session.revert) return false;
    const at = c.messages.findIndex((m) => m.id === c.session.revert);
    const next = c.messages.slice(at + 1).find((m) => m.role === 'user');
    c.session = { ...c.session, revert: next?.id };
    emit('chat:session', { agent, session: c.session, removed: false });
    return true;
  },
  async ForkSession(agent, sessionId, before) {
    const c = find(agent, sessionId);
    const session: Session = { id: id('ses'), title: `${c.session.title} (fork)`, created: Date.now(), updated: Date.now() };
    const upTo = before || c.session.revert;
    const end = upTo ? c.messages.findIndex((m) => m.id === upTo) : c.messages.length;
    conversations(agent).set(session.id, {
      session, messages: structuredClone(c.messages.slice(0, end)).map((m) => ({ ...m, sessionId: session.id })),
      busy: false, stop: false, waiting: new Map(), permissions: [], asking: new Map(), questions: [],
    });
    emit('chat:session', { agent, session, removed: false });
    return session;
  },
  async SaveText(name, text) {
    const link = document.createElement('a');
    link.href = URL.createObjectURL(new Blob([text], { type: 'text/markdown' }));
    link.download = name;
    link.click();
    URL.revokeObjectURL(link.href);
    return name;
  },
  async AttachFiles(): Promise<Attachment[]> { return [{ name: 'design-notes.pdf', path: '/workspace/uploads/design-notes.pdf' }]; },
  async AttachFolder(): Promise<Attachment[]> {
    await sleep(300);
    return [{ name: 'customer-specs', path: '/workspace/uploads/customer-specs/' }];
  },
  async AttachPaths(_agent, paths) {
    return paths.map((p) => {
      const name = p.split(/[\\/]/).pop() ?? p;
      return { name, path: `/workspace/uploads/${name}` };
    });
  },
  async AttachData(_agent, name, data) {
    await sleep(150);
    if (data.length > 25 * (1 << 20) * 1.4) throw 'what was pasted is larger than 25 MB; attach it as a file instead';
    const saved = name === 'image.png' ? `screenshot-${new Date().toISOString().slice(0, 19).replace(/\D/g, '')}.png` : name;
    const kind = pictureType(data);
    if (kind) pasted.set(`/workspace/uploads/${saved}`, `data:${kind};base64,${data}`);
    return { name: saved, path: `/workspace/uploads/${saved}` };
  },
  async ShareState(_agent, session) {
    await sleep(250);
    if (!portalSignedIn) throw 'sign in to the EFP Portal first';
    return shareOf(session);
  },
  async ShareSession(_agent, session, scope) {
    await sleep(700);
    if (!portalSignedIn) throw 'sign in to the EFP Portal first';
    const now = new Date().toISOString();
    const kept = shares.get(session);
    shares.set(session, { url: kept?.url ?? `https://portal.demo.example/share/${Math.random().toString(36).slice(2, 14)}`, scope, created: kept?.created ?? now, updated: now });
    return shareOf(session);
  },
  async SetShareScope(_agent, session, scope) {
    await sleep(300);
    const kept = shares.get(session);
    if (!kept) throw 'the EFP Portal answered 404: This conversation is not shared';
    kept.scope = scope;
    return shareOf(session);
  },
  async Unshare(_agent, session) {
    await sleep(300);
    shares.delete(session);
  },
  async ImageStamp(_agent, path) {
    return pasted.has(path) ? 'pasted' : 'demo';
  },
  async ReadImage(_agent, path) {
    await sleep(120);
    const kept = pasted.get(path);
    if (kept) return kept;
    if (!/^\/workspace\/.+\.(png|jpe?g|gif|webp|bmp)$/i.test(path)) throw 'that is not a picture that can be shown';
    return placeholderPicture(path.split('/').pop() ?? path);
  },
  async Attention() {
    attentions++;
    document.title = `(${attentions}) Spark`;
  },
  async RewindSession(agent, sessionId, messageId) {
    const c = find(agent, sessionId);
    const at = c.messages.findIndex((m) => m.id === messageId);
    if (at < 0 || c.messages[at].role !== 'user') throw 'no such message of yours in this conversation';
    if (c.busy) {
      c.stop = true;
      c.waiting.forEach((answer) => answer('reject'));
      c.asking.forEach((answer) => answer(null));
      while (c.busy) await sleep(50);
    }
    c.session = { ...c.session, revert: messageId };
    emit('chat:session', { agent, session: c.session, removed: false });
  },
  async PreviewFile(_agent, path) {
    await sleep(150);
    return demoPreviewFile(path);
  },
  async PreviewPage(kind, content) {
    return demoPreviewPage(kind, content);
  },
  async PreviewEnd(id) {
    endDemoPreview(id);
  },
  async PreviewStamp(_agent, path) {
    return demoStamp(path);
  },
  async OpenFile(_agent, path) {
    if (/\.(bat|exe|ps1|sh)$/i.test(path)) throw `${path.split('/').pop()} is not opened from Spark: show it in its folder and open it from there if you trust it`;
    console.info(`[mock] opened ${path} in its app`);
  },
  async RevealFile(_agent, path) {
    console.info(`[mock] showed ${path} in its folder`);
  },
  async OpenWorkspace() { /* nothing to open in a browser */ },
  async ProjectFiles(_agent, path) {
    await sleep(80);
    return demoFolder(path);
  },
  ...demoTerminals(emit),
  async OpenExternal(url) { window.open(url, '_blank', 'noreferrer'); },
  // A window of one conversation is a browser tab here, with a demo of its
  // own: it finds the conversation by its title.
  async OpenWindow(agent, sessionId) {
    const c = find(agent, sessionId);
    const open = windowsOpen.find((w) => w.target.agent === agent && w.target.session === sessionId && !w.tab.closed);
    if (open) {
      open.tab.focus();
      return;
    }
    const url = new URL(location.href);
    url.searchParams.set('window', agent);
    url.searchParams.set('title', c.session.title);
    const tab = window.open(url.toString(), '_blank');
    if (!tab) throw 'the browser did not open the window';
    windowsOpen.push({ target: { agent, session: sessionId }, tab });
    tellWindows();
  },
  ...demoBrowser(),
};

// The browser beside a conversation. Its page is a window of the app's own,
// laid over the tab; here a box of this page stands in for the page of the
// tab in use. A link of the stand-in opens a tab, as a page's new window does.
function demoBrowser(): Pick<Api, 'BrowserPlace' | 'BrowserState' | 'BrowserNavigate' | 'BrowserGo' | 'BrowserHold' | 'BrowserAnswer' | 'BrowserDialog'
  | 'BrowserNewTab' | 'BrowserSelectTab' | 'BrowserCloseTab' | 'BrowserClose' | 'BrowserOutside' | 'BrowserClear'> {
  type Page = { id: number; url: string; title: string; loading: boolean; dialog: BrowserState['dialog']; problem: string; history: string[]; at: number };
  type Kept = { tabs: Page[]; active: number; next: number; held: boolean; driving: boolean; ask: BrowserState['ask'] };
  const browsers = new Map<string, Kept>();
  let shown: { agent: string; box: BrowserBox } | null = null;
  const of = (agent: string) => {
    let b = browsers.get(agent);
    if (!b) browsers.set(agent, (b = { tabs: [], active: 0, next: 1, held: false, driving: false, ask: null }));
    return b;
  };
  const page = (url = ''): Page => ({ id: 0, url, title: '', loading: false, dialog: null, problem: '', history: url ? [url] : [], at: url ? 0 : -1 });
  const add = (b: Kept, after?: number, p = page()) => {
    if (b.tabs.length >= 8) throw '8 tabs are open, as many as the browser keeps: close one first';
    p.id = b.next++;
    const at = b.tabs.findIndex((x) => x.id === after);
    b.tabs.splice(at >= 0 ? at + 1 : b.tabs.length, 0, p);
    if (!b.active) b.active = p.id;
    return p;
  };
  const inUse = (b: Kept) => b.tabs.find((x) => x.id === b.active);
  const view = (agent: string): BrowserState => {
    const b = of(agent);
    const p = inUse(b);
    return {
      agent, active: b.active, held: b.held, driving: b.driving, ask: b.ask,
      tabs: b.tabs.map((x) => ({ id: x.id, title: x.title, url: x.url, loading: x.loading, asking: !!x.dialog })),
      open: !!p?.history.length, url: p?.url ?? '', title: p?.title ?? '', loading: !!p?.loading,
      canBack: !!p && p.at > 0, canForward: !!p && p.at < p.history.length - 1, dialog: p?.dialog ?? null, problem: p?.problem ?? '',
    };
  };
  const draw = () => {
    let el = document.getElementById('demo-browser-page');
    const p = shown ? inUse(of(shown.agent)) : undefined;
    if (!shown || !p?.history.length) {
      el?.remove();
      return;
    }
    if (!el) {
      el = document.createElement('div');
      el.id = 'demo-browser-page';
      el.style.cssText = 'position:fixed;z-index:5;background:#fff;color:#222;font:14px system-ui;padding:24px;overflow:hidden;box-sizing:border-box;';
      document.body.append(el);
    }
    const { box, agent } = shown;
    Object.assign(el.style, { left: `${box.x}px`, top: `${box.y}px`, width: `${box.width}px`, height: `${box.height}px` });
    el.innerHTML = '';
    const h = document.createElement('h2');
    h.textContent = p.title;
    const u = document.createElement('p');
    u.textContent = `${p.url} (a stand-in for the page)`;
    const a = document.createElement('a');
    a.href = '#';
    a.textContent = 'Open the docs in a new window';
    a.dataset.demo = 'popup';
    a.onclick = (e) => {
      e.preventDefault();
      const b = of(agent);
      try {
        const opened = add(b, p.id);
        b.active = opened.id;
        void go(agent, opened, `https://docs.example.com/${opened.id}`);
      } catch (why) {
        console.info(`[mock] ${why}`);
      }
    };
    el.append(h, u, a);
  };
  const tell = (agent: string) => {
    emit('browser:state', view(agent));
    draw();
  };
  const go = async (agent: string, p: Page, url: string, push = true) => {
    if (push) {
      p.history = [...p.history.slice(0, p.at + 1), url];
      p.at = p.history.length - 1;
    }
    Object.assign(p, { url, title: '', loading: true, problem: '' });
    tell(agent);
    await sleep(400);
    p.loading = false;
    p.title = new URL(url).hostname;
    tell(agent);
  };
  // ?browser=ask opens a page with the assistant waiting for an OK; ?browser=dialog, with the page asking;
  // ?browser=tabs, three tabs, one of which asks.
  const demo = query.get('browser');
  if ((demo === 'ask' || demo === 'dialog' || demo === 'tabs') && agents[0]) {
    const b = of(agents[0].name);
    const p = add(b, undefined, { ...page('https://mail.example.com/compose'), title: 'New message' });
    b.driving = demo === 'ask';
    if (demo === 'ask') b.ask = { id: 'ask1', action: 'click [12] button "Send"', site: 'mail.example.com', why: 'it submits a form', tab: p.id };
    if (demo === 'dialog') p.dialog = { kind: 'prompt', message: 'Name the new folder', default: 'Untitled' };
    if (demo === 'tabs') {
      add(b, undefined, { ...page('https://docs.example.com/guide/getting-started'), title: 'Getting started with the example service' });
      add(b, undefined, { ...page('https://jira.example.com/browse/EFP-42'), title: 'EFP-42 Retry the upload', dialog: { kind: 'leave', message: '', default: '' } });
    }
  }
  return {
    async BrowserPlace(agent, box) {
      shown = box ? { agent, box } : null;
      draw();
    },
    async BrowserState(agent) {
      return view(agent);
    },
    async BrowserNavigate(agent, address) {
      if (settings.noBrowser) throw 'the browser is switched off in Settings';
      const url = /^[a-z]+:/i.test(address) ? address : `https://${address}`;
      if (!/^https?:/i.test(url)) throw "Spark's browser opens web pages only";
      const b = of(agent);
      void go(agent, inUse(b) ?? add(b), url);
    },
    async BrowserGo(agent, how) {
      const p = inUse(of(agent));
      if (!p) return;
      if (how === 'back' && p.at > 0) void go(agent, p, p.history[--p.at], false);
      if (how === 'forward' && p.at < p.history.length - 1) void go(agent, p, p.history[++p.at], false);
      if (how === 'reload' && p.history.length) void go(agent, p, p.url, false);
      if (how === 'stop') {
        p.loading = false;
        tell(agent);
      }
    },
    async BrowserHold(agent, held) {
      of(agent).held = held;
      tell(agent);
    },
    async BrowserAnswer(agent, askId, choice) {
      const b = of(agent);
      if (b.ask?.id !== askId) return;
      b.ask = null;
      b.driving = false;
      tell(agent);
      console.info(`[mock] the member answered ${choice}`);
    },
    async BrowserDialog(agent, accept, text) {
      const p = inUse(of(agent));
      if (p) p.dialog = null;
      tell(agent);
      console.info(`[mock] the page's question: ${accept ? `OK ${text}` : 'cancelled'}`);
    },
    async BrowserNewTab(agent) {
      if (settings.noBrowser) throw 'the browser is switched off in Settings';
      const b = of(agent);
      b.active = add(b, b.active).id;
      tell(agent);
    },
    async BrowserSelectTab(agent, id) {
      const b = of(agent);
      if (b.tabs.some((x) => x.id === id)) b.active = id;
      tell(agent);
    },
    async BrowserCloseTab(agent, id) {
      const b = of(agent);
      const at = b.tabs.findIndex((x) => x.id === id);
      if (at < 0) return;
      b.tabs.splice(at, 1);
      if (!b.tabs.length) browsers.delete(agent);
      else if (b.active === id) b.active = b.tabs[Math.min(at, b.tabs.length - 1)].id;
      tell(agent);
    },
    async BrowserClose(agent) {
      browsers.delete(agent);
      tell(agent);
    },
    async BrowserOutside(agent) {
      const url = inUse(of(agent))?.url;
      if (url) window.open(url, '_blank', 'noreferrer');
    },
    async BrowserClear() {
      for (const agent of [...browsers.keys()]) {
        browsers.delete(agent);
        tell(agent);
      }
    },
  };
}

// A model or thinking level picked is told to every page, as the app's main
// process tells the main window and the windows of one conversation. Here the
// windows are browser tabs, each with a demo of its own, so a picked choice
// also goes to the other tabs.
const choices = typeof BroadcastChannel === 'undefined' ? null : new BroadcastChannel('efp-demo-agent-choice');

function keepChoice(c: AgentChoice) {
  agents = agents.map((a) => (a.name === c.name ? {
    ...a, ...(c.model !== undefined ? { model: c.model } : {}), ...(c.effort !== undefined ? { effort: c.effort } : {}),
  } : a));
  emit('agent:choice', c);
}

function setChoice(c: AgentChoice) {
  keepChoice(c);
  choices?.postMessage(c);
}

if (choices) choices.onmessage = (e: MessageEvent<AgentChoice>) => keepChoice(e.data);

const windowsOpen: Array<{ target: WindowTarget; tab: Window }> = [];

function tellWindows() {
  emit('windows:changed', { open: windowsOpen.map((w) => w.target) });
}

setInterval(() => {
  const before = windowsOpen.length;
  for (let i = windowsOpen.length - 1; i >= 0; i--) if (windowsOpen[i].tab.closed) windowsOpen.splice(i, 1);
  if (windowsOpen.length !== before) tellWindows();
}, 1000);

let attentions = 0;

// Conversations shared on the demo's Portal, by their id.
const shares = new Map<string, { url: string; scope: ShareScope; created: string; updated: string }>();

function shareOf(session: string): ShareState {
  const kept = shares.get(session);
  return { shared: !!kept, ...kept, messages: kept ? 6 : undefined, groupName: 'Demo team', anyoneEnabled: query.get('anyone') !== 'off' };
}

// Pictures pasted in the demo, by their path; any other picture is drawn.
const pasted = new Map<string, string>();

function pictureType(base64: string): string {
  if (base64.startsWith('iVBOR')) return 'image/png';
  if (base64.startsWith('/9j/')) return 'image/jpeg';
  if (base64.startsWith('R0lG')) return 'image/gif';
  if (base64.startsWith('UklGR')) return 'image/webp';
  return '';
}

function placeholderPicture(name: string): string {
  const canvas = document.createElement('canvas');
  canvas.width = 960;
  canvas.height = 600;
  const g = canvas.getContext('2d')!;
  const fill = g.createLinearGradient(0, 0, 960, 600);
  fill.addColorStop(0, '#dfe8f3');
  fill.addColorStop(1, '#f4efe6');
  g.fillStyle = fill;
  g.fillRect(0, 0, 960, 600);
  g.strokeStyle = '#9aa7b6';
  g.lineWidth = 6;
  g.beginPath();
  g.moveTo(80, 480);
  [[240, 360], [400, 400], [560, 220], [720, 280], [880, 120]].forEach(([x, y]) => g.lineTo(x, y));
  g.stroke();
  g.fillStyle = '#212121';
  g.font = '600 34px system-ui, sans-serif';
  g.fillText(name, 80, 90);
  return canvas.toDataURL('image/png');
}

export function installMock() {
  const single = query.get('window');
  const opened = async (): Promise<WindowTarget> => ({
    agent: single ?? '',
    session: [...conversations(single ?? '').values()].find((c) => c.session.title === query.get('title'))?.session.id ?? '',
  });
  const call = (method: string, args: unknown[]) => (mock as unknown as Record<string, (...a: unknown[]) => Promise<unknown>>)[method](...args);
  Object.assign(window, {
    go: { desktop: { App: mock, ...(single ? { Window: { Opened: opened, Shows: async () => undefined, Call: call } } : {}) } },
    runtime: {
      EventsOn(event: string, handler: Handler) {
        let set = handlers.get(event);
        if (!set) handlers.set(event, (set = new Set()));
        set.add(handler);
        return () => set.delete(handler);
      },
      // A browser gives no paths: the names stand in for them.
      OnFileDrop(callback: (x: number, y: number, paths: string[]) => void) {
        window.addEventListener('dragover', (e) => e.preventDefault());
        window.addEventListener('drop', (e) => {
          e.preventDefault();
          const files = [...(e.dataTransfer?.files ?? [])];
          if (files.length) callback(e.clientX, e.clientY, files.map((f) => `C:\\Users\\me\\Desktop\\${f.name}`));
        });
      },
    },
  });
}
