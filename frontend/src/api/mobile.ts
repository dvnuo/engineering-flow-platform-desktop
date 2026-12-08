// The Mobile tab and the phones of this computer (internal/desktop/mobile.go):
// what mobile-auto's recording core answers, and what Spark found on this
// computer for a phone of its own.

/** Whether the Mobile tab can start. */
export interface MobileStatus {
  /** The BrowserStack connector's state (off, downloading, ready, ...), signed_out, or none when the Portal lists none. */
  connector: string;
  /** A BrowserStack account in its settings. */
  account: boolean;
  /** The phones of this computer switched on in its settings. */
  localDevices: boolean;
  /** This build of Spark holds the Appium Inspector. */
  inspector: boolean;
  /** windows or darwin: an iPhone needs a Mac. */
  os: string;
}

export interface MobileProblem {
  code: string;
  message: string;
  hint?: string;
}

/** The recording core's answer: its data, or what went wrong (and, for some codes, data about it). */
export interface MobileAnswer {
  ok: boolean;
  data?: unknown;
  error?: MobileProblem;
}

export type MobileProvider = 'local' | 'browserstack';
export type MobilePlatform = 'android' | 'ios';

/** A device devices.list names: BrowserStack's, or a phone, emulator or simulator of this computer. */
export interface MobileDevice {
  provider?: MobileProvider;
  /** local:<serial or udid> for a device of this computer. */
  id?: string;
  device: string;
  os: string;
  os_version: string;
  form_factor?: string;
  /** real, emulator or simulator. */
  kind?: string;
  tier?: string;
  /** adb's (device, unauthorized, offline) or the simulator's (Booted, Shutdown). */
  state?: string;
  usable?: boolean;
}

/** A build in the member's BrowserStack app library. */
export interface MobileApp {
  app_url: string;
  app_id: string;
  app_name: string;
  app_version: string;
  custom_id: string;
  uploaded_at: string;
  platform: string;
}

export interface MobileReplay {
  id: string;
  /** running, passed, failed, error or cancelled. */
  status: string;
  progress?: string;
  segments: string[];
  start: string;
  error?: MobileProblem;
}

/** A recording: a device held for the member, recorded through the Inspector. */
export interface MobileRecording {
  id: string;
  provider?: MobileProvider;
  session_id: string;
  platform: string;
  device?: string;
  os_version?: string;
  app?: string;
  hold_deadline?: string;
  /** The name what is recorded now is saved under. */
  segment: string;
  /** starting, active, failed, finishing, finished, expired. */
  status: string;
  progress?: string;
  error?: MobileProblem;
  summary?: { actions?: number; secrets?: number };
  replay?: MobileReplay;
}

/** A recording, a script or a replay the Mobile tab wrote into the assistant's project. */
export interface MobileItem {
  kind: 'recording' | 'script' | 'replay';
  name: string;
  /** In the sandbox: /workspace/mobile/... */
  path: string;
  platform?: string;
  status?: string;
  grade?: string;
  /** Unix milliseconds. */
  modified: number;
}

/** One thing a phone of this computer needs, as Spark found it. */
export interface LocalRow {
  /** adb, phones, sdk, java, node, appium, uiautomator2, xcode, xcuitest, simulators, server */
  id: string;
  /** ok, missing, warning, off or starting. */
  state: string;
  detail: string;
}

export interface LocalPhone {
  serial: string;
  model: string;
  state: string;
}

/** The member's Appium, as Spark runs it. */
export interface AppiumStatus {
  /** stopped, starting, running or failed. */
  state: string;
  url: string;
  version: string;
  error: string;
  program: string;
  log: string;
}

export interface LocalReport {
  os: string;
  rows: LocalRow[];
  phones: LocalPhone[];
  appium: AppiumStatus;
}
