// The Go side of the app, as the page sees it. In the built app Wails puts the
// bound methods on window.go.main.App and the event functions on
// window.runtime; in `npm run dev` without Wails, mock.ts stands in for both.

export interface Settings {
  lorPath: string;
  workspaceRoot: string;
  kitDir: string;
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

export interface AgentView {
  name: string;
  workspace: string;
  model: string;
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
  callId?: string;
}

export interface Transcript {
  agent: string;
  sessionId: string;
  messages: Message[];
  busy: boolean;
  permissions: Permission[];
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
  /** Why the app cannot install the build by itself: unsigned or folder; empty when it can. */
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
}

export interface Api {
  Environment(): Promise<Environment>;
  SaveSettings(s: Settings): Promise<Environment>;
  PickLor(): Promise<string>;
  PickFolder(title: string, start: string): Promise<string>;
  ListAgents(): Promise<AgentList>;
  CreateCommand(name: string, workspace: string): Promise<string>;
  CreateAgent(name: string, workspace: string): Promise<AgentView>;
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
  UpdateState(): Promise<UpdateState>;
  CheckForUpdate(): Promise<UpdateState>;
  /** Downloads the newer build, puts it in place and restarts the app; settles when the app is about to close. */
  InstallUpdate(): Promise<UpdateState>;
  CompactSession(agent: string, id: string, model: string): Promise<void>;
  /** The text of the message that was taken back; empty when there was none. */
  UndoSession(agent: string, id: string): Promise<string>;
  /** False when nothing was rolled back. */
  RedoSession(agent: string, id: string): Promise<boolean>;
  ForkSession(agent: string, id: string): Promise<Session>;
  /** The path the text was saved to; empty when the user cancelled. */
  SaveText(name: string, text: string): Promise<string>;
  AttachFiles(agent: string): Promise<Attachment[]>;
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
  };
}

const host = window as unknown as Bridge;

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
