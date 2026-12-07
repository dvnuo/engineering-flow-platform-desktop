// The page's state and everything that changes it. Components read slices
// with useStore and call the exported functions; nothing else mutates state.

import { useSyncExternalStore } from 'react';
import {
  api, on, errorText, windowShows, windowTarget,
  type AgentChoice, type AgentKitView, type AgentStatus, type AgentView, type Attachment, type ChatError, type Command, type Environment,
  type KitChoice, type KitStatus, type McpServer, type Message, type MessageUpdate, type Model, type Models, type Part, type Permission,
  type AppCard, type AppDraft, type AppList, type AppOpening, type AppVisibility, type PermissionRequest, type Published, type PublishStep, type PermissionResolved, type PortalTasks, type QuestionAsked, type QuestionRequest,
  type QuestionResolved, type SearchHit, type SearchIndexed, type Session, type SessionStatus, type SessionUpdate, type Settings, type ToolsStatus, type Transcript,
  type UpdateState, type WindowsOpen, type WindowTarget, type Preview, type BrowserState,
} from './api';
import { langForTag, systemLang, translate, type Key, type Lang } from './i18n';

/** A message the user sent that the server has not echoed back yet. */
export interface Pending {
  id: string;
  text: string;
  afterId: string; // the newest message at the time of sending
  error: string;
}

export interface Chat {
  messages: Message[];
  pending: Pending[];
  permissions: Permission[];
  questions: QuestionRequest[]; // what the agent asks and waits for
  busy: boolean;
  retry: string;
  error: string;
  loaded: boolean;
  live: boolean;
}

/** What is in the composer of a conversation, kept while the user looks elsewhere. */
export interface Draft {
  text: string;
  files: Attachment[];
}

export interface SessionsOf {
  list: Session[];
  live: boolean;
  loaded: boolean;
}

export type Dialog =
  | { kind: 'new-agent' }
  | { kind: 'adopt'; name: string; fields: Record<string, string> }
  | { kind: 'remove-agent'; name: string; sandbox: string }
  | { kind: 'kit'; name: string }
  | { kind: 'delete-session'; agent: string; session: Session }
  | { kind: 'settings' }
  | { kind: 'help' }
  | { kind: 'update' }
  | { kind: 'image'; src: string; name: string }
  | { kind: 'share'; agent: string; session: Session }
  | { kind: 'app-allow'; app: AppCard }
  | { kind: 'app-link'; app: string; url: string; answer: (open: boolean) => void }
  | { kind: 'app-grants'; app: AppCard }
  | { kind: 'app-new' }
  | { kind: 'app-publish'; draft: AppDraft }
  | { kind: 'app-manage'; id: string; name: string };

/**
 * What the rail switches between: the agents with their conversations, the
 * connectors, and for a member who signed in to the EFP Portal their apps and
 * tasks there.
 */
export type View = 'agents' | 'connectors' | 'apps' | 'tasks';

/** A list read from the Portal: what came last, and whether it is being asked for. */
export interface Listing<T> {
  data: T | null;
  loading: boolean;
  error: string;
}

/** The MCP servers of one agent, as last read. */
export interface McpOf {
  list: McpServer[];
  loaded: boolean;
  error: string;
  switching: string; // the server whose switch was just used
}

/**
 * What the find bar of a conversation is asked to look for when the
 * conversation opens from a search: the words, and the message to go to.
 */
export interface FindRequest {
  agent: string;
  session: string;
  query: string;
  message: string;
  nonce: number;
}

export interface Toast {
  id: number;
  text: string;
  kind: 'info' | 'error';
}

export interface State {
  booted: boolean;
  env: Environment | null;
  lang: Lang;
  dark: boolean;
  agents: AgentView[];
  agentsError: string;
  agent: string; // the selected agent
  session: string; // the open conversation; '' is a new one not created yet
  sessions: Record<string, SessionsOf>;
  chats: Record<string, Chat>;
  models: Record<string, Models>;
  commands: Record<string, Command[]>;
  mcp: Record<string, McpOf>;
  tools: ToolsStatus | null; // the Portal sign-in and the tools that run on this PC
  toolsBusy: string; // what was just asked for: 'signin', 'refresh', or a connector's id
  update: UpdateState | null; // the app's own version, and the newer build on offer
  kits: Record<string, AgentKitView>; // the instructions and skills of an agent, as last read
  apps: Listing<AppList>;
  running: AppOpening | null; // the app open full-page in the Apps view
  opening: string; // the app being opened: its files may be on their way
  icons: Record<string, string>; // app id -> its icon as a data: address
  making: AppDraft[]; // the apps being made on this computer
  publish: PublishRun | null; // the publication the Publish dialog shows
  tasks: Listing<PortalTasks>;
  view: View;
  connector: string; // what is open in the Connectors view: "portal", "tool:<id>" or "mcp:<name>"; '' for the first there is
  app: string; // the app that is open in the Apps view
  task: string; // the task that is open in the Tasks view
  seed: { nonce: number }; // the composer takes the focus when this changes
  drafts: Record<string, Draft>; // by chatKey
  unread: Record<string, true>; // conversations whose turn ended while the user was not looking, by chatKey
  dragging: boolean; // files are being dragged over the window
  dialog: Dialog | null;
  toasts: Toast[];
  pane: boolean; // the list column is shown
  // A window of one conversation (internal/bridge): the conversation it was opened
  // on; null in the main window.
  single: WindowTarget | null;
  elsewhere: Record<string, true>; // conversations open in windows of their own, by chatKey; the main window's
  order: Record<string, string[]>; // by agent: the order the member dragged its conversations into; none is by latest activity
  panel: Panel | null; // the tab the panel beside the conversation shows; null when it is closed
  preview: PreviewState | null; // what its Preview tab shows
  trial: Trial | null; // the app being made, tried in its App tab (trial.ts)
  browsers: Record<string, BrowserState>; // by agent: its browser, as its Browser tab shows it
  find: FindRequest | null; // what the find bar of the conversation opened from a search looks for
  indexed: Record<string, number>; // by agent: counts the times more of its conversations became searchable
}

/**
 * An app being made, tried beside the conversation of the assistant that
 * makes it, by the member and by the assistant (efp app). One at a time.
 */
export interface Trial {
  agent: string;
  folder: string;
  /** Its folder as the assistant's sandbox sees it. */
  path: string;
  name: string;
  /** The open session; null while it opens, or while it asks. */
  opening: AppOpening | null;
  /** What it asks for, until the member allows it. */
  asking: AppCard | null;
  /** Goes up with every load: the frame is made anew. */
  load: number;
  busy: boolean;
  error: string;
  /**
   * The assistant opened, reloaded or drove it, or its files changed: its
   * calls to the member's files and connectors are held back, unless the
   * member lets them through (trusted).
   */
  guarded: boolean;
  trusted: boolean;
  /** Errors since it was loaded, and calls held back. */
  errors: number;
  held: number;
  /** The member is marking the page; the marks so far. */
  marking: boolean;
  marks: TrialMark[];
}

/** A mark the member put on the tried app, for the assistant. */
export interface TrialMark {
  n: number;
  /** A box drawn over the page, rather than one element. */
  area: boolean;
  selector: string;
  tag: string;
  text: string;
  /** How the page text names it, for what can be clicked or typed into. */
  describe: string;
  note: string;
}

/** A publication of an app being made, as it goes. */
export interface PublishRun {
  draft: string;
  steps: Partial<Record<PublishStep['step'], { state: PublishStep['state']; note: string }>>;
  busy: boolean;
  error: string;
  done: Published | null;
}

/** The tabs of the panel beside the conversation. */
export type Panel = 'files' | 'preview' | 'terminal' | 'app' | 'browser';

/** What the preview panel is asked to show: a file of a project folder, or a block of a reply. */
export type PreviewSource =
  | { kind: 'file'; agent: string; path: string }
  | { kind: 'block'; lang: 'html' | 'svg' | 'mermaid'; text: string };

export interface PreviewState {
  source: PreviewSource;
  /** What is shown; while a file is read anew, the version before. */
  shown: Preview | null;
  error: string;
  loading: boolean;
  /** The version of the file that was read last, or tried: the panel reads it again when it changes. */
  stamp: string;
}

const emptyChat: Chat = {
  messages: [], pending: [], permissions: [], questions: [], busy: false, retry: '', error: '', loaded: false, live: false,
};

export const emptyDraft: Draft = { text: '', files: [] };

const noListing = { data: null, loading: false, error: '' };

