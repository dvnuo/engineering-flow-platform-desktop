// The Go side of the app, as the page sees it. In the built app Wails puts the
// bound methods on window.go.desktop.App and the event functions on
// window.runtime; in `npm run dev` without Wails, mock.ts stands in for both.

export interface Settings {
  lorPath: string;
  workspaceRoot: string;
  demo: boolean;
  language: string;
  theme: string;
  /** The EFP Portal to take connector settings from; empty for the one this build was made for. */
  portalUrl: string;
  /** Assistants may not use the browser beside their conversation. */
  noBrowser: boolean;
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
  /** This computer has the engine the browser beside a conversation needs (WebView2 on Windows; WKWebView on macOS 11 or later). */
  browser: boolean;
}

/** Where the browser's page goes, in the page's CSS pixels, and their size on the screen. */
export interface BrowserBox {
  x: number;
  y: number;
  width: number;
  height: number;
  scale: number;
}

/** What the assistant would do in the browser, waiting for the member's OK. */
export interface BrowserAsk {
  id: string;
  /** In the assistant's words: click [3] button "Send". */
  action: string;
  /** The page's host. */
  site: string;
  why: string;
  /** The number of the tab it is about. */
  tab: number;
}

/** A question the page asked, which the member answers. */
export interface BrowserDialog {
  kind: 'confirm' | 'prompt' | 'leave';
  message: string;
  default: string;
}

/** One tab of an assistant's browser, as the strip shows it. */
export interface BrowserTabInfo {
  /** Its number, which stays while it is open. */
  id: number;
  title: string;
  url: string;
  loading: boolean;
  /** Its page asks the member something. */
  asking: boolean;
}

/** An assistant's browser, as its Browser tab shows it: its tabs, and the one in use. */
export interface BrowserState {
  agent: string;
  /** In the strip's order. */
  tabs: BrowserTabInfo[];
  /** The number of the tab in use (shown, and the one the assistant acts on); 0 when there is none. */
  active: number;
  /** The tab in use has a page. */
  open: boolean;
  url: string;
  title: string;
  loading: boolean;
  canBack: boolean;
  canForward: boolean;
  /** The member took it over: the assistant waits. */
  held: boolean;
  /** The assistant runs a command in it now. */
  driving: boolean;
  ask: BrowserAsk | null;
  dialog: BrowserDialog | null;
  /** Why the tab's last page did not open, or that it stopped working. */
  problem: string;
}

/** A sheet of a workbook, as Excel shows its cells. */
export interface Sheet {
  name: string;
  hidden?: boolean;
  rows: string[][];
  /** Only the first rows or columns are here. */
  more?: boolean;
}

export type PreviewKind =
  | 'page' | 'pdf' | 'image' | 'video' | 'audio' | 'markdown' | 'text' | 'csv' | 'sheet' | 'docx' | 'diagram' | 'other';

/** What the preview panel shows: a file of the project folder, or a page a reply wrote out. */
export interface Preview {
  /** A preview served to the panel's frame; ended with PreviewEnd. */
  id?: string;
  kind: PreviewKind;
  name: string;
  /** Its path in the sandbox, /workspace/...; none for a page of a reply. */
  path?: string;
  size: number;
  /** Which version of the file this is. */
  stamp?: string;
  /** Where a page, a PDF, a picture or a video is served. */
  url?: string;
  text?: string;
  /** What text is written in, by its extension. */
  language?: string;
  /** A document's bytes, base64. */
  data?: string;
  sheets?: Sheet[];
  /** Only the start of the file is here. */
  more?: boolean;
  /** The computer's own app for it may open it. */
  openable?: boolean;
}

/** One file or folder of a folder of the project. */
export interface FileEntry {
  name: string;
  /** In the sandbox: /workspace/... */
  path: string;
  dir: boolean;
  size: number;
  /** Unix milliseconds. */
  modified: number;
}

export interface FileList {
  path: string;
  entries: FileEntry[];
  /** The folder has more than were listed. */
  more: boolean;
}

/** An assistant's terminal as a page opens it. */
export interface TerminalView {
  /** Changes when a new shell starts. */
  id: string;
  running: boolean;
  /** base64: the end of what it drew so far. */
  drawn: string;
  /** Where in all it drew that ends: output from before it is drawn already. */
  at: number;
  code: number;
  /** Why it ended, when it did not end by itself. */
  note: string;
}

/** terminal:output — data (base64) starts at from in all the terminal drew. */
export interface TerminalOutput {
  id: string;
  data: string;
  from: number;
}

