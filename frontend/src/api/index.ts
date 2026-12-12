// The Go side of the app, as the page sees it. In the built app Wails puts the
// bound methods on window.go.desktop.App and the event functions on
// window.runtime; in `npm run dev` without Wails, mock/ stands in for both.
// The types are kept by what they are about; bridge.ts holds the calls.

export { api, appWindow, errorText, on, onFileDrop, windowShows, windowTarget } from './bridge';
export type { Api } from './bridge';
export type { CloseChoice, Environment, Settings, UpdateState, WindowTarget, WindowsOpen } from './app';
export type { AgentChoice, AgentKitView, AgentList, AgentStatus, AgentView, Command, ConnState, Errand, ErrandState, MainView, Model, Models, Note } from './agents';
export { DEFAULT_LEVEL, LEVELS } from './chat';
export type { Attachment, ChatError, ErrandMark, Level, Message, MessageUpdate, Part, Permission, PermissionRequest, PermissionResolved, Question, QuestionAsked, QuestionOption, QuestionRequest, QuestionResolved, SearchHit, SearchIndexed, SearchResult, Session, SessionList, SessionStatus, SessionUpdate, Step, Todo, Transcript } from './chat';
export type { AssistantType, KitChoice, KitSkill, KitStatus, StarterAsk, StarterCard, StarterField, StarterGroup, StarterInput, StarterItem, StarterList, StarterSource } from './kit';
export type { FileEntry, FileList, Preview, PreviewKind, Sheet, TerminalExit, TerminalOutput, TerminalView } from './panel';
export type { BrowserAsk, BrowserBox, BrowserDialog, BrowserLogin, BrowserLoginInput, BrowserProfile, BrowserState, BrowserTabInfo, ProfileColor } from './browser';
export { anyProfile, profileColors } from './browser';
export type {
  CardTest, ConnectorBody, ConnectorForm, ConnectorProposal, ConnectorSaved, FormField, FormItem, FormRows, FormValue, HostTool, McpServer, ProposedField,
  ProxyInput, ProxyMode, ProxyOutcome, ProxyTest, ProxyView, ToolConnector, ToolsStatus,
} from './connectors';
export type { AppAnswer, AppCard, AppDraft, AppError, AppFolder, AppGrant, AppList, AppOpening, AppRelease, AppVisibility, ManagedApp, ManagedView, PublishReady, PublishStep, Published } from './apps';
export type { ShareScope, ShareState } from './portal';
export type {
  AppiumStatus, LocalPhone, LocalReport, LocalRow, MobileAnswer, MobileApp, MobileDevice, MobileItem, MobilePlatform, MobileProblem, MobileProvider,
  MobileRecording, MobileReplay, MobileStatus,
} from './mobile';
export type {
  AppTask, PresenceView, RunOutcome, ScheduleApp, ScheduledAppView, ScheduleFile, ScheduleInput, ScheduleKind, ScheduleList, ScheduleRule,
  ScheduleRun, ScheduleView, ScheduleWhen, WakeView,
} from './schedules';
