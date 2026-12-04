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
}

export interface Environment {
  version: string;
  settings: Settings;
  lorPath: string;
  lorVersion: string;
  lorError: string;
  workspaceRoot: string;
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
}

export interface McpServer {
  name: string;
  status: string;
  error?: string;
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
