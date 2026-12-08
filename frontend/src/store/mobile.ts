// The Mobile tab beside a conversation (internal/desktop/mobile.go): a device
// held for the member through mobile-auto's recording core, used through the
// Appium Inspector, and what is made of it in the assistant's project under
// mobile/: recordings, the scripts compiled from them, and replays. One
// recording per assistant; the core's own state is the truth, asked again
// every few seconds, and the page remembers the recording's id to find it
// again after a reload.

import { api, errorText, type MobileItem, type MobilePlatform, type MobileRecording, type MobileReplay } from '../api';
import { addToComposer } from './composer';
import { set, state, t, type MobileRun, type MobileSaved } from './core';

/** What the recording core said went wrong, with its code and, for some, data about it. */
export class MobileError extends Error {
  constructor(public code: string, message: string, public hint = '', public data: unknown = null) {
    super(message);
  }
}

/** What went wrong, as the member reads it. */
export function mobileText(e: unknown): string {
  if (e instanceof MobileError) return e.hint && !e.message.includes(e.hint) ? `${e.message} ${e.hint}` : e.message;
  return errorText(e);
}

/** A command of the recording core for an assistant's Mobile tab; its data, or a MobileError. */
export async function mobileCall<T>(agent: string, command: string, params: Record<string, unknown> = {}, wait = 0): Promise<T> {
  let answer;
  try {
    answer = await api.MobileRun(agent, command, params, wait);
  } catch (e) {
    throw new MobileError('spark', errorText(e));
  }
  if (!answer.ok) {
    throw new MobileError(answer.error?.code ?? 'error', answer.error?.message || t('mobileFailed'), answer.error?.hint ?? '', answer.data ?? null);
  }
  return (answer.data ?? {}) as T;
}

/** The names a recording is saved under: as the core takes them. */
export const MOBILE_NAME = /^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$/;

const keyOf = (agent: string) => `spark.mobile.${agent}`;
const timers = new Map<string, number>();

function remember(agent: string) {
  const run = state.mobile[agent];
  if (run) localStorage.setItem(keyOf(agent), JSON.stringify({ id: run.recording.id, saved: run.saved }));
}

function patch(agent: string, change: Partial<MobileRun> | ((run: MobileRun) => Partial<MobileRun>)) {
  const run = state.mobile[agent];
  if (!run) return;
  set({ mobile: { ...state.mobile, [agent]: { ...run, ...(typeof change === 'function' ? change(run) : change) } } });
}

function note(agent: string, text: string, tone: '' | 'good' | 'bad' = '') {
  patch(agent, { note: { text, tone } });
}

function schedule(agent: string, ms: number) {
  window.clearTimeout(timers.get(agent));
  timers.set(agent, window.setTimeout(() => void tick(agent), ms));
}

/** Leaves the recording: the core finished it, or lost it. */
export function dropRecording(agent: string) {
  window.clearTimeout(timers.get(agent));
  timers.delete(agent);
  localStorage.removeItem(keyOf(agent));
  const mobile = { ...state.mobile };
  delete mobile[agent];
  set({ mobile });
}

const fresh = (recording: MobileRecording, saved: MobileSaved[] = []): MobileRun => ({
  recording, saved, unsaved: null, replay: recording.replay ?? null, replayDone: null, busy: '', note: null, inspector: '',
});

/** Starts a recording: the core answers at once, and the device starts meanwhile. */
export async function startRecording(agent: string, params: Record<string, unknown>) {
  const recording = await mobileCall<MobileRecording>(agent, 'session.start', params);
  set({ mobile: { ...state.mobile, [agent]: fresh(recording) } });
  remember(agent);
  schedule(agent, 1500);
}

/** Finds the recording this page held for the assistant before it was loaded again. */
export async function resumeRecording(agent: string) {
  if (state.mobile[agent]) {
    if (!timers.has(agent)) schedule(agent, 0);
    return;
  }
  let kept: { id?: string; saved?: MobileSaved[] } = {};
  try {
    kept = JSON.parse(localStorage.getItem(keyOf(agent)) ?? '{}');
  } catch {
    // nothing kept
  }
  if (!kept.id) return;
  try {
    const recording = await mobileCall<MobileRecording>(agent, 'session.status', { id: kept.id });
    if (recording.status !== 'starting' && recording.status !== 'active') throw new Error('over');
    if (state.mobile[agent]) return;
    set({ mobile: { ...state.mobile, [agent]: fresh(recording, kept.saved ?? []) } });
    applyRecording(agent, recording);
    schedule(agent, recording.replay?.status === 'running' ? 0 : 3000);
  } catch {
    localStorage.removeItem(keyOf(agent));
  }
}