let state: State = {
  booted: false, env: null, lang: systemLang(), dark: false,
  agents: [], agentsError: '', agent: '', session: '',
  sessions: {}, chats: {}, models: {}, commands: {}, mcp: {}, tools: null, toolsBusy: '', update: null,
  kits: {}, apps: noListing, running: null, opening: '', icons: {}, making: [], publish: null, tasks: noListing,
  view: 'agents', connector: '', app: '', task: '', seed: { nonce: 0 }, drafts: {}, unread: {}, dragging: false,
  dialog: null, toasts: [], pane: true, single: null, elsewhere: {}, order: {}, panel: null, preview: null, trial: null,
  browsers: {}, find: null, indexed: {},
};

const listeners = new Set<() => void>();

function set(patch: Partial<State>) {
  const before = state;
  state = { ...state, ...patch };
  // A window of one conversation that goes on to another (a fork, a new one)
  // says so: the main window leaves that one to it.
  if (state.single && before.single && (state.agent !== before.agent || state.session !== before.session)) {
    void windowShows(state.agent, state.session).catch(() => undefined);
  }
  listeners.forEach((l) => l());
}

export function getState(): State {
  return state;
}

/** Subscribes a component to one slice; the selector must return a stored value, not build one. */
export function useStore<T>(selector: (s: State) => T): T {
  return useSyncExternalStore(
    (l) => {
      listeners.add(l);
      return () => listeners.delete(l);
    },
    () => selector(state),
  );
}

export function useT() {
  const lang = useStore((s) => s.lang);
  return (key: Key, vars?: Record<string, string>) => translate(lang, key, vars);
}

function t(key: Key, vars?: Record<string, string>) {
  return translate(state.lang, key, vars);
}

export const chatKey = (agent: string, session: string) => `${agent}\n${session}`;

export function chatOf(s: State, agent: string, session: string): Chat {
  return s.chats[chatKey(agent, session)] ?? emptyChat;
}

function updateChat(agent: string, session: string, change: (c: Chat) => Chat) {
  const key = chatKey(agent, session);
  set({ chats: { ...state.chats, [key]: change(state.chats[key] ?? emptyChat) } });
}

export function agentOf(s: State, name: string): AgentView | undefined {
  return s.agents.find((a) => a.name === name);
}

// --- toasts and dialogs ---

let toastId = 0;

export function toast(text: string, kind: Toast['kind'] = 'info') {
  const id = ++toastId;
  set({ toasts: [...state.toasts, { id, text, kind }] });
  setTimeout(() => set({ toasts: state.toasts.filter((x) => x.id !== id) }), kind === 'error' ? 9000 : 3500);
}

export function dismissToast(id: number) {
  set({ toasts: state.toasts.filter((x) => x.id !== id) });
}

export function fail(e: unknown) {
  toast(errorText(e), 'error');
}

export function openDialog(dialog: Dialog | null) {
  set({ dialog });
}

// --- the panel beside the conversation: files, preview, terminal ---

/** Shows the panel on that tab. */
export function openPanel(panel: Panel) {
  set({ panel });
}

/** Shows the panel on that tab, or closes it when it shows that tab already. */
export function togglePanel(panel: Panel) {
  if (state.panel === panel) closePanel();
  else set({ panel });
}

/** Changes the app tried beside a conversation (trial.ts); null ends it. */
export function setTrial(trial: Trial | null) {
  const patch: Partial<State> = { trial };
  if (!trial && state.panel === 'app') patch.panel = null;
  set(patch);
}

// --- the browser beside a conversation (internal/desktop/browser.go) ---

/** Puts what Spark said of an assistant's browser into the store. */
export function putBrowser(s: BrowserState) {
  set({ browsers: { ...state.browsers, [s.agent]: s } });
}

/**
 * Brings the browser of an assistant before the member: its tab, when the
 * main window shows that assistant's conversation. When it waits for their
 * answer and they look elsewhere, a note says so.
 */
function revealBrowser(agent: string, waits: boolean) {
  if (state.single || state.env?.browser !== true) return;
  if (state.view === 'agents' && state.agent === agent) {
    if (state.panel !== 'browser') set({ panel: 'browser' });
  } else if (waits) {
    toast(t('browserWaits', { name: agent }));
  }
}

function onBrowserState(s: BrowserState) {
  const before = state.browsers[s.agent];
  putBrowser(s);
  const asks = !!s.ask && s.ask.id !== before?.ask?.id;
  // A page's question, in the tab in use or another.
  const dialog = (!!s.dialog && !before?.dialog)
    || s.tabs.some((tab) => tab.asking && !before?.tabs.find((was) => was.id === tab.id)?.asking);
  if (asks || dialog) revealBrowser(s.agent, true);
}

/** Changes part of the app tried beside a conversation. */
export function patchTrial(patch: Partial<Trial>) {
  if (state.trial) set({ trial: { ...state.trial, ...patch } });
}

/**
 * Puts text, and files, at the end of what is being written to an assistant
 * in the conversation shown, for the member to read and send.
 */
export function addToComposer(agent: string, text: string, files: Attachment[] = []) {
  const key = chatKey(agent, state.agent === agent ? state.session : '');
  const draft = state.drafts[key] ?? emptyDraft;
  const fresh = files.filter((f) => !draft.files.some((o) => o.path === f.path));
  setDraft(key, { text: draft.text.trim() ? `${draft.text.trimEnd()}\n\n${text}` : text, files: [...draft.files, ...fresh] });
  if (state.agent !== agent || state.view !== 'agents') selectAgent(agent, state.agent === agent ? state.session : '');
  set({ seed: { nonce: state.seed.nonce + 1 } });
}

/** Closes the panel; what the Preview tab showed goes with it. The terminal keeps running. */
export function closePanel() {
  previewAsked++;
  const id = state.preview?.shown?.id;
  if (id) void api.PreviewEnd(id).catch(() => undefined);
  set({ panel: null, preview: null });
}

let previewAsked = 0;

const sameSource = (a: PreviewSource | undefined, b: PreviewSource) => JSON.stringify(a) === JSON.stringify(b);

/**
 * Shows a file or a block of a reply in the Preview tab, and brings the tab
 * forward unless reveal is false (a file read anew because it changed); the
 * same file again is read anew.
 */
export async function showPreview(source: PreviewSource, reveal = true) {
  const mine = ++previewAsked;
  const before = state.preview;
  const again = sameSource(before?.source, source);
  // Another file leaves the panel at once; the same one stays shown until its new version is read.
  if (!again && before?.shown?.id) void api.PreviewEnd(before.shown.id).catch(() => undefined);
  set({
    panel: reveal ? 'preview' : state.panel,
    preview: { source, shown: again ? before?.shown ?? null : null, error: '', loading: true, stamp: before?.stamp ?? '' },
  });
  try {
    let shown: Preview;
    if (source.kind === 'file') shown = await api.PreviewFile(source.agent, source.path);
    else if (source.lang === 'mermaid') shown = { kind: 'diagram', name: 'mermaid', size: source.text.length, text: source.text };
    else shown = await api.PreviewPage(source.lang, source.text);
    if (mine !== previewAsked) {
      if (shown.id) void api.PreviewEnd(shown.id).catch(() => undefined);
      return;
    }
    set({ preview: { source, shown, error: '', loading: false, stamp: shown.stamp ?? '' } });
  } catch (e) {
    // What could not be shown is tried again only once the file changes.
    const stamp = source.kind === 'file' ? await api.PreviewStamp(source.agent, source.path).catch(() => '') : '';
    if (mine === previewAsked) set({ preview: { source, shown: null, error: errorText(e), loading: false, stamp } });
  }
  if (again && before?.shown?.id) void api.PreviewEnd(before.shown.id).catch(() => undefined);
}

export function togglePane() {
  set({ pane: !state.pane });
}

export function setView(view: View) {
  set({ view, pane: true });
  if (view === 'connectors') void loadTools();
  if (view === 'connectors' && agentOf(state, state.agent)?.state === 'ready') void loadMcp(state.agent);
  if (view === 'apps') void loadApps();
  if (view === 'tasks') void loadTasks();
}

export function openConnector(id: string) {
  set({ connector: id });
}

export function openApp(id: string) {
  set({ app: id });
}

// --- Spark apps: open full-page in the Apps view (apphost.ts carries their calls) ---

/** Opens an app; asks the member first when they have not allowed it what it asks for now. */
export async function runApp(card: AppCard) {
  if (state.opening) return;
  set({ app: card.id, opening: card.id });
  try {
    const opened = card.local ? await api.AppOpenFolder(card.folder) : await api.AppOpen(card.id);
    if (opened.ask) {
      set({ dialog: { kind: 'app-allow', app: opened.app } });
      return;
    }
    if (state.running) void api.AppClose(state.running.session);
    set({ running: opened, view: 'apps' });
  } catch (e) {
    fail(e);
    void loadApps(); // an app no longer listed leaves the list too
  } finally {
    set({ opening: '' });
  }
}

