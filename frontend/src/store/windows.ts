// A turn that ended where the member was not looking, and conversations in windows of their own.

import { api, type WindowsOpen } from '../api';
import { chatKey, fail, set, state } from './core';

/** The window is in front and the user is in it. */
const looking = () => document.hasFocus() && document.visibilityState === 'visible';

/** Asks for the user's eye when the window is behind others; the system decides how. */
export function callAttention() {
  if (!looking()) void api.Attention().catch(() => undefined);
}

/**
 * Whether this window looks after a conversation: tells of its turns that
 * ended and of what it waits for. A window of one conversation looks after
 * the one it shows, and the main window after every other.
 */
export function mine(agent: string, session: string): boolean {
  if (state.single) return state.agent === agent && state.session === session;
  return !state.elsewhere[chatKey(agent, session)];
}

export function onWindows(w: WindowsOpen) {
  if (state.single) return;
  const elsewhere: Record<string, true> = {};
  for (const target of w.open) elsewhere[chatKey(target.agent, target.session)] = true;
  set({ elsewhere });
}

/** Shows a conversation in a window of its own. */
export async function openWindow(agent: string, session: string) {
  try {
    await api.OpenWindow(agent, session);
  } catch (e) {
    fail(e);
  }
}

export function markRead(key: string) {
  if (!state.unread[key]) return;
  const unread = { ...state.unread };
  delete unread[key];
  set({ unread });
}

/** The user came back to the window: what is open is read. */
export function windowFocused() {
  if (state.view === 'agents' && state.session) markRead(chatKey(state.agent, state.session));
}

export function turnEnded(agent: string, session: string) {
  const key = chatKey(agent, session);
  const open = state.view === 'agents' && state.agent === agent && state.session === session;
  if (mine(agent, session)) {
    if (!open || !looking()) set({ unread: { ...state.unread, [key]: true } });
    callAttention();
  }
}
