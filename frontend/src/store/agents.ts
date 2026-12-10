// The assistants: their list, the one shown, starting and stopping them.

import { api, errorText, type AgentStatus, type AgentView } from '../api';
import { loadSessions, loadTranscript } from './chats';
import { loadMcp } from './connectors';
import { agentOf, chatKey, fail, set, state, t, toast, type View } from './core';
import { orderByTime } from './order';
import { queueBack } from './queue';
import { markRead } from './windows';

// The model or level last picked for each agent, in this window or another,
// numbered in the order heard. Reading the list goes through lor and takes a
// while: a pick heard meanwhile is newer than what the list says, and stays.
let choices = 0;
const lastChoice = new Map<string, { at: number; patch: Partial<AgentView> }>();

export function choose(name: string, patch: Partial<AgentView>) {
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
  // The main assistant has one conversation: whatever opens it, opens that one.
  const main = agentOf(state, name);
  if (main?.managed && main.main) session = main.mainSession;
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
  if (!state.agent) return;
  if (agentOf(state, state.agent)?.main) {
    // Nothing starts a second conversation with the main assistant.
    toast(t('mainOneChat'));
    return;
  }
  set({ session: '', view: 'agents' });
}

export function openSession(agent: string, id: string) {
  selectAgent(agent, id);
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

/**
 * Gives an assistant a display name, or with an empty one shows it by its
 * name again; every window hears of it (agent:choice). Why the Go side
 * refused it, or '' when it was kept.
 */
export async function setAgentTitle(name: string, title: string): Promise<string> {
  try {
    const view = await api.SetAgentTitle(name, title);
    // The ones it had before too: no new assistant is named so (names.ts).
    choose(name, { title: view.title, titles: view.titles });
    return '';
  } catch (e) {
    return errorText(e);
  }
}

export function patchAgent(name: string, patch: Partial<AgentView>) {
  set({ agents: state.agents.map((a) => (a.name === name ? { ...a, ...patch } : a)) });
}

const waiters = new Map<string, Array<{ resolve: () => void; reject: (e: Error) => void }>>();

/** Resolves when the agent is connected, starting it when it is not. */
export function ensureReady(name: string): Promise<void> {
  const agent = agentOf(state, name);
  if (agent?.state === 'ready') return Promise.resolve();
  return new Promise<void>((resolve, reject) => {
    const list = waiters.get(name) ?? [];
    list.push({ resolve, reject });
    waiters.set(name, list);
    if (agent?.state !== 'starting') void connect(name);
  });
}

export function onAgentStatus(status: AgentStatus) {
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
    const waiting: string[] = [];
    for (const key of Object.keys(chats)) {
      if (!key.startsWith(status.name + '\n')) continue;
      if (chats[key].queue.length) waiting.push(key.slice(status.name.length + 1));
      if (chats[key].busy || chats[key].permissions.length || chats[key].questions.length) {
        chats[key] = { ...chats[key], busy: false, retry: '', permissions: [], questions: [], live: false };
      }
    }
    set({ chats });
    // What waited for a turn's end has none to wait for: it goes back into its message box.
    waiting.forEach((session) => queueBack(status.name, session));
    void refreshAgents();
  }
}

/** The models and commands of a connected assistant, asked again: which model is its default depends on whether it is the main one. */
export async function loadMenus(agent: string) {
  try {
    const [models, commands] = await Promise.all([api.ListModels(agent), api.ListCommands(agent)]);
    set({ models: { ...state.models, [agent]: models }, commands: { ...state.commands, [agent]: commands } });
  } catch {
    // The menus are optional; the chat works without them.
  }
}