/** Opens an app from a folder on this computer, for its author to try; '' asks for the folder. */
export async function runAppFolder(folder = '') {
  if (state.opening) return;
  set({ opening: folder ? `folder:${folder}` : 'folder' });
  try {
    const opened = await api.AppOpenFolder(folder);
    if (!opened.app.id) return; // the member cancelled
    if (opened.ask) {
      set({ dialog: { kind: 'app-allow', app: opened.app } });
      return;
    }
    if (state.running) void api.AppClose(state.running.session);
    set({ running: opened, app: opened.app.id, view: 'apps' });
  } catch (e) {
    fail(e);
  } finally {
    set({ opening: '' });
  }
}

/** The member allowed the app what it asks for: it opens. */
export async function allowApp(card: AppCard) {
  try {
    await api.AppAllow(card.id);
  } catch (e) {
    fail(e);
    return false;
  }
  set({ dialog: null });
  await runApp({ ...card, allowed: true });
  return true;
}

/** Closes the open app: its tools stop and the links it made stop working. */
export function closeApp() {
  const running = state.running;
  if (!running) return;
  set({ running: null });
  void api.AppClose(running.session).catch(() => undefined);
}

/** Opens the open app again, in a new session. */
export function reloadApp() {
  const running = state.running;
  if (!running) return;
  closeApp();
  void runApp(running.app);
}

/** Takes back what the member allowed the app; it closes, and asks again next time. */
export async function forgetApp(card: AppCard) {
  if (state.running?.app.id === card.id) closeApp();
  try {
    await api.AppForget(card.id);
  } catch (e) {
    fail(e);
  }
  set({ dialog: null });
  void loadApps();
}

// --- apps made here: in an assistant's project, then published from Spark (internal/desktop/appmake.go) ---

export async function loadMaking() {
  try {
    set({ making: await api.AppDrafts() });
  } catch (e) {
    fail(e);
  }
}

/** Opens a new conversation of an assistant with text waiting in its message box. */
function handTo(agent: string, text: string) {
  setDraft(chatKey(agent, ''), { text, files: [] });
  selectAgent(agent, '');
  set({ seed: { nonce: state.seed.nonce + 1 } });
}

/** Makes a new app in an assistant's project and hands it to the assistant to write. */
export async function makeApp(agent: string, name: string, what: string) {
  const made = await api.AppNew(agent, name, what);
  set({ making: [made, ...state.making.filter((d) => d.id !== made.id)], dialog: null });
  handTo(agent, t('appNewPrompt', { path: made.path, what: what.trim() || name.trim() }));
  toast(t('appNewMade', { name: made.name, agent }));
}

/** Goes back to the assistant an app is made with, to change it. */
export function keepMaking(draft: AppDraft) {
  handTo(draft.agent, t('appContinuePrompt', { path: draft.path, name: draft.name }));
}

export async function forgetDraft(draft: AppDraft) {
  try {
    await api.AppDraftForget(draft.id);
    set({ making: state.making.filter((d) => d.id !== draft.id) });
    toast(t('appDraftForgotten'));
  } catch (e) {
    fail(e);
  }
}

function onPublishStep(step: PublishStep) {
  const run = state.publish;
  if (!run || run.draft !== step.draft) return;
  set({ publish: { ...run, steps: { ...run.steps, [step.step]: { state: step.state, note: step.note } } } });
}

/** Publishes an app being made; the Publish dialog shows each step. */
export async function publishApp(draft: AppDraft, visibility: AppVisibility | '') {
  if (state.publish?.busy) return;
  set({ publish: { draft: draft.id, steps: {}, busy: true, error: '', done: null } });
  try {
    const done = await api.AppPublish(draft.id, visibility);
    if (state.publish?.draft === draft.id) set({ publish: { ...state.publish, busy: false, done } });
    void loadApps();
  } catch (e) {
    if (state.publish?.draft === draft.id) set({ publish: { ...state.publish, busy: false, error: errorText(e) } });
  }
  void loadMaking();
}

export function endPublish() {
  if (!state.publish?.busy) set({ publish: null });
}

/** Fetches the icons of the listed apps that have one, once each. */
async function loadIcons(list: AppList) {
  for (const app of list.apps) {
    if (!app.hasIcon || state.icons[`${app.id}@${app.version}`] !== undefined) continue;
    try {
      const url = await api.AppIcon(app.id);
      set({ icons: { ...state.icons, [`${app.id}@${app.version}`]: url } });
    } catch {
      set({ icons: { ...state.icons, [`${app.id}@${app.version}`]: '' } });
    }
  }
}

export function openTask(id: string) {
  set({ task: id });
}

/** Puts text into the composer of the open conversation for the user to edit and send. */
export function fillComposer(text: string) {
  const key = chatKey(state.agent, state.session);
  setDraft(key, { ...(state.drafts[key] ?? emptyDraft), text });
  set({ seed: { nonce: state.seed.nonce + 1 } });
}

// --- what is being written ---

export function setDraft(key: string, draft: Draft) {
  const drafts = { ...state.drafts };
  if (!draft.text && draft.files.length === 0) delete drafts[key];
  else drafts[key] = draft;
  set({ drafts });
}

/** Adds files to what is being written in a conversation. */
function addFiles(key: string, files: Attachment[]) {
  const draft = state.drafts[key] ?? emptyDraft;
  const fresh = files.filter((f) => !draft.files.some((o) => o.path === f.path));
  if (fresh.length) setDraft(key, { ...draft, files: [...draft.files, ...fresh] });
}

/** Where files dropped or pasted now go: the composer of the open conversation, if one is shown. */
function composerKey(): string | null {
  const agent = agentOf(state, state.agent);
  if (state.view !== 'agents' || !agent?.managed || state.dialog) return null;
  return chatKey(agent.name, state.session);
}

export function setDragging(dragging: boolean) {
  if (state.dragging !== dragging) set({ dragging });
}

/** Files dropped on the window: they are attached to the message being written. */
export async function attachDropped(dropped: string[]) {
  setDragging(false);
  // A drag within the page that ends on it (a conversation moved in the list)
  // can come as a drop with one empty path on a Mac: that is no file.
  const paths = dropped.filter((p) => p !== '');
  const key = composerKey();
  if (!key || paths.length === 0) return;
  const agent = state.agent;
  try {
    addFiles(key, await api.AttachPaths(agent, paths));
    set({ seed: { nonce: state.seed.nonce + 1 } });
  } catch (e) {
    fail(e);
  }
}

const maxPaste = 25 << 20;

/** Files pasted into the composer (a screenshot, a copied file). */
export async function attachPasted(agent: string, session: string, files: File[]) {
  const key = chatKey(agent, session);
  for (const file of files) {
    if (file.size > maxPaste) {
      toast(t('pasteTooLarge', { name: file.name || 'image.png' }), 'error');
      continue;
    }
    try {
      const data = await base64Of(file);
      const saved = await api.AttachData(agent, file.name || 'image.png', data);
      addFiles(key, [{ ...saved, preview: file.type.startsWith('image/') ? URL.createObjectURL(file) : undefined }]);
    } catch (e) {
      fail(e);
    }
  }
}

function base64Of(file: Blob): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(String(reader.result).replace(/^data:[^,]*,/, ''));
    reader.onerror = () => reject(reader.error ?? new Error('the file could not be read'));
    reader.readAsDataURL(file);
  });
}

// What a message says of its attachments: a list of their paths at its end,
// under a line that names them, in any of the app's languages.
const attachedLabels = ['en', 'zh-Hans', 'zh-Hant-HK'].map((lang) => translate(lang as Lang, 'attachedFiles'));

/** The text that is sent for a message with files: the files are named by their paths in the sandbox. */
export function withAttachments(text: string, files: Attachment[]): string {
  const body = text.trim();
  if (files.length === 0) return body;
  const list = `${t('attachedFiles')}\n` + files.map((a) => `- ${a.path}`).join('\n');
  return body ? `${body}\n\n${list}` : list;
}

/** A message's text without its list of attachments, and the attachments. */
export function splitAttachments(text: string): { body: string; files: Attachment[] } {
  for (const label of attachedLabels) {
    const at = text.lastIndexOf(`${label}\n`);
    if (at < 0 || (at > 0 && text.slice(at - 2, at) !== '\n\n')) continue;
    const lines = text.slice(at + label.length + 1).split('\n');
    if (!lines.every((line) => /^- \/\S/.test(line))) continue;
    const files = lines.map((line) => {
      const path = line.slice(2).trim();
      // A folder's path ends in a slash.
      return { name: path.replace(/\/+$/, '').split('/').pop() || path, path };
    });
    return { body: text.slice(0, Math.max(0, at - 2)), files };
  }
  return { body: text, files: [] };
}

