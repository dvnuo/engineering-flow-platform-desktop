// The app itself: its settings and what it runs with, its updates, and its windows.


export interface Settings {
  lorPath: string;
  workspaceRoot: string;
  demo: boolean;
  language: string;
  theme: string;
  /** The EFP Portal to take connector settings from; empty for the one this build was made for. */
  portalUrl: string;
  /** Assistants may not use the browser beside their conversation. */
  noBrowser: boolean;
  /** Assistants may not reach the phones plugged into this computer (efp phone). */
  noPhones: boolean;
  /** Spark starts in the background when the member signs in to the computer, so schedules run. */
  startAtSignIn: boolean;
  /** What closing the window does on Windows: '' asks each time. */
  onClose: '' | CloseChoice;
}

/** What closing the window comes to: Spark goes on in the notification area, or quits. */
export type CloseChoice = 'background' | 'quit';

export interface Environment {
  version: string;
  settings: Settings;
  lorPath: string;
  lorVersion: string;
  lorError: string;
  workspaceRoot: string;
  /** The Portal this build uses when the settings name none; may be empty. */
  portalDefault: string;
  /** This computer has the engine the browser beside a conversation needs (WebView2 on Windows; WKWebView on macOS 11 or later). */
  browser: boolean;
  /** Spark can start itself when the member signs in to the computer. */
  signIn: boolean;
}

/** The app's own version, and the newer build the EFP Portal offers. */
export interface UpdateState {
  version: string;
  /** A newer version on offer; empty when there is none. */
  available: string;
  /** What installing it downloads, in bytes. */
  size: number;
  /** The Portal no longer answers this version. */
  required: boolean;
  /** Why the app cannot install the build by itself: folder (its folder cannot be written to) or http (the Portal is reached without HTTPS); empty when it can. */
  blocked: string;
  /** Where the member gets a build by hand; empty when no Portal is set. */
  page: string;
  /** checking, downloading, installing or restarting; empty when nothing is under way. */
  phase: string;
  progress: number;
  error: string;
  checked: number;
}

/** The conversation a window of its own shows. */
export interface WindowTarget {
  agent: string;
  session: string;
}

/** Which conversations are open in windows of their own, as the main window hears it. */
export interface WindowsOpen {
  open: WindowTarget[];
}
