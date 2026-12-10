// The slash commands the app carries out itself. OpenCode's terminal interface
// has these built in; its server does not list them (GET /command returns the
// skills, the MCP prompts, /init and /review), so a desktop client has to do
// them on its own, each through the server call the terminal interface uses.
//
// Left out on purpose: /models (the model menu is in the composer), /themes
// and /editor (Settings), /sessions (the list on the left), /connect
// (providers are managed by the platform), /share (it would upload the
// conversation to a public service) and /exit. Not done yet: /agents (the app
// has no switch between OpenCode's own agents such as build and plan) and
// /timeline.

import type { Key } from './i18n';
import {
  chatMarkdown, compactChat, effortCommand, exportChat, forkChat, getState, newChat, openDialog, redoChat, renameChat, setView, toast,
  undoChat,
} from './store';

export interface BuiltIn {
  name: string;
  aliases?: string[];
  about: Key;
  /** Shown after the name when the command takes text, e.g. a title. */
  takes?: Key;
  run(args: string, tell: (key: Key) => string): void | Promise<void>;
  /** Only in the main window: what it opens is not in a window of one conversation. */
  mainOnly?: true;
  /** Makes another conversation: not offered with the main assistant, which has one. */
  another?: true;
}

async function copyTranscript(tell: (key: Key) => string) {
  const text = chatMarkdown();
  if (text === null) return;
  try {
    await navigator.clipboard.writeText(text);
    toast(tell('transcriptCopied'));
  } catch {
    toast(tell('copyFailed'), 'error');
  }
}

export const builtIns: BuiltIn[] = [
  { name: 'new', aliases: ['clear'], about: 'cmdNew', run: () => newChat(), another: true },
  { name: 'compact', aliases: ['summarize'], about: 'cmdCompact', run: () => compactChat() },
  { name: 'undo', about: 'cmdUndo', run: () => undoChat() },
  { name: 'redo', about: 'cmdRedo', run: () => redoChat() },
  { name: 'fork', about: 'cmdFork', run: () => forkChat(), another: true },
  { name: 'rename', about: 'cmdRename', takes: 'cmdRenameTakes', run: (args) => renameChat(args) },
  // Claude Code's command; OpenCode's terminal cycles the levels with Ctrl+T instead.
  { name: 'effort', about: 'cmdEffort', takes: 'cmdEffortTakes', run: (args) => effortCommand(args) },
  { name: 'export', about: 'cmdExport', run: () => exportChat() },
  { name: 'copy', about: 'cmdCopy', run: (_args, tell) => copyTranscript(tell) },
  { name: 'mcps', aliases: ['mcp', 'status'], about: 'cmdMcps', run: () => setView('connectors'), mainOnly: true },
  { name: 'help', about: 'cmdHelp', run: () => openDialog({ kind: 'help' }) },
];

/** The built-in command a message stands for, if it is one. */
export function builtInFor(text: string): { command: BuiltIn; args: string } | null {
  const match = /^\/([\w.:-]+)(?:\s+([\s\S]*))?$/.exec(text.trim());
  if (!match) return null;
  const name = match[1].toLowerCase();
  const command = builtIns.find((c) => (c.name === name || c.aliases?.includes(name)) && !(c.mainOnly && getState().single));
  return command ? { command, args: (match[2] ?? '').trim() } : null;
}
