// An assistant's instructions and skills, the assistant types of the Portal, and the
// cards a conversation can start from.


/** Where an agent's instructions and skills come from. */
export interface KitChoice {
  /** '' for none, 'folder' for a folder on this computer, 'type' for an assistant type of the EFP Portal. */
  kind: '' | 'folder' | 'type';
  folder?: string;
  typeId?: string;
  /** The type's name when it was chosen, to show while signed out. */
  typeName?: string;
}

export interface KitSkill {
  name: string;
  description: string;
}

/** What an agent has of instructions and skills. */
export interface KitStatus {
  agent: string;
  /** It has an AGENTS.md. */
  agents: boolean;
  instructions: string[];
  skills: KitSkill[];
  /** Skills that were left out, and why, a line each. */
  skipped: string[];
  /** Why they are not what was asked for. */
  error: string;
  /** The running server was started with other ones and was busy: these wait for the next start. */
  pending: boolean;
  /** Markdown under the greeting of a conversation with no messages yet; empty for none. */
  welcome: string;
  /** The prompts such a conversation offers to start with. */
  cards: StarterCard[];
}

/**
 * A prompt to start a conversation with, from the kit's portal/cards.yaml, as
 * the hosted runtime reads it for the Portal. A card with `input` asks for one
 * value, put in place of {{input}} in its prompt; one with `fields` and a
 * `template` asks for each field and puts the values in the template.
 */
export interface StarterCard {
  title: string;
  description: string;
  /** A Lucide icon's name. */
  icon: string;
  prompt: string;
  input?: StarterInput;
  fields?: StarterField[];
  template?: string;
}

export interface StarterInput {
  label: string;
  placeholder: string;
  /** A list to pick from (jira.issues), when the Portal offers it to Spark; a plain text box otherwise. */
  source?: string;
  /** What narrows that list; text may name another field of the form as {{name}}. */
  params?: Record<string, unknown>;
  multiline?: boolean;
}

/** A list the Portal offers a starter card's field to pick from (its DESKTOP_CONTRACT.md, section 15). */
export interface StarterSource {
  id: string;
  /** The connector a member sets up for it, such as jira. */
  connector: string;
  /** Whether typing asks the Portal again; the others are a short list filtered here. */
  searchable: boolean;
}

/** What one request for a list says: what was typed, the params with the form's values in them, the values used before. */
export interface StarterAsk {
  q: string;
  params: Record<string, string[]>;
  recent: string[];
}

/** One row of a list. `value` is what a pick puts into the prompt; the rest is only shown. */
export interface StarterItem {
  value: string;
  title: string;
  subtitle?: string;
  /** An instant, shown as "2 hours ago". */
  meta?: string;
  badge?: string;
  status?: string;
  count?: number;
  /** Values the row offers the form's other fields, by their names. */
  fields?: Record<string, string>;
}

export interface StarterGroup {
  id: string;
  items: StarterItem[];
}

export interface StarterList {
  source: string;
  /** ok, not_configured (the member has not set up `connector`) or unavailable (`reason` says how). */
  state: string;
  groups: StarterGroup[];
  connector: string;
  reason: string;
  /** shared: the connector signs in with shared credentials; unknown: the member was not found there. */
  identity: string;
}

export interface StarterField {
  name: string;
  label: string;
  type: 'text' | 'textarea' | 'choice' | 'file';
  placeholder: string;
  required: boolean;
  source?: string;
  params?: Record<string, unknown>;
  options?: { value: string; label: string }[];
  multiple?: boolean;
  /** A file's endings, such as .pdf, in lower case. */
  accept?: string[];
  default?: string | string[];
}

export interface AssistantType {
  id: string;
  name: string;
  description: string;
  icon: string;
}
