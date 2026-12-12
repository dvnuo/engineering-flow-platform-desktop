// Conversations: their lists and messages, what is sent, and the find bar's requests.

import {
  DEFAULT_LEVEL, LEVELS, api, errorText, type Attachment, type Command, type Level, type Message, type MessageUpdate, type Part, type SearchHit,
  type SearchIndexed, type Session, type SessionStatus, type Transcript,
} from '../api';
import { joinPastes } from '../pastedText';
import { mergeQuotes } from '../quotes';
import { ensureReady, openSession } from './agents';
import { dropDraftHistory, moveDraftHistory, setDraft, withAttachments } from './composer';
import { agentOf, chatKey, chatOf, emptyChat, fail, set, state, updateChat, type Draft, type Pending } from './core';
import { afterRead, fitsCommand } from './echoes';
import { effortOf } from './models';
import { dropFromOrder } from './order';
import { turnEnded } from './windows';
import { queueAtTurnEnd, queueBack, turnStopping } from './queue';
import { errandEvent } from '../errandEvents';

let findNonce = 0;

/**
 * A conversation's permission level: the one picked here that the
 * conversation has not said back yet, else the one it keeps, else the
 * default. A new conversation takes the level picked in its draft.
 */
export function levelOf(agent: string, session: string): Level {
  const picked = chatOf(state, agent, session).level;
  if (picked) return picked;
  const kept = state.sessions[agent]?.list.find((s) => s.id === session)?.level;
  return LEVELS.find((l) => l === kept) ?? DEFAULT_LEVEL;
}

/** Whether the conversation keeps the rules it began with (an errand's): no level changes them. */
export function ownRules(agent: string, session: string) {
  return !!session && state.errands.some((e) => e.agent === agent && e.session === session);
}

/** Changes a conversation's permission level; it holds from the assistant's next step. */
export async function setLevel(level: Level, agent = state.agent, session = state.session) {
  if (ownRules(agent, session)) return;
  updateChat(agent, session, (c) => ({ ...c, level }));
  // Not heard: the next message carries the level.
  if (session) await api.SetLevel(agent, session, level).catch(fail);
}

/** Opens a conversation a search found, with its find bar on the words, at the message that has them. */
export function openFound(agent: string, hit: SearchHit, query: string) {
  openSession(agent, hit.sessionId);
  set({ find: { agent, session: hit.sessionId, query: query.trim(), message: hit.messageId ?? '', nonce: ++findNonce } });
}

/** The find bar of the conversation took the request; it is not taken again. */
export function clearFind() {
  if (state.find) set({ find: null });
}

export function onIndexed(e: SearchIndexed) {
  set({ indexed: { ...state.indexed, [e.agent]: (state.indexed[e.agent] ?? 0) + 1 } });
}

export async function loadSessions(agent: string) {
  try {
    const r = await api.ListSessions(agent);
    set({ sessions: { ...state.sessions, [agent]: { list: r.sessions, live: r.live, loaded: true } } });
  } catch {
    set({ sessions: { ...state.sessions, [agent]: { list: state.sessions[agent]?.list ?? [], live: false, loaded: true } } });
  }
}

export function putSession(agent: string, session: Session, removed = false) {
  // The level picked here has been said back: the conversation's own decides from now on.
  if (session.level && chatOf(state, agent, session.id).level === session.level) {
    updateChat(agent, session.id, (c) => ({ ...c, level: undefined }));
  }
  const current = state.sessions[agent] ?? { list: [], live: true, loaded: true };
  let list = current.list.filter((s) => s.id !== session.id);
  if (!removed) list = [session, ...list].sort((a, b) => b.updated - a.updated || (a.id < b.id ? 1 : -1));
  set({ sessions: { ...state.sessions, [agent]: { ...current, list } } });
}

export async function loadTranscript(agent: string, session: string) {
  const before = chatOf(state, agent, session);
  try {
    const read = await api.GetTranscript(agent, session);
    const current = afterRead(before, chatOf(state, agent, session), read);
    if (current) applyTranscript(current);
  } catch (e) {
    updateChat(agent, session, (c) => ({ ...c, loaded: true, error: errorText(e) }));
  }
}

