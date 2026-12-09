// What an assistant can reach: MCP servers, the tools that run on this PC, and a
// connector's settings as the Portal lays them out.

import type { AssistantType } from './kit';

/** One input of a connector's form, as the Portal lays it out. */
export interface FormField {
  kind: 'toggle' | 'text' | 'secret' | 'number' | 'select' | 'multiselect';
  name: string;
  label: string;
  placeholder?: string;
  hint?: string;
  options?: { value: string; label: string }[];
  /** A select that also offers the names of the cards of this kind in the form. */
  choices_from?: string;
  min?: number;
  max?: number;
  /** A secret's value is never sent; set says whether one is stored (the group's when the connector follows it). */
  value?: FormValue;
  set?: boolean;
}

export type FormValue = string | boolean | string[];

/** Cards of one kind (instances, accounts): each card holds the fields, and its key matches it to what is stored. */
export interface FormRows {
  kind: 'rows';
  name: string;
  title: string;
  add: string;
  fields: FormField[];
  /** set: which of a card's secrets are stored, by field name; their values are never sent. */
  rows: { key: Record<string, string>; values: Record<string, FormValue>; set?: Record<string, boolean> }[];
}

export type FormItem = FormField | FormRows | { kind: 'note'; label: string } | { kind: 'heading'; label: string };

/** A connector's settings as the Portal lets the app change them (the Portal's DESKTOP_CONTRACT.md, section 13). */
export interface ConnectorForm {
  id: string;
  title: string;
  about: string;
  /** custom: the member's own; system: their group's or the platform's Default connectors. */
  mode: 'custom' | 'system';
  managed: boolean;
  editable: boolean;
  group: string;
  defaults: boolean;
  items: FormItem[];
}

export interface ConnectorSaved {
  level: 'success' | 'warning' | 'error';
  message: string;
  connector: ConnectorForm;
}

/** What a save sends: the fields, and the cards of each kind in their order. A secret left
 * out (or blank) keeps what is stored; clear names the secrets to empty. */
export interface ConnectorBody {
  values: Record<string, FormValue>;
  rows: Record<string, { key: Record<string, string>; values: Record<string, FormValue>; clear?: string[] }[]>;
  clear?: string[];
}

/** How a test on this computer ended: of one card, or of a connector that is one sign-in. */
export interface CardTest {
  ok: boolean;
  /** Whom the instance took the member for, when it says. */
  who?: string;
  /** It answered, but as to a visitor who did not sign in. */
  anonymous?: boolean;
  /** Why it failed, as the tool puts it. */
  message?: string;
  hint?: string;
}

export interface McpServer {
  name: string;
  /** connected, disabled, failed, needs_auth or needs_client_registration. */
  status: string;
  error?: string;
}

/** One tool of a connector: a program the app runs on this PC for an agent. */
export interface HostTool {
  name: string;
  /** What the agent types; empty for a helper of another tool. */
  command: string;
  about: string;
  size: number;
  installed: boolean;
}

/** A connector whose tools run on this PC with settings from the EFP Portal. */
export interface ToolConnector {
  id: string;
  title: string;
  about: string;
  /** Whose settings they are: member, group or platform. */
  source: string;
  on: boolean;
  /** unavailable, not_set_up, off, downloading, failed or ready. */
  state: string;
  progress: number;
  error: string;
  /** What switching it on still has to download, in bytes. */
  size: number;
  tools: HostTool[];
  /** Its settings switch on the phones of this computer (the BrowserStack connector's). */
  localDevices?: boolean;
  /** How its settings are tried on this computer: not at all (''), as one sign-in ('whole'),
   * or card by card, which is then the name of the form's cards. */
  test?: string;
}

export interface ToolsStatus {
  portal: string;
  signedIn: boolean;
  signingIn: boolean;
  user: string;
  error: string;
  /** The Portal no longer answers this version of the app; the tools wait for the update. */
  outdated: boolean;
  checked: number;
  settingsUrl: string;
  connectors: ToolConnector[];
  /** The presets the Portal keeps for kinds of work: instructions and skills to start an agent with. */
  assistantTypes: AssistantType[];
}
