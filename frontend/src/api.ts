// The Go side of the app, as the page sees it. In the built app Wails puts the
// bound methods on window.go.main.App and the event functions on
// window.runtime; in `npm run dev` without Wails, mock.ts stands in for both.

export interface Settings {
  lorPath: string;
  workspaceRoot: string;
  demo: boolean;
  language: string;
  theme: string;
  /** The EFP Portal to take connector settings from; empty for the one this build was made for. */
  portalUrl: string;
}

export interface Environment {
  version: string;
  settings: Settings;
  lorPath: string;
  lorVersion: string;
  lorError: string;
  workspaceRoot: string;
  /** The Portal this build uses when the settings name none; may be empty. */
  portalDefault: string;
}

export type ConnState = 'stopped' | 'starting' | 'ready' | 'error';

/** Where an agent's instructions and skills come from. */
export interface KitChoice {
  /** '' for none, 'folder' for a folder on this computer, 'type' for an assistant type of the EFP Portal. */
  kind: '' | 'folder' | 'type';
  folder?: string;
  typeId?: string;
  /** The type's name when it was chosen, to show while signed out. */
  typeName?: string;
}

export interface KitSkill {
  name: string;
  description: string;
}

/** What an agent has of instructions and skills. */
export interface KitStatus {
  agent: string;
  /** It has an AGENTS.md. */
  agents: boolean;
  instructions: string[];
  skills: KitSkill[];
  /** Skills that were left out, and why, a line each. */
  skipped: string[];
  /** Why they are not what was asked for. */
  error: string;
  /** The running server was started with other ones and was busy: these wait for the next start. */
  pending: boolean;
}

export interface AgentKitView {
  choice: KitChoice;
  status: KitStatus;
}

export interface AgentView {
  name: string;
  workspace: string;
  model: string;
  kit: KitChoice;
  managed: boolean;
  sandbox: string; // running, stopped, unknown, missing
  state: ConnState;
  detail: string;
  fields: Record<string, string>;
}

export interface AgentList {
  agents: AgentView[];
  error: string;
}

export interface AgentStatus {
  name: string;
  state: ConnState;
  detail: string;
}

export interface Session {
  id: string;
  title: string;
  created: number;
  updated: number;
  /** Set while the conversation is rolled back: the first message that is undone. */
  revert?: string;
}

export interface SessionList {
  sessions: Session[];
  live: boolean;
}

export interface Part {
  id: string;
  type: 'text' | 'reasoning' | 'tool' | 'file' | string;
  text?: string;
  tool?: string;
  status?: string;
  title?: string;
  summary?: string;
  input?: string;
  output?: string;
  callId?: string;
  /** The change the tool made to a file, or proposes, as a unified diff. */
  diff?: string;
  /** The agent's to-do list as a to-do tool left it. */
  todos?: Todo[];
  /** What a subagent the task tool started has done so far. */
  steps?: Step[];
}

export interface Todo {
  content: string;
  /** pending, in_progress, completed or cancelled. */
  status: string;
  priority?: string;
}

export interface Step {
  tool: string;
  title?: string;
  status?: string;
}

export interface Message {
  id: string;
  sessionId: string;
  role: string;
  created: number;
  completed: number;
  model?: string;
  error?: string;
  cost?: number;
  tokens?: number;
  parts: Part[];
}

export interface Permission {
  id: string;
  sessionId: string;
  tool: string;
  title: string;
  patterns: string[];
  detail?: string;
  /** The change to a file the agent asks to make, when it says. */
  diff?: string;
  callId?: string;
}

export interface QuestionOption {
  label: string;
  description?: string;
}

/** One thing the agent asks in the middle of a turn. */
export interface Question {
  text: string;
  header?: string;
  options: QuestionOption[];
  /** Several options may be picked. */
  multiple?: boolean;
  /** An answer of the user's own may be typed. */
  custom: boolean;
}

/** A turn that waits for the user's answers: one question or a few, answered together. */
export interface QuestionRequest {
  id: string;
  sessionId: string;
  questions: Question[];
  callId?: string;
}

export interface Transcript {
  agent: string;
  sessionId: string;
  messages: Message[];
  busy: boolean;
  permissions: Permission[];
  questions: QuestionRequest[];
  live: boolean;
}

export interface MessageUpdate {
  agent: string;
  sessionId: string;
  message: Message; // header and changed parts
  order: string[]; // ids of all visible parts
}

export interface SessionStatus {
  agent: string;
  sessionId: string;
  busy: boolean;
  retry?: string;
}

export interface SessionUpdate {
  agent: string;
  session: Session;
  removed: boolean;
}

export interface ChatError {
  agent: string;
  sessionId: string;
  message: string;
}

export interface PermissionRequest {
  agent: string;
  sessionId: string;
  permission: Permission;
}

export interface PermissionResolved {
  agent: string;
  sessionId: string;
  id: string;
}

export interface QuestionAsked {
  agent: string;
  sessionId: string;
  question: QuestionRequest;
}

