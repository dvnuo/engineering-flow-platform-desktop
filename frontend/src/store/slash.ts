// What the built-in slash commands do, and a conversation as Markdown.

import { api, type Message, type Session } from '../api';
import { ensureReady, openSession } from './agents';
import { putSession, renameSession } from './chats';
import { againOf, fillComposer, setDraft } from './composer';
import { queueBack } from './queue';
import { agentOf, chatKey, chatOf, fail, state, t, toast, updateChat, type Draft } from './core';

/** The messages a conversation shows: all of them, or those before the point it is rolled back to. */
export function shownMessages(messages: Message[], revert: string | undefined): Message[] {
  if (!revert) return messages;
  const at = messages.findIndex((m) => m.id === revert);
  return at < 0 ? messages : messages.slice(0, at);
}

function openConversation(): { agent: string; session: string } | null {
  const { agent, session } = state;
  if (agent && session) return { agent, session };
  toast(t('noConversation'));
  return null;
}

export async function compactChat() {
  const open = openConversation();
  if (!open) return;
  updateChat(open.agent, open.session, (c) => ({ ...c, busy: true, error: '' }));
  try {
    await ensureReady(open.agent);
    await api.CompactSession(open.agent, open.session, agentOf(state, open.agent)?.model ?? '');
  } catch (e) {
    updateChat(open.agent, open.session, (c) => ({ ...c, busy: false }));
    queueBack(open.agent, open.session);
    fail(e);
  }
}

/** Takes the last message back and hands its text to the composer. */
export async function undoChat() {
  const open = openConversation();
  if (!open) return;
  try {
    await ensureReady(open.agent);
    const before = state.sessions[open.agent]?.list.find((s) => s.id === open.session)?.revert;
    const text = await api.UndoSession(open.agent, open.session);
    const after = state.sessions[open.agent]?.list.find((s) => s.id === open.session)?.revert;
    if (!text && before === after) toast(t('nothingToUndo'));
    else if (text) fillComposer(againOf(open.agent, text));
  } catch (e) {
    fail(e);
  }
}

export async function redoChat() {
  const open = openConversation();
  if (!open) return;
  try {
    await ensureReady(open.agent);
    if (!(await api.RedoSession(open.agent, open.session))) toast(t('nothingToRedo'));
  } catch (e) {
    fail(e);
  }
}

/**
 * Copies the open conversation into a new one and opens it: the messages
 * before `before`, or all that are shown. What `draft` holds waits in the new
 * one's message box.
 */
export async function forkChat(before = '', draft?: Draft) {
  const open = openConversation();
  if (!open) return;
  if (agentOf(state, open.agent)?.main) {
    toast(t('mainOneChat')); // a copy would be a second conversation with the main assistant
    return;
  }
  try {
    await ensureReady(open.agent);
    const copy = await api.ForkSession(open.agent, open.session, before);
    putSession(open.agent, copy);
    if (draft) setDraft(chatKey(open.agent, copy.id), draft);
    openSession(open.agent, copy.id);
    toast(t('forked'));
  } catch (e) {
    fail(e);
  }
}

export async function renameChat(title: string) {
  const open = openConversation();
  if (!open) return;
  const session = state.sessions[open.agent]?.list.find((s) => s.id === open.session);
  if (!title.trim()) toast(t('renameUsage'));
  else if (session) await renameSession(open.agent, session, title);
}

/** The open conversation as Markdown: what was said, with tool calls as one line each. */
function transcriptMarkdown(): { title: string; text: string } | null {
  const open = openConversation();
  if (!open) return null;
  const session = state.sessions[open.agent]?.list.find((s) => s.id === open.session);
  const title = session ? sessionTitle(session, t('untitled')) : t('untitled');
  const lines = [`# ${title}`, ''];
  for (const m of shownMessages(chatOf(state, open.agent, open.session).messages, session?.revert)) {
    lines.push(m.role === 'user' ? `## ${t('you')}` : `## ${open.agent}${m.model ? ` (${m.model})` : ''}`, '');
    for (const p of m.parts) {
      if (p.type === 'text' && p.text) lines.push(p.text.trim(), '');
      if (p.type === 'tool') lines.push(`- \`${p.tool ?? 'tool'}\` ${(p.summary || p.title || '').replace(/\s+/g, ' ')}`.trimEnd(), '');
    }
  }
  return { title, text: lines.join('\n').replace(/\n{3,}/g, '\n\n') };
}

export async function exportChat() {
  const doc = transcriptMarkdown();
  if (!doc) return;
  try {
    const name = doc.title.replace(/[\\/:*?"<>|\s]+/g, ' ').trim().slice(0, 60) || 'conversation';
    const path = await api.SaveText(`${name}.md`, doc.text);
    if (path) toast(t('savedTo', { path }));
  } catch (e) {
    fail(e);
  }
}

/** The open conversation as Markdown, for the caller to put on the clipboard. */
export function chatMarkdown(): string | null {
  return transcriptMarkdown()?.text ?? null;
}

/** OpenCode names a conversation "New session - <time>" until the first reply. */
export function sessionTitle(s: Session, untitled: string): string {
  return !s.title || /^New session - /.test(s.title) ? untitled : s.title;
}