/**
 * A message's text as a command OpenCode ran made it (the command's whole
 * text, which begins with its lead), told back: `typed` is how it shows, the
 * command and, when they go in at its end, the words typed after it; `again`
 * is what to send again or change, the command as typed when it can be told,
 * else the whole text. A text no command made comes back as it is.
 */
export function asTyped(text: string, commands: Command[]): { ran?: Command; typed: string; again: string } {
  const ran = commands.find((c) => c.lead && text.startsWith(c.lead));
  if (!ran?.lead) return { typed: text, again: text };
  const typed = `/${ran.name} ${ran.words ? text.slice(ran.lead.length).trim() : ''}`.trim();
  return { ran, typed, again: ran.words ? typed : text };
}

/** asTyped with the commands of an assistant, as the store has them. */
export const againOf = (agent: string, text: string) => asTyped(text, state.commands[agent] ?? []).again;

// --- appearance ---

const darkQuery = window.matchMedia('(prefers-color-scheme: dark)');

/** The member's choice of theme and language, as the settings hold it ('' follows the system). */
type Look = Pick<Settings, 'theme' | 'language'>;

const lookKey = 'efp.look';

/**
 * The look last applied, kept on this computer so that the app starts in it:
 * the splash shows before the settings are read, and should not flash light
 * for a member who works dark, or speak another language than theirs.
 */
function keptLook(): Look {
  try {
    const kept: unknown = JSON.parse(localStorage.getItem(lookKey) ?? 'null');
    if (kept && typeof kept === 'object') {
      const { theme, language } = kept as Record<string, unknown>;
      if (typeof theme === 'string' && typeof language === 'string') return { theme, language };
    }
  } catch {
    // Nothing usable kept: follow the system.
  }
  return { theme: '', language: '' };
}

let look: Look = keptLook();

function applyAppearance(next: Look) {
  look = { theme: next.theme, language: next.language };
  // The main window keeps it: a window of one conversation does not hear of
  // a change made in Settings, and could keep an old look.
  if (!state.single) {
    try {
      localStorage.setItem(lookKey, JSON.stringify(look));
    } catch {
      // The look is applied all the same; only the next start may differ.
    }
  }
  // A saved choice is one of the app's language codes ("zh" from the first
  // version reads as Simplified); nothing saved follows the system.
  const lang: Lang = langForTag(look.language) ?? systemLang();
  const dark = look.theme === 'dark' || (look.theme !== 'light' && darkQuery.matches);
  document.documentElement.dataset.theme = dark ? 'dark' : 'light';
  document.documentElement.lang = lang;
  set({ lang, dark });
}

darkQuery.addEventListener('change', () => applyAppearance(look));

// Before anything is drawn: the look the app had when it was last used.
applyAppearance(look);

// --- start-up ---

export async function boot() {
  wire();
  const single = await windowTarget().catch(() => null);
  if (single) set({ single, pane: false });
  else set({ order: readOrder() });
  const env = await api.Environment();
  set({ env });
  applyAppearance(env.settings);
  if (!single) void loadUpdate();
  // Whether a member is signed in to the Portal decides what the rail offers.
  void api.ToolsStatus().then(putTools).catch(() => undefined);
  await refreshAgents();
  if (single) {
    set({ booted: true });
    selectAgent(single.agent, single.session);
    return;
  }
  const managed = state.agents.filter((a) => a.managed);
  const last = localStorage.getItem('efp.agent');
  const pick = managed.find((a) => a.name === last) ?? managed[0];
  set({ booted: true });
  if (pick) selectAgent(pick.name);
}

export async function saveSettings(settings: Settings): Promise<boolean> {
  try {
    const before = state.env?.settings;
    const env = await api.SaveSettings(settings);
    set({ env });
    applyAppearance(env.settings);
    if (!before || before.demo !== env.settings.demo || before.lorPath !== env.settings.lorPath) {
      // Another lor: everything that came from the old one is stale.
      set({ agent: '', session: '', sessions: {}, chats: {}, models: {}, commands: {}, mcp: {}, kits: {}, connector: '' });
      await refreshAgents();
      const first = state.agents.find((a) => a.managed);
      if (first) selectAgent(first.name);
    }
    return true;
  } catch (e) {
    fail(e);
    return false;
  }
}

// --- agents ---

// The model or level last picked for each agent, in this window or another,
// numbered in the order heard. Reading the list goes through lor and takes a
// while: a pick heard meanwhile is newer than what the list says, and stays.
let choices = 0;
const lastChoice = new Map<string, { at: number; patch: Partial<AgentView> }>();

function choose(name: string, patch: Partial<AgentView>) {
  choices++;
  lastChoice.set(name, { at: choices, patch: { ...lastChoice.get(name)?.patch, ...patch } });
  patchAgent(name, patch);
}

export async function refreshAgents() {
  const asked = choices;
  try {
    const list = await api.ListAgents();
    const agents = list.agents.map((a) => {
      const c = lastChoice.get(a.name);
      return c && c.at > asked ? { ...a, ...c.patch } : a;
    });
    set({ agents, agentsError: list.error });
  } catch (e) {
    set({ agentsError: errorText(e) });
  }
}

export function selectAgent(name: string, session = '', view: View = 'agents') {
  set({ agent: name, session, view });
  if (session) markRead(chatKey(name, session));
  if (!state.single) localStorage.setItem('efp.agent', name); // what the main window opens on next
  const agent = agentOf(state, name);
  if (!agent?.managed) return;
  void loadSessions(name);
  if (session) void loadTranscript(name, session);
  // Connecting to a running sandbox is cheap; a stopped one waits for the user.
  if (agent.state === 'stopped' && agent.sandbox === 'running') void connect(name);
  if (agent.state === 'ready') void loadMenus(name);
  if (agent.state === 'ready' && view === 'connectors') void loadMcp(name);
}

export function newChat() {
  if (state.agent) set({ session: '', view: 'agents' });
}

export function openSession(agent: string, id: string) {
  selectAgent(agent, id);
}

let findNonce = 0;

/** Opens a conversation a search found, with its find bar on the words, at the message that has them. */
export function openFound(agent: string, hit: SearchHit, query: string) {
  openSession(agent, hit.sessionId);
  set({ find: { agent, session: hit.sessionId, query: query.trim(), message: hit.messageId ?? '', nonce: ++findNonce } });
}

/** The find bar of the conversation took the request; it is not taken again. */
export function clearFind() {
  if (state.find) set({ find: null });
}

/** Gives the message box of the open conversation the keys. */
export function focusComposer() {
  set({ seed: { nonce: state.seed.nonce + 1 } });
}

function onIndexed(e: SearchIndexed) {
  set({ indexed: { ...state.indexed, [e.agent]: (state.indexed[e.agent] ?? 0) + 1 } });
}

export async function connect(name: string) {
  try {
    patchAgent(name, { state: 'starting', detail: 'sandbox' });
    await api.StartAgent(name);
  } catch (e) {
    patchAgent(name, { state: 'error', detail: errorText(e) });
  }
}

export async function stopAgent(name: string) {
  try {
    await api.StopAgent(name);
    patchAgent(name, { state: 'stopped', detail: '', sandbox: 'stopped' });
  } catch (e) {
    fail(e);
  }
  void refreshAgents();
}

export async function removeAgent(name: string, deleteSandbox: boolean): Promise<boolean> {
  try {
    await api.RemoveAgent(name, deleteSandbox);
  } catch (e) {
    fail(e);
    return false;
  }
  if (state.agent === name) set({ agent: '', session: '' });
  // Its conversations go with the sandbox; one kept can be adopted again, with them.
  if (deleteSandbox) orderByTime(name);
  await refreshAgents();
  if (!state.agent) {
    const first = state.agents.find((a) => a.managed);
    if (first) selectAgent(first.name);
  }
  return true;
}

export async function addAgent(view: AgentView) {
  await refreshAgents();
  patchAgent(view.name, { state: 'starting', detail: 'sandbox' });
  selectAgent(view.name);
}

function patchAgent(name: string, patch: Partial<AgentView>) {
  set({ agents: state.agents.map((a) => (a.name === name ? { ...a, ...patch } : a)) });
}

const waiters = new Map<string, Array<{ resolve: () => void; reject: (e: Error) => void }>>();

