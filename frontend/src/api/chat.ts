// Conversations: their messages, the permissions and questions asked in them, search,
// and the events that change them.


export interface Session {
  id: string;
  title: string;
  created: number;
  updated: number;
  /** Set while the conversation is rolled back: the first message that is undone. */
  revert?: string;
  /** The conversation's permission level, as Spark keeps it; absent when none was set. */
  level?: string;
}

/** How much an assistant does in a conversation before it asks. */
export type Level = 'plan' | 'ask' | 'edits' | 'auto' | 'bypass';
/** The levels in the picker's order, which Shift+Tab goes through too: Auto, the default, first, as in Claude Code. */
export const LEVELS: Level[] = ['auto', 'ask', 'edits', 'plan', 'bypass'];
export const DEFAULT_LEVEL: Level = 'auto';

export interface SessionList {
  sessions: Session[];
  live: boolean;
}

export interface Part {
  id: string;
  /**
   * "skill" is the skill a user's message called: title is its name, text what was sent of it. "note" is what Spark
   * sent with a message of its own: title is what it is called, text what it says.
   */
  type: 'text' | 'reasoning' | 'tool' | 'file' | 'skill' | 'note' | string;
  text?: string;
  tool?: string;
  status?: string;
  title?: string;
  summary?: string;
  input?: string;
  output?: string;
  callId?: string;
  /** The change the tool made to a file, or proposes, as a unified diff. */
  diff?: string;
  /** The agent's to-do list as a to-do tool left it. */
  todos?: Todo[];
  /** What a subagent the task tool started has done so far. */
  steps?: Step[];
  /** On the text of the message Spark sends when an errand ends: which errand, and how it ended. */
  errand?: ErrandMark;
  /** On the text of the message Spark sends for a scheduled run: which schedule and run. */
  schedule?: ScheduleMark;
}

/** The schedule and run a message of Spark's was sent for. */
export interface ScheduleMark {
  id: string;
  run: string;
  name: string;
}

/** An errand whose end a message of Spark's tells. */
export interface ErrandMark {
  id: string;
  /** The assistant it was handed to. */
  agent: string;
  title: string;
  /** done, failed or stopped. */
  state: string;
  error?: string;
}

export interface Todo {
  content: string;
  /** pending, in_progress, completed or cancelled. */
  status: string;
  priority?: string;
}

export interface Step {
  tool: string;
  title?: string;
  status?: string;
}

export interface Message {
  id: string;
  sessionId: string;
  role: string;
  /** OpenCode primary agent, distinct from Spark's sandbox name. */
  agent?: string;
  created: number;
  completed: number;
  model?: string;
  /** The thinking level the message was answered with; missing for the model's default. */
  variant?: string;
  error?: string;
  cost?: number;
  tokens?: number;
  /** What the conversation took of the model's context window at this reply: everything sent and written, cached included. */
  context?: number;
  parts: Part[];
}

export interface Permission {
  id: string;
  sessionId: string;
  tool: string;
  title: string;
  patterns: string[];
  detail?: string;
  /** The change to a file the agent asks to make, when it says. */
  diff?: string;
  callId?: string;
  /** An answer holds for this request alone: "always" is not offered (an errand's conversation, a request the company's settings ask for). */
  once?: boolean;
  /** The assistant's own rules, the company's settings, ask for this: no level lets it through. */
  byBase?: boolean;
  /** What Spark's check said when it left the request to the member (auto level). */
  note?: string;
  /** What Spark's check decided of a request it left to the member: it was unsure (ask), would stop it (block), or could not decide (error). */
  verdict?: 'ask' | 'block' | 'error';
}

export interface QuestionOption {
  label: string;
  description?: string;
}

/** One thing the agent asks in the middle of a turn. */
export interface Question {
  text: string;
  header?: string;
  options: QuestionOption[];
  /** Several options may be picked. */
  multiple?: boolean;
  /** An answer of the user's own may be typed. */
  custom: boolean;
}

/** A turn that waits for the user's answers: one question or a few, answered together. */
export interface QuestionRequest {
  id: string;
  sessionId: string;
  questions: Question[];
  callId?: string;
}

export interface Transcript {
  agent: string;
  sessionId: string;
  messages: Message[];
  busy: boolean;
  permissions: Permission[];
  questions: QuestionRequest[];
  live: boolean;
}

/** A conversation that has every word looked for, in its title or in one of its messages. */
export interface SearchHit {
  sessionId: string;
  title: string;
  updated: number;
  /** The first message that has the words, who wrote it and a piece of it around them; none when only the title has them. */
  messageId?: string;
  role?: string;
  snippet?: string;
  /** How many messages have the words. */
  matches: number;
}

export interface SearchResult {
  agent: string;
  query: string;
  hits: SearchHit[];
  /** Conversations with no copy on this computer yet, whose messages were not searched. */
  pending: number;
  /** Those are being fetched; chat:indexed says when more can be searched. */
  fetching: boolean;
}

export interface SearchIndexed {
  agent: string;
}

export interface MessageUpdate {
  agent: string;
  sessionId: string;
  message: Message; // header and changed parts
  order: string[]; // ids of all visible parts
}

export interface SessionStatus {
  agent: string;
  sessionId: string;
  busy: boolean;
  retry?: string;
}

export interface SessionUpdate {
  agent: string;
  session: Session;
  removed: boolean;
}

export interface ChatError {
  agent: string;
  sessionId: string;
  message: string;
}

export interface PermissionRequest {
  agent: string;
  sessionId: string;
  permission: Permission;
}

export interface PermissionResolved {
  agent: string;
  sessionId: string;
  id: string;
}

export interface QuestionAsked {
  agent: string;
  sessionId: string;
  question: QuestionRequest;
}

export interface QuestionResolved {
  agent: string;
  sessionId: string;
  id: string;
}

export interface Attachment {
  name: string;
  path: string;
  /** A picture to show for it in the composer; the page's own, never sent to Go. */
  preview?: string;
}
