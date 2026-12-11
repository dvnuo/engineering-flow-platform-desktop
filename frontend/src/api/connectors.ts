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
  /** Names the log of a test that failed, which RunLog reads for Copy details; absent when none was kept. */
  logId?: string;
  /** Whom the instance took the member for, when it says. */
  who?: string;
  /** It answered, but as to a visitor who did not sign in. */
  anonymous?: boolean;
  /** Why it failed, as the tool puts it. */
  message?: string;
  hint?: string;
}

/** One field of a connector's form in a change the main assistant proposed. */
export interface ProposedField {
  name: string;
  /** As the Portal's form names it. */
  label: string;
  kind: FormField['kind'];
  /** How the field reads before and after. A credential has neither. */
  was: string;
  to: string;
  /** A credential is stored now. */
  stored?: boolean;
}

/**
 * A change to a connector that the main assistant proposed from the conversation
 * (efp connector propose): nothing changes until the member saves it on its card.
 * It is about the connector's own fields, or about one card of it.
 */
export interface ConnectorProposal {
  id: string;
  agent: string;
  /** The conversation it was proposed in. */
  session: string;
  connector: string;
  title: string;
  made: string;
  /** Whose settings the connector uses from now on. */
  mode?: 'custom' | 'system';
  /** The connector's switch on this computer. */
  switch?: 'on' | 'off';
  list?: string;
  /** The card's name; none for the connector's own fields. */
  card?: string;
  cardDo?: 'add' | 'remove';
  fields?: ProposedField[];
  /** The credentials the member types on the card: they are in no command and in no conversation. */
  asks?: ProposedField[];
  /** An address changes and the credential stored with it stays. */
  keepsSecret?: boolean;
  state: 'proposed' | 'saved' | 'declined';
  /** What the Portal said of the save. */
  message?: string;
  /**
   * How the Portal said the save went. Each is a change it stored: a warning
   * or an error is about handing it to the assistants on the Portal, which
   * message tells. None from a Spark that does not say.
   */
  level?: 'success' | 'warning' | 'error';
  ended?: string;
  /** How the connector is tried on this computer: not at all (''), 'whole', or card by card. */
  test: string;
  /**
   * Once saved, the card it is about (or the connector, for its own fields) is
   * switched on and, a card, has its address: something to test. Go reads
   * which fields those are from the connector's form.
   */
  usable: boolean;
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
