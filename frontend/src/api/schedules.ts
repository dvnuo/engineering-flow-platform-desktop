// Scheduled conversations: a prompt Spark sends to an assistant by itself, in
// a new conversation, at the times the member set (internal/schedule). Times
// are read in Hong Kong time.

/** How often a schedule comes round; a watch asks again until the assistant says it is over. */
export type ScheduleKind = 'once' | 'daily' | 'weekdays' | 'weekly' | 'hourly' | 'watch';

export interface ScheduleRule {
  kind: ScheduleKind;
  /** 15:04, or for once 2006-01-02T15:04; empty for a watch. */
  at: string;
  /** For weekly: 0 for Sunday to 6 for Saturday. */
  days?: number[];
  /** For hourly: the hours between runs. */
  hours?: number;
  /** For a watch: the minutes between checks, and the hours it goes on at most. */
  every?: number;
  for?: number;
}

/** When a run may go ahead, read once when it is due: any time, only while the member is away, or only while they are here. */
export type ScheduleWhen = '' | 'away' | 'here';

/** What is sent to save a schedule: no id for a new one. */
export interface ScheduleInput {
  id?: string;
  name: string;
  agent: string;
  prompt: string;
  rule: ScheduleRule;
  on: boolean;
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
}

/** What a condition would read now. */
export interface PresenceView {
  /** False where this computer cannot tell: a condition other than any time is then not met. */
  known: boolean;
  locked: boolean;
  idleSeconds: number;
}
