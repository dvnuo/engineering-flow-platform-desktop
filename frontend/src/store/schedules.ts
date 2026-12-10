// Scheduled conversations (internal/desktop/schedules.go): the list, kept
// current by schedules:changed, and what the Scheduled view does with it.

import { api, errorText, type ScheduledAppView, type ScheduleInput, type ScheduleList, type ScheduleView } from '../api';
import { selectAgent } from './agents';
import { agentOf, fail, set, shown, state, t, toast } from './core';
import { mine } from './windows';

export async function loadSchedules() {
  if (state.single) return; // the main window keeps them
  set({ schedules: { ...state.schedules, loading: true } });
  try {
    putSchedules(await api.ListSchedules());
  } catch (e) {
    set({ schedules: { ...state.schedules, loading: false, error: errorText(e) } });
  }
}

// --- scheduled app runs ---
// Each loads its app's page in a frame that is never shown (ScheduledApps.tsx);
// Go ends the run and says so.

// The runs that ended since the page loaded: one listed by loadAppRuns as it
// ended is not put back.
const endedRuns = new Set<string>();

export function addAppRun(run: ScheduledAppView) {
  if (state.single || endedRuns.has(run.session) || state.appRuns.some((r) => r.session === run.session)) return;
  set({ appRuns: [...state.appRuns, run] });
}

export function endAppRun(session: string) {
  endedRuns.add(session);
  set({ appRuns: state.appRuns.filter((r) => r.session !== session) });
}

/** The runs that went on before the page loaded (it was loaded again). */
export async function loadAppRuns() {
  if (state.single) return;
  try {
    for (const run of await api.ScheduledAppRuns()) addAppRun(run);
  } catch {
    // Spark's own call: nothing for the member to do
  }
}

export function putSchedules(list: ScheduleList) {
  if (state.single) return;
  set({ schedules: { data: list, loading: false, error: '' } });
}

/** Opens a schedule in the Scheduled view; 'new' for the form of a new one. */
export function openSchedule(id: string) {
  set({ schedule: id, view: 'schedules', pane: true });
}

/** Saves the form; says what was saved, or null when it was refused (the member was told why). */
export async function saveSchedule(input: ScheduleInput): Promise<ScheduleView | null> {
  try {
    const saved = await api.SaveSchedule(input);
    const list = state.schedules.data;
    if (list) {
      const known = list.schedules.some((s) => s.id === saved.id);
      const schedules = known ? list.schedules.map((s) => (s.id === saved.id ? saved : s)) : [...list.schedules, saved];
      putSchedules({ ...list, schedules });
    }
    set({ schedule: saved.id });
    toast(t(saved.rule.kind === 'watch' && saved.on && !input.id ? 'scheduleWatchStarted' : 'scheduleSaved'));
    return saved;
  } catch (e) {
    fail(e);
    return null;
  }
}

/** Switches on a schedule the assistant proposed; says whether it is. */
export async function confirmSchedule(id: string): Promise<boolean> {
  // The one it replaces goes with the confirm (schedules:changed says so too).
  const replaced = state.schedules.data?.schedules.find((s) => s.id === id)?.replaces ?? '';
  try {
    const saved = await api.ConfirmSchedule(id);
    const list = state.schedules.data;
    if (list) {
      const schedules = list.schedules.filter((s) => !replaced || s.id !== replaced).map((s) => (s.id === saved.id ? saved : s));
      putSchedules({ ...list, schedules });
    }
    toast(t('scheduleConfirmed'));
    return true;
  } catch (e) {
    fail(e);
    return false;
  }
}

/** An assistant proposed a schedule: its card is in the conversation; one not in view gets a word. */
export function onProposed(p: { agent: string; session: string; id: string }) {
  // With no conversation known, Spark's own notification has told the member.
  if (state.single || !p.session) return;
  const inView = state.view === 'agents' && state.agent === p.agent && state.session === p.session && !!p.session;
  if (!inView || !mine(p.agent, p.session)) toast(t('scheduleProposedToast', { agent: shown(p.agent) }));
}

export async function removeSchedule(id: string): Promise<boolean> {
  try {
    await api.RemoveSchedule(id);
    const list = state.schedules.data;
    if (list) putSchedules({ ...list, schedules: list.schedules.filter((s) => s.id !== id) });
    if (state.schedule === id) set({ schedule: '' });
    return true;
  } catch (e) {
    fail(e);
    return false;
  }
}

export async function runScheduleNow(id: string) {
  try {
    await api.RunScheduleNow(id);
    toast(t('scheduleStarted'));
  } catch (e) {
    fail(e);
  }
}

/**
 * Opens the conversation of a run: from the Scheduled view, a click on a notification, or Spark opened from its
 * marked icon. Not of an assistant that is gone since the member was told of it.
 */
export function openRun(agent: string, session: string) {
  if (state.single || !agent || !session || !agentOf(state, agent)) return;
  selectAgent(agent, session);
}

/** Tells the Go side the language the page shows, for its notifications and its icon in the notification area. */
export function tellLanguage() {
  if (!state.single) void api.UseLanguage(state.lang).catch(() => undefined);
}
