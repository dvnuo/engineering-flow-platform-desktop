// Scheduled conversations: a prompt Spark sends to an assistant by itself, in
// a new conversation or one the member chose, at the times the member set
// (internal/schedule). Times are read in Hong Kong time. An assistant can
// propose one from the chat (efp schedule); it is off until the member
// confirms it.

/**
 * How often a schedule comes round; a watch asks again until the assistant
 * says it is over; firstuse runs once a day, the first time the member is at
 * the computer from its time.
 */
export type ScheduleKind = 'once' | 'daily' | 'weekdays' | 'weekly' | 'hourly' | 'cron' | 'watch' | 'firstuse';

export interface ScheduleRule {
  kind: ScheduleKind;
  /** 15:04, or for once 2006-01-02T15:04; empty for a watch and for cron. */
  at: string;
  /** For cron: minute hour day month weekday, in Hong Kong time. */
  cron?: string;
  /** For weekly, and for firstuse when not every day: 0 for Sunday to 6 for Saturday. */
  days?: number[];
  /** For hourly: the hours between runs. */
  hours?: number;
  /** For a watch: the minutes between checks, and the hours it goes on at most. */
  every?: number;
  for?: number;
}

/** When a run may go ahead, read once when it is due: any time, only while the member is away, or only while they are here. */
export type ScheduleWhen = '' | 'away' | 'here';

/** A file sent with a scheduled prompt: a path in the assistant's project, as the composer attaches it. */
export interface ScheduleFile {
  name: string;
  path: string;
}

/** What is sent to save a schedule: no id for a new one. */
export interface ScheduleInput {
  id?: string;
  name: string;
  agent: string;
  prompt: string;
  /** The model ("provider/model") and thinking level of the runs; '' for the assistant's own at the time. */
  model: string;
  effort: string;
  files: ScheduleFile[];
  /** An app's task in place of a conversation: the app's id on the Portal and the task's id. */
  app: string;
  task: string;
  /** The conversation each run replies in; '' starts a conversation of its own each run. */
  session: string;
  rule: ScheduleRule;
  on: boolean;
  /** Wake the computer from sleep for the runs (Windows). */
  wake: boolean;
  when: ScheduleWhen;
  idleMinutes: number;
  /** A run that fell while Spark was not running: '' runs once when it is next up, 'skip' lets it go. */
  missed: '' | 'skip';
  /** What a run does when the assistant asks something: '' waits for the member, 'refuse' refuses. */
  asks: '' | 'refuse';
  /** Tells the member when a run is done too; failures and questions always are. */
  notify: boolean;
  limitMinutes: number;
}

export type RunOutcome = 'running' | 'waiting' | 'done' | 'failed' | 'stopped' | 'skipped' | 'missed';

/** One time a schedule came due, or was started by hand. Times are RFC 3339. */
export interface ScheduleRun {
  id: string;
  /** Missing for a run started by hand. */
  due?: string;
  started: string;
  ended?: string;
  /** Its conversation, once there is one. */
  session?: string;
  outcome: RunOutcome;
  /** Why it was skipped or stopped: here, away, unknown, busy, limit, closed, gaveup, off. */
  why?: string;
  error?: string;
  /** A watch's checks so far, what the assistant said at the last one, and when it checks next. */
  checks?: number;
  status?: string;
  nextCheck?: string;
}

export interface ScheduleView extends Required<Omit<ScheduleInput, 'id'>> {
  id: string;
  /** The conversation the assistant proposed it from; '' when the member made it. */
  origin: string;
  /** Set up by the assistant from the chat (efp schedule), which may pause, resume and remove it. */
  chat: boolean;
  /** Proposed by the assistant and not confirmed yet: it is off until the member confirms it. */
  proposed: boolean;
  /** The schedule a proposal takes the place of once confirmed. */
  replaces: string;
  /** When Spark switched it off because it is over; missing while it is on, paused or proposed. */
  ended?: string;
  /** Why it ended: its watch said it is over, its one time came, or its watch's hours ran out. */
  endedWhy?: 'done' | 'once' | 'limit';
  created: string;
  last: string;
  /** Newest first, at most 20. */
  runs: ScheduleRun[];
  /** When it is due next; missing when it is off or will not come round again. */
  next?: string;
}

export interface ScheduleList {
  schedules: ScheduleView[];
  /** Closing the window leaves Spark running for its schedules (Windows); a Mac runs them only while Spark is open. */
  background: boolean;
  /** A schedule may wake the computer from sleep (Windows). */
  wake: boolean;
}

/** A task an app offers to do on a schedule. */
export interface AppTask {
  id: string;
  name: string;
  description?: string;
}

/** An app from the Portal the member allowed, with the tasks it offers. */
export interface ScheduleApp {
  id: string;
  name: string;
  tasks: AppTask[];
}

/** A scheduled app run going now: its page loads in a frame that is never shown. */
export interface ScheduledAppView {
  session: string;
  url: string;
  app: import('./apps').AppCard;
  allowed: string[];
  task: AppTask;
  /** RFC 3339; missing for a run started by hand. */
  due?: string;
}

/** What "Allow wake timers" says in the power plan: on, off, important (only Windows' own), or '' when not known. */
export interface WakeView {
  can: boolean;
  timers: { plugged: string; battery: string };
  /** When Spark wakes the computer next. */
  at?: string;
  /** Why the timer could not be set. */
  error: string;
}

/** What a condition would read now. */
export interface PresenceView {
  /** False where this computer cannot tell: a condition other than any time is then not met. */
  known: boolean;
  locked: boolean;
  idleSeconds: number;
}