/** Takes what the core says of the recording now. */
function applyRecording(agent: string, recording: MobileRecording) {
  const run = state.mobile[agent];
  if (!run) return;
  const became = run.recording.status !== recording.status;
  // A replay the page did not start (before it was loaded again) is followed too.
  const replay = recording.replay && (!run.replay || run.replay.id !== recording.replay.id || run.replay.status === 'running') ? recording.replay : run.replay;
  patch(agent, { recording: { ...run.recording, ...recording }, replay });
  if (recording.status === 'active' && !state.mobile[agent]?.inspector && recording.session_id) {
    void api.MobileInspector(recording.id, recording.session_id).then((url) => {
      if (state.mobile[agent]?.recording.id === recording.id) patch(agent, { inspector: url });
    }).catch(() => undefined);
  }
  if (became && recording.status === 'active') note(agent, t('mobileReady'), 'good');
  if (recording.status === 'failed') note(agent, recording.error?.message ? t('mobileStartFailed', { error: recording.error.message }) : t('mobileStartFailedPlain'), 'bad');
}

async function tick(agent: string) {
  const run = state.mobile[agent];
  if (!run) return;
  const id = run.recording.id;
  try {
    if (run.replay?.status === 'running') {
      await pollReplay(agent);
    } else {
      applyRecording(agent, await mobileCall<MobileRecording>(agent, 'session.status', { id }));
    }
  } catch (e) {
    if (e instanceof MobileError && e.code === 'not_found' && state.mobile[agent]?.recording.id === id) {
      patch(agent, (r) => ({ recording: { ...r.recording, status: 'finished' } }));
      note(agent, t('mobileGone'), 'bad');
      localStorage.removeItem(keyOf(agent));
      return;
    }
    // Asked again at the next tick.
  }
  const now = state.mobile[agent];
  if (!now || now.recording.id !== id) return;
  const status = now.recording.status;
  if (status === 'finished' || status === 'failed') {
    localStorage.removeItem(keyOf(agent));
    return;
  }
  schedule(agent, now.replay?.status === 'running' || status === 'starting' ? 2000 : 15000);
}

// --- saving what was recorded ---

/** Hands what was recorded since the last save to the project, and goes on recording under next. */
export async function saveRecording(agent: string, name: string, next: string) {
  const run = state.mobile[agent];
  if (!run || run.busy) return;
  patch(agent, { busy: 'save', note: null });
  try {
    const data = await mobileCall<{ segment: string; next_segment: string; log: unknown; summary?: { actions?: number; secrets?: number } }>(
      agent, 'segment.done', { id: run.recording.id, segment: name, next_segment: next },
    );
    patch(agent, (r) => ({ recording: { ...r.recording, segment: data.next_segment, summary: {} } }));
    await writeRecording(agent, data.segment, data.log, Number(data.summary?.actions) || 0, Number(data.summary?.secrets) || 0);
  } catch (e) {
    note(agent, e instanceof MobileError && e.code === 'nothing_recorded' ? t('mobileNothingRecorded') : mobileText(e), 'bad');
  } finally {
    patch(agent, { busy: '' });
  }
}

async function writeRecording(agent: string, name: string, log: unknown, actions: number, secrets: number) {
  let path: string;
  try {
    path = await api.MobileWrite(agent, `mobile/recordings/${name}.wdlog.json`, JSON.stringify(log, null, 2), 'text');
  } catch (e) {
    patch(agent, { unsaved: { name, log, actions, error: errorText(e) } });
    note(agent, t('mobileWriteFailed', { name, error: errorText(e) }), 'bad');
    return;
  }
  patch(agent, (r) => ({ unsaved: null, saved: [...r.saved, { name, path, actions, secrets, script: null }] }));
  remember(agent);
  note(agent, t('mobileSaved', { name, next: state.mobile[agent]?.recording.segment ?? '' }), 'good');
  void loadMobileLibrary(agent);
}

/** Writes again what could not be written. */
export async function saveAgain(agent: string) {
  const unsaved = state.mobile[agent]?.unsaved;
  if (unsaved) await writeRecording(agent, unsaved.name, unsaved.log, unsaved.actions, 0);
}

/**
 * Compiles a recording of the project into its script, next to its compiler's
 * report under mobile/scripts/<platform>/; mobile-auto compiles it on this
 * computer.
 */