export interface QuestionResolved {
  agent: string;
  sessionId: string;
  id: string;
}

export interface Model {
  id: string;
  name: string;
  provider: string;
  providerName: string;
}

export interface Models {
  default: string;
  items: Model[];
}

export interface Command {
  name: string;
  description: string;
  /** Where the server has it from: skill, mcp (a prompt of an MCP server) or command. */
  source?: string;
}

export interface McpServer {
  name: string;
  /** connected, disabled, failed, needs_auth or needs_client_registration. */
  status: string;
  error?: string;
}

/** One tool of a connector: a program the app runs on this PC for an agent. */
export interface HostTool {
  name: string;
  /** What the agent types; empty for a helper of another tool. */
  command: string;
  about: string;
  size: number;
  installed: boolean;
}

/** A connector whose tools run on this PC with settings from the EFP Portal. */
export interface ToolConnector {
  id: string;
  title: string;
  about: string;
  /** Whose settings they are: member, group or platform. */
  source: string;
  on: boolean;
  /** unavailable, not_set_up, off, downloading, failed or ready. */
  state: string;
  progress: number;
  error: string;
  /** What switching it on still has to download, in bytes. */
  size: number;
  tools: HostTool[];
}

export interface ToolsStatus {
  portal: string;
  signedIn: boolean;
  signingIn: boolean;
  user: string;
  error: string;
  /** The Portal no longer answers this version of the app; the tools wait for the update. */
  outdated: boolean;
  checked: number;
  settingsUrl: string;
  connectors: ToolConnector[];
  /** The presets the Portal keeps for kinds of work: instructions and skills to start an agent with. */
  assistantTypes: AssistantType[];
}

export interface AssistantType {
  id: string;
  name: string;
  description: string;
  icon: string;
}

/** One app on the Portal the member can open. */
export interface PortalApp {
  id: string;
  name: string;
  description: string;
  owner: string;
  mine: boolean;
  /** Opening it leads somewhere now. */
  ready: boolean;
  /** The app itself. */
  url: string;
  /** Its page on the Portal. */
  page: string;
}

export interface PortalApps {
  /** False: this Portal has no apps. */
  enabled: boolean;
  /** The Portal's own list. */
  page: string;
  apps: PortalApp[];
}

/** One of the member's tasks on the Portal. */
export interface PortalTask {
  id: string;
  title: string;
  /** queued, running, done, failed, blocked, stale, cancelled, pending_restart or cancel_failed. */
  status: string;
  assistant: string;
  /** UTC, as the Portal writes a time. */
  created: string;
  updated: string;
  page: string;
}

export interface PortalTasks {
  page: string;
  tasks: PortalTask[];
}

/** The app's own version, and the newer build the EFP Portal offers. */
export interface UpdateState {
  version: string;
  /** A newer version on offer; empty when there is none. */
  available: string;
  /** What installing it downloads, in bytes. */
  size: number;
  /** The Portal no longer answers this version. */
  required: boolean;
  /** Why the app cannot install the build by itself: folder (its folder cannot be written to) or http (the Portal is reached without HTTPS); empty when it can. */
  blocked: string;
  /** Where the member gets a build by hand; empty when no Portal is set. */
  page: string;
  /** checking, downloading, installing or restarting; empty when nothing is under way. */
  phase: string;
  progress: number;
  error: string;
  checked: number;
}

export interface Attachment {
  name: string;
  path: string;
  /** A picture to show for it in the composer; the page's own, never sent to Go. */
  preview?: string;
}