/** terminal:exit */
export interface TerminalExit {
  id: string;
  code: number;
  note: string;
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
  /** Markdown under the greeting of a conversation with no messages yet; empty for none. */
  welcome: string;
  /** The prompts such a conversation offers to start with. */
  cards: StarterCard[];
}

/**
 * A prompt to start a conversation with, from the kit's portal/cards.yaml, as
 * the hosted runtime reads it for the Portal. A card with `input` asks for one
 * value, put in place of {{input}} in its prompt; one with `fields` and a
 * `template` asks for each field and puts the values in the template.
 */
export interface StarterCard {
  title: string;
  description: string;
  /** A Lucide icon's name. */
  icon: string;
  prompt: string;
  input?: StarterInput;
  fields?: StarterField[];
  template?: string;
}

export interface StarterInput {
  label: string;
  placeholder: string;
  /** A list to pick from (jira.issues), when the Portal offers it to Spark; a plain text box otherwise. */
  source?: string;
  /** What narrows that list; text may name another field of the form as {{name}}. */
  params?: Record<string, unknown>;
  multiline?: boolean;
}

/** A list the Portal offers a starter card's field to pick from (its DESKTOP_CONTRACT.md, section 15). */
export interface StarterSource {
  id: string;
  /** The connector a member sets up for it, such as jira. */
  connector: string;
  /** Whether typing asks the Portal again; the others are a short list filtered here. */
  searchable: boolean;
}

/** What one request for a list says: what was typed, the params with the form's values in them, the values used before. */
export interface StarterAsk {
  q: string;
  params: Record<string, string[]>;
  recent: string[];
}

/** One row of a list. `value` is what a pick puts into the prompt; the rest is only shown. */
export interface StarterItem {
  value: string;
  title: string;
  subtitle?: string;
  /** An instant, shown as "2 hours ago". */
  meta?: string;
  badge?: string;
  status?: string;
  count?: number;
  /** Values the row offers the form's other fields, by their names. */
  fields?: Record<string, string>;
}

export interface StarterGroup {
  id: string;
  items: StarterItem[];
}

export interface StarterList {
  source: string;
  /** ok, not_configured (the member has not set up `connector`) or unavailable (`reason` says how). */
  state: string;
  groups: StarterGroup[];
  connector: string;
  reason: string;
  /** shared: the connector signs in with shared credentials; unknown: the member was not found there. */
  identity: string;
}

export interface StarterField {
  name: string;
  label: string;
  type: 'text' | 'textarea' | 'choice' | 'file';
  placeholder: string;
  required: boolean;
  source?: string;
  params?: Record<string, unknown>;
  options?: { value: string; label: string }[];
  multiple?: boolean;
  /** A file's endings, such as .pdf, in lower case. */
  accept?: string[];
  default?: string | string[];
}

export interface AgentKitView {
  choice: KitChoice;
  status: KitStatus;
}