export function applyTranscript(tr: Transcript) {
  const was = state.chats[chatKey(tr.agent, tr.sessionId)]?.busy ?? false;
  updateChat(tr.agent, tr.sessionId, (c) => {
    const settled = settle(c.pending, tr.messages, state.commands[tr.agent]);
    const pending = tr.live && !tr.busy ? doubted(settled) : settled;
    return {
      ...c,
      messages: tr.messages,
      pending,
      permissions: tr.live ? tr.permissions : [],
      questions: tr.live ? tr.questions ?? [] : [],
      busy: tr.live ? tr.busy || pending.some((p) => !p.error) : false,
      loaded: true,
      live: tr.live,
    };
  });
  // The whole conversation can say a turn has ended before its status does.
  if (was && tr.live && !state.chats[chatKey(tr.agent, tr.sessionId)]?.busy) ended(tr.agent, tr.sessionId);
  // A conversation that is no longer followed has no turn's end to wait for.
  if (!tr.live) queueBack(tr.agent, tr.sessionId);
}

const written = (d?: Draft): d is Draft => !!d && (d.text.trim() !== '' || d.files.length > 0 || !!d.pastes?.length || !!d.quotes?.length);

/** What a message of the member's says, as the conversation shows it. */
const said = (m: Message) => m.parts.filter((part) => part.type === 'text').map((part) => part.text ?? '').join('').trim();

/**
 * Drops the placeholders the server has echoed back as real messages. A
 * message of the member's that came after one was handed to the assistant
 * stands for it, and for that one alone. Of several on their way, each is
 * the one that says what it said, in whatever order they come: the words go
 * to OpenCode as they were written. A slash command comes in OpenCode's own
 * words, identified by the command's lead where known. Until a
 * message is handed over nothing that comes is that message; nor is a
 * message of Spark's own that carries somebody's words (an errand's outcome
 * in the main assistant's conversation), nor one whose words have not come
 * yet.
 */
function settle(pending: Pending[], messages: Message[], commands: Command[] = []): Pending[] {
  const open = (p: Pending) => !!p.sent && !p.error;
  if (!pending.some(open)) return pending;
  const echoes = messages.filter((m) => m.role === 'user' && !errandEvent(m));
  const taken = new Set<string>();
  const echoOf = new Map<string, string>();
  const free = (p: Pending, m: Message) => m.id > p.afterId && !taken.has(m.id) && !p.others?.includes(m.id);
  const take = (p: Pending, echo?: Message) => {
    if (!echo) return;
    taken.add(echo.id);
    echoOf.set(p.id, echo.id);
  };
  for (const p of pending) {
    if (open(p)) take(p, echoes.find((m) => free(p, m) && said(m) === p.text.trim()));
  }
  // A command's echo is what the command made of it; it carries what was
  // written after the command's name, where the command uses it. An echo that
  // carries another command's words and not this one's is the other's.
  const command = (p: Pending) => open(p) && !echoOf.has(p.id) && p.text.trimStart().startsWith('/');
  const carries = (m: Message, p: Pending) => {
    const words = p.text.trim().replace(/^\S+/, '').trim();
    return words !== '' && said(m).includes(words);
  };
  for (const p of pending) {
    if (!command(p)) continue;
    const echo = echoes.filter((m) => free(p, m) && said(m) !== '' && fitsCommand(p.text, said(m), commands) &&
      !pending.some((q) => open(q) && !echoOf.has(q.id) && said(m) === q.text.trim()));
    take(p, echo.find((m) => carries(m, p)) ??
      echo.find((m) => !pending.some((q) => q !== p && command(q) && carries(m, q))));
  }
  if (echoOf.size === 0) return pending;
  // What came for one is never another's, in a later look too.
  return pending
    .filter((p) => !echoOf.has(p.id))
    .map((p) => (open(p) ? { ...p, others: [...(p.others ?? []), ...taken] } : p));
}

export function onMessage(u: MessageUpdate) {
  updateChat(u.agent, u.sessionId, (c) => {
    const index = c.messages.findIndex((m) => m.id === u.message.id);
    const before = index >= 0 ? c.messages[index] : undefined;
    const known = new Map<string, Part>((before?.parts ?? []).map((p) => [p.id, p]));
    for (const p of u.message.parts) known.set(p.id, p);
    const merged: Message = { ...u.message, parts: u.order.map((id) => known.get(id)).filter((p): p is Part => !!p) };
    let messages: Message[];
    if (index >= 0) {
      messages = c.messages.slice();
      messages[index] = merged;
    } else {
      messages = [...c.messages, merged].sort((a, b) => (a.id < b.id ? -1 : a.id > b.id ? 1 : 0));
    }
    return { ...c, messages, pending: settle(c.pending, messages, state.commands[u.agent]) };
  });
}