export async function compileRecording(agent: string, name: string, path: string, fallback: MobilePlatform) {
  const log = JSON.parse(await api.MobileRead(agent, path)) as { platform?: string };
  const platform: MobilePlatform = String(log.platform ?? fallback).toLowerCase() === 'ios' ? 'ios' : 'android';
  const data = await mobileCall<{ name?: string; script?: string; report?: { grade?: string } }>(
    agent, 'script.compile', { log, file: `${name}.wdlog.json`, name, platform },
  );
  const script = String(data.name || name);
  const folder = `mobile/scripts/${platform}`;
  const scriptPath = await api.MobileWrite(agent, `${folder}/${script}.yaml`, String(data.script ?? ''), 'text');
  const reportPath = await api.MobileWrite(agent, `${folder}/${script}.report.json`, JSON.stringify(data.report ?? {}, null, 2), 'text');
  const done = { name: script, path: scriptPath, grade: String(data.report?.grade ?? '') };
  patch(agent, (r) => ({ saved: r.saved.map((s) => (s.path === path ? { ...s, script: done } : s)) }));
  remember(agent);
  void loadMobileLibrary(agent);
  return { ...done, report: reportPath };
}

// --- replays ---

/**
 * Replays a recording or a script of the project on the held device. Answers
 * the names of the values it types that were not given; null when it started
 * or could not.
 */
export async function startReplay(agent: string, item: MobileItem, secrets: Record<string, string>, start: string): Promise<string[] | null> {
  const run = state.mobile[agent];
  if (!run || run.busy) return null;
  patch(agent, { busy: 'replay', note: null });
  try {
    let data: { replay?: MobileReplay };
    if (item.kind === 'recording') {
      const log = JSON.parse(await api.MobileRead(agent, item.path));
      data = await mobileCall(agent, 'recording.replay', { id: run.recording.id, name: item.name, path: item.path, log, secrets, start });
    } else {
      const yaml = await api.MobileRead(agent, item.path);
      data = await mobileCall(agent, 'segment.replay', { id: run.recording.id, segments: [{ name: item.name, path: item.path, yaml }], secrets, start });
    }
    patch(agent, { replay: data.replay ?? null, replayDone: null });
    note(agent, t('mobileReplaying', { name: item.name }));
    schedule(agent, 2000);
    return null;
  } catch (e) {
    if (e instanceof MobileError && e.code === 'missing_secrets') {
      const missing = (e.data as { missing?: unknown[] } | null)?.missing;
      if (Array.isArray(missing) && missing.length) return missing.map(String);
    }
    note(agent, t('mobileReplayFailed', { error: mobileText(e) }), 'bad');
    return null;
  } finally {
    patch(agent, { busy: '' });
  }
}

export async function stopReplay(agent: string) {
  const run = state.mobile[agent];
  if (!run) return;
  try {
    const data = await mobileCall<{ replay?: MobileReplay }>(agent, 'replay.stop', { id: run.recording.id });
    if (data.replay) patch(agent, { replay: data.replay });
    note(agent, t('mobileReplayStopping'));
  } catch (e) {
    note(agent, mobileText(e), 'bad');
  }
}

interface ReplayReport {
  status?: string;
  segments?: { name?: string; status?: string }[];
  failure?: { segment?: string; step?: number | string };
}