/** Resolves when the agent is connected, starting it when it is not. */
function ensureReady(name: string): Promise<void> {
  const agent = agentOf(state, name);
  if (agent?.state === 'ready') return Promise.resolve();
  return new Promise<void>((resolve, reject) => {
    const list = waiters.get(name) ?? [];
    list.push({ resolve, reject });
    waiters.set(name, list);
    if (agent?.state !== 'starting') void connect(name);
  });
}

function onAgentStatus(status: AgentStatus) {
  const patch: Partial<AgentView> = { state: status.state, detail: status.detail };
  if (status.state === 'ready') patch.sandbox = 'running';
  patchAgent(status.name, patch);
  if (status.state === 'starting') return;
  const list = waiters.get(status.name) ?? [];
  waiters.delete(status.name);
  if (status.state === 'ready') {
    list.forEach((w) => w.resolve());
    void loadSessions(status.name);
    void loadMenus(status.name);
    if (state.agent === status.name && state.session) void loadTranscript(status.name, state.session);
    if (state.agent === status.name && state.view === 'connectors') void loadMcp(status.name);
  } else {
    const reason = status.detail || t('stateStopped');
    list.forEach((w) => w.reject(new Error(reason)));
    // Nothing is running any more as far as this app can tell.
    const chats = { ...state.chats };
    for (const key of Object.keys(chats)) {
      if (key.startsWith(status.name + '\n') && (chats[key].busy || chats[key].permissions.length || chats[key].questions.length)) {
        chats[key] = { ...chats[key], busy: false, retry: '', permissions: [], questions: [], live: false };
      }
    }
    set({ chats });
    void refreshAgents();
  }
}

async function loadMenus(agent: string) {
  try {
    const [models, commands] = await Promise.all([api.ListModels(agent), api.ListCommands(agent)]);
    set({ models: { ...state.models, [agent]: models }, commands: { ...state.commands, [agent]: commands } });
  } catch {
    // The menus are optional; the chat works without them.
  }
}

// --- the model menu ---
// The menu shows the platform's default, the newest model of each family
// (as OpenCode tells them apart, by provider) and the one picked. The older
// ones wait under "More models".

/**
 * The model menu of an agent: the platform's default (null when the models
 * do not name one), the other models it shows in the order of the list, and
 * the rest. A pick of the default's own id counts as the default.
 */
export function modelChoices(models: Models, picked: string) {
  const fallback = models.items.find((m) => m.id === models.default) ?? null;
  const shown: Model[] = [];
  const more: Model[] = [];
  for (const m of models.items) {
    if (m === fallback) continue;
    (m.latest || m.id === picked ? shown : more).push(m);
  }
  return { fallback, shown, more };
}

export async function setModel(agent: string, model: string) {
  choose(agent, { model });
  try {
    await api.SetAgentModel(agent, model);
  } catch (e) {
    fail(e);
  }
}

// --- thinking level ---
// OpenCode calls a model's thinking levels its variants and lists them with
// the model; a message names the one to use. The level picked belongs to the
// assistant, like its model, and stays when the model changes.

/** OpenCode's level names, from least to most thinking. */
const effortLadder = ['none', 'minimal', 'low', 'medium', 'high', 'xhigh', 'max'];

const effortKeys: Record<string, Key> = {
  none: 'effortOff', minimal: 'effortMinimal', low: 'effortLow', medium: 'effortMedium',
  high: 'effortHigh', xhigh: 'effortXhigh', max: 'effortMax', thinking: 'effortOn',
};

/** What a level is called; empty is the model's default. A name of a model's own shows as it is. */
export function effortLabel(name: string, tr: (key: Key) => string = t): string {
  if (!name) return tr('effortDefault');
  const key = effortKeys[name];
  return key ? tr(key) : name;
}

/** The model a message to the agent goes to: the one picked, else the platform's default. */
export function modelOf(s: State, agent: string): Model | undefined {
  const models = s.models[agent];
  if (!models) return undefined;
  const picked = agentOf(s, agent)?.model;
  return models.items.find((m) => m.id === picked) ?? models.items.find((m) => m.id === models.default);
}

/**
 * How full a conversation's context window is, as Claude Code shows it: what
 * the last reply took, against the window of the model the next message goes
 * to. `used` is 0 before the first reply and `window` 0 when the server does
 * not say (Auto picks a model per request).
 */
export function contextUse(s: State, agent: string, session: string): { used: number; window: number } {
  const messages = chatOf(s, agent, session).messages;
  let used = 0;
  for (let i = messages.length - 1; i >= 0; i--) {
    const m = messages[i];
    if (m.role === 'assistant' && m.context) {
      used = m.context;
      break;
    }
  }
  return { used, window: modelOf(s, agent)?.context ?? 0 };
}

/**
 * The thinking level a message to the agent goes with: the one picked, when
 * its model has it. A model without it gets the nearest level below it that
 * still thinks, as Claude Code does, and its default when there is none. Until
 * the models are known, the level picked goes as it is (OpenCode ignores a
 * name the model does not have).
 */
export function effortOf(s: State, agent: string): string {
  const wanted = agentOf(s, agent)?.effort ?? '';
  const model = modelOf(s, agent);
  if (!wanted || !model) return wanted;
  const levels = model.variants ?? [];
  if (levels.includes(wanted)) return wanted;
  for (let i = effortLadder.indexOf(wanted) - 1; i > 0; i--) {
    if (levels.includes(effortLadder[i])) return effortLadder[i];
  }
  return '';
}

export async function setEffort(agent: string, effort: string) {
  choose(agent, { effort });
  try {
    await api.SetAgentEffort(agent, effort);
  } catch (e) {
    fail(e);
  }
}

/**
 * /effort, as in Claude Code: with a level (its name, or what the page calls
 * it), picks it; "auto" or "default" goes back to the model's default; with
 * nothing, says which level is in use and which the model has.
 */
export function effortCommand(args: string) {
  const agent = state.agent;
  if (!state.models[agent]) {
    toast(t('effortLoading'));
    return;
  }
  const model = modelOf(state, agent);
  const levels = model?.variants ?? [];
  if (!model || levels.length === 0) {
    toast(t('effortNoChoice', { model: model?.name ?? t('model') }));
    return;
  }
  const choices = ['', ...levels].map((v) => effortLabel(v)).join(t('effortSep'));
  const word = args.trim().toLowerCase();
  if (!word) {
    toast(t('effortNow', { level: effortLabel(effortOf(state, agent)), model: model.name, choices }));
    return;
  }
  const pick = ['auto', 'default', effortLabel('').toLowerCase()].includes(word)
    ? ''
    : levels.find((v) => v === word || effortLabel(v).toLowerCase() === word);
  if (pick === undefined) {
    toast(t('effortUnknown', { level: args.trim(), model: model.name, choices }), 'error');
    return;
  }
  void setEffort(agent, pick);
  toast(t('effortSet', { level: effortLabel(pick) }));
}

// --- conversations ---

export async function loadSessions(agent: string) {
  try {
    const r = await api.ListSessions(agent);
    set({ sessions: { ...state.sessions, [agent]: { list: r.sessions, live: r.live, loaded: true } } });
  } catch {
    set({ sessions: { ...state.sessions, [agent]: { list: state.sessions[agent]?.list ?? [], live: false, loaded: true } } });
  }
}

function putSession(agent: string, session: Session, removed = false) {
  const current = state.sessions[agent] ?? { list: [], live: true, loaded: true };
  let list = current.list.filter((s) => s.id !== session.id);
  if (!removed) list = [session, ...list].sort((a, b) => b.updated - a.updated || (a.id < b.id ? 1 : -1));
  set({ sessions: { ...state.sessions, [agent]: { ...current, list } } });
}

export async function loadTranscript(agent: string, session: string) {
  try {
    applyTranscript(await api.GetTranscript(agent, session));
  } catch (e) {
    updateChat(agent, session, (c) => ({ ...c, loaded: true, error: errorText(e) }));
  }
}

function applyTranscript(tr: Transcript) {
  const was = state.chats[chatKey(tr.agent, tr.sessionId)]?.busy ?? false;
  updateChat(tr.agent, tr.sessionId, (c) => ({
    ...c,
    messages: tr.messages,
    pending: settle(c.pending, tr.messages),
    permissions: tr.live ? tr.permissions : [],
    questions: tr.live ? tr.questions ?? [] : [],
    busy: tr.live ? tr.busy || c.pending.some((p) => !p.error && !echoed(p, tr.messages)) : false,
    loaded: true,
    live: tr.live,
  }));
  // The whole conversation can say a turn has ended before its status does.
  if (was && tr.live && !state.chats[chatKey(tr.agent, tr.sessionId)]?.busy) turnEnded(tr.agent, tr.sessionId);
}

