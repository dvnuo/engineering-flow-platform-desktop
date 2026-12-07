// Spark apps: those the Portal lists, opening one, and those made and published here.


/** One Spark app the member may open: pages that run in Spark, from the Portal or a folder of theirs. */
export interface AppCard {
  id: string;
  name: string;
  description: string;
  owner: string;
  mine: boolean;
  /** The start of the commit it runs; "local" for one from a folder. */
  version: string;
  /** What it asks for: "files", "connector:<id>". */
  permissions: string[];
  hasIcon: boolean;
  /** Its page on the Portal; "" for one from a folder. */
  page: string;
  /** The member allowed what it asks for now. */
  allowed: boolean;
  /** Opened from a folder on this computer (developer mode). */
  local: boolean;
  folder: string;
}

export interface AppList {
  /** False: this Portal has no apps. */
  enabled: boolean;
  /** The Portal's own list. */
  page: string;
  apps: AppCard[];
}

/** Opening an app: the question to ask the member first, or the open session and its frame's address. */
export interface AppOpening {
  ask: boolean;
  app: AppCard;
  session: string;
  url: string;
  allowed: string[];
}

export interface AppError {
  code: number;
  message: string;
}

/** What one call of an app answers. */
export interface AppAnswer {
  result?: unknown;
  error?: AppError;
}

export interface AppFolder {
  id: string;
  path: string;
  name: string;
}

/** What the member allowed an app, and the folders they gave it. */
export interface AppGrant {
  allowed: boolean;
  permissions: string[];
  folders: AppFolder[];
}

/** An app being made on this computer, in a folder of an assistant's project. */
export interface AppDraft {
  id: string;
  agent: string;
  folder: string;
  /** In the assistant's sandbox: /workspace/apps/... */
  path: string;
  /** What its efp-app.json says now. */
  name: string;
  description: string;
  /** Why it does not open as it is; empty when it does. */
  problem: string;
  missing: boolean;
  /** owner/name, once published. */
  repo: string;
  /** Its app on the Portal, once published. */
  appId: string;
  created: number;
  published: number;
}

/** Who may open a Spark app: the member only, their group, or every member of the Portal. */
export type AppVisibility = 'private' | 'public' | 'platform';

/** Whether an app can be published now, and where it goes. */
export interface PublishReady {
  ready: boolean;
  problem: string;
  githubHost: string;
  /** The member's account on that GitHub, which owns the repositories. */
  account: string;
  /** The account the Portal reads app repositories with: it is invited to each. */
  serviceAccount: string;
  visibilities: AppVisibility[];
}

/** How one step of a publication goes. */
export interface PublishStep {
  draft: string;
  step: 'check' | 'repository' | 'push' | 'invite' | 'register' | 'deploy';
  state: 'running' | 'done' | 'failed';
  note: string;
}

/** One of the member's own Spark apps, as its owner manages it. */
export interface ManagedApp {
  id: string;
  name: string;
  description: string;
  visibility: AppVisibility;
  /** The repository's page. */
  repo: string;
  ref: string;
  enabled: boolean;
  deployed: boolean;
  commit: string;
  /** A release still running; empty for none. */
  deploying: string;
  canRollBack: boolean;
}

/** One deployment or rollback of an app. */
export interface AppRelease {
  id: string;
  kind: 'deploy' | 'rollback';
  status: 'queued' | 'running' | 'succeeded' | 'failed';
  commit: string;
  message: string;
  by: string;
  started: string;
  finished: string;
  current: boolean;
  error: string;
  steps: Array<{ name: string; status: string }>;
}

export interface ManagedView {
  app: ManagedApp;
  releases: AppRelease[];
}

export interface Published {
  app: ManagedApp;
  release: AppRelease;
}