export interface Api {
  Environment(): Promise<Environment>;
  SaveSettings(s: Settings): Promise<Environment>;
  PickLor(): Promise<string>;
  PickFolder(title: string, start: string): Promise<string>;
  ListAgents(): Promise<AgentList>;
  CreateCommand(name: string, workspace: string): Promise<string>;
  CreateAgent(name: string, workspace: string, kit: KitChoice): Promise<AgentView>;
  /** Why a source of instructions and skills cannot be used for a new agent; empty when it can. */
  CheckAgentKit(kit: KitChoice): Promise<string>;
  AgentKit(name: string): Promise<AgentKitView>;
  /**
   * Saves where the instructions and skills come from and brings them in; a connected agent starts again for it,
   * unless it is in the middle of a turn: then it keeps what it has, and the status says the rest waits.
   */
  SetAgentKit(name: string, kit: KitChoice): Promise<AgentKitView>;
  AdoptAgent(name: string, workspace: string): Promise<AgentView>;
  StartAgent(name: string): Promise<void>;
  StopAgent(name: string): Promise<void>;
  RemoveAgent(name: string, deleteSandbox: boolean): Promise<void>;
  SetAgentModel(name: string, model: string): Promise<void>;
  ListSessions(agent: string): Promise<SessionList>;
  CreateSession(agent: string): Promise<Session>;
  RenameSession(agent: string, id: string, title: string): Promise<void>;
  DeleteSession(agent: string, id: string): Promise<void>;
  GetTranscript(agent: string, id: string): Promise<Transcript>;
  SendMessage(agent: string, sessionId: string, text: string, model: string): Promise<void>;
  Abort(agent: string, sessionId: string): Promise<void>;
  ReplyPermission(agent: string, permissionId: string, response: string): Promise<void>;
  /** One list of answers per question, in the order they were asked. */
  ReplyQuestion(agent: string, questionId: string, answers: string[][]): Promise<void>;
  RejectQuestion(agent: string, questionId: string): Promise<void>;
  ListModels(agent: string): Promise<Models>;
  ListCommands(agent: string): Promise<Command[]>;
  McpStatus(agent: string): Promise<McpServer[]>;
  SetMcpEnabled(agent: string, name: string, on: boolean): Promise<McpServer[]>;
  ToolsStatus(): Promise<ToolsStatus>;
  RefreshTools(): Promise<ToolsStatus>;
  /** Opens the Portal's approval page in the browser; settles when the member answered there. */
  PortalSignIn(): Promise<ToolsStatus>;
  PortalCancelSignIn(): Promise<ToolsStatus>;
  PortalSignOut(): Promise<ToolsStatus>;
  /** Switching on downloads the connector's tools in the background. */
  SetToolConnector(id: string, on: boolean): Promise<ToolsStatus>;
  /** The member's apps on the Portal; needs the sign-in. */
  PortalApps(): Promise<PortalApps>;
  /** The member's own tasks on the Portal; needs the sign-in. */
  PortalTasks(): Promise<PortalTasks>;
  UpdateState(): Promise<UpdateState>;
  CheckForUpdate(): Promise<UpdateState>;
  /** Downloads the newer build, puts it in place and restarts the app; settles when the app is about to close. */
  InstallUpdate(): Promise<UpdateState>;
  CompactSession(agent: string, id: string, model: string): Promise<void>;
  /** The text of the message that was taken back; empty when there was none. */
  UndoSession(agent: string, id: string): Promise<string>;
  /** False when nothing was rolled back. */
  RedoSession(agent: string, id: string): Promise<boolean>;
  /** Takes back a message of the user and what followed it, files included, to send it again; stops a running turn first. */
  RewindSession(agent: string, id: string, messageId: string): Promise<void>;
  ForkSession(agent: string, id: string): Promise<Session>;
  /** The path the text was saved to; empty when the user cancelled. */
  SaveText(name: string, text: string): Promise<string>;
  AttachFiles(agent: string): Promise<Attachment[]>;
  /** Files dropped on the window, by their paths on this computer. */
  AttachPaths(agent: string, paths: string[]): Promise<Attachment[]>;
  /** Something pasted, its content in base64. */
  AttachData(agent: string, name: string, data: string): Promise<Attachment>;
  /** Asks for the user's eye while the window is behind others (Windows flashes the taskbar button). */
  Attention(): Promise<void>;
  OpenWorkspace(agent: string): Promise<void>;
  OpenExternal(url: string): Promise<void>;
}

interface Bridge {
  go?: { main?: { App?: Api } };
  runtime?: {
    EventsOn(event: string, handler: (payload: never) => void): () => void;
    WindowMinimise?(): void;
    WindowToggleMaximise?(): void;
    WindowIsMaximised?(): Promise<boolean>;
    Quit?(): void;
    OnFileDrop?(callback: (x: number, y: number, paths: string[]) => void, useDropTarget: boolean): void;
  };
}

const host = window as unknown as Bridge;

/** Calls back with the paths of files dropped anywhere on the window. */
export function onFileDrop(callback: (paths: string[]) => void) {
  host.runtime?.OnFileDrop?.((_x, _y, paths) => callback(paths), false);
}

/** The window has no title bar of its own: the page draws the buttons and calls these. */
export const appWindow = {
  minimize: () => host.runtime?.WindowMinimise?.(),
  toggleMaximize: () => host.runtime?.WindowToggleMaximise?.(),
  isMaximized: (): Promise<boolean> => host.runtime?.WindowIsMaximised?.() ?? Promise.resolve(false),
  close: () => host.runtime?.Quit?.(),
};

export const api: Api = new Proxy({} as Api, {
  get(_target, method: string) {
    return (...args: unknown[]) => {
      const app = host.go?.main?.App as unknown as Record<string, (...a: unknown[]) => Promise<unknown>> | undefined;
      if (!app || typeof app[method] !== 'function') {
        return Promise.reject(new Error(`the app backend has no ${method}`));
      }
      return app[method](...args);
    };
  },
});

export function on<T>(event: string, handler: (payload: T) => void): () => void {
  return host.runtime!.EventsOn(event, handler as (payload: never) => void);
}

/** Wails rejects with the Go error's text, not an Error. */
export function errorText(e: unknown): string {
  if (typeof e === 'string') return e;
  if (e instanceof Error) return e.message;
  return String(e);
}
