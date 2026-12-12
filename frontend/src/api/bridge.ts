// How the page reaches the Go side: the methods it calls and the events it hears.

import type { AgentKitView, AgentList, AgentView, Command, Errand, MainView, Models, Note } from './agents';
import type { Environment, Settings, UpdateState, WindowTarget } from './app';
import type {
  AppAnswer, AppDraft, AppGrant, AppList, AppOpening, AppVisibility, ManagedApp, ManagedView, Published, PublishReady,
} from './apps';
import type { BrowserBox, BrowserLogin, BrowserLoginInput, BrowserProfile, BrowserState } from './browser';
import type { Attachment, SearchResult, Session, SessionList, Transcript } from './chat';
import type { CardTest, ConnectorBody, ConnectorForm, ConnectorProposal, ConnectorSaved, McpServer, ProxyInput, ProxyTest, ProxyView, ToolsStatus } from './connectors';
import type { KitChoice, StarterAsk, StarterList, StarterSource } from './kit';
import type { AppiumStatus, LocalReport, MobileAnswer, MobileItem, MobilePlatform, MobileProvider, MobileStatus } from './mobile';
import type { FileList, Preview, TerminalView } from './panel';
import type { ShareScope, ShareState } from './portal';
import type { PresenceView, ScheduleApp, ScheduledAppView, ScheduleInput, ScheduleList, ScheduleRule, ScheduleView, WakeView } from './schedules';

