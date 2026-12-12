// The store itself: the state, how it changes and how a component reads it,
// and the notes and dialogs over the page. The other modules of this folder
// change the state through set; index.ts names what components may call.

import { useSyncExternalStore } from 'react';
import {
  errorText, windowShows, type AgentKitView, type AgentView, type AppCard, type AppDraft, type AppList, type AppOpening,
  type Attachment, type BrowserProfile, type BrowserState, type Command, type ConnectorProposal, type Environment, type Errand, type McpServer, type Note, type Message, type MobileItem, type MobileRecording, type MobileReplay, type Models,
  type Permission, type Preview, type ProxyView, type Published, type PublishStep, type QuestionRequest, type ScheduledAppView, type ScheduleList,
  type Session, type ToolsStatus, type UpdateState, type WindowTarget,
} from '../api';
import { systemLang, translate, type Key, type Lang } from '../i18n';
import { nameAmong } from '../names';

/** A message the user sent that the server has not echoed back yet. */
export interface Pending {
  id: string;
  text: string;
  afterId: string; // the newest message at the time of sending
  error: string;
  /** Handed to the assistant: until then no message that comes is this one. */
  sent?: boolean;
  /** Messages that came and stand for others on their way: never this one. */
  others?: string[];
  /**
   * A message with the same words failed after a message was taken for it,
   * which may have been this one's: this one has failed with these words if
   * the turn ends before its own comes.
   */
  doubt?: string;
  /** Its send has answered: the assistant has it, and a turn runs for it. */
  kept?: boolean;
}

/** A message written while a turn runs, which waits for the turn to end. */
export interface Queued {
  id: string;
  text: string;
  files: Attachment[];
  pastes: import('../pastedText').PastedText[];
  quotes: string[];
}

export interface Chat {
  /** The permission level picked here that the conversation has not said back yet (levelOf). */
  level?: import('../api').Level;
  messages: Message[];
  pending: Pending[];
  queue: Queued[]; // kept by this window alone: what it has not sent yet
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
  pastes?: import('../pastedText').PastedText[];
  quotes?: string[]; // words quoted from a reply: beside the message, not in it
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
  | { kind: 'rename-agent'; name: string }
  | { kind: 'main-assistant'; name: string; leave?: true }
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
  | { kind: 'app-manage'; id: string; name: string }
  | { kind: 'remove-schedule'; id: string; name: string };

/**
 * What the rail switches between: the agents with their conversations, the
 * scheduled conversations, the connectors, and for a member who signed in to
 * the EFP Portal their apps there.
 */
export type View = 'agents' | 'schedules' | 'connectors' | 'apps';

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
  errands: Errand[]; // what the main assistant handed to the others, the latest first
  notes: Note[]; // what the member asked the main assistant to keep, oldest first
  proposals: ConnectorProposal[]; // the changes to connectors the main assistant proposed, oldest first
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
  schedules: Listing<ScheduleList>;
  appRuns: ScheduledAppView[]; // scheduled app runs going now: their pages load in frames never shown
  view: View;
  connector: string; // what is open in the Connectors view: "portal", "tool:<id>" or "mcp:<name>"; '' for the first there is
  app: string; // the app that is open in the Apps view
  schedule: string; // the schedule open in the Scheduled view; 'new' for one being made, '' for the first there is
  seed: { nonce: number }; // the composer takes the focus when this changes
  drafts: Record<string, Draft>; // by chatKey
  unread: Record<string, true>; // conversations whose turn ended while the user was not looking, by chatKey
  dragging: boolean; // files are being dragged over the window
  dialog: Dialog | null;
  closeAsk: boolean; // the window was closed and Spark asks what that should do (closing.ts)
  toasts: Toast[];
  pane: boolean; // the list column is shown
  // A window of one conversation (internal/bridge): the conversation it was opened
  // on; null in the main window.
  single: WindowTarget | null;
  elsewhere: Record<string, true>; // conversations open in windows of their own, by chatKey; the main window's
  order: Record<string, string[]>; // by agent: the order the member dragged its conversations into; none is by latest activity
  pinned: Record<string, string[]>; // by agent: the conversations pinned to the top of its list, the latest pinned first
  folded: Record<string, string[]>; // by agent: the parts of its list the member folded ('list', or a heading's key)
  panel: Panel | null; // the tab the panel beside the conversation shows; null when it is closed
  preview: PreviewState | null; // what its Preview tab shows
  trial: Trial | null; // the app being made, tried in its App tab (trial.ts)
  alongside: Alongside | null; // the errand whose conversation its Errand tab shows, read only
  browsers: Record<string, BrowserState>; // by agent: its browser, as its Browser tab shows it
  browserProfiles: BrowserProfile[] | null; // the browser's named profiles, on this computer; null until read
  proxy: ProxyView | null; // the connectors' proxy, kept on this computer; null until read
  find: FindRequest | null; // what the find bar of the conversation opened from a search looks for
  indexed: Record<string, number>; // by agent: counts the times more of its conversations became searchable
  mobile: Record<string, MobileRun>; // by agent: the recording its Mobile tab holds (mobile.ts)
  mobileLibrary: Record<string, MobileItem[]>; // by agent: the recordings, scripts and replays in its project
}

