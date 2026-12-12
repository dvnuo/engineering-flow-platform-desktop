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
// splash (?boot=fail: the start fails), ?main=1 starts with the first
// assistant as the main one (ask it to hand something over). An app being made is tried beside its
// assistant's conversation with Spark's real helper in it; window.mockAppDev(op,
// args) asks of it what the assistant's efp app would, and window.mockAppTouch()
// stands for a change of its files.
//
// This file keeps the stand-in's state and the methods that change it; the
// other files of this folder hold the parts that change none of it. kit.ts
// and browser.ts read some of it (agents, settings, portalSignedIn) when
// called, never as they load: this file imports them before its state exists.

import type {
  AgentChoice, AgentView, Api, AppCard, AppDraft, AppList, AppOpening, AppRelease, AppTask, AppVisibility, Attachment,
  CardTest, ConnectorForm, ConnectorProposal, Environment, Errand, ErrandMark, FormField, FormItem, FormRows, FormValue, MainView, ManagedApp, ManagedView, McpServer, Message, Note, Part,
  Permission, Published, PublishReady, PublishStep, QuestionRequest, SearchHit, SearchResult, Session,
  Settings, ShareScope, ShareState, ToolConnector, ToolsStatus, Transcript, UpdateState, WindowTarget,
} from '../api';
import { demoFolder, demoPicture, demoPreviewFile, demoPreviewPage, demoStamp, endDemoPreview, writeDemoPlan, writeDemoReport } from './files';
import { demoTerminals } from './terminal';
import { isMac } from '../platform';
import { demoBrowser } from './browser';
import { demoProxy } from './proxy';
import { demoMobile } from './mobile';
import { demoSchedules, proposeInDemo, scheduledCall } from './schedules';
import { emit, handlers, id, lorAt, none, query, sleep, type Handler } from './core';
import { demoDiagnostics, withLog } from './diagnostics';
import { mockForms } from './forms';
import { splitPastes } from '../pastedText';
import { splitQuotes } from '../quotes';
import { checkTitle, newName, sameName, shownName, trimSpace } from '../names';
import { assistantTypes, checkKit, kitStatus, kitView, mockList, mockSources } from './kit';
import { samplePage, trialPage } from './pages';

export let settings: Settings = {
  lorPath: query.get('lor') === 'missing' ? '' : lorAt,
  demo: false, language: query.get('lang') ?? '', theme: query.get('theme') ?? '',
  portalUrl: '', noBrowser: false, noPhones: false, startAtSignIn: false, onClose: '',
};

let appVersion = '0.31.1';

const environment = (): Environment => ({
  version: appVersion, settings, portalDefault: query.get('portal') === 'none' ? '' : 'https://portal.demo.example', lorPath: settings.demo ? 'demo' : settings.lorPath,
  lorVersion: settings.lorPath || settings.demo ? 'lor 0.28.0 (mock)' : '', lorError: settings.lorPath || settings.demo ? '' : 'lor was not found',
  workspaceRoot: settings.demo ? (isMac ? '/Users/me/Library/Application Support/Spark/demo/workspace' : 'C:\\Users\\me\\AppData\\Roaming\\Spark\\demo\\workspace')
    : isMac ? '/Users/me/workspace' : 'C:\\workspace',
  browser: query.get('browser') !== 'none', signIn: true,
});

const notMain = { main: false, mainSession: '' };