async function pollReplay(agent: string) {
  const run = state.mobile[agent];
  if (!run) return;
  let data: { replay?: MobileReplay; result?: { report?: ReplayReport; files?: Record<string, string> } };
  try {
    data = await mobileCall(agent, 'replay.status', { id: run.recording.id });
  } catch (e) {
    if (e instanceof MobileError && (e.code === 'no_replay' || e.code === 'not_found')) patch(agent, { replay: null });
    throw e;
  }
  const replay = data.replay;
  if (!replay) return;
  patch(agent, { replay });
  if (replay.status === 'running' || state.mobile[agent]?.replayDone?.id === replay.id) return;
  const report = data.result?.report;
  const failure = report?.failure;
  if (replay.status === 'passed') note(agent, t('mobileReplayPassed'), 'good');
  else if (replay.status === 'failed') {
    note(agent, failure?.segment ? t('mobileReplayFailedAt', { segment: failure.segment, step: String(failure.step ?? '?') }) : t('mobileReplayFailedPlain'), 'bad');
  } else if (replay.status === 'cancelled') note(agent, t('mobileReplayStopped'));
  else note(agent, t('mobileReplayFailed', { error: replay.error?.message ?? replay.status }), 'bad');
  if (!data.result || (replay.status !== 'passed' && replay.status !== 'failed')) {
    patch(agent, { replayDone: { id: replay.id, status: replay.status, path: '', failure: null, passed: 0, total: 0 } });
    return;
  }
  // The files first and the report last, so that what the report names is there.
  const dir = `mobile/replays/${replay.id}`;
  try {
    for (const [rel, value] of Object.entries(data.result.files ?? {})) {
      await api.MobileWrite(agent, `${dir}/${rel}`, value, 'base64');
    }
    const path = await api.MobileWrite(agent, `${dir}/report.json`, JSON.stringify(report ?? {}, null, 2), 'text');
    const segments = report?.segments ?? [];
    patch(agent, {
      replayDone: {
        id: replay.id, status: replay.status, path,
        failure: failure?.segment ? { segment: failure.segment, step: String(failure.step ?? '?') } : null,
        passed: segments.filter((s) => s.status === 'passed').length, total: segments.length,
      },
    });
    void loadMobileLibrary(agent);
  } catch (e) {
    patch(agent, { replayDone: { id: replay.id, status: replay.status, path: '', failure: null, passed: 0, total: 0 } });
    note(agent, t('mobileReplayWriteFailed', { error: errorText(e) }), 'bad');
  }
}

// --- the device ---

/** Holds the device longer, where it is held for a time (BrowserStack's). */
export async function extendRecording(agent: string) {
  const run = state.mobile[agent];
  if (!run || run.busy) return;
  patch(agent, { busy: 'extend' });
  try {
    applyRecording(agent, await mobileCall<MobileRecording>(agent, 'session.extend', { id: run.recording.id }));
    note(agent, t('mobileExtended'), 'good');
  } catch (e) {
    note(agent, mobileText(e), 'bad');
  } finally {
    patch(agent, { busy: '' });
  }
}

/**
 * Lets the device go; what was saved stays in the project. Unless forced, it
 * first asks the core how many actions the recording holds since the last
 * save, and stops there with that count when there are any: finishing would
 * lose them.
 */
export async function finishRecording(agent: string, force = false): Promise<number> {
  const run = state.mobile[agent];
  if (!run || run.busy === 'finish') return 0;
  if (run.recording.status === 'finished' || run.recording.status === 'failed') {
    dropRecording(agent);
    return 0;
  }
  if (!force && run.recording.status === 'active') {
    try {
      const now = await mobileCall<MobileRecording>(agent, 'session.status', { id: run.recording.id });
      applyRecording(agent, now);
      const left = now.status === 'active' ? now.summary?.actions ?? 0 : 0;
      if (left > 0) return left;
    } catch {
      // Finishing says what is wrong, if anything.
    }
  }
  patch(agent, { busy: 'finish', note: { text: t('mobileFinishing'), tone: '' } });
  try {
    await mobileCall(agent, 'session.finish', { id: run.recording.id });
    dropRecording(agent);
  } catch (e) {
    if (e instanceof MobileError && e.code === 'not_found') {
      dropRecording(agent);
      return 0;
    }
    patch(agent, { busy: '' });
    note(agent, mobileText(e), 'bad');
  }
  return 0;
}

// --- the project's files ---

export async function loadMobileLibrary(agent: string) {
  try {
    const items = await api.MobileLibrary(agent);
    set({ mobileLibrary: { ...state.mobileLibrary, [agent]: items } });
  } catch {
    // The list stays as it was.
  }
}

// --- the assistant ---

/** What the assistant is told of a saved recording: the words the EFP Portal's Mobile testing panel uses too. */
export const recordingMessage = (name: string, path: string) => `Recording ${name} saved: ${path}`;
export const compiledMessage = (name: string, path: string, report: string) => `Script ${name} compiled: ${path}\nReport: ${report}`;

export function replayMessage(done: { passed: number; total: number; status: string; failure: { segment: string; step: string } | null; path: string }) {
  let line = `Replay finished: ${done.passed} of ${done.total} passed`;
  if (done.status === 'failed' && done.failure) line += `; ${done.failure.segment} failed at step ${done.failure.step}`;
  return `${line}.\nReport: ${done.path}`;
}

/** Puts a message for the assistant into the composer, for the member to read and send. */
export function tellAssistant(agent: string, text: string) {
  addToComposer(agent, text);
}
