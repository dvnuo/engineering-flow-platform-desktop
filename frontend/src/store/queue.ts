// Messages written while a turn runs wait for it to end, as in Claude Code:
// each can be changed, sent at once (it then joins the turn) or taken off.
// When the turn ends the first goes, and the next when its own turn ends. A
// turn that was stopped or failed sends nothing: what waited is put back
// into the message box. So is what has no turn left to wait for (a send that
// failed, a connection that was lost), and what waits in a window that no
// longer shows the conversation.

import type { Attachment } from '../api';
import type { PastedText } from '../pastedText';
import { mergeQuotes } from '../quotes';
import { sendTo } from './chats';
import { asSent, focusComposer, setDraft } from './composer';
import { chatKey, emptyDraft, state, updateChat, type Queued } from './core';
import { mine } from './windows';

let queuedId = 0;

/** Keeps a message of the open conversation for the end of the turn that runs. */
export function queueMessage(text: string, files: Attachment[], pastes: PastedText[], quotes: string[]) {
  const { agent, session } = state;
  if (!agent || (!text.trim() && files.length === 0 && pastes.length === 0 && quotes.length === 0)) return;
  updateChat(agent, session, (c) => ({ ...c, queue: [...c.queue, { id: `queued-${++queuedId}`, text, files, pastes, quotes }] }));
}

/** Takes one of the open conversation's waiting messages out of the line, and gives it back. */
function take(id: string): Queued | undefined {
  const { agent, session } = state;
  const found = state.chats[chatKey(agent, session)]?.queue.find((q) => q.id === id);
  if (found) updateChat(agent, session, (c) => ({ ...c, queue: c.queue.filter((q) => q.id !== id) }));
  return found;
}

export function dropQueued(id: string) {
  take(id);
}

/** Sends a waiting message now: while a turn runs it joins it, and OpenCode reads it at the turn's next step. */
export function sendQueued(id: string) {
  const { agent, session } = state;
  const q = take(id);
  if (q) void sendTo(agent, session, asSent(q.text, q.quotes, q.pastes), q.files);
}

/** Puts a waiting message back into the message box, to be changed. */
export function editQueued(id: string) {
  const { agent, session } = state;
  const q = take(id);
  if (!q) return;
  toDraft(chatKey(agent, session), [q]);
  focusComposer();
}

/** Messages put before what is being written: their words, quotes, files and pasted texts, each once. */
function toDraft(key: string, items: Queued[]) {
  const draft = state.drafts[key] ?? emptyDraft;
  const files = [...items.flatMap((q) => q.files), ...draft.files];
  const pastes = [...items.flatMap((q) => q.pastes), ...(draft.pastes ?? [])];
  setDraft(key, {
    text: [...items.map((q) => q.text), draft.text].filter((words) => words.trim() !== '').join('\n\n'),
    files: files.filter((f, i) => files.findIndex((o) => o.path === f.path) === i),
    pastes: pastes.filter((p, i) => pastes.findIndex((o) => o.id === p.id) === i),
    quotes: mergeQuotes(...items.map((q) => q.quotes), draft.quotes),
  });
}

/** Gives what waits in a conversation back to its message box: nothing will send it now. */
export function queueBack(agent: string, session: string) {
  const key = chatKey(agent, session);
  const waiting = state.chats[key]?.queue ?? [];
  if (waiting.length === 0) return;
  toDraft(key, waiting);
  updateChat(agent, session, (c) => ({ ...c, queue: [] }));
  if (state.agent === agent && state.session === session) focusComposer();
}

/** The conversations whose turn the member has just stopped. */
const stopping = new Set<string>();

/** A turn the member stops sends nothing of what waited for it. */
export function turnStopping(agent: string, session: string, on = true) {
  const key = chatKey(agent, session);
  if (on) stopping.add(key);
  else stopping.delete(key);
}

/** A turn has ended: the first waiting message goes, unless the turn was stopped or failed. */
export function queueAtTurnEnd(agent: string, session: string) {
  const key = chatKey(agent, session);
  const stopped = stopping.delete(key);
  const chat = state.chats[key];
  if (!chat || chat.queue.length === 0) return;
  // A message on its way starts a turn of its own, whose end comes here again.
  if (chat.pending.some((p) => !p.error)) return;
  const last = chat.messages[chat.messages.length - 1];
  // Nor does a window send into a conversation it no longer shows: it is open in a window of its own.
  if (stopped || chat.error || (last && last.role !== 'user' && last.error) || !mine(agent, session)) {
    queueBack(agent, session);
    return;
  }
  const next = chat.queue[0];
  updateChat(agent, session, (c) => ({ ...c, queue: c.queue.filter((q) => q.id !== next.id) }));
  void sendTo(agent, session, asSent(next.text, next.quotes, next.pastes), next.files);
}
