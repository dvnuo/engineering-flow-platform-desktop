// The main assistant (internal/desktop/mainassistant.go): the one assistant
// the member talks to in a single conversation that goes on, and the errands
// it handed to the others (errands.go). It is a way of working beside the
// Agents view, not in its place: the rail opens it from its own entry, and
// the other assistants are talked to as before.

import { api, type AgentView, type Errand, type MainView, type Note } from '../api';
import { loadMenus, selectAgent } from './agents';
import { loadSessions, moveDraft } from './chats';
import { agentOf, chatKey, fail, set, shown, state, t, toast, type State } from './core';
import { openWindow } from './windows';

/** The main assistant, when there is one. */
export const mainOf = (s: State): AgentView | undefined => s.agents.find((a) => a.managed && a.main);

/** The main assistant's name while the window shows its conversation; '' otherwise. */
export function mainShown(s: State): string {
  const main = s.view === 'agents' ? mainOf(s) : undefined;
  return main && main.name === s.agent ? main.name : '';
}

// The assistant the Agents view showed last: where the rail goes back to from the main assistant.
let lastOther = '';

/** Opens the main assistant's conversation. */
export function openMain() {
  const main = mainOf(state);
  if (!main) return;
  if (state.agent && state.agent !== main.name) lastOther = state.agent;
  selectAgent(main.name);
  set({ pane: true });
}

/** The Agents view, from the main assistant: the assistant it showed before, or the first there is. */
export function openAssistants() {
  const others = state.agents.filter((a) => a.managed && !a.main);
  const pick = others.find((a) => a.name === lastOther) ?? others[0];
  if (pick) selectAgent(pick.name);
  else set({ agent: '', session: '', view: 'agents' });
  set({ pane: true });
}

/** Which assistant is the main one changed, or its conversation was made (main:changed). */
export function onMain(view: MainView) {
  const before = mainOf(state)?.name ?? '';
  set({
    agents: state.agents.map((a) => {
      const main = !!view.name && a.name === view.name;
      const session = main ? view.session : '';
      return a.main === main && a.mainSession === session ? a : { ...a, main, mainSession: session };
    }),
  });
  // The main assistant lists its one conversation; one that no longer is lists them all again.
  // Its default model is its own too.
  if (before !== view.name) {
    for (const name of [before, view.name]) {
      if (!name) continue;
      void loadSessions(name);
      if (agentOf(state, name)?.state === 'ready') void loadMenus(name);
    }
  }
  // A window of one conversation keeps the one it was opened on.
  if (state.single || !view.name) return;
  // What was being written to it before it had a conversation follows into
  // the one it has now, whichever assistant the window shows: from then on
  // nothing shows the unnamed draft.
  if (view.session && (state.chats[chatKey(view.name, '')] || state.drafts[chatKey(view.name, '')])) moveDraft(view.name, view.session);
  // The window shows the assistant: it shows its one conversation.
  if (state.agent === view.name && state.session !== view.session) selectAgent(view.name, view.session, state.view);
}

/**
 * Makes an assistant the main one and opens it; session is the conversation
 * of its that goes on, '' for a new one. An empty name leaves no main assistant.
 */
export async function setMainAssistant(name: string, session = ''): Promise<boolean> {
  const before = mainOf(state)?.name ?? '';
  try {
    onMain(await api.SetMainAssistant(name, session));
  } catch (e) {
    fail(e);
    return false;
  }
  if (name) {
    openMain();
    toast(t('mainMade', { name: shown(name) }));
  } else if (before) {
    toast(t('mainLeft', { name: shown(before) }));
  }
  return true;
}

/** Opens a piece of work the main assistant handed over: the conversation of the assistant that works on it. */
export function openErrand(e: Errand) {
  if (!agentOf(state, e.agent)?.managed) {
    toast(t('errandGone', { name: e.agent }));
    return;
  }
  // Work that has no conversation yet has nothing to open: the assistant's
  // new conversation is not it, and would not follow when it starts.
  if (!e.session) {
    toast(t(e.state === 'starting' ? 'errandNotYet' : 'errandNoChat', { name: shown(e.agent) }));
    return;
  }
  // A window of one conversation keeps it: the errand's opens in a window of its own.
  if (state.single) void openWindow(e.agent, e.session);
  else selectAgent(e.agent, e.session);
}

export async function loadErrands() {
  try {
    set({ errands: await api.ListErrands() });
  } catch {
    // Spark's own list: nothing for the member to do
  }
}

export function putErrands(list: Errand[]) {
  set({ errands: list });
}

/** The member's notes: what they asked the main assistant to keep. */
export async function loadNotes() {
  if (state.single) return; // the main window lists them
  try {
    set({ notes: await api.ListNotes() });
  } catch {
    // Spark's own list: nothing for the member to do
  }
}

export function putNotes(list: Note[]) {
  if (!state.single) set({ notes: list });
}

/** Keeps a note the member wrote; false when it was refused, and they are told why. */
export async function addNote(text: string): Promise<boolean> {
  try {
    await api.AddNote(text);
    return true;
  } catch (e) {
    fail(e);
    return false;
  }
}

export async function forgetNote(id: string) {
  try {
    await api.ForgetNote(id);
  } catch (e) {
    fail(e);
    void loadNotes();
  }
}
