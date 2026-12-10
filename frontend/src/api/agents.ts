// The assistants, and the models and commands they work with.

import type { KitChoice, KitStatus } from './kit';

export type ConnState = 'stopped' | 'starting' | 'ready' | 'error';

export interface AgentKitView {
  choice: KitChoice;
  status: KitStatus;
}

export interface AgentView {
  /** Its fixed name: its sandbox's, and the key of everything kept of it. */
  name: string;
  /** What the member calls it, shown in place of the name; empty when it is shown by its name. */
  title: string;
  /** The display names it had before, the latest first; missing for none. No new assistant is named so. */
  titles?: string[];
  workspace: string;
  model: string;
  /** The thinking level picked, an OpenCode variant name such as high; empty for the model's default. */
  effort: string;
  kit: KitChoice;
  managed: boolean;
  sandbox: string; // running, stopped, unknown, missing
  state: ConnState;
  detail: string;
  fields: Record<string, string>;
  /** The member's main assistant: it has one conversation, and hands work to the others. */
  main: boolean;
  /** That conversation; empty until its first message, and for every other assistant. */
  mainSession: string;
}

/** The main assistant, as main:changed tells of it; the name is empty when there is none. */
export interface MainView {
  name: string;
  session: string;
}

/** Something the member asked their main assistant to keep: a preference or a convention, in a sentence. */
export interface Note {
  id: string;
  text: string;
  made: string;
  /** Who wrote it down: the main assistant when asked, or the member in Spark. */
  by: 'assistant' | 'member';
}

export type ErrandState = 'starting' | 'working' | 'waiting' | 'done' | 'failed' | 'stopped';

/** A piece of work the main assistant handed to another assistant: a conversation of that assistant's. */
export interface Errand {
  id: string;
  /** The main assistant that handed it over. */
  from: string;
  /** The assistant that works on it, and its conversation there; the conversation is empty until it is made. */
  agent: string;
  session: string;
  title: string;
  started: string;
  /** When work was last sent into it. */
  sent: string;
  turns: number;
  state: ErrandState;
  error?: string;
  ended?: string;
  /** The main assistant was given the outcome. */
  told: boolean;
}

export interface AgentList {
  agents: AgentView[];
  error: string;
}

/** The model, thinking level or display name of an agent changed, in this window or another; a field left out did not change. */
export interface AgentChoice {
  name: string;
  model?: string;
  effort?: string;
  title?: string;
}

export interface AgentStatus {
  name: string;
  state: ConnState;
  detail: string;
}

export interface Model {
  id: string;
  name: string;
  provider: string;
  providerName: string;
  /** Its thinking levels (OpenCode's variants), from least to most thinking; empty when it has no such choice. */
  variants: string[];
  /** The newest model of its family at its provider: the menu shows these, the others under "More models". */
  latest: boolean;
  /** Its context window in tokens; missing when the server does not say. */
  context?: number;
}

export interface Models {
  /** The model a message goes to when none is picked: the platform's, or the main assistant's own. */
  default: string;
  items: Model[];
  /** The platform's default, when the default is the main assistant's own and another. */
  platform?: string;
}

export interface Command {
  name: string;
  description: string;
  /** Where the server has it from: skill, mcp (a prompt of an MCP server) or command. */
  source?: string;
  /** How the message OpenCode makes of the command begins: such a message shows as the command. */
  lead?: string;
  /** What follows the lead in such a message is the words typed after the command. */
  words?: boolean;
}