export function onStatus(s: SessionStatus) {
  const was = state.chats[chatKey(s.agent, s.sessionId)]?.busy ?? false;
  // A turn that has ended waits for nothing: what it asked goes with it.
  updateChat(s.agent, s.sessionId, (c) => ({
    ...c, busy: s.busy, retry: s.retry ?? '', ...(s.busy ? {} : { permissions: [], questions: [], pending: doubted(c.pending) }),
  }));
  if (was && !s.busy) ended(s.agent, s.sessionId);
}

/** A turn is over: the member is told, and what waited for it goes. */
function ended(agent: string, session: string) {
  turnEnded(agent, session);
  queueAtTurnEnd(agent, session);
}

/**
 * Moves what the user sees from an assistant's unnamed draft to the
 * conversation made for it, with what was written meanwhile. The main
 * assistant's conversation can be made by Spark as well (a scheduled run, an
 * errand's outcome), whichever assistant the window shows then, so this may
 * be asked twice for one conversation: the second time finds nothing left to
 * move. A conversation the page already holds keeps what it shows and what
 * is being written in it, and takes what the draft had besides.
 */
export function moveDraft(agent: string, id: string) {
  const at = chatKey(agent, '');
  const to = chatKey(agent, id);
  const draft = state.drafts[at];
  const there = state.drafts[to];
  if (written(there)) {
    // Something is being written in the conversation already: the draft's
    // words come after it, in a step that can be undone, and the draft's
    // own steps go with the draft.
    if (written(draft)) {
      const files = [...there.files, ...draft.files];
      setDraft(to, {
        ...there,
        text: [there.text, draft.text].filter((words) => words.trim() !== '').join('\n\n'),
        files: files.filter((f, i) => files.findIndex((o) => o.path === f.path) === i),
        pastes: joinPastes(there.pastes, draft.pastes),
        quotes: mergeQuotes(there.quotes, draft.quotes),
      });
    }
    dropDraftHistory(at);
  } else {
    moveDraftHistory(at, to);
  }
  const drafts = { ...state.drafts };
  if (!written(there) && draft) drafts[to] = draft;
  delete drafts[at];
  const chats = { ...state.chats };
  const from = chats[at];
  const held = chats[to];
  const coming = from?.pending ?? [];
  // A message on its way keeps the conversation it arrives in busy, as it did the draft.
  chats[to] = held
    ? { ...held, pending: [...held.pending, ...coming], queue: [...held.queue, ...(from?.queue ?? [])], busy: held.busy || coming.some((p) => !p.error), live: true }
    : { ...(from ?? emptyChat), live: true };
  delete chats[at];
  // A pasted text of the draft that is open beside the conversation follows it, under the name it has there.
  const preview = state.preview;
  const source = preview?.source;
  const shown = preview && source?.kind === 'paste' && source.draftKey === at
    ? drafts[to]?.pastes?.find((p) => p.id === source.artifact.id) ?? source.artifact : undefined;
  set({
    chats, drafts,
    ...(preview && source?.kind === 'paste' && shown ? {
      preview: { ...preview, source: { ...source, draftKey: to, artifact: shown }, shown: preview.shown && { ...preview.shown, name: shown.name } },
    } : {}),
    ...(state.agent === agent && state.session === '' ? { session: id } : {}),
  });
}

/** The conversation of an assistant that holds a message on its way: the one it was written in, or the one it was moved to meanwhile. */
function holding(agent: string, pending: string, first: string): string {
  const prefix = chatKey(agent, '');
  for (const [key, chat] of Object.entries(state.chats)) {
    if (key.startsWith(prefix) && chat.pending.some((p) => p.id === pending)) return key.slice(prefix.length);
  }
  return first;
}

let localId = 0;

/** The new conversations being made, by the draft they come from, to the id they get. */
const creating = new Map<string, Promise<string>>();

/** Sends the user's message in the open conversation, creating the conversation when it is new. */
export function send(text: string, attachments: Attachment[] = []) {
  return sendTo(state.agent, state.session, text, attachments);
}