const echoed = (p: Pending, messages: Message[]) => messages.some((m) => m.role === 'user' && m.id > p.afterId);

/** Drops the placeholders the server has echoed back as real messages. */
function settle(pending: Pending[], messages: Message[]): Pending[] {
  if (pending.length === 0) return pending;
  const left = pending.filter((p) => p.error || !echoed(p, messages));
  return left.length === pending.length ? pending : left;
}

function onMessage(u: MessageUpdate) {
  updateChat(u.agent, u.sessionId, (c) => {
    const index = c.messages.findIndex((m) => m.id === u.message.id);
    const before = index >= 0 ? c.messages[index] : undefined;
    const known = new Map<string, Part>((before?.parts ?? []).map((p) => [p.id, p]));
    for (const p of u.message.parts) known.set(p.id, p);
    const merged: Message = { ...u.message, parts: u.order.map((id) => known.get(id)).filter((p): p is Part => !!p) };
    let messages: Message[];
    if (index >= 0) {
      messages = c.messages.slice();
      messages[index] = merged;
    } else {
      messages = [...c.messages, merged].sort((a, b) => (a.id < b.id ? -1 : a.id > b.id ? 1 : 0));
    }
    return { ...c, messages, pending: settle(c.pending, messages) };
  });
}

function onStatus(s: SessionStatus) {
  const was = state.chats[chatKey(s.agent, s.sessionId)]?.busy ?? false;
  // A turn that has ended waits for nothing: what it asked goes with it.
  updateChat(s.agent, s.sessionId, (c) => ({
    ...c, busy: s.busy, retry: s.retry ?? '', ...(s.busy ? {} : { permissions: [], questions: [] }),
  }));
  if (was && !s.busy) turnEnded(s.agent, s.sessionId);
}

// --- the turn's end, seen from elsewhere ---

/** The window is in front and the user is in it. */
const looking = () => document.hasFocus() && document.visibilityState === 'visible';

/** Asks for the user's eye when the window is behind others; the system decides how. */
function callAttention() {
  if (!looking()) void api.Attention().catch(() => undefined);
}

/**
 * Whether this window looks after a conversation: tells of its turns that
 * ended and of what it waits for. A window of one conversation looks after
 * the one it shows, and the main window after every other.
 */
function mine(agent: string, session: string): boolean {
  if (state.single) return state.agent === agent && state.session === session;
  return !state.elsewhere[chatKey(agent, session)];
}

function onWindows(w: WindowsOpen) {
  if (state.single) return;
  const elsewhere: Record<string, true> = {};
  for (const target of w.open) elsewhere[chatKey(target.agent, target.session)] = true;
  set({ elsewhere });
}

/** Shows a conversation in a window of its own. */
export async function openWindow(agent: string, session: string) {
  try {
    await api.OpenWindow(agent, session);
  } catch (e) {
    fail(e);
  }
}

function markRead(key: string) {
  if (!state.unread[key]) return;
  const unread = { ...state.unread };
  delete unread[key];
  set({ unread });
}

/** The user came back to the window: what is open is read. */
export function windowFocused() {
  if (state.view === 'agents' && state.session) markRead(chatKey(state.agent, state.session));
}

function turnEnded(agent: string, session: string) {
  const key = chatKey(agent, session);
  const open = state.view === 'agents' && state.agent === agent && state.session === session;
  if (mine(agent, session)) {
    if (!open || !looking()) set({ unread: { ...state.unread, [key]: true } });
    callAttention();
  }
}

// --- the order of the conversations ---

const orderKey = 'efp.order';

/** The orders the member gave the lists, as kept on this computer. */
function readOrder(): Record<string, string[]> {
  try {
    const kept: unknown = JSON.parse(localStorage.getItem(orderKey) ?? '{}');
    if (!kept || typeof kept !== 'object' || Array.isArray(kept)) return {};
    const order: Record<string, string[]> = {};
    for (const [agent, ids] of Object.entries(kept)) {
      if (Array.isArray(ids)) order[agent] = ids.filter((id): id is string => typeof id === 'string');
    }
    return order;
  } catch {
    return {};
  }
}

function putOrder(order: Record<string, string[]>) {
  set({ order });
  // The main window keeps it; a window of one conversation has no list.
  if (!state.single) localStorage.setItem(orderKey, JSON.stringify(order));
}

/**
 * An agent's conversations as its list shows them: the latest first, or, once
 * the member moved one, in the member's order, with the ones started since on
 * top (the latest first).
 */
export function inOrder(list: Session[], order: string[] | undefined): Session[] {
  if (!order) return list;
  const place = new Map(order.map((id, i) => [id, i]));
  const since = list.filter((s) => !place.has(s.id));
  const placed = list.filter((s) => place.has(s.id)).sort((a, b) => place.get(a.id)! - place.get(b.id)!);
  return [...since, ...placed];
}

/** Puts a conversation at place `to` of its agent's list as shown; the list keeps the member's order from then on. */
export function moveSession(agent: string, id: string, to: number) {
  const kept = state.order[agent];
  const shown = inOrder(state.sessions[agent]?.list ?? [], kept).map((s) => s.id);
  const from = shown.indexOf(id);
  if (from < 0) return;
  const rest = shown.filter((x) => x !== id);
  const at = Math.max(0, Math.min(rest.length, to));
  if (at === from) return;
  // A list read from the copy on this computer may lack some: they stay in the
  // order, after the ones it shows. A live list has them all.
  const unseen = state.sessions[agent]?.live ? [] : (kept ?? []).filter((x) => !shown.includes(x));
  putOrder({ ...state.order, [agent]: [...rest.slice(0, at), id, ...rest.slice(at), ...unseen] });
}

/** Lists an agent's conversations by their latest activity again. */
export function orderByTime(agent: string) {
  if (!state.order[agent]) return;
  const order = { ...state.order };
  delete order[agent];
  putOrder(order);
}

/** A conversation that is gone leaves the member's order too. */
function dropFromOrder(agent: string, id: string) {
  const kept = state.order[agent];
  if (kept?.includes(id)) putOrder({ ...state.order, [agent]: kept.filter((x) => x !== id) });
}

function onSession(u: SessionUpdate) {
  putSession(u.agent, u.session, u.removed);
  if (u.removed && state.agent === u.agent && state.session === u.session.id) set({ session: '' });
  if (u.removed) dropFromOrder(u.agent, u.session.id);
}

function onChatError(e: ChatError) {
  updateChat(e.agent, e.sessionId, (c) => ({ ...c, error: e.message }));
}

function onPermission(r: PermissionRequest) {
  if (mine(r.agent, r.sessionId) && !chatOf(state, r.agent, r.sessionId).permissions.some((p) => p.id === r.permission.id)) callAttention();
  updateChat(r.agent, r.sessionId, (c) =>
    c.permissions.some((p) => p.id === r.permission.id) ? c : { ...c, permissions: [...c.permissions, r.permission] },
  );
}

function onPermissionResolved(r: PermissionResolved) {
  updateChat(r.agent, r.sessionId, (c) => ({ ...c, permissions: c.permissions.filter((p) => p.id !== r.id) }));
}

function onQuestion(r: QuestionAsked) {
  if (mine(r.agent, r.sessionId) && !chatOf(state, r.agent, r.sessionId).questions.some((q) => q.id === r.question.id)) callAttention();
  updateChat(r.agent, r.sessionId, (c) =>
    c.questions.some((q) => q.id === r.question.id) ? c : { ...c, questions: [...c.questions, r.question] },
  );
}

function onQuestionResolved(r: QuestionResolved) {
  updateChat(r.agent, r.sessionId, (c) => ({ ...c, questions: c.questions.filter((q) => q.id !== r.id) }));
}

/** A model or thinking level picked in any window: every window shows it and sends with it. */
function onAgentChoice(c: AgentChoice) {
  const patch: Partial<AgentView> = {};
  if (c.model !== undefined) patch.model = c.model;
  if (c.effort !== undefined) patch.effort = c.effort;
  choose(c.name, patch);
}

function onKit(status: KitStatus) {
  const choice = state.kits[status.agent]?.choice ?? agentOf(state, status.agent)?.kit ?? { kind: '' };
  set({ kits: { ...state.kits, [status.agent]: { choice, status } } });
}

let wired = false;