export interface Api {
  Environment(): Promise<Environment>;
  SaveSettings(s: Settings): Promise<Environment>;
  /** The page shows the question of what closing the window should do; false when it was taken back meanwhile. */
  CloseAsked(): Promise<boolean>;
  /** The member's answer to it ('' keeps the window), kept for the next time with remember; the settings as they are then. */
  CloseChoice(choice: string, remember: boolean): Promise<Environment>;
  PickLor(): Promise<string>;
  PickFolder(title: string, start: string): Promise<string>;
  ListAgents(): Promise<AgentList>;
  /**
   * An empty name is the one CreateAgent made for the folder last, in the last minutes (lor may have made the sandbox
   * before it failed), else one made of the folder's, as CreateAgent makes it.
   */
  CreateCommand(name: string, workspace: string): Promise<string>;
  /**
   * An empty name is made of the folder's name (free of the names of assistants and sandboxes); title is the display
   * name, and left empty it is the folder's name when that differs from the name made of it and nothing has it.
   */
  CreateAgent(name: string, workspace: string, title: string, kit: KitChoice): Promise<AgentView>;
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
  /** What the member calls the assistant, shown in place of its name; empty shows the name again. The name does not change. */
  SetAgentTitle(name: string, title: string): Promise<AgentView>;
  /**
   * Makes an assistant the main one, and no other; an empty name leaves none. session is the conversation of its
   * that goes on as its one; empty for one made with its first message.
   */
  SetMainAssistant(name: string, session: string): Promise<MainView>;
  /** What the main assistant handed to the others, the latest first. */
  ListErrands(): Promise<Errand[]>;
  /** What the member asked their main assistant to keep, oldest first. */
  ListNotes(): Promise<Note[]>;
  /** Keeps a note the member wrote; what looks like a credential is refused. */
  AddNote(text: string): Promise<Note>;
  ForgetNote(id: string): Promise<void>;
  ListSessions(agent: string): Promise<SessionList>;
  CreateSession(agent: string): Promise<Session>;
  RenameSession(agent: string, id: string, title: string): Promise<void>;
  DeleteSession(agent: string, id: string): Promise<void>;
  GetTranscript(agent: string, id: string): Promise<Transcript>;
  /** An agent's conversations by their titles and by what was said in them, newest first. */
  SearchChats(agent: string, query: string): Promise<SearchResult>;
  /** Model and thinking level are empty for the defaults. */
  SendMessage(agent: string, sessionId: string, text: string, model: string, effort: string, level: string): Promise<void>;
  SetLevel(agent: string, sessionId: string, level: string): Promise<void>;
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
  /** Tries one instance card on this computer with the connector's own tool and the saved settings. */
  TestConnectorCard(id: string, instance: string): Promise<CardTest>;
  /** How the connectors' tools reach their systems from this computer; kept here, never sent to the Portal. */
  ConnectorProxy(): Promise<ProxyView>;
  /** Keeps the choice; the next tool run follows it. */
  SaveConnectorProxy(input: ProxyInput): Promise<ProxyView>;
  /** Reaches an address the way a connector's tool would with the setting as the form has it, saved or not. */
  TestConnectorProxy(input: ProxyInput, address: string): Promise<ProxyTest>;
  /** The changes to connectors the main assistant proposed, answered or not, oldest first. */
  ListConnectorProposals(): Promise<ConnectorProposal[]>;
  /** Carries a proposed change out; typed are the credentials the member typed on its card, by field name. */
  SaveConnectorProposal(id: string, typed: Record<string, string>): Promise<ConnectorProposal>;
  DeclineConnectorProposal(id: string): Promise<void>;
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
  /** Writes a plan Markdown file in the assistant's project folder (/workspace/.opencode/plans/...) and returns its preview. */
  SavePlan(agent: string, sessionId: string, path: string, content: string): Promise<Preview>;
  /** Opens a file of the project folder in the computer's own app for it; only documents and media. */
  OpenFile(agent: string, path: string): Promise<void>;
  /** Shows a file of the project folder in the file manager. */
  RevealFile(agent: string, path: string): Promise<void>;
  /** Asks where to save a copy of a file of the project folder and copies it there: where the copy is, empty when the member cancelled. */
  SaveFileCopy(agent: string, path: string): Promise<string>;
  /** Asks where to save what the page made (in base64) under a name such as diagram.png: where the file is, empty when the member cancelled. */
  SaveData(name: string, data: string): Promise<string>;
  /** Puts a file of the project folder on the clipboard, as the file manager copies one. */
  CopyFile(agent: string, path: string): Promise<void>;
  /** Puts text on the clipboard, where the page's engine does not let the page do so. */
  CopyText(text: string): Promise<void>;
  /** Puts a PNG picture the page drew (in base64) on the clipboard, where the page's engine does not let the page do so. */
  CopyPicture(data: string): Promise<void>;
  /** The log of a connector's run that failed, by the id its card's Test gave: its start and its end, about 200 KB at most. */
  RunLog(id: string): Promise<string>;
  /** Asks where to save Spark's logs and a summary as a zip, and saves them: where the file is, empty when the member cancelled. */
  ExportDiagnostics(): Promise<string>;
  /** Where a file or a folder of the project folder is on this computer. */
  LocalPath(agent: string, path: string): Promise<string>;
  /** A picture of the project folder as a data: address, an SVG picture too: the page draws it as a PNG for the clipboard. */
  PictureData(agent: string, path: string): Promise<string>;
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
  /** The member's answer to what the assistant would do; a sign-in is allowed once, always, or not. */
  BrowserAnswer(agent: string, id: string, choice: 'once' | 'site' | 'always' | 'no'): Promise<void>;
  /** The member's answer to the page's question. */
  BrowserDialog(agent: string, accept: boolean, text: string): Promise<void>;
  /** Opens an empty tab beside the one in use, in the profile numbered profile ('' for the shared one), and shows it. */
  BrowserNewTab(agent: string, profile: string): Promise<void>;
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
  /** Puts the tab numbered id (0: the one in use) into a window of its own, in front. */
  BrowserPopOut(agent: string, id: number): Promise<void>;
  /** Puts the tab's page back in the panel. */
  BrowserDock(agent: string, id: number): Promise<void>;
  /** Brings the tab's window to the front. */
  BrowserRaise(agent: string, id: number): Promise<void>;
  /** Lays the pages in windows of their own side by side on the screen. */
  BrowserTile(agent: string): Promise<void>;
  /** The named profiles (the shared one is not among them); kept on this computer. */
  BrowserProfiles(): Promise<BrowserProfile[]>;
  BrowserAddProfile(name: string, color: string): Promise<BrowserProfile>;
  BrowserSaveProfile(id: string, name: string, color: string): Promise<void>;
  /** Forgets what the profile kept; its tabs close. */
  BrowserClearProfile(id: string): Promise<void>;
  BrowserDeleteProfile(id: string): Promise<void>;
  /** The saved sign-ins, without passwords; sealed on this computer, never sent to the Portal. */
  BrowserLogins(): Promise<BrowserLogin[]>;
  BrowserSaveLogin(input: BrowserLoginInput): Promise<BrowserLogin>;
  BrowserDeleteLogin(id: string): Promise<void>;
  /** The scheduled conversations, in the order they were made. */
  ListSchedules(): Promise<ScheduleList>;
  /** Adds a schedule (no id) or changes one; a watch saved switched on starts at once. */
  SaveSchedule(s: ScheduleInput): Promise<ScheduleView>;
  RemoveSchedule(id: string): Promise<void>;
  /** Switches on a schedule the assistant proposed, as it is; one it replaces goes. */
  ConfirmSchedule(id: string): Promise<ScheduleView>;
  /** Starts a run at once, whatever the condition says; refuses while its run before goes on. */
  RunScheduleNow(id: string): Promise<void>;
  /** What a schedule's condition would read now. */
  ComputerPresence(): Promise<PresenceView>;
  /** Whether Spark can wake this computer for a schedule, what the power plan allows, and when it is set to. */
  ComputerWake(): Promise<WakeView>;
  /** The next three times a rule is due (to show beside a cron expression); refuses a rule that cannot run. */
  ScheduleTimes(rule: ScheduleRule): Promise<string[]>;
  /** The apps from the Portal the member allowed that offer tasks to schedule. */
  ScheduleApps(): Promise<ScheduleApp[]>;
  /** The scheduled app runs going now, for a page loaded while they go. */
  ScheduledAppRuns(): Promise<ScheduledAppView[]>;
  /** The language the page shows, for what Spark says outside it (notifications, the notification-area icon). */
  UseLanguage(lang: string): Promise<void>;
  /** Whether the Mobile tab can start: the BrowserStack connector, its account and the phones of this computer. */
  MobileStatus(): Promise<MobileStatus>;
  /**
   * A command of mobile-auto's recording core (devices.list, session.start, segment.done, ...); wait is how long
   * a job command may wait, in seconds. A build to install is a file of the project or one picked with MobilePickBuild.
   */
  MobileRun(agent: string, command: string, params: Record<string, unknown>, wait: number): Promise<MobileAnswer>;
  /** Asks the member for a build of the app on this computer, of the kinds the provider takes; "" when they cancelled. */
  MobilePickBuild(platform: MobilePlatform, provider: MobileProvider): Promise<string>;
  /** The Appium Inspector attached to a recording's session; "" when this build has none. */
  MobileInspector(recording: string, session: string): Promise<string>;
  /** Writes a file under mobile/ in the assistant's project; encoding is base64 for bytes. Returns its path in the sandbox. */
  MobileWrite(agent: string, path: string, data: string, encoding: 'text' | 'base64'): Promise<string>;
  /** Reads a text file under mobile/ in the assistant's project. */
  MobileRead(agent: string, path: string): Promise<string>;
  /** The recordings, scripts and replays in the assistant's project, the newest first. */
  MobileLibrary(agent: string): Promise<MobileItem[]>;
  /** Looks at what a phone of this computer needs: adb, the Android SDK, Java, Node.js, Appium and its drivers, Xcode. */
  LocalDevicesCheck(): Promise<LocalReport>;
  /** What Appium's own check of a driver (uiautomator2, xcuitest) said. */
  AppiumDoctor(driver: string): Promise<string>;
  AppiumStart(): Promise<AppiumStatus>;
  AppiumStop(): Promise<AppiumStatus>;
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