export async function sendTo(agent: string, session: string, text: string, attachments: Attachment[]) {
  if (!agent || (!text.trim() && attachments.length === 0)) return;
  const full = withAttachments(text, attachments);
  const draft = session;
  const chat = chatOf(state, agent, session);
  // Sent while a turn runs, the message joins it (OpenCode answers it at the
  // turn's next step); a send that fails then leaves the turn running.
  const running = chat.busy;
  const pending: Pending = {
    id: `local-${++localId}`, text: full, error: '',
    afterId: chat.messages.length ? chat.messages[chat.messages.length - 1].id : '',
  };
  updateChat(agent, session, (c) => ({ ...c, pending: [...c.pending, pending], busy: true, error: '', loaded: true }));

  try {
    await ensureReady(agent);
    if (!session) {
      // A message sent while the new conversation is still being made goes to
      // that conversation, not to one more.
      const at = chatKey(agent, draft);
      let made = creating.get(at);
      if (!made) {
        made = (async () => {
          const created = await api.CreateSession(agent);
          putSession(agent, created);
          moveDraft(agent, created.id);
          return created.id;
        })();
        creating.set(at, made);
        const done = () => creating.delete(at);
        made.then(done, done);
      }
      session = await made;
    }
    // The message goes where its bubble is: it may have been moved meanwhile
    // to the one conversation of an assistant that became the main one.
    session = holding(agent, pending.id, session) || session;
    // From here on a message of the member's that comes is this one: not what
    // was said, by Spark too, while the assistant started or the conversation was made.
    updateChat(agent, session, (c) => ({
      ...c,
      pending: c.pending.map((p) => (p.id === pending.id
        ? { ...p, sent: true, afterId: c.messages.length ? c.messages[c.messages.length - 1].id : '' } : p)),
    }));
    // The level as it is when the message goes, which a conversation that keeps rules of its own has none of.
    const level = ownRules(agent, session) ? '' : levelOf(agent, session);
    await api.SendMessage(agent, session, full, agentOf(state, agent)?.model ?? '', effortOf(state, agent), level);
    const at = holding(agent, pending.id, session);
    updateChat(agent, at, (c) => ({ ...c, pending: c.pending.map((p) => (p.id === pending.id ? { ...p, kept: true } : p)) }));
    // In doubt, it may have come and its turn ended before its send answered.
    if (chatOf(state, agent, at).pending.some((p) => p.id === pending.id && p.doubt)) void loadTranscript(agent, at);
  } catch (e) {
    // The message may have been moved meanwhile, to a conversation Spark made
    // for the main assistant: it is marked where it is, not where it was written.
    const at = holding(agent, pending.id, session);
    const moved = at !== draft;
    const gone = !chatOf(state, agent, at).pending.some((p) => p.id === pending.id);
    updateChat(agent, at, (c) => ({
      ...c,
      busy: (running || moved) && c.busy,
      pending: failed(c.pending, pending, errorText(e)),
    }));
    // A message of the same words now in doubt may already have had its turn.
    if (gone) void loadTranscript(agent, at);
    // A conversation the message was moved to can have a turn of its own
    // running (Spark's): the assistant says whether one does. This is no
    // turn's end: nothing that waited is sent for it.
    if (moved) {
      let turn = false;
      try {
        turn = (await api.GetTranscript(agent, at)).busy;
      } catch {
        // nothing the page can wait for
      }
      updateChat(agent, at, (c) => ({ ...c, busy: turn || c.pending.some((p) => !p.error) }));
    }
    // With no turn running, what waited behind this message has nothing to wait for.
    if (!chatOf(state, agent, at).busy) queueBack(agent, at);
  }
}

/**
 * Marks a message that could not be sent. One that is no longer on its way
 * had a message with the same words taken for it: its own, if OpenCode kept
 * it all the same, or that of another sent after it with those words. The
 * earliest of those still on its way is then in doubt: if its own words come
 * it was sent, and if its send has answered and the turn ends first, the
 * failure was the one that came in its place (doubted).
 */
function failed(pending: Pending[], sent: Pending, error: string): Pending[] {
  if (pending.some((p) => p.id === sent.id)) return pending.map((p) => (p.id === sent.id ? { ...p, error } : p));
  const twin = pending.find((p) => p.sent && !p.error && !p.doubt && p.text === sent.text)?.id;
  return pending.map((p) => (p.id === twin ? { ...p, doubt: error } : p));
}