function wire() {
  if (wired) return;
  wired = true;
  on<AgentStatus>('agent:status', onAgentStatus);
  on<AgentChoice>('agent:choice', onAgentChoice);
  on<MessageUpdate>('chat:message', onMessage);
  on<Transcript>('chat:snapshot', applyTranscript);
  on<SessionStatus>('chat:status', onStatus);
  on<SessionUpdate>('chat:session', onSession);
  on<ChatError>('chat:error', onChatError);
  on<PermissionRequest>('chat:permission', onPermission);
  on<PermissionResolved>('chat:permission-resolved', onPermissionResolved);
  on<QuestionAsked>('chat:question', onQuestion);
  on<QuestionResolved>('chat:question-resolved', onQuestionResolved);
  on<KitStatus>('agent:kit', onKit);
  on<ToolsStatus>('tools:status', putTools);
  on<UpdateState>('update:state', onUpdate);
  on<WindowsOpen>('windows:changed', onWindows);
  on<PublishStep>('apps:publish', onPublishStep);
  on<SearchIndexed>('chat:indexed', onIndexed);
  on<BrowserState>('browser:state', onBrowserState);
  on<{ agent: string }>('browser:show', ({ agent }) => revealBrowser(agent, false));
}

let localId = 0;

/** The new conversations being made, by the draft they come from, to the id they get. */
const creating = new Map<string, Promise<string>>();

/** Sends the user's message in the open conversation, creating the conversation when it is new. */
export function send(text: string, attachments: Attachment[] = []) {
  return sendTo(state.agent, state.session, text, attachments);
}

async function sendTo(agent: string, session: string, text: string, attachments: Attachment[]) {
  if (!agent || (!text.trim() && attachments.length === 0)) return;
  const full = withAttachments(text, attachments);
  const draft = session;
  const chat = chatOf(state, agent, session);
  // Sent while a turn runs, the message joins it (OpenCode answers it at the
  // turn's next step); a send that fails then leaves the turn running.
  const running = chat.busy;
  const pending: Pending = {
    id: `local-${++localId}`, text: full, error: '',
    afterId: chat.messages.length ? chat.messages[chat.messages.length - 1].id : '',
  };
  updateChat(agent, session, (c) => ({ ...c, pending: [...c.pending, pending], busy: true, error: '', loaded: true }));

  try {
    await ensureReady(agent);
    if (!session) {
      // A message sent while the new conversation is still being made goes to
      // that conversation, not to one more.
      const at = chatKey(agent, draft);
      let made = creating.get(at);
      if (!made) {
        made = (async () => {
          const created = await api.CreateSession(agent);
          const id = created.id;
          putSession(agent, created);
          // Move what the user sees from the unnamed draft to the real conversation,
          // with what was written meanwhile.
          const chats = { ...state.chats };
          chats[chatKey(agent, id)] = { ...(chats[at] ?? emptyChat), live: true };
          delete chats[at];
          const drafts = { ...state.drafts };
          if (drafts[at]) {
            drafts[chatKey(agent, id)] = drafts[at];
            delete drafts[at];
          }
          set({ chats, drafts, ...(state.agent === agent && state.session === draft ? { session: id } : {}) });
          return id;
        })();
        creating.set(at, made);
        const done = () => creating.delete(at);
        made.then(done, done);
      }
      session = await made;
    }
    await api.SendMessage(agent, session, full, agentOf(state, agent)?.model ?? '', effortOf(state, agent));
  } catch (e) {
    updateChat(agent, session, (c) => ({
      ...c,
      busy: running && c.busy,
      pending: c.pending.map((p) => (p.id === pending.id ? { ...p, error: errorText(e) } : p)),
    }));
  }
}

export function dropPending(id: string) {
  updateChat(state.agent, state.session, (c) => ({ ...c, pending: c.pending.filter((p) => p.id !== id) }));
}

export async function resend(p: Pending) {
  dropPending(p.id);
  await send(p.text);
}

/**
 * Takes back a message of the user and what followed it, and sends text in
 * its place: editing a message, or, with the same text, asking for another
 * reply. Changes to files made since then are taken back too.
 */
export async function resendFrom(messageId: string, text: string, files: Attachment[]): Promise<boolean> {
  const { agent, session } = state;
  if (!agent || !session || (!text.trim() && files.length === 0)) return false;
  try {
    await ensureReady(agent);
    await api.RewindSession(agent, session, messageId);
  } catch (e) {
    fail(e);
    return false;
  }
  if (state.agent === agent && state.session === session) await sendTo(agent, session, text, files);
  return true;
}

export async function abort() {
  const { agent, session } = state;
  if (!session) return; // nothing was sent yet: the agent is still starting
  try {
    await api.Abort(agent, session);
    // A stopped turn takes what it asked along.
    updateChat(agent, session, (c) => ({ ...c, permissions: [], questions: [] }));
  } catch (e) {
    fail(e);
  }
}

export async function replyPermission(id: string, response: 'once' | 'always' | 'reject') {
  const { agent, session } = state;
  try {
    await api.ReplyPermission(agent, id, response);
    updateChat(agent, session, (c) => ({ ...c, permissions: c.permissions.filter((p) => p.id !== id) }));
  } catch (e) {
    fail(e);
    void loadTranscript(agent, session);
  }
}

/** Answers what the agent asked: one list of answers per question. */
export async function replyQuestion(id: string, answers: string[][]) {
  const { agent, session } = state;
  try {
    await api.ReplyQuestion(agent, id, answers);
    updateChat(agent, session, (c) => ({ ...c, questions: c.questions.filter((q) => q.id !== id) }));
  } catch (e) {
    fail(e);
    void loadTranscript(agent, session);
  }
}

/** Dismisses what the agent asked, which ends the turn. */
export async function rejectQuestion(id: string) {
  const { agent, session } = state;
  try {
    await api.RejectQuestion(agent, id);
    updateChat(agent, session, (c) => ({ ...c, questions: c.questions.filter((q) => q.id !== id) }));
  } catch (e) {
    fail(e);
    void loadTranscript(agent, session);
  }
}

export async function renameSession(agent: string, session: Session, title: string) {
  title = title.trim();
  if (!title || title === session.title) return;
  try {
    await api.RenameSession(agent, session.id, title);
    putSession(agent, { ...session, title });
  } catch (e) {
    fail(e);
  }
}

export async function deleteSession(agent: string, id: string): Promise<boolean> {
  try {
    await api.DeleteSession(agent, id);
  } catch (e) {
    fail(e);
    return false;
  }
  const current = state.sessions[agent];
  if (current) set({ sessions: { ...state.sessions, [agent]: { ...current, list: current.list.filter((s) => s.id !== id) } } });
  if (state.agent === agent && state.session === id) set({ session: '' });
  dropFromOrder(agent, id);
  return true;
}

// --- connectors ---

const noMcp: McpOf = { list: [], loaded: false, error: '', switching: '' };

function patchMcp(agent: string, patch: Partial<McpOf>) {
  set({ mcp: { ...state.mcp, [agent]: { ...(state.mcp[agent] ?? noMcp), ...patch } } });
}

export async function loadMcp(agent: string) {
  try {
    patchMcp(agent, { list: await api.McpStatus(agent), loaded: true, error: '' });
  } catch (e) {
    patchMcp(agent, { loaded: true, error: errorText(e) });
  }
}

/** Switches one MCP server of an agent on or off; the app remembers it for that agent. */
export async function setMcp(agent: string, name: string, on: boolean) {
  patchMcp(agent, { switching: name });
  try {
    patchMcp(agent, { list: await api.SetMcpEnabled(agent, name, on), loaded: true, error: '', switching: '' });
  } catch (e) {
    patchMcp(agent, { switching: '' });
    fail(e);
  }
}

// --- tools that run on this PC ---

/** Takes the Portal's state in. Apps and tasks belong to the sign-in: without it there is nothing of them to show. */
function putTools(tools: ToolsStatus) {
  const patch: Partial<State> = { tools };
  if (!tools.signedIn) {
    patch.apps = noListing;
    patch.tasks = noListing;
    if (state.running) {
      void api.AppClose(state.running.session).catch(() => undefined);
      patch.running = null;
    }
    asked.apps++; // a list still on its way belongs to the sign-in that ended
    asked.tasks++;
    if (state.view === 'apps' || state.view === 'tasks') {
      patch.view = 'connectors';
      patch.connector = 'portal';
    }
  }
  set(patch);
}

export async function loadTools() {
  try {
    putTools(await api.ToolsStatus());
  } catch (e) {
    fail(e);
  }
}

async function toolsCall(busy: string, call: () => Promise<ToolsStatus>) {
  set({ toolsBusy: busy });
  try {
    putTools(await call());
  } catch (e) {
    // The app has sent the state as it is now; what is left to say is why.
    if (errorText(e) !== 'context canceled') fail(e);
    void loadTools();
  } finally {
    set({ toolsBusy: '' });
  }
}