export interface AgentView {
  name: string;
  workspace: string;
  model: string;
  /** The thinking level picked, an OpenCode variant name such as high; empty for the model's default. */
  effort: string;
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

/** The model or thinking level of an agent changed, in this window or another; a field left out did not change. */
export interface AgentChoice {
  name: string;
  model?: string;
  effort?: string;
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
  /** "skill" is the skill a user's message called: title is its name, text what was sent of it. */
  type: 'text' | 'reasoning' | 'tool' | 'file' | 'skill' | string;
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
  /** The thinking level the message was answered with; missing for the model's default. */
  variant?: string;
  error?: string;
  cost?: number;
  tokens?: number;
  /** What the conversation took of the model's context window at this reply: everything sent and written, cached included. */
  context?: number;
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

/** A conversation that has every word looked for, in its title or in one of its messages. */
export interface SearchHit {
  sessionId: string;
  title: string;
  updated: number;
  /** The first message that has the words, who wrote it and a piece of it around them; none when only the title has them. */
  messageId?: string;
  role?: string;
  snippet?: string;
  /** How many messages have the words. */
  matches: number;
}

export interface SearchResult {
  agent: string;
  query: string;
  hits: SearchHit[];
  /** Conversations with no copy on this computer yet, whose messages were not searched. */
  pending: number;
  /** Those are being fetched; chat:indexed says when more can be searched. */
  fetching: boolean;
}

export interface SearchIndexed {
  agent: string;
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
  /** Its thinking levels (OpenCode's variants), from least to most thinking; empty when it has no such choice. */
  variants: string[];
  /** The newest model of its family at its provider: the menu shows these, the others under "More models". */
  latest: boolean;
  /** Its context window in tokens; missing when the server does not say. */
  context?: number;
}

/** One input of a connector's form, as the Portal lays it out. */
export interface FormField {
  kind: 'toggle' | 'text' | 'secret' | 'number' | 'select' | 'multiselect';
  name: string;
  label: string;
  placeholder?: string;
  hint?: string;
  options?: { value: string; label: string }[];
  /** A select that also offers the names of the cards of this kind in the form. */
  choices_from?: string;
  min?: number;
  max?: number;
  value?: FormValue;
}

export type FormValue = string | boolean | string[];

/** Cards of one kind (instances, accounts): each card holds the fields, and its key matches it to what is stored. */
export interface FormRows {
  kind: 'rows';
  name: string;
  title: string;
  add: string;
  fields: FormField[];
  rows: { key: Record<string, string>; values: Record<string, FormValue> }[];
}

export type FormItem = FormField | FormRows | { kind: 'note'; label: string } | { kind: 'heading'; label: string };

/** A connector's settings as the Portal lets the app change them (the Portal's DESKTOP_CONTRACT.md, section 13). */
export interface ConnectorForm {
  id: string;
  title: string;
  about: string;
  /** custom: the member's own; system: their group's or the platform's Default connectors. */
  mode: 'custom' | 'system';
  managed: boolean;
  editable: boolean;
  group: string;
  defaults: boolean;
  items: FormItem[];
}

export interface ConnectorSaved {
  level: 'success' | 'warning' | 'error';
  message: string;
  connector: ConnectorForm;
}

/** What a save sends: the fields, and the cards of each kind in their order. */
export interface ConnectorBody {
  values: Record<string, FormValue>;
  rows: Record<string, { key: Record<string, string>; values: Record<string, FormValue> }[]>;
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
  /** How the message OpenCode makes of the command begins: such a message shows as the command. */
  lead?: string;
  /** What follows the lead in such a message is the words typed after the command. */
  words?: boolean;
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

/** One Spark app the member may open: pages that run in Spark, from the Portal or a folder of theirs. */
export interface AppCard {
  id: string;
  name: string;
  description: string;
  owner: string;
  mine: boolean;
  /** The start of the commit it runs; "local" for one from a folder. */
  version: string;
  /** What it asks for: "files", "connector:<id>". */
  permissions: string[];
  hasIcon: boolean;
  /** Its page on the Portal; "" for one from a folder. */
  page: string;
  /** The member allowed what it asks for now. */
  allowed: boolean;
  /** Opened from a folder on this computer (developer mode). */
  local: boolean;
  folder: string;
}

export interface AppList {
  /** False: this Portal has no apps. */
  enabled: boolean;
  /** The Portal's own list. */
  page: string;
  apps: AppCard[];
}

/** Opening an app: the question to ask the member first, or the open session and its frame's address. */
export interface AppOpening {
  ask: boolean;
  app: AppCard;
  session: string;
  url: string;
  allowed: string[];
}

export interface AppError {
  code: number;
  message: string;
}

/** What one call of an app answers. */
export interface AppAnswer {
  result?: unknown;
  error?: AppError;
}

export interface AppFolder {
  id: string;
  path: string;
  name: string;
}

/** What the member allowed an app, and the folders they gave it. */
export interface AppGrant {
  allowed: boolean;
  permissions: string[];
  folders: AppFolder[];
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

/** An app being made on this computer, in a folder of an assistant's project. */
export interface AppDraft {
  id: string;
  agent: string;
  folder: string;
  /** In the assistant's sandbox: /workspace/apps/... */
  path: string;
  /** What its efp-app.json says now. */
  name: string;
  description: string;
  /** Why it does not open as it is; empty when it does. */
  problem: string;
  missing: boolean;
  /** owner/name, once published. */
  repo: string;
  /** Its app on the Portal, once published. */
  appId: string;
  created: number;
  published: number;
}

/** Who may open a Spark app: the member only, their group, or every member of the Portal. */
export type AppVisibility = 'private' | 'public' | 'platform';

/** Whether an app can be published now, and where it goes. */
export interface PublishReady {
  ready: boolean;
  problem: string;
  githubHost: string;
  /** The member's account on that GitHub, which owns the repositories. */
  account: string;
  /** The account the Portal reads app repositories with: it is invited to each. */
  serviceAccount: string;
  visibilities: AppVisibility[];
}

/** How one step of a publication goes. */
export interface PublishStep {
  draft: string;
  step: 'check' | 'repository' | 'push' | 'invite' | 'register' | 'deploy';
  state: 'running' | 'done' | 'failed';
  note: string;
}

/** One of the member's own Spark apps, as its owner manages it. */
export interface ManagedApp {
  id: string;
  name: string;
  description: string;
  visibility: AppVisibility;
  /** The repository's page. */
  repo: string;
  ref: string;
  enabled: boolean;
  deployed: boolean;
  commit: string;
  /** A release still running; empty for none. */
  deploying: string;
  canRollBack: boolean;
}

/** One deployment or rollback of an app. */
export interface AppRelease {
  id: string;
  kind: 'deploy' | 'rollback';
  status: 'queued' | 'running' | 'succeeded' | 'failed';
  commit: string;
  message: string;
  by: string;
  started: string;
  finished: string;
  current: boolean;
  error: string;
  steps: Array<{ name: string; status: string }>;
}

export interface ManagedView {
  app: ManagedApp;
  releases: AppRelease[];
}

export interface Published {
  app: ManagedApp;
  release: AppRelease;
}

/** Who may open a shared conversation's link: the member's group, every member signed in to the Portal, or anyone. */
export type ShareScope = 'group' | 'members' | 'anyone';

/** The conversation a window of its own shows. */
export interface WindowTarget {
  agent: string;
  session: string;
}

/** Which conversations are open in windows of their own, as the main window hears it. */
export interface WindowsOpen {
  open: WindowTarget[];
}

/** How a conversation is shared on the Portal. */
export interface ShareState {
  shared: boolean;
  url?: string;
  scope?: ShareScope;
  /** When the link was made and the copy last sent, in UTC as the Portal writes a time. */
  created?: string;
  updated?: string;
  messages?: number;
  /** The member's group on the Portal. */
  groupName: string;
  /** Whether this Portal allows a link for anyone. */
  anyoneEnabled: boolean;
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
  /** An OpenCode variant name, or empty for the model's default. */
  SetAgentEffort(name: string, effort: string): Promise<void>;
  ListSessions(agent: string): Promise<SessionList>;
  CreateSession(agent: string): Promise<Session>;
  RenameSession(agent: string, id: string, title: string): Promise<void>;
  DeleteSession(agent: string, id: string): Promise<void>;
  GetTranscript(agent: string, id: string): Promise<Transcript>;
  /** An agent's conversations by their titles and by what was said in them, newest first. */
  SearchChats(agent: string, query: string): Promise<SearchResult>;
  /** Model and thinking level are empty for the defaults. */
  SendMessage(agent: string, sessionId: string, text: string, model: string, effort: string): Promise<void>;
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
  /** A connector's settings as a form; fails when the Portal does not let the app change it. */
  ConnectorForm(id: string): Promise<ConnectorForm>;
  /** Stores the form on the Portal as the member's own settings, then reads the connectors again. */
  SaveConnector(id: string, body: ConnectorBody): Promise<ConnectorSaved>;
  SetConnectorMode(id: string, mode: 'custom' | 'system'): Promise<ConnectorSaved>;
  /** The Spark apps the member may open; needs the sign-in. */
  AppList(): Promise<AppList>;
  /** An app's icon as a data: address; "" for none. */
  AppIcon(id: string): Promise<string>;
  /** Opens an app of a list read afresh; ask is true while the member has not allowed it what it asks for. */
  AppOpen(id: string): Promise<AppOpening>;
  /** Opens an app from a folder on this computer; "" asks for the folder. */
  AppOpenFolder(folder: string): Promise<AppOpening>;
  /** Records that the member allowed the app what it asks for now. */
  AppAllow(id: string): Promise<void>;
  /** One call of an app's frame; params is JSON text. */
  AppCall(session: string, method: string, params: string): Promise<AppAnswer>;
  AppClose(session: string): Promise<void>;
  AppGrants(id: string): Promise<AppGrant>;
  /** Takes back what the member allowed the app; it asks again next time. */
  AppForget(id: string): Promise<void>;
  /** Opens an app of an assistant's project beside its conversation, with Spark's helper in its pages. */
  AppTry(agent: string, folder: string): Promise<AppOpening>;
  /** Which version of an app's folder is on disk: it changes when a file in it does. */
  AppFolderStamp(folder: string): Promise<string>;
  /** The answer to what the assistant asked of the tried app (appdev:command): JSON, or why not. */
  AppDevAnswer(id: string, result: string, problem: string): Promise<void>;
  /** A picture of the tried app with the member's marks, put in the project's uploads folder. */
  AppTrialPicture(agent: string, box: { x: number; y: number; width: number; height: number; scale: number }): Promise<Attachment>;
  /** The apps being made on this computer, newest first. */
  AppDrafts(): Promise<AppDraft[]>;
  /** Makes a new app in an assistant's project, under apps/, with Spark's guide beside it. */
  AppNew(agent: string, name: string, description: string): Promise<AppDraft>;
  /** Takes an app off the list of those being made; its folder, repository and app on the Portal stay. */
  AppDraftForget(id: string): Promise<void>;
  /** Whether an app can be published now (the GitHub connector, the Portal), and where it goes. */
  AppPublishReady(): Promise<PublishReady>;
  /** Pushes the app's folder to its repository and has the Portal deploy it; the steps come as apps:publish. */
  AppPublish(id: string, visibility: AppVisibility | ''): Promise<Published>;
  /** The member's own Spark apps on the Portal, deployed or not. */
  AppMine(): Promise<ManagedApp[]>;
  AppManage(id: string): Promise<ManagedView>;
  AppSetVisibility(id: string, visibility: AppVisibility): Promise<ManagedApp>;
  /** Deploys what was pushed last, and settles when it ended. */
  AppDeploy(id: string): Promise<ManagedView>;
  /** Returns to the version before the current one, and settles when it ended. */
  AppRollBack(id: string): Promise<ManagedView>;
  /** Deletes the app on the Portal; its repository stays. */
  AppDelete(id: string): Promise<void>;
  /** The member's own tasks on the Portal; needs the sign-in. */
  PortalTasks(): Promise<PortalTasks>;
  /** The lists a starter card's field may pick from; none while Spark is not signed in to the Portal. */
  StarterSources(): Promise<StarterSource[]>;
  /** One such list: the member's recent work, which the Portal reads with their own connector settings. */
  StarterSuggestions(source: string, ask: StarterAsk): Promise<StarterList>;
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
  /** Copies a conversation into a new one: the messages before `before`, or all that are shown when it is empty. */
  ForkSession(agent: string, id: string, before: string): Promise<Session>;
  /** The path the text was saved to; empty when the user cancelled. */
  SaveText(name: string, text: string): Promise<string>;
  AttachFiles(agent: string): Promise<Attachment[]>;
  /** A folder the user picks: one outside the project is copied into its uploads folder. Empty when cancelled. */
  AttachFolder(agent: string, title: string): Promise<Attachment[]>;
  /** Files and folders dropped on the window, by their paths on this computer. */
  AttachPaths(agent: string, paths: string[]): Promise<Attachment[]>;
  /** Something pasted, its content in base64. */
  AttachData(agent: string, name: string, data: string): Promise<Attachment>;
  /** A picture in the agent's project folder, by its path in the sandbox (/workspace/...), as a data: address. */
  ReadImage(agent: string, path: string): Promise<string>;
  /** Which version of that picture is in the folder now: changes when it is written anew. */
  ImageStamp(agent: string, path: string): Promise<string>;
  /** Whether a conversation is shared on the Portal, and with whom it may be; needs the sign-in. */
  ShareState(agent: string, session: string): Promise<ShareState>;
  /** Sends the Portal a copy of the conversation as it is now, for that audience; the link stays the same. */
  ShareSession(agent: string, session: string, scope: ShareScope): Promise<ShareState>;
  /** Changes who may open the link; the copy stays as it was. */
  SetShareScope(agent: string, session: string, scope: ShareScope): Promise<ShareState>;
  /** Takes the link away; the Portal deletes its copy. */
  Unshare(agent: string, session: string): Promise<void>;
  /** Asks for the user's eye while the window is behind others (Windows flashes the taskbar button). */
  Attention(): Promise<void>;
  /** A file of the project folder, by its path in the sandbox, for the preview panel. */
  PreviewFile(agent: string, path: string): Promise<Preview>;
  /** A page or a picture a reply wrote out (an html or svg block), served for the preview panel. */
  PreviewPage(kind: 'html' | 'svg', content: string): Promise<Preview>;
  /** Stops serving what the panel no longer shows. */
  PreviewEnd(id: string): Promise<void>;
  /** Which version of a file is in the folder now: changes when it is written anew. */
  PreviewStamp(agent: string, path: string): Promise<string>;
  /** Opens a file of the project folder in the computer's own app for it; only documents and media. */
  OpenFile(agent: string, path: string): Promise<void>;
  /** Shows a file of the project folder in the file manager. */
  RevealFile(agent: string, path: string): Promise<void>;
  OpenWorkspace(agent: string): Promise<void>;
  /** A folder of the assistant's project, by its path in the sandbox (/workspace for the project itself); folders first. */
  ProjectFiles(agent: string, path: string): Promise<FileList>;
  /** The assistant's terminal as it is, started when it has none; one that ended stays ended until TerminalRestart. */
  TerminalOpen(agent: string, cols: number, rows: number): Promise<TerminalView>;
  /** A new shell in place of replace, the one shown; when another page started one already, that one. */
  TerminalRestart(agent: string, replace: string, cols: number, rows: number): Promise<TerminalView>;
  TerminalEnd(agent: string): Promise<void>;
  /** What was typed or pasted, as xterm.js gives it. */
  TerminalWrite(id: string, data: string): Promise<void>;
  TerminalResize(id: string, cols: number, rows: number): Promise<void>;
  OpenExternal(url: string): Promise<void>;
  /** Shows a conversation in a window of its own, or brings forward the one that shows it. */
  OpenWindow(agent: string, session: string): Promise<void>;
  /** Lays the assistant's browser page over that box of the main window's page; null hides every page. */
  BrowserPlace(agent: string, box: BrowserBox | null): Promise<void>;
  BrowserState(agent: string): Promise<BrowserState>;
  /** Opens an address the member typed. */
  BrowserNavigate(agent: string, address: string): Promise<void>;
  BrowserGo(agent: string, how: 'back' | 'forward' | 'reload' | 'stop'): Promise<void>;
  /** Takes the browser over for the member, or gives it back to the assistant. */
  BrowserHold(agent: string, held: boolean): Promise<void>;
  /** The member's answer to what the assistant would do. */
  BrowserAnswer(agent: string, id: string, choice: 'once' | 'site' | 'no'): Promise<void>;
  /** The member's answer to the page's question. */
  BrowserDialog(agent: string, accept: boolean, text: string): Promise<void>;
  /** Opens an empty tab beside the one in use, and shows it. */
  BrowserNewTab(agent: string): Promise<void>;
  /** Shows the tab numbered id; the assistant's commands act on it. */
  BrowserSelectTab(agent: string, id: number): Promise<void>;
  /** Closes the tab numbered id; the last one closes the browser. */
  BrowserCloseTab(agent: string, id: number): Promise<void>;
  /** Closes every tab. */
  BrowserClose(agent: string): Promise<void>;
  /** Opens the page in the computer's own browser. */
  BrowserOutside(agent: string): Promise<void>;
  /** Closes every page and forgets the browser's sign-ins, cookies and what pages stored. */
  BrowserClear(): Promise<void>;
}

/**
 * What the page of a window of one conversation is bound to in place of the
 * App: the conversation, and a way to the App, which runs in the main
 * window's process.
 */
interface WindowBinding {
  Opened(): Promise<WindowTarget>;
  Shows(agent: string, session: string): Promise<void>;
  Call(method: string, args: unknown[]): Promise<unknown>;
}

interface Bridge {
  go?: { desktop?: { App?: Api; Window?: WindowBinding } };
  runtime?: {
    EventsOn(event: string, handler: (payload: never) => void): () => void;
    WindowMinimise?(): void;
    WindowToggleMaximise?(): void;
    WindowIsMaximised?(): Promise<boolean>;
    WindowSetTitle?(title: string): void;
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
  /** What the taskbar and the window switcher call the window. */
  setTitle: (title: string) => host.runtime?.WindowSetTitle?.(title),
};

/** Tells the main window which conversation this window of its own went on to. */
export function windowShows(agent: string, session: string): Promise<void> {
  return host.go?.desktop?.Window?.Shows?.(agent, session) ?? Promise.resolve();
}

/** The conversation this window shows when it is a window of its own; null in the main window. */
export function windowTarget(): Promise<WindowTarget | null> {
  return host.go?.desktop?.Window?.Opened() ?? Promise.resolve(null);
}

export const api: Api = new Proxy({} as Api, {
  get(_target, method: string) {
    return (...args: unknown[]) => {
      const app = host.go?.desktop?.App as unknown as Record<string, (...a: unknown[]) => Promise<unknown>> | undefined;
      if (app && typeof app[method] === 'function') return app[method](...args);
      // A window of one conversation asks the main window's process.
      const window = host.go?.desktop?.Window;
      if (window) return window.Call(method, args);
      return Promise.reject(new Error(`the app backend has no ${method}`));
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