/** A recording the Mobile tab holds for an assistant, and what was made of it. */
export interface MobileRun {
  recording: MobileRecording;
  /** What was saved from it, in order. */
  saved: MobileSaved[];
  /** A recording the core handed over that could not be written into the project: kept to save again. */
  unsaved: { name: string; log: unknown; actions: number; error: string } | null;
  /** The replay running, or the last one. */
  replay: MobileReplay | null;
  /** How the last replay ended, once its report was written. */
  replayDone: MobileReplayDone | null;
  /** What is being done: save, compile, extend, finish, replay. */
  busy: string;
  note: { text: string; tone: '' | 'good' | 'bad' } | null;
  /** The Inspector attached to the recording's session; '' until it is ready, or in a build without one. */
  inspector: string;
}

export interface MobileSaved {
  name: string;
  path: string;
  actions: number;
  secrets: number;
  script: { name: string; path: string; grade: string } | null;
}

export interface MobileReplayDone {
  id: string;
  status: string;
  /** The report in the project. */
  path: string;
  failure: { segment: string; step: string } | null;
  passed: number;
  total: number;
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
export type Panel = 'files' | 'preview' | 'terminal' | 'app' | 'browser' | 'mobile' | 'errand';

/** An errand's conversation, shown beside the main assistant's (from) that handed it over. */
export interface Alongside {
  from: string;
  agent: string;
  session: string;
  title: string;
}

/** What the preview panel is asked to show: a file of a project folder, a plan under review, or a block of a reply. */
export type PreviewSource =
  | { kind: 'paste'; artifact: import('../pastedText').PastedText; draftKey?: string }
  | { kind: 'plan'; agent: string; sessionId: string; path: string; fallbackText?: string }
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

export const emptyChat: Chat = {
  messages: [], pending: [], queue: [], permissions: [], questions: [], busy: false, retry: '', error: '', loaded: false, live: false,
};

export const emptyDraft: Draft = { text: '', files: [] };

export const noListing = { data: null, loading: false, error: '' };

export let state: State = {
  booted: false, env: null, lang: systemLang(), dark: false,
  agents: [], agentsError: '', errands: [], notes: [], proposals: [], agent: '', session: '',
  sessions: {}, chats: {}, models: {}, commands: {}, mcp: {}, tools: null, toolsBusy: '', update: null,
  kits: {}, apps: noListing, running: null, opening: '', icons: {}, making: [], publish: null, schedules: noListing, appRuns: [],
  view: 'agents', connector: '', app: '', schedule: '', seed: { nonce: 0 }, drafts: {}, unread: {}, dragging: false,
  dialog: null, closeAsk: false, toasts: [], pane: true, single: null, elsewhere: {}, order: {}, pinned: {}, folded: {}, panel: null, preview: null, trial: null, alongside: null,
  browsers: {}, browserProfiles: null, proxy: null, find: null, indexed: {}, mobile: {}, mobileLibrary: {},
};

const listeners = new Set<() => void>();

export function set(patch: Partial<State>) {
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

export function t(key: Key, vars?: Record<string, string>) {
  return translate(state.lang, key, vars);
}

export const chatKey = (agent: string, session: string) => `${agent}\n${session}`;

export function chatOf(s: State, agent: string, session: string): Chat {
  return s.chats[chatKey(agent, session)] ?? emptyChat;
}

export function updateChat(agent: string, session: string, change: (c: Chat) => Chat) {
  const key = chatKey(agent, session);
  set({ chats: { ...state.chats, [key]: change(state.chats[key] ?? emptyChat) } });
}

export function agentOf(s: State, name: string): AgentView | undefined {
  return s.agents.find((a) => a.name === name);
}

/** What the page calls the assistant named name: its display name, else the name (names.ts). */
export const shownOf = (s: State, name: string) => nameAmong(s.agents, name);

/** That, now: for what is said once, such as a note. */
export const shown = (name: string) => shownOf(state, name);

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