export const refreshTools = () => toolsCall('refresh', () => api.RefreshTools());
export const portalSignIn = () => toolsCall('signin', () => api.PortalSignIn());
export const portalSignOut = () => toolsCall('signout', () => api.PortalSignOut());
export const setToolConnector = (id: string, on: boolean) => toolsCall(id, () => api.SetToolConnector(id, on));

export async function portalCancelSignIn() {
  try {
    putTools(await api.PortalCancelSignIn());
  } catch (e) {
    fail(e);
  }
}

// --- what a signed-in member sees of the Portal: their apps and tasks ---

// The latest request for each list. An answer to an earlier one is not shown:
// it was overtaken, or the sign-in it was asked under has ended.
const asked = { apps: 0, tasks: 0 };

export async function loadApps() {
  const mine = ++asked.apps;
  set({ apps: { ...state.apps, loading: true } });
  if (!state.single) void loadMaking();
  try {
    const data = await api.AppList();
    if (mine !== asked.apps) return;
    set({ apps: { data, loading: false, error: '' } });
    // An app the list no longer holds was taken down or is no longer shared: it closes.
    const running = state.running;
    if (running && !running.app.local && !data.apps.some((a) => a.id === running.app.id)) closeApp();
    void loadIcons(data);
  } catch (e) {
    // What was read before stays on screen; the reason is shown above it.
    if (mine === asked.apps) set({ apps: { data: state.apps.data, loading: false, error: errorText(e) } });
  }
}

export async function loadTasks() {
  const mine = ++asked.tasks;
  set({ tasks: { ...state.tasks, loading: true } });
  try {
    const data = await api.PortalTasks();
    if (mine === asked.tasks) set({ tasks: { data, loading: false, error: '' } });
  } catch (e) {
    if (mine === asked.tasks) set({ tasks: { data: state.tasks.data, loading: false, error: errorText(e) } });
  }
}

// --- an agent's instructions and skills ---

/** Reads what an agent has of instructions and skills; quiet says nothing when that fails (the start screen). */
export async function loadKit(agent: string, quiet = false) {
  try {
    const view = await api.AgentKit(agent);
    set({ kits: { ...state.kits, [agent]: view } });
  } catch (e) {
    if (!quiet) fail(e);
  }
}

/**
 * Saves where an agent's instructions and skills come from and brings them
 * in. It returns why that failed, or nothing when it worked.
 */
export async function saveKit(agent: string, choice: KitChoice): Promise<string> {
  try {
    const view = await api.SetAgentKit(agent, choice);
    set({ kits: { ...state.kits, [agent]: view } });
    patchAgent(agent, { kit: view.choice });
    return '';
  } catch (e) {
    return errorText(e);
  }
}

// --- the app's own version ---

/** While a newer build is being fetched and put in place; the window closes at the end of it. */
export const updating = (u: UpdateState | null) => !!u && ['downloading', 'installing', 'restarting'].includes(u.phase);

function onUpdate(update: UpdateState) {
  const was = state.update;
  set({ update });
  // A version the Portal no longer answers is said once, unasked; after that
  // the rail's mark stays until the app is updated.
  if (update.required && !was?.required && !state.dialog) set({ dialog: { kind: 'update' } });
}

async function loadUpdate() {
  try {
    onUpdate(await api.UpdateState());
  } catch {
    // Nothing is known about a newer build: nothing is shown.
  }
}

/** Asks the Portal now, and says what it found. */
export async function checkForUpdate() {
  try {
    const update = await api.CheckForUpdate();
    set({ update });
    if (update.available || update.required) set({ dialog: { kind: 'update' } });
    else toast(t(update.page ? 'updateUpToDate' : 'updateNoPortal'));
  } catch (e) {
    fail(e);
  }
}

export async function installUpdate() {
  try {
    set({ update: await api.InstallUpdate() });
  } catch (e) {
    // The app has sent the state with the reason in it, and the dialog shows it.
    try {
      set({ update: await api.UpdateState() });
    } catch {
      fail(e);
    }
  }
}

// --- what the built-in slash commands do ---

/** The messages a conversation shows: all of them, or those before the point it is rolled back to. */
export function shownMessages(messages: Message[], revert: string | undefined): Message[] {
  if (!revert) return messages;
  const at = messages.findIndex((m) => m.id === revert);
  return at < 0 ? messages : messages.slice(0, at);
}

function openConversation(): { agent: string; session: string } | null {
  const { agent, session } = state;
  if (agent && session) return { agent, session };
  toast(t('noConversation'));
  return null;
}

export async function compactChat() {
  const open = openConversation();
  if (!open) return;
  updateChat(open.agent, open.session, (c) => ({ ...c, busy: true, error: '' }));
  try {
    await ensureReady(open.agent);
    await api.CompactSession(open.agent, open.session, agentOf(state, open.agent)?.model ?? '');
  } catch (e) {
    updateChat(open.agent, open.session, (c) => ({ ...c, busy: false }));
    fail(e);
  }
}

/** Takes the last message back and hands its text to the composer. */
export async function undoChat() {
  const open = openConversation();
  if (!open) return;
  try {
    await ensureReady(open.agent);
    const before = state.sessions[open.agent]?.list.find((s) => s.id === open.session)?.revert;
    const text = await api.UndoSession(open.agent, open.session);
    const after = state.sessions[open.agent]?.list.find((s) => s.id === open.session)?.revert;
    if (!text && before === after) toast(t('nothingToUndo'));
    else if (text) fillComposer(againOf(open.agent, text));
  } catch (e) {
    fail(e);
  }
}

export async function redoChat() {
  const open = openConversation();
  if (!open) return;
  try {
    await ensureReady(open.agent);
    if (!(await api.RedoSession(open.agent, open.session))) toast(t('nothingToRedo'));
  } catch (e) {
    fail(e);
  }
}

/**
 * Copies the open conversation into a new one and opens it: the messages
 * before `before`, or all that are shown. What `draft` holds waits in the new
 * one's message box.
 */
export async function forkChat(before = '', draft?: Draft) {
  const open = openConversation();
  if (!open) return;
  try {
    await ensureReady(open.agent);
    const copy = await api.ForkSession(open.agent, open.session, before);
    putSession(open.agent, copy);
    if (draft) setDraft(chatKey(open.agent, copy.id), draft);
    openSession(open.agent, copy.id);
    toast(t('forked'));
  } catch (e) {
    fail(e);
  }
}

export async function renameChat(title: string) {
  const open = openConversation();
  if (!open) return;
  const session = state.sessions[open.agent]?.list.find((s) => s.id === open.session);
  if (!title.trim()) toast(t('renameUsage'));
  else if (session) await renameSession(open.agent, session, title);
}

/** The open conversation as Markdown: what was said, with tool calls as one line each. */
function transcriptMarkdown(): { title: string; text: string } | null {
  const open = openConversation();
  if (!open) return null;
  const session = state.sessions[open.agent]?.list.find((s) => s.id === open.session);
  const title = session ? sessionTitle(session, t('untitled')) : t('untitled');
  const lines = [`# ${title}`, ''];
  for (const m of shownMessages(chatOf(state, open.agent, open.session).messages, session?.revert)) {
    lines.push(m.role === 'user' ? `## ${t('you')}` : `## ${open.agent}${m.model ? ` (${m.model})` : ''}`, '');
    for (const p of m.parts) {
      if (p.type === 'text' && p.text) lines.push(p.text.trim(), '');
      if (p.type === 'tool') lines.push(`- \`${p.tool ?? 'tool'}\` ${(p.summary || p.title || '').replace(/\s+/g, ' ')}`.trimEnd(), '');
    }
  }
  return { title, text: lines.join('\n').replace(/\n{3,}/g, '\n\n') };
}

export async function exportChat() {
  const doc = transcriptMarkdown();
  if (!doc) return;
  try {
    const name = doc.title.replace(/[\\/:*?"<>|\s]+/g, ' ').trim().slice(0, 60) || 'conversation';
    const path = await api.SaveText(`${name}.md`, doc.text);
    if (path) toast(t('savedTo', { path }));
  } catch (e) {
    fail(e);
  }
}

/** The open conversation as Markdown, for the caller to put on the clipboard. */
export function chatMarkdown(): string | null {
  return transcriptMarkdown()?.text ?? null;
}

/** OpenCode names a conversation "New session - <time>" until the first reply. */
export function sessionTitle(s: Session, untitled: string): string {
  return !s.title || /^New session - /.test(s.title) ? untitled : s.title;
}
