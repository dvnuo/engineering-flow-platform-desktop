// The browser beside a conversation (internal/desktop/browser.go).


/** Where the browser's page goes, in the page's CSS pixels, and their size on the screen. */
export interface BrowserBox {
  x: number;
  y: number;
  width: number;
  height: number;
  scale: number;
}

/** What the assistant would do in the browser, waiting for the member's OK. */
export interface BrowserAsk {
  id: string;
  /** '' for what may send something; 'signin' for a saved sign-in the assistant would use. */
  kind: '' | 'signin';
  /** In the assistant's words: click [3] button "Send". */
  action: string;
  /** The page's host. */
  site: string;
  why: string;
  /** The number of the tab it is about. */
  tab: number;
  /** The saved sign-in's name, for a sign-in. */
  login: string;
}

/** A question the page asked, which the member answers. */
export interface BrowserDialog {
  kind: 'confirm' | 'prompt' | 'leave';
  message: string;
  default: string;
}

/** One tab of an assistant's browser, as the strip shows it. */
export interface BrowserTabInfo {
  /** Its number, which stays while it is open. */
  id: number;
  title: string;
  url: string;
  loading: boolean;
  /** Its page asks the member something. */
  asking: boolean;
  /** The profile it is open in: '' for the shared one; and that profile's name and colour. */
  profile: string;
  profileName: string;
  color: string;
  /** It is in a window of its own. */
  popped: boolean;
}

/** The colours a profile can have. */
export const profileColors = ['blue', 'green', 'orange', 'purple', 'red', 'teal', 'pink', 'gray'] as const;
export type ProfileColor = (typeof profileColors)[number];

/** A named profile of the browser: sign-ins of its own, apart from the shared profile's. Kept on this computer. */
export interface BrowserProfile {
  id: string;
  name: string;
  color: ProfileColor;
}

/** For a saved sign-in, the profile that means any profile. */
export const anyProfile = '*';

/** A sign-in the member saved for the assistants, sealed on this computer; its password never leaves Spark. */
export interface BrowserLogin {
  id: string;
  name: string;
  /** Hosts; *.example.com is example.com and every host under it. */
  sites: string[];
  /** A profile's id, '' for the shared one, '*' for any. */
  profile: string;
  /** The assistants that may use it; every one when empty. */
  agents: string[];
  /** The member allows each use. */
  ask: boolean;
  user: string;
  hasPassword: boolean;
  /** One-time codes are filled in from a saved key. */
  hasCode: boolean;
  /** When it was last used, in Unix seconds; 0 never. */
  used: number;
  usedBy: string;
}

/** What the member saves of a sign-in: an empty password keeps the saved one; an empty code keeps the key unless noCode. */
export interface BrowserLoginInput {
  id: string;
  name: string;
  sites: string[];
  profile: string;
  agents: string[];
  ask: boolean;
  user: string;
  password: string;
  code: string;
  noCode: boolean;
}

/** An assistant's browser, as its Browser tab shows it: its tabs, and the one in use. */
export interface BrowserState {
  agent: string;
  /** In the strip's order. */
  tabs: BrowserTabInfo[];
  /** The number of the tab in use (shown, and the one the assistant acts on); 0 when there is none. */
  active: number;
  /** The tab in use has a page. */
  open: boolean;
  url: string;
  title: string;
  loading: boolean;
  canBack: boolean;
  canForward: boolean;
  /** The member took it over: the assistant waits. */
  held: boolean;
  /** The assistant runs a command in it now. */
  driving: boolean;
  ask: BrowserAsk | null;
  dialog: BrowserDialog | null;
  /** Why the tab's last page did not open, or that it stopped working. */
  problem: string;
}
