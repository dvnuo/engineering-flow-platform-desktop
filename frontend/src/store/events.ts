// What the Go side tells the page, and where each event goes.

import {
  on, type AgentChoice, type AgentStatus, type AgentView, type BrowserProfile, type BrowserState, type ChatError, type ConnectorProposal, type Errand, type KitStatus, type Note,
  type MainView, type MessageUpdate, type PermissionRequest, type PermissionResolved, type PublishStep, type QuestionAsked,
  type QuestionResolved, type ScheduledAppView, type ScheduleList, type SearchIndexed, type SessionStatus, type SessionUpdate, type ToolsStatus,
  type Transcript, type UpdateState, type WindowsOpen,
} from '../api';
import { choose, onAgentStatus } from './agents';
import { onPublishStep } from './apps';
import { applyTranscript, onIndexed, onMessage, onStatus, putSession } from './chats';
import { putProposals, putTools } from './connectors';
import { agentOf, chatOf, set, state, updateChat } from './core';
import { onCloseAsk, onCloseDropped } from './closing';
import { onMain, putErrands, putNotes } from './main';
import { dropFromOrder } from './order';
import { onBrowserSigned, onBrowserState, putBrowserProfiles, revealBrowser } from './panel';
import { addAppRun, endAppRun, onProposed, openRun, putSchedules } from './schedules';
import { onUpdate } from './update';
import { callAttention, mine, onWindows } from './windows';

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

/** A model, thinking level or display name picked in any window: every window shows it and sends with it. */
function onAgentChoice(c: AgentChoice) {
  const patch: Partial<AgentView> = {};
  if (c.model !== undefined) patch.model = c.model;
  if (c.effort !== undefined) patch.effort = c.effort;
  if (c.title !== undefined) patch.title = c.title;
  choose(c.name, patch);
}

function onKit(status: KitStatus) {
  const choice = state.kits[status.agent]?.choice ?? agentOf(state, status.agent)?.kit ?? { kind: '' };
  set({ kits: { ...state.kits, [status.agent]: { choice, status } } });
}

let wired = false;

export function wire() {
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
  on<ConnectorProposal[]>('connectors:proposals', putProposals);
  on<UpdateState>('update:state', onUpdate);
  on<WindowsOpen>('windows:changed', onWindows);
  on<PublishStep>('apps:publish', onPublishStep);
  on<SearchIndexed>('chat:indexed', onIndexed);
  on<BrowserState>('browser:state', onBrowserState);
  on<{ agent: string }>('browser:show', ({ agent }) => revealBrowser(agent, false));
  on<BrowserProfile[]>('browser:profiles', putBrowserProfiles);
  on<{ agent: string; name: string; site: string }>('browser:signed', onBrowserSigned);
  on<ScheduleList>('schedules:changed', putSchedules);
  on('window:close-ask', onCloseAsk);
  on('window:close-dropped', onCloseDropped);
  // The member clicked a notification, or opened Spark from its icon while it said something waited.
  on<{ agent: string; session: string }>('schedules:open', ({ agent, session }) => openRun(agent, session));
  on<ScheduledAppView>('schedules:app', addAppRun);
  on<{ agent: string; session: string; id: string }>('schedules:proposed', onProposed);
  on<{ session: string }>('schedules:app-end', ({ session }) => endAppRun(session));
  on<MainView>('main:changed', onMain);
  on<Errand[]>('errands:changed', putErrands);
  on<Note[]>('notes:changed', putNotes);
}
