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
  /** In the assistant's words: click [3] button "Send". */
  action: string;
  /** The page's host. */
  site: string;
  why: string;
  /** The number of the tab it is about. */
  tab: number;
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