export let agents: AgentView[] = query.get('empty') ? [] : [
  { name: 'opencode-lor-work', title: '', workspace: 'C:\\workspace\\lor-work', model: '', effort: '', kit: { kind: 'folder', folder: 'C:\\workspace\\team-kit' }, managed: true, sandbox: 'running', state: 'stopped', detail: '', fields: {}, ...notMain, main: query.get('main') === '1' },
  { name: 'opencode-billing-service', title: '', workspace: 'C:\\workspace\\billing-service', model: '', effort: '', kit: none, managed: true, sandbox: 'stopped', state: 'stopped', detail: '', fields: {}, ...notMain },
  { name: 'scratch-sandbox', title: '', workspace: '', model: '', effort: '', kit: none, managed: false, sandbox: 'stopped', state: 'stopped', detail: '', fields: { workspace: 'C:\\workspace\\scratch' }, ...notMain },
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
  // A month of a nightly check's conversations: a list long enough to fold, and to show only part of.
  for (let n = 8; n < 38; n++) {
    const on = new Date(Date.now() - n * day);
    make('opencode-lor-work', `夜间构建检查 ${on.getMonth() + 1}月${on.getDate()}日`, n * day, '看一下昨晚的构建结果。', n % 6 ? '全部通过。' : '有 **1 个**测试失败：`TestRetryBackoff` 超时。');
  }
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
  // Schedules were set up from this one (mock/schedules.ts): one on, one paused, and a watch that replied here, waiting
  // five times and then done; it ended before the member's last message.
  {
    const sid = id('ses');
    const base = Date.now() - 2 * day;
    const minute = 60_000;
    const messages: Message[] = [];
    const say = (at: number, words: string, answer: string, mark?: { id: string; run: string; name: string }) => {
      messages.push({ id: id('msg'), sessionId: sid, role: 'user', created: at, completed: 0, parts: [{ id: id('prt'), type: 'text', text: words, ...(mark ? { schedule: mark } : {}) }] });
      messages.push({
        id: id('msg'), sessionId: sid, role: 'assistant', created: at + 2000, completed: at + 9000, model: 'google-vertex/gemini-3.7-flash', tokens: 1800,
        context: 16000 + messages.length * 900, parts: [{ id: id('prt'), type: 'text', text: answer }],
      });
    };
    say(base, 'Watch release-build #490 and tell me when it is done. Also remind me each Monday to write the release notes, and add a daily smoke check on staging, paused until the freeze ends.',
      'I proposed three schedules: a watch on build #490, the Monday reminder and the smoke check. Confirm them on their cards.');
    const mark = { id: 'sch_490', run: 'run_490', name: 'release-build #490' };
    const stamp = new Date(base + 5 * minute + 8 * 3600_000).toISOString().slice(0, 16).replace('T', ' ');
    const day3 = new Date(base + 5 * minute).toLocaleDateString('en-US', { weekday: 'short', timeZone: 'Asia/Hong_Kong' });
    const prompt = `Check whether build #490 of release-build has finished.\n\n(Sent by the schedule “release-build #490”, ${stamp} ${day3}, Hong Kong time.)` +
      '\n\n---\nSpark asks this again every 10 minutes, in this conversation, until you say it is over. Each time, check it now; do not wait or loop inside one reply. ' +
      'End your reply with one line: `[DONE]` and one sentence on the result once it is over (whatever the result, or if you cannot check it at all), or `[WAITING]` and one sentence on where it stands.';
    const again = 'Check it again now, and end with the `[DONE]` or `[WAITING]` line as before.';
    const stages = ['is compiling', 'is compiling', 'is running the unit tests', 'is running the unit tests', 'is running the integration tests'];
    stages.forEach((stage, k) => say(base + (5 + k * 10) * minute, k ? again : prompt, `Build #490 ${stage}.\n\n[WAITING] Build #490 ${stage}.`, mark));
    say(base + 55 * minute, again, 'Build #490 passed: 1,212 tests, 0 failures.\n\n[DONE] Build #490 passed.', mark);
    say(base + 70 * minute, 'Good. Draft the release notes from the merged PRs.', 'Here is a first draft, grouped by area.');
    conversations('opencode-lor-work').set(sid, {
      session: { id: sid, title: 'Release 4.2 follow-ups', created: base, updated: base + 70 * minute }, messages, busy: false, stop: false,
      waiting: new Map(), permissions: [], asking: new Map(), questions: [],
    });
  }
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

/** What Spark sends with a message of its own, by the message's text: what it is called, what it says, and the errand it tells of. */
const carriedWith = new Map<string, { title?: string; text?: string; errand?: ErrandMark }>();

/**
 * A user's message as it comes back: a skill goes with what was typed, in a
 * part of its own (as Spark sends it); another command's message is its
 * whole template with the words put in (as OpenCode runs it).
 */
function userParts(text: string): Part[] {
  // A message of Spark's own carries what goes with it in a part the conversation folds away.
  const carried = carriedWith.get(text);
  if (carried) {
    const shown: Part = { id: id('prt'), type: 'text', text, errand: carried.errand };
    return carried.text ? [shown, { id: id('prt'), type: 'note', title: carried.title, text: carried.text }] : [shown];
  }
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

// --- the main assistant: one conversation, and what it hands to the others ---

let errands: Errand[] = [];

/** An errand's conversation: what is allowed there is allowed once, as Spark marks it. */
const ofErrand = (agent: string, session: string) => errands.some((e) => e.agent === agent && e.session === session) || undefined;
let notes: Note[] = [];

/** What looks like a credential is no note, as in Spark itself. */
const secretLike = (text: string) => /\b(sk|pk)[-_][A-Za-z0-9_-]{16,}|gh[pousr]_[A-Za-z0-9]{20,}|(password|api[ _-]?key|token|密码|密碼)\s*(is|=|:|是)\s*\S*\d\S*/i.test(text);

function keepNote(text: string, by: Note['by']): Note {
  const clean = text.replace(/\s+/g, ' ').trim();
  if (!clean) throw 'the note is empty';
  if (secretLike(clean)) throw 'that looks like a password or a key, and a note is no place for one. Nothing was kept.';
  const note: Note = { id: Math.random().toString(16).slice(2, 6).padEnd(4, '0'), text: clean, made: new Date().toISOString(), by };
  notes = [...notes, note];
  emit('notes:changed', notes);
  return note;
}

const mainView = (): MainView => {
  const main = agents.find((a) => a.main);
  return { name: main?.name ?? '', session: main?.mainSession ?? '' };
};

function newConversation(agent: string, title: string): Conversation {
  const session: Session = { id: id('ses'), title, created: Date.now(), updated: Date.now() };
  const c: Conversation = { session, messages: [], busy: false, stop: false, waiting: new Map(), permissions: [], asking: new Map(), questions: [] };
  conversations(agent).set(session.id, c);
  return c;
}

/** The main assistant's one conversation, made when there is none; it is called after the assistant, as the member calls it. */
function mainConversation(agent: string): Conversation {
  const known = conversations(agent).get(agents.find((a) => a.name === agent)?.mainSession ?? '');
  if (known) return known;
  const c = newConversation(agent, shownName(agents.find((a) => a.name === agent) ?? { name: agent }));
  agents = agents.map((a) => (a.name === agent ? { ...a, mainSession: c.session.id } : a));
  emit('chat:session', { agent, session: c.session, removed: false });
  emit('main:changed', mainView());
  return c;
}

/**
 * Hands a piece of work to another assistant, as efp assistant send does: a
 * conversation of that assistant's, whose reply Spark sends into the main
 * assistant's conversation when the turn has ended.
 */
function handOver(main: string, to: string, title: string, brief: string): Errand {
  const now = new Date().toISOString();
  const errand: Errand = { id: Math.random().toString(16).slice(2, 8).padEnd(6, '0'), from: main, agent: to, session: '', title, started: now, sent: now, turns: 1, state: 'starting', told: false };
  const put = (patch: Partial<Errand>) => {
    errands = errands.map((e) => (e.id === errand.id ? { ...e, ...patch } : e));
    emit('errands:changed', errands);
  };
  errands = [errand, ...errands];
  put({});
  void (async () => {
    void startAgent(to);
    for (let i = 0; i < 100 && agents.find((a) => a.name === to)?.state !== 'ready'; i++) await sleep(200);
    if (agents.find((a) => a.name === to)?.state !== 'ready') {
      put({ state: 'failed', error: `${to} could not be started`, ended: new Date().toISOString(), told: true });
      return;
    }
    const c = newConversation(to, `${main} · ${title}`);
    emit('chat:session', { agent: to, session: c.session, removed: false });
    put({ session: c.session.id, state: 'working' });
    // An errand whose assistant asks the member something waits, as Spark's own watch finds it.
    const watch = setInterval(() => {
      const waits = c.permissions.length > 0 || c.questions.length > 0;
      const now = errands.find((e) => e.id === errand.id)?.state;
      if (waits && now === 'working') put({ state: 'waiting' });
      else if (!waits && now === 'waiting') put({ state: 'working' });
    }, 300);
    await turn(to, c, `${brief}\n\n(Sent by the member's main assistant “${main}”.)`, '');
    clearInterval(watch);
    const reply = c.messages.filter((m) => m.role === 'assistant').flatMap((m) => m.parts).filter((p) => p.type === 'text').map((p) => p.text ?? '').join('\n').trim();
    put({ state: c.stop ? 'stopped' : 'done', ended: new Date().toISOString(), told: true });
    const lead = agents.find((a) => a.name === main && a.main);
    if (!lead || lead.state !== 'ready') return;
    // One line of what came of it; what the assistant said goes folded under it.
    const told = `Errand ${errand.id} “${title}” ${c.stop ? `was stopped before ${to} had finished.` : `is done: ${to} has replied.`}\n\n(Sent by Spark for the assistant “${to}”.)`;
    const mark: ErrandMark = { id: errand.id, agent: to, title, state: c.stop ? 'stopped' : 'done' };
    carriedWith.set(told, reply ? { title: `What ${to} replied`, text: reply, errand: mark } : { errand: mark });
    void mock.SendMessage(main, mainConversation(main).session.id, told, '', '', '');
  })();
  return errand;
}

async function turn(agent: string, c: Conversation, text: string, model: string, effort = '', mode: 'plan' | 'build' = 'build') {
  const sessionId = c.session.id;
  c.busy = true;
  c.stop = false;
  dropReverted(agent, c);
  const first = c.messages.length === 0;
  const variant = effort || undefined; // OpenCode records the level on both messages
  const user: Message = { id: id('msg'), sessionId, role: 'user', agent: mode, created: Date.now(), completed: 0, variant, parts: userParts(text) };
  c.messages.push(user);
  emit('chat:message', { agent, sessionId, message: user, order: user.parts.map((p) => p.id) });
  emit('chat:status', { agent, sessionId, busy: true });

  const newReply = (): Message => ({ id: id('msg'), sessionId, role: 'assistant', agent: mode, created: Date.now(), completed: 0, model: model || models.default, variant, parts: [] });
  let reply = newReply();
  c.messages.push(reply);
  const push = (changed: Part[]) =>
    emit('chat:message', { agent, sessionId, message: { ...reply, parts: changed }, order: reply.parts.map((p) => p.id) });
  push([]);
  if (mode === 'plan') {
    const planPath = `/workspace/.opencode/plans/${sessionId}.md`;
    const planText = `# Implementation Plan\n\n## 1. Context & Scope\nInspect the relevant code paths, contracts, and tests before modifying behavior.\n\n## 2. Proposed Changes\n- Update the mode selector and synchronize session state with OpenCode.\n- Render and edit the generated plan in the side panel.\n\n## 3. Verification\n1. Run unit and type checks.\n2. Verify the end-to-end flow in the desktop window.\n`;
    writeDemoPlan(sessionId, planPath, planText);
    reply.parts = [
      { id: id('prt'), type: 'tool', tool: 'write', status: 'completed', title: 'Write plan', summary: planPath, input: JSON.stringify({ filePath: planPath }) },
      { id: id('prt'), type: 'text', text: planText },
    ];
    reply.completed = Date.now();
    push(reply.parts);
    c.busy = false;
    emit('chat:status', { agent, sessionId, busy: false });
    return;
  }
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
  const zh = /[一-鿿]/.test(text);
  const lead = agents.find((a) => a.name === agent)?.main === true;
  if (lead && /\(Sent by Spark for the assistant/.test(text)) {
    // What an errand came to, sent by Spark: the main assistant tells the member.
    const who = /assistant “([^”]+)”\.\)/.exec(text)?.[1] ?? '';
    await stream('text', `**${who}** 做完了交办的工作，它的回复折叠在上面那条消息下面。它的对话里有完整的过程，需要的文件可以用 \`efp assistant fetch\` 取回。`);
  } else if (lead && /^(请|請)?(记住|記住|以后|以後)|^(please )?remember\b|^from now on\b/i.test(text.trim())) {
    // Something to keep: efp memory writes the note, and Spark shows it under the main assistant.
    const wish = text.trim().replace(/^(请|請)?(记住|記住)[：:，,\s]*/, '').replace(/^(please )?remember( that)?[:,\s]*/i, '');
    try {
      const note = keepNote(wish, 'assistant');
      await tool('bash', `efp memory add "${wish}"`, `Kept as note ${note.id}: ${note.text}\nTell the member what you kept. They see their notes in Spark, under the main assistant.\n`);
      if (!c.stop) await stream('text', zh ? `记下了：「${note.text}」它在左边“替你记着的”里，随时可以忘掉。` : `Kept: “${note.text}” It is on the left under “Kept for you”, where you can forget it any time.`);
    } catch (e) {
      await tool('bash', `efp memory add "${wish}"`, `efp memory: ${String(e)}\n`);
      if (!c.stop) await stream('text', zh ? '这看起来像密码或密钥，我没有记下：笔记每一轮都会给模型看。请把它放到连接器的设置里。' : 'That looks like a password or a key, so I kept nothing: a note is shown to the model on every turn. A connector’s settings are the place for it.');
    }
  } else if (lead && /交给|交給|交办|交辦|委派|hand (it|this|that) (over|to)|hand over|delegate/i.test(text)) {
    // Work for another assistant: efp assistant hands it over and returns at once.
    const others = agents.filter((a) => a.managed && !a.main);
    await stream('reasoning', zh ? '这件事交给别的助手做：先看有哪些助手，再用 efp assistant send 交办，不等它。' : 'This goes to another assistant: see who there is, then hand it over with efp assistant send, without waiting.');
    await tool('bash', 'efp assistant list', others.length
      ? others.map((a) => `${a.name}${a.title ? ` (the member calls it “${a.title}”)` : ''}  ${a.state === 'ready' ? 'connected' : 'stopped (Spark starts it for an errand)'}\n    project: ${a.workspace}`).join('\n') + '\n'
      : 'The member has no other assistant.\n');
    if (c.stop) {
      // stopped meanwhile
    } else if (others.length === 0) {
      await stream('text', zh ? '现在没有其他助手可以交办。可以先在“助手”里新建一个。' : 'There is no other assistant to hand this to. Add one under Assistants first.');
    } else {
      // "Each" of them gets it, one errand each; otherwise the first.
      const every = /每个|每個|各个|各個|\b(each|every|all)\b/i.test(text);
      const title = text.replace(/\s+/g, ' ').slice(0, 40);
      const handed: string[] = [];
      for (const other of every ? others : others.slice(0, 1)) {
        const errand = handOver(agent, other.name, title, text);
        handed.push(`**${other.name}**（${errand.id}）`);
        await tool('bash', `efp assistant send ${other.name} "${title}"`,
          `Handed to ${other.name} as errand ${errand.id} "${title}". Spark sends its reply into your conversation when the work is done: do not wait for it, poll it or sleep.\n`);
      }
      if (!c.stop) {
        await stream('text', zh
          ? `我把这件事交给了 ${handed.join('、')}。它们做完后，结果会回到这个对话里。`
          : `I handed this to ${handed.join(', ')}. The results come back into this conversation when they are done.`);
      }
    }
  } else if (lead && /jira/i.test(text) && /\brename\b.*\bto\s+\S|\bswitch\b.*\boff\b/i.test(text)) {
    // A card renamed or switched off: what a saved change makes of the card is what its line tests.
    const name = /\bto\s+([\w.-]+)/i.exec(text)?.[1] ?? '';
    const card = String(mockForms.jira?.own.rows.jira?.[0]?.values.name ?? 'main');
    const proposed = proposeJiraInDemo(agent, sessionId, '', name ? { name } : { off: true });
    await tool('bash', `efp connector propose jira --card ${card} ${name ? `name=${name}` : 'enabled=false'}`,
      `Proposed (${proposed?.id ?? ''}): Jira: in the card ${card}, ${name ? `Name from "${card}" to "${name}"` : 'Enabled from on to off'}.\n`
      + 'Nothing has changed: the member saves it on the card Spark shows in this conversation, or turns it down there. Tell them that in one sentence; do not propose it again.\n');
    if (!c.stop) await stream('text', name ? `I proposed renaming the Jira card ${card} to ${name}. Save it on the card below.` : `I proposed switching the Jira card ${card} off. Save it on the card below.`);
  } else if (lead && /jira/i.test(text) && /(https?:\/\/[^\s，。)）]+)|token|令牌/i.test(text)) {
    // A change to a connector: efp connector proposes it, and the member saves it on the card under this turn.
    // A token the member wrote is in no command: its field is asked for, and they type it on the card.
    const address = (/https?:\/\/[^\s，。)）]+/.exec(text)?.[0] ?? '').replace(/[.,;:]+$/, '');
    await stream('reasoning', zh ? '这是改连接器的设置：先看它现在是什么，再用 efp connector propose 提议，成员在卡片上保存。令牌不能写进命令。' : 'This changes a connector: look at how it is set, then propose with efp connector, which the member saves on its card. A token is never part of a command.');
    const card = String(mockForms.jira?.own.rows.jira?.[0]?.values.name ?? 'main');
    await tool('bash', 'efp connector show jira', `Jira (jira): ready; the member's own settings\n  jira_enabled = true  (Enabled)\n  cards (Instance), 1:\n    card ${card}\n      url = ${String(mockForms.jira?.own.rows.jira?.[0]?.values.url ?? '')}  (URL)\n      token: a credential, stored  (API token)\n`);
    const proposed = proposeJiraInDemo(agent, sessionId, address);
    await tool('bash', address ? `efp connector propose jira --card ${card} url=${address}` : `efp connector propose jira --card ${card} --ask token`,
      `Proposed (${proposed?.id ?? ''}): Jira: in the card ${card}, ${address ? `URL to "${address}"` : 'a new API token that the member types'}.\n`
      + 'Nothing has changed: the member saves it on the card Spark shows in this conversation, or turns it down there. Tell them that in one sentence; do not propose it again.\n');
    if (!c.stop) {
      await stream('text', address
        ? (zh ? `我提议把 Jira（${card}）的地址改成 ${address}。还没有改：请在下面的卡片上保存。已保存的令牌会用于新地址。` : `I proposed changing the address of Jira (${card}) to ${address}. Nothing has changed yet: save it on the card below. The stored token would be used with the new address.`)
        : (zh ? `我提议给 Jira（${card}）换一个新的 API Token。请在下面的卡片上输入并保存：令牌不要写在对话里，写在这里的会留在对话记录中。` : `I proposed a new API token for Jira (${card}). Type it on the card below and save: a token does not belong in the conversation, where what is written stays in its record.`));
    }
  } else if (/每天|每日|every (morning|day)/i.test(text) && !/由定时任务|由定時任務|sent by the schedule/i.test(text)) {
    // Something to do every day: efp schedule proposes it, and the card under this turn confirms it.
    await stream('reasoning', zh ? '这是定时要做的事：用 efp schedule 提议，成员确认后才开始。不能用 crontab。' : 'This is for a schedule: propose it with efp schedule, which starts once the member confirms. Not crontab.');
    const prompt = zh
      ? '汇总昨天 Confluence 和 Jira 上与我有关的更新：新建和更新的页面、分配给我的和我关注的工单，按重要程度列出。'
      : "Sum up yesterday's Confluence and Jira updates that concern me: pages created and changed, tickets assigned to me or that I watch, most important first.";
    const name = zh ? '每日 Confluence 和 Jira 汇总' : 'Daily Confluence and Jira sum-up';
    const proposed = proposeInDemo?.(agent, sessionId, prompt, name, { kind: 'firstuse', at: '08:00', days: [1, 2, 3, 4, 5] });
    await tool('bash', `efp schedule add "${prompt}" --when "first-use from 08:00 weekdays" --name "${name}"`,
      `Proposed schedule ${proposed?.id ?? ''} "${name}": Monday to Friday, the first time the member is at the computer from 08:00 (Hong Kong time); each run replies in this conversation.\n`
      + 'It does nothing until the member confirms it on the card Spark shows in this conversation. Tell them that in one sentence; do not add it again.\n');
    if (!c.stop) {
      await stream('text', zh
        ? '我提议了一个定时任务：工作日每天早上 8 点后你第一次用电脑时，在这个对话里汇总昨天的 Confluence 和 Jira。请在下面的卡片上确认，它才会开始。'
        : "I proposed a schedule: on weekdays, the first time you are at the computer after 08:00, I sum up yesterday's Confluence and Jira here. Confirm it on the card below and it starts.");
    }
  } else if (/copilot.*(截图|screenshot)|(截图|screenshot).*copilot/i.test(text)) {
    // GitHub Copilot turning down a conversation that holds a picture (internal/chat/pictures.go).
    await tool('read', 'shots/now.png', 'Image read successfully');
    reply.error = 'Vision has been disabled for your enterprise, organization or user.';
    emit('chat:error', { agent, sessionId, message: reply.error });
  } else if (/模拟错误|simulate error/i.test(text)) {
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
  } else if (!lead && /old builds|旧构建|舊構建/i.test(text)) {
    // An errand that writes what it found, takes a few steps, then asks the member two things at once:
    // a question and a permission, both answered from the main assistant's conversation.
    await stream('text', 'I read the release checklist and listed the build folders. build/2026-10 and build/2026-11 are older than the last release; before I touch them, two things need your word.');
    await tool('read', 'docs/RELEASE.md', '# Release checklist\n');
    await tool('bash', 'ls build', '2026-10\n2026-11\n2026-12\n');
    await tool('glob', 'build/**/manifest.json', 'build/2026-12/manifest.json\n');
    const request: QuestionRequest = {
      id: id('que'), sessionId,
      questions: [{
        text: 'Keep a copy of the old builds before they go?', header: 'Old builds', custom: true,
        options: [{ label: 'Archive them', description: 'Zip them into archive/ first' }, { label: 'Delete them', description: 'Nothing is kept' }],
      }],
    };
    const permission: Permission = {
      id: id('per'), sessionId, tool: 'bash', title: 'bash', patterns: ['rm -rf build/2026-10 build/2026-11'], detail: 'rm -rf build/2026-10 build/2026-11',
      once: ofErrand(agent, sessionId),
    };
    const part: Part = { id: id('prt'), type: 'tool', tool: 'question', status: 'running', summary: request.questions[0].text };
    reply.parts.push(part);
    push([part]);
    const answered = new Promise<string[][] | null>((resolve) => {
      c.questions.push(request);
      c.asking.set(request.id, resolve);
      emit('chat:question', { agent, sessionId, question: request });
    });
    const allowed = new Promise<boolean>((resolve) => {
      c.permissions.push(permission);
      c.waiting.set(permission.id, (answer) => resolve(answer !== 'reject'));
      emit('chat:permission', { agent, sessionId, permission });
    });
    const answers = await answered;
    c.questions = c.questions.filter((q) => q.id !== request.id);
    emit('chat:question-resolved', { agent, sessionId, id: request.id });
    part.status = answers ? 'completed' : 'error';
    part.output = answers ? `"${request.questions[0].text}"="${answers[0].join(', ')}"` : 'The user dismissed this question';
    push([part]);
    const removed = await allowed;
    if (!c.stop) await stream('text', removed ? `Done: ${answers ? answers[0].join(', ') : 'no answer'}; the old builds are gone.` : 'I left the old builds as they are.');
  } else if (/push|commit|提交|推送/i.test(text)) {
    await stream('reasoning', '推送会改动远端仓库，按策略要先问用户。');
    await tool('bash', 'git status --short', ' M src/server.go\n M src/server_test.go\n');
    const allowed = await tool('bash', 'git push origin HEAD', 'To github.example.com:demo/project.git\n   3f2a1c9..8d4e7b0  HEAD -> feature/demo\n', () =>
      new Promise<boolean>((resolve) => {
        const permission: Permission = {
          id: id('per'), sessionId, tool: 'bash', title: 'bash', patterns: ['git push origin HEAD'], detail: 'git push origin HEAD',
          once: ofErrand(agent, sessionId),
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
          detail: '/workspace/src/config.go', diff, once: ofErrand(agent, sessionId),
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
  if (first && /^New session - /.test(c.session.title)) {
    c.session = { ...c.session, title: (splitQuotes(splitPastes(text).text).text || text).slice(0, 36), updated: Date.now() };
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

// How each connector is tried on this computer, as the app's tools say it.
const tested: Record<string, string> = {
  jira: 'jira', confluence: 'confluence', jenkins: 'jenkins', nexus: 'nexus', splunk: 'splunk', pgsql: 'pgsql',
  image_analysis: 'whole', github: 'whole', heet: 'whole', browserstack: 'whole', aws: 'aws_accounts',
};

const toolRow = (id: string, title: string, about: string, source: string, state: string, tools: string[], size: number): ToolConnector => ({
  id, title, about, source, on: state === 'ready', state, progress: 0, error: '', size: state === 'ready' ? 0 : size, test: tested[id] ?? '',
  tools: tools.map((name) => ({ name, command: name === 'aws' ? 'efp aws' : name, about: '', size: size / tools.length, installed: state === 'ready' })),
});

let toolRows: ToolConnector[] = [
  toolRow('image_analysis', 'Image analysis', 'Screenshots, photos and diagrams, read through AI Platform', 'member', 'off', ['inspect-image'], 11.4 * (1 << 20)),
  toolRow('jira', 'Jira', 'Issues and projects', 'member', 'ready', ['jira'], 14.2 * (1 << 20)),
  toolRow('confluence', 'Confluence', 'Pages and spaces', 'group', 'off', ['confluence'], 13.8 * (1 << 20)),
  toolRow('github', 'GitHub', 'Repositories, issues and pull requests', 'member', 'off', ['gh'], 14.5 * (1 << 20)),
  toolRow('jenkins', 'Jenkins', 'Jobs, builds and logs', 'platform', 'off', ['jenkins'], 13.1 * (1 << 20)),
  toolRow('heet', 'HEET', 'HEET requests', 'member', 'off', ['heet'], 12.6 * (1 << 20)),
  // Its settings switch on the phones of this computer too.
  { ...toolRow('browserstack', 'BrowserStack', 'Real mobile devices for app tests', 'member', 'off', ['mobile-auto'], 19.7 * (1 << 20)), localDevices: true },
  toolRow('nexus', 'Nexus', 'Components and artifacts', '', 'not_set_up', ['nexus'], 12.9 * (1 << 20)),
  toolRow('splunk', 'Splunk', 'Log searches', '', 'not_set_up', ['splunk'], 14 * (1 << 20)),
  toolRow('pgsql', 'PostgreSQL', 'Database queries', '', 'not_set_up', ['pgsql'], 15.3 * (1 << 20)),
  toolRow('aws', 'AWS', 'Accounts and EKS clusters', 'member', 'off', ['aws-auth', 'aws', 'kubectl'], 96 * (1 << 20)),
];
export let portalSignedIn = query.get('portal') === 'in';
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
/** The tasks a sample app declares for schedules, as an efp-app.json's "scheduled". */
const sampleTasks: Record<string, AppTask[]> = {
  'app-1': [{ id: 'daily-note', name: 'Write the daily note', description: 'Keeps a dated note in the app\'s storage.' }],
};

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

let appSessions = 0;
let mockAppTabs = 0;

// --- an app being made, tried beside its assistant's conversation (trial.ts) ---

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
    case 'spark.device.phones': return { phones: [
      { serial: 'demo-phone', model: 'Demo phone', state: 'device', platform: 'android', canScreenshot: true, canRemove: true },
      { serial: 'demo-harmony', model: 'Demo HarmonyOS phone', state: 'device', platform: 'harmony', canScreenshot: true, canRemove: true },
      { serial: 'demo-iphone', model: 'Demo iPhone', state: 'device', platform: 'ios', canScreenshot: false, canRemove: false },
    ] };
    case 'spark.device.media':
      return { files: [{ path: '/sdcard/DCIM/Screenshots/Screenshot_1.png', name: 'Screenshot_1.png', size: 2048, modified: utc(minutesAgo(3)), kind: 'picture' }] };
    case 'spark.device.pull':
      return { files: ((params.paths as string[]) ?? []).map((p) => ({ path: p, name: p.split('/').pop(), size: 2048, skipped: false })) };
    case 'spark.device.remove': return { removed: ((params.paths as string[]) ?? []).length };
    case 'spark.device.screenshot': return { name: String(params.path), size: 2048 };
    case 'spark.model.ask': return { answer: '{"covered":["The sign-in page shows"],"missing":[]}', model: 'demo-vision' };
    case 'spark.browser.open': {
      const tab = { tab: ++mockAppTabs, profile: String(params.profile || params.aws || 'shared'), loading: false, window: false,
        url: params.aws ? 'https://ap-east-1.console.aws.amazon.com/ec2/home?region=ap-east-1#Instances:' : String(params.url),
        title: params.aws ? 'Instances | EC2 | ap-east-1' : 'Demo page' };
      return tab;
    }
    case 'spark.browser.tabs': return { tabs: [] };
    case 'spark.browser.wait': return { found: true };
    case 'spark.browser.shot': return { name: String(params.path), size: 2048 };
    case 'spark.browser.reload': return { tab: Number(params.tab) || 1, profile: 'shared', url: 'https://example.com/', title: 'Demo page', loading: false, window: false };
    case 'spark.browser.window': case 'spark.browser.close': return {};
    case 'spark.browser.command': return { output: `Did: efp browser ${((params.args as string[]) ?? []).join(' ')}` };
    case 'spark.assistant.list': return { assistants: [{ id: 'opencode-lor-work', name: shownName(agents[0] ?? { name: 'opencode-lor-work' }), connected: true }] };
    case 'spark.assistant.start': return { assistant: String(params.assistant), conversation: `ses_app_${++appSessions}` };
    case 'spark.assistant.reply': return { busy: false, waiting: false, text: 'The refresh waits on instance i-0abc: its health check fails.' };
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

// --- a connector's settings, changed from the app: the forms the Portal lays out ---

// The changes the main assistant proposed (efp connector propose): each waits
// for the member on its card in the main conversation.
let proposals: ConnectorProposal[] = [];

/**
 * A change to the first Jira card, as the main assistant proposes one: a new
 * address, a new token to type, a new name, or the card switched off.
 */
function proposeJiraInDemo(agent: string, session: string, address: string, change: { name?: string; off?: boolean } = {}): ConnectorProposal | null {
  const card = mockForms.jira?.own.rows.jira?.[0];
  if (!card) return null;
  const name = String(card.values.name ?? '');
  const p: ConnectorProposal = {
    id: id('c'), agent, session, connector: 'jira', title: 'Jira', made: new Date().toISOString(), list: 'jira', card: name,
    state: 'proposed', test: 'jira', usable: true,
  };
  if (change.name) {
    p.fields = [{ name: 'name', label: 'Name', kind: 'text', was: name, to: change.name }];
  } else if (change.off) {
    p.fields = [{ name: 'enabled', label: 'Enabled', kind: 'toggle', was: 'on', to: 'off' }];
  } else if (address) {
    p.fields = [{ name: 'url', label: 'URL', kind: 'text', was: String(card.values.url ?? ''), to: address }];
    p.keepsSecret = String(card.values.token ?? '').trim() !== '';
  } else {
    p.asks = [{ name: 'token', label: 'API Token', kind: 'secret', was: '', to: '', stored: String(card.values.token ?? '').trim() !== '' }];
  }
  // As Go reads it from the form: the card after the change is on and has its address.
  const url = p.fields?.find((f) => f.name === 'url')?.to ?? String(card.values.url ?? '');
  p.usable = !change.off && url.trim() !== '';
  proposals = [...proposals.filter((o) => !(o.state === 'proposed' && o.connector === 'jira' && o.card === name)), p];
  emit('connectors:proposals', proposals);
  return p;
}

function describeMock(id: string): ConnectorForm {
  const f = mockForms[id];
  const shown = f.managed && f.mode === 'system' ? f.group : f.own;
  const editable = !f.managed || f.mode === 'custom';
  // As the Portal: a credential is never sent; set says whether one is stored.
  const secret = (fields: FormField[], name: string) => fields.find((x) => x.name === name)?.kind === 'secret';
  const hide = (fields: FormField[], values: Record<string, FormValue>) =>
    Object.fromEntries(Object.entries(values).map(([k, v]) => [k, secret(fields, k) ? '' : v]));
  const setOf = (fields: FormField[], values: Record<string, FormValue>) =>
    Object.fromEntries(fields.filter((x) => x.kind === 'secret').map((x) => [x.name, String(values[x.name] ?? '').trim() !== '']));
  const items = f.items.map((item): FormItem => {
    if (item.kind === 'rows') return { ...item, rows: (shown.rows[item.name] ?? []).map((r) => ({ key: r.key, values: hide(item.fields, r.values), set: setOf(item.fields, r.values) })) };
    if (item.kind === 'note' || item.kind === 'heading') return item;
    const value = shown.values[item.name] ?? '';
    if (item.kind === 'secret') return { ...item, value: '', set: String(value).trim() !== '' };
    return { ...item, value };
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

/** A card's Test in the stand-in, as the connector's tool answers it. */
async function testInDemo(id: string, instance: string): Promise<CardTest> {
  await sleep(900);
  const row = toolRows.find((c) => c.id === id);
  if (!row?.test || !mockForms[id]) throw `Spark has no test for ${id}`;
  if (row.state !== 'ready') throw `${id} is switched off. The member can switch the ${row.title} connector on in Spark, under Connectors`;
  // The tool reads the saved cards, the switched-off ones left out, as the Portal hands them over.
  const f = mockForms[id];
  if (row.test === 'whole') {
    if (instance) throw `${id} is tested as a whole: it has no cards`;
    const password = Object.entries(f.own.values).find(([name]) => /password|token|key/.test(name))?.[1];
    return String(password ?? '').trim() ? { ok: true } : { ok: false, message: `${row.title} needs its credentials.`, hint: 'Set them above and save.' };
  }
  if (id === 'aws') {
    // As aws-auth: it signs in to the account, and AWS says which role that is.
    const account = (f.own.rows.aws_accounts ?? []).find((c) => c.values.enabled !== false && String(c.values.name ?? '').trim() === instance.trim());
    if (!account) return { ok: false, message: `No AWS account is named ${instance}.`, hint: 'Run aws-auth account list --json.' };
    if (!/^\d{12}$/.test(String(account.values.account_id ?? ''))) return { ok: false, message: 'The sign-in page offered no role for this account.', hint: 'Check the account id and the role on this card.' };
    return { ok: true, who: `arn:aws:sts::${account.values.account_id}:assumed-role/${account.values.role || 'ADFS-ReadOnly'}/demo.member` };
  }
  const card = ((f.mode === 'system' ? f.group : f.own).rows[id] ?? [])
    .find((c) => c.values.enabled !== false && String(c.values.url ?? '').trim() && String(c.values.name ?? '').trim() === instance.trim());
  if (!card) return { ok: false, message: `No ${id} instance is named ${instance}.`, hint: `Run ${id} auth list --json to see the instances.` };
  if (/fail/i.test(String(card.values.url)) || !String(card.values.token ?? '').trim()) {
    return { ok: false, message: `${row.title} answered 401 Unauthorized: the credentials were refused.`, hint: 'Check the API token and the email on this card.' };
  }
  return { ok: true, who: 'Demo Member' };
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
    // A blank credential keeps what is stored, as one left out; clear empties it.
    const fields = f.items.filter((x): x is FormField => x.kind !== 'rows' && x.kind !== 'note' && x.kind !== 'heading');
    const keep = (layout: FormField[], given: Record<string, FormValue>, stored: Record<string, FormValue>, clear: string[] = []) => {
      const out = { ...given };
      for (const x of layout.filter((x) => x.kind === 'secret')) out[x.name] = clear.includes(x.name) ? '' : out[x.name] ? out[x.name] : stored[x.name] ?? '';
      return out;
    };
    f.own = {
      values: keep(fields, { ...f.own.values, ...body.values }, f.own.values, body.clear),
      rows: {
        ...f.own.rows,
        ...Object.fromEntries(Object.entries(body.rows).map(([k, cards]) => {
          const layout = (f.items.find((x) => x.kind === 'rows' && x.name === k) as FormRows | undefined)?.fields ?? [];
          return [k, cards.map((c) => {
            const was = (f.own.rows[k] ?? []).find((r) => Object.entries(c.key).length > 0 && Object.entries(c.key).every(([n, v]) => r.key[n] === v));
            return { key: { name: String(c.values.name ?? ''), url: String(c.values.url ?? '') }, values: keep(layout, c.values, was?.values ?? {}, c.clear) };
          })];
        })),
      },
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
  async ListConnectorProposals() { return proposals; },
  async SaveConnectorProposal(proposal, typed) {
    await sleep(700);
    const p = proposals.find((o) => o.id === proposal);
    if (!p || p.state !== 'proposed') throw 'proposal_answered: that proposal is answered already, or gone';
    const f = mockForms[p.connector];
    const card = (f?.own.rows[p.list ?? ''] ?? []).find((c) => String(c.values.name ?? '') === p.card);
    if (!f || !card) throw `the card ${p.card} is no longer there: the proposal is out of date`;
    for (const x of p.fields ?? []) card.values[x.name] = x.kind === 'toggle' ? x.to === 'on' : x.to;
    // What the member typed on the card: kept by the Portal, and nowhere in the proposal.
    for (const x of p.asks ?? []) if ((typed[x.name] ?? '').trim()) card.values[x.name] = typed[x.name];
    card.key = { name: String(card.values.name ?? ''), url: String(card.values.url ?? '') };
    mockConnectorChanged(p.connector);
    const saved: ConnectorProposal = { ...p, state: 'saved', message: 'Saved.', level: 'success', ended: new Date().toISOString() };
    proposals = proposals.map((o) => (o.id === proposal ? saved : o));
    emit('connectors:proposals', proposals);
    return saved;
  },
  async DeclineConnectorProposal(proposal) {
    proposals = proposals.map((o) => (o.id === proposal && o.state === 'proposed' ? { ...o, state: 'declined', ended: new Date().toISOString() } : o));
    emit('connectors:proposals', proposals);
  },
  async TestConnectorCard(id, instance) {
    // A test that failed has a log, which Copy details copies (diagnostics.ts).
    const row = toolRows.find((c) => c.id === id);
    const tool = id === 'aws' ? 'aws-auth' : row?.tools[0]?.name ?? id;
    const args = row?.test === 'whole' ? ['--json', 'auth', 'test']
      : id === 'aws' ? ['login', `--account=${instance}`, '--json'] : [`--instance=${instance}`, '--json', 'auth', 'test'];
    return withLog(id, row?.title ?? id, tool, args, await testInDemo(id, instance));
  },
  async SaveSettings(s) {
    if (s.lorPath && !/(\.exe|\/lor)$/i.test(s.lorPath)) throw `${s.lorPath} is not a file`;
    settings = { ...s, onClose: s.onClose === 'background' || s.onClose === 'quit' ? s.onClose : '' };
    return environment();
  },
  async CloseAsked() { return true; },
  async CloseChoice(choice, remember) {
    if ((choice === 'background' || choice === 'quit') && remember) settings = { ...settings, onClose: choice };
    // A browser has no window to hide or end: the console says what the app would do.
    if (choice) console.info(`[mock] closing the window: ${choice}`);
    return environment();
  },
  async PickLor() { return lorAt; },
  async PickFolder(_title, start) {
    // ?pick=outside picks a folder outside the projects folder.
    if (query.get('pick') === 'outside') return isMac ? '/Users/me/Documents/elsewhere' : 'D:\\elsewhere';
    const sep = start.includes('/') ? '/' : '\\';
    return `${start || 'C:\\workspace'}${sep}picked-project`;
  },
  async ListAgents() { return { agents, error: '' }; },
  async CreateCommand(name, workspace) {
    // As the Go side: the name the last Create made for the folder, else one made now.
    return `lor run opencode -w ${workspace} --name ${name || lastMade.get(workspace) || nameForFolder(workspace)}`;
  },
  async CreateAgent(name, workspace, title, kit) {
    const choice = checkKit(kit);
    // As the Go side: a name made of the folder's when none is given (with a number when an assistant, a display name
    // it has or had, or a sandbox has it), and the folder's name shown when it differs and nothing has it.
    const folder = trimSpace(workspace.replace(/[\\/]+$/, '').split(/[\\/]/).pop() ?? '');
    const made = !name.trim();
    name = made ? nameForFolder(workspace) : name.trim();
    if (agents.some((a) => a.managed && a.name === name)) throw `an assistant named "${name}" already exists`;
    const shownAs = agents.find((a) => a.managed && a.title && sameName(a.title, name));
    if (shownAs) throw `another assistant is shown as "${shownAs.title}"; rename that one first, or choose another name`;
    const checked = checkTitle(agents, name, title);
    if ('error' in checked) throw checked.error;
    let shown = checked.title;
    if (!shown && made && folder && folder !== name && !agents.some((a) => (a.titles ?? []).some((x) => sameName(x, folder)))) {
      const auto = checkTitle(agents, name, folder);
      if ('title' in auto) shown = auto.title;
    }
    if (made) lastMade.set(workspace, name);
    await sleep(1800);
    if (/fail/.test(name)) throw 'lor run: exit status 1: this command needs an interactive terminal';
    lastMade.delete(workspace);
    const view: AgentView = { name, title: shown, workspace, model: '', effort: '', kit: choice, managed: true, sandbox: 'running', state: 'stopped', detail: '', fields: {}, ...notMain };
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
  async AppCall(session, method, params) {
    await sleep(method === 'spark.connector.run' ? 700 : 60);
    const own = scheduledCall(session, method, JSON.parse(params) as Record<string, unknown>);
    if (own !== undefined) return { result: own };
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
    // As the Go side: not a sandbox named as another assistant is shown.
    const shownAs = agents.find((a) => a.managed && a.name !== name && a.title && sameName(a.title, name));
    if (shownAs) throw `another assistant is shown as "${shownAs.title}"; rename that one first, or choose another name`;
    agents = agents.map((a) => (a.name === name ? { ...a, managed: true, workspace } : a));
    void startAgent(name);
    return agents.find((a) => a.name === name)!;
  },
  async StartAgent(name) { void startAgent(name); },
  async StopAgent(name) { await sleep(400); setAgent(name, { state: 'stopped', detail: '', sandbox: 'stopped' }); },
  async RemoveAgent(name) {
    const was = agents.find((a) => a.name === name)?.main;
    agents = agents.filter((a) => a.name !== name);
    if (was) emit('main:changed', mainView());
  },
  async SetMainAssistant(name, session) {
    await sleep(200);
    if (name && !agents.some((a) => a.name === name && a.managed)) throw `no assistant named "${name}"`;
    if (name && agents.find((a) => a.name === name)?.main) return mainView();
    const known = name && session && conversations(name).has(session) ? session : '';
    agents = agents.map((a) => ({ ...a, main: !!name && a.name === name, mainSession: a.name === name ? known : '' }));
    emit('main:changed', mainView());
    return mainView();
  },
  async ListErrands() { return errands; },
  async ListNotes() { return notes; },
  async AddNote(text) { return keepNote(text, 'member'); },
  async ForgetNote(id) {
    if (!notes.some((n) => n.id === id)) throw 'that note is no longer there';
    notes = notes.filter((n) => n.id !== id);
    emit('notes:changed', notes);
  },
  async SetAgentModel(name, model) { setChoice({ name, model }); },
  async SetAgentEffort(name, effort) { setChoice({ name, effort: effort.trim() }); },
  async SetAgentTitle(name, title) {
    await sleep(200);
    const agent = agents.find((a) => a.name === name && a.managed);
    if (!agent) throw `no assistant named "${name}"`;
    // As the Go side: checked against the assistants and the sandboxes Spark does not manage; the last five kept.
    const checked = checkTitle(agents, name, title);
    if ('error' in checked) throw checked.error;
    if (checked.title !== agent.title) {
      const titles = formerTitles(agent.title, checked.title, agent.titles ?? []);
      agents = agents.map((a) => (a.name === name ? { ...a, titles } : a));
    }
    setChoice({ name, title: checked.title });
    return agents.find((a) => a.name === name)!;
  },
  async ListSessions(agent) {
    const lead = agents.find((a) => a.name === agent);
    const list = [...conversations(agent).values()].map((c) => c.session).sort((a, b) => b.updated - a.updated)
      .filter((x) => !lead?.main || x.id === lead.mainSession); // the main assistant lists its one conversation
    return { sessions: list, live: lead?.state === 'ready' };
  },
  async CreateSession(agent) {
    await sleep(400); // as long as the sandbox takes, so a second message can come in meanwhile
    if (agents.find((a) => a.name === agent)?.main) return mainConversation(agent).session; // never a second one
    return newConversation(agent, 'New session - ' + new Date().toISOString()).session;
  },
  async RenameSession(agent, sessionId, title) { find(agent, sessionId).session.title = title; },
  async DeleteSession(agent, sessionId) {
    if (agents.find((a) => a.name === agent)?.mainSession === sessionId) throw 'the main assistant has one conversation, which is not deleted';
    conversations(agent).delete(sessionId);
  },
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
  async SendMessage(agent, sessionId, text, model, effort, level = '') {
    if (agents.find((a) => a.name === agent)?.state !== 'ready') throw 'the assistant is not connected';
    const c = find(agent, sessionId);
    if (level && c.session.level !== level) {
      c.session = { ...c.session, level };
      emit('chat:session', { agent, session: c.session, removed: false });
    }
    const mode = (c.session.level ?? 'auto') === 'plan' ? 'plan' : 'build';
    if (c.busy) {
      // As OpenCode does: the message is kept at once and joins the running turn.
      const user: Message = { id: id('msg'), sessionId, role: 'user', agent: mode, created: Date.now(), completed: 0, variant: effort || undefined, parts: userParts(text) };
      c.messages.push(user);
      emit('chat:message', { agent, sessionId, message: user, order: user.parts.map((p) => p.id) });
      c.steer = [...(c.steer ?? []), text];
      return;
    }
    void turn(agent, c, text, model, effort, mode);
  },
  async SetLevel(agent, sessionId, level) {
    if (!['plan', 'ask', 'edits', 'auto', 'bypass'].includes(level)) throw `unknown permission level "${level}"`;
    const c = find(agent, sessionId);
    c.session = { ...c.session, level };
    emit('chat:session', { agent, session: c.session, removed: false });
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
  // The main assistant's default is the larger model, as the demo mode names it (demoMainModel).
  async ListModels(agent) {
    return agents.find((a) => a.name === agent)?.main
      ? { ...models, default: 'google-vertex/gemini-3.7-pro', platform: models.default }
      : models;
  },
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
    if (agents.find((a) => a.name === agent)?.main) throw 'the main assistant has one conversation: it cannot be copied into another';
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
  async SavePlan(_agent, sessionId, path, content) {
    return writeDemoPlan(sessionId, path, content);
  },
  async OpenFile(_agent, path) {
    if (/\.(bat|exe|ps1|sh)$/i.test(path)) throw `${path.split('/').pop()} is not opened from Spark: show it in its folder and open it from there if you trust it`;
    console.info(`[mock] opened ${path} in its app`);
  },
  async RevealFile(_agent, path) {
    console.info(`[mock] showed ${path} in its folder`);
  },
  async SaveFileCopy(_agent, path) {
    demoPreviewFile(path); // one that is not there says so
    console.info(`[mock] saved a copy of ${path}`);
    return `C:\\Users\\you\\Downloads\\${path.split('/').pop()}`;
  },
  async SaveData(name, data) {
    if (!/\.(png|jpe?g|gif|webp|bmp|svg|html|md|txt|csv|mmd)$/i.test(name)) throw `Spark does not save a "${name.slice(name.lastIndexOf('.'))}" file from the page`;
    console.info(`[mock] saved ${name}, ${Math.round((data.length * 3) / 4)} bytes`);
    (window as unknown as { __saved?: { name: string; data: string } }).__saved = { name, data };
    return `C:\\Users\\you\\Downloads\\${name}`;
  },
  async CopyFile(_agent, path) {
    demoPreviewFile(path);
    console.info(`[mock] put ${path} on the clipboard as a file`);
  },
  async CopyText(text) {
    console.info(`[mock] put ${text.length} characters on the clipboard`);
    (window as unknown as { __copiedText?: string }).__copiedText = text;
  },
  async CopyPicture(data) {
    console.info(`[mock] put a picture of ${Math.round((data.length * 3) / 4)} bytes on the clipboard`);
    (window as unknown as { __copiedPicture?: string }).__copiedPicture = data;
  },
  async LocalPath(_agent, path) {
    return `C:\\Projects\\demo${path.replace(/^\/workspace/, '').replace(/\//g, '\\')}`;
  },
  async PictureData(_agent, path) {
    return demoPicture(path);
  },
  async OpenWorkspace() { /* nothing to open in a browser */ },
  async ProjectFiles(_agent, path) {
    await sleep(80);
    return demoFolder(path);
  },
  ...demoTerminals(emit),
  ...demoDiagnostics(),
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
  // An address of a connector that is switched on, as the Go side offers one to try.
  ...demoProxy(() => (portalSignedIn && toolRows.some((c) => c.id === 'jira' && c.on) ? 'https://jira.demo.example' : '')),
  ...demoMobile(() => ({ signedIn: portalSignedIn, row: toolRows.find((c) => c.id === 'browserstack') })),
  ...demoSchedules({
    agents: () => agents.filter((a) => a.managed).map((a) => a.name),
    async ready(name) {
      if (!agents.some((a) => a.name === name)) throw `no assistant named "${name}"`;
      void startAgent(name);
      for (let i = 0; i < 100 && agents.find((a) => a.name === name)?.state !== 'ready'; i++) await sleep(200);
      const a = agents.find((x) => x.name === name);
      if (a?.state !== 'ready') throw 'the assistant could not start';
      return { model: a.model, effort: a.effort };
    },
    async open(agent, title) {
      const session = await mock.CreateSession(agent);
      await mock.RenameSession(agent, session.id, title);
      emit('chat:session', { agent, session: find(agent, session.id).session, removed: false });
      return session.id;
    },
    send: (agent, session, text, model, effort) => mock.SendMessage(agent, session, text, model, effort, ''),
    busy: (agent, session) => find(agent, session).busy,
    has: (agent, session) => conversations(agent).has(session),
    seeded: (agent, title) => [...conversations(agent).values()].find((c) => c.session.title === title)?.session.id,
    apps: () => appList().apps.filter((a) => a.allowed && sampleTasks[a.id]).map((a) => ({ id: a.id, name: a.name, tasks: sampleTasks[a.id] })),
    app(appId) {
      const card = appList().apps.find((a) => a.id === appId);
      if (!card) throw 'this app is no longer available to you on the EFP Portal';
      if (!card.allowed) throw 'the app asks for something you have not allowed: open it once and allow it, since a scheduled run cannot ask you';
      return { card, allowed: card.permissions };
    },
  }),
};

// A model, thinking level or display name picked is told to every page, as the app's main
// process tells the main window and the windows of one conversation. Here the
// windows are browser tabs, each with a demo of its own, so a picked choice
// also goes to the other tabs.
const choices = typeof BroadcastChannel === 'undefined' ? null : new BroadcastChannel('efp-demo-agent-choice');

/** The name the Go side makes of a folder's name, with a number when it is taken (nameForFolder). */
function nameForFolder(workspace: string): string {
  return newName(agents, workspace.replace(/[\\/]+$/, '').split(/[\\/]/).pop() ?? '').name;
}

/** The name the last Create made for each folder, which a command for a terminal names as the Go side's does. */
const lastMade = new Map<string, string>();

/** The display names an assistant had before, as the Go side keeps them (formerTitles): the latest first, each once, at most five. */
function formerTitles(was: string, now: string, before: readonly string[]): string[] {
  const out: string[] = [];
  for (const title of [was, ...before]) {
    if (!title || sameName(title, now) || out.some((x) => sameName(x, title))) continue;
    out.push(title);
    if (out.length === 5) break;
  }
  return out;
}

function keepChoice(c: AgentChoice) {
  agents = agents.map((a) => (a.name === c.name ? {
    ...a, ...(c.model !== undefined ? { model: c.model } : {}), ...(c.effort !== undefined ? { effort: c.effort } : {}),
    ...(c.title !== undefined ? { title: c.title } : {}),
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
      // The close button: asked, as in the app, unless the member chose once for all.
      Quit() {
        if (settings.onClose) console.info(`[mock] closing the window: ${settings.onClose}`);
        else emit('window:close-ask', null);
      },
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
