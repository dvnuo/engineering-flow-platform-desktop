import type { Command, Message, Transcript } from '../api';
import type { Chat } from './core';

/**
 * A requested transcript can arrive after a newer live message or snapshot.
 * Once we have a live conversation, keep that newer view. On the first read
 * we still need the history before the messages that arrived meanwhile.
 * A fresh read (and a pushed snapshot) can remove messages, e.g. after undo.
 */
export function afterRead(before: Chat, now: Chat, read: Transcript): Transcript | undefined {
  if (before.messages === now.messages) return read;
  if (now.loaded && now.live) return undefined;
  const previous = new Set(before.messages);
  const messages = new Map(read.messages.map((m) => [m.id, m]));
  for (const m of now.messages) {
    if (!previous.has(m)) messages.set(m.id, m);
  }
  return { ...read, messages: [...messages.values()].sort((a, b) => a.id < b.id ? -1 : a.id > b.id ? 1 : 0) };
}

/**
 * An expanded command with a known template can only echo that template.
 * When the arguments end it, distinguish concurrent calls of the same
 * command too. Dynamic commands without a lead still need the order fallback.
 */
export function fitsCommand(text: string, echo: string, commands: Command[]): boolean {
  const name = text.trim().slice(1).split(/\s/, 1)[0];
  const command = commands.find((c) => c.name === name);
  if (!command?.lead) return true;
  if (!echo.startsWith(command.lead)) return false;
  return !command.words || echo.slice(command.lead.length).trim() === text.trim().slice(name.length + 1).trim();
}

/** Headers and folded details can precede the text or files that fill a bubble. */
export function hasUserBubble(message: Message): boolean {
  return message.parts.some((p) => p.type === 'file' || (p.type === 'text' && !!p.text?.trim()));
}