/**
 * At a turn's end, what is in doubt, was taken by the assistant and has not
 * come has failed. One whose send has not answered yet may still start a
 * turn of its own; one whose send fails is marked by that failure.
 */
const doubtful = (p: Pending) => !!p.doubt && !p.error && !!p.kept;
const doubted = (pending: Pending[]) =>
  pending.some(doubtful) ? pending.map((p) => (doubtful(p) ? { ...p, error: p.doubt! } : p)) : pending;

export function dropPending(id: string) {
  updateChat(state.agent, state.session, (c) => ({ ...c, pending: c.pending.filter((p) => p.id !== id) }));
}

export async function resend(p: Pending) {
  dropPending(p.id);
  await sendTo(state.agent, state.session, p.text, []);
}

/**
 * Takes back a message of the user and what followed it, and sends text in
 * its place: editing a message, or, with the same text, asking for another
 * reply. Changes to files made since then are taken back too.
 */
export async function resendFrom(messageId: string, text: string, files: Attachment[]): Promise<boolean> {
  const { agent, session } = state;
  if (!agent || !session || (!text.trim() && files.length === 0)) return false;
  try {
    await ensureReady(agent);
    await api.RewindSession(agent, session, messageId);
  } catch (e) {
    fail(e);
    return false;
  }
  if (state.agent === agent && state.session === session) await sendTo(agent, session, text, files);
  return true;
}

export async function abort() {
  const { agent, session } = state;
  if (!session) return; // nothing was sent yet: the agent is still starting
  // What waits for this turn's end is not sent after a stop: it goes back into the message box.
  if (chatOf(state, agent, session).busy) turnStopping(agent, session);
  try {
    await api.Abort(agent, session);
    // A stopped turn takes what it asked along.
    updateChat(agent, session, (c) => ({ ...c, permissions: [], questions: [] }));
  } catch (e) {
    turnStopping(agent, session, false);
    fail(e);
  }
}

/** Answers a permission request: in the conversation shown, or in the one named (an errand's, answered from the main assistant's). */
export async function replyPermission(id: string, response: 'once' | 'always' | 'reject', at?: { agent: string; session: string }) {
  const { agent, session } = at ?? state;
  try {
    await api.ReplyPermission(agent, id, response);
    updateChat(agent, session, (c) => ({ ...c, permissions: c.permissions.filter((p) => p.id !== id) }));
  } catch (e) {
    fail(e);
    void loadTranscript(agent, session);
  }
}

/** Answers what the agent asked: one list of answers per question; in the conversation shown, or in the one named (an errand's). */
export async function replyQuestion(id: string, answers: string[][], at?: { agent: string; session: string }) {
  const { agent, session } = at ?? state;
  try {
    await api.ReplyQuestion(agent, id, answers);
    updateChat(agent, session, (c) => ({ ...c, questions: c.questions.filter((q) => q.id !== id) }));
  } catch (e) {
    fail(e);
    void loadTranscript(agent, session);
  }
}

/** Dismisses what the agent asked, which ends the turn; in the conversation shown, or in the one named. */
export async function rejectQuestion(id: string, at?: { agent: string; session: string }) {
  const { agent, session } = at ?? state;
  try {
    await api.RejectQuestion(agent, id);
    updateChat(agent, session, (c) => ({ ...c, questions: c.questions.filter((q) => q.id !== id) }));
  } catch (e) {
    fail(e);
    void loadTranscript(agent, session);
  }
}

export async function renameSession(agent: string, session: Session, title: string) {
  title = title.trim();
  if (!title || title === session.title) return;
  try {
    await api.RenameSession(agent, session.id, title);
    putSession(agent, { ...session, title });
  } catch (e) {
    fail(e);
  }
}

export async function deleteSession(agent: string, id: string): Promise<boolean> {
  try {
    await api.DeleteSession(agent, id);
  } catch (e) {
    fail(e);
    return false;
  }
  const current = state.sessions[agent];
  if (current) set({ sessions: { ...state.sessions, [agent]: { ...current, list: current.list.filter((s) => s.id !== id) } } });
  if (state.agent === agent && state.session === id) set({ session: '' });
  dropFromOrder(agent, id);
  return true;
}
