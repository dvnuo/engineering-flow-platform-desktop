// An app being made, tried beside the conversation of the assistant that
// makes it. Its frame lives in TrialHost (components/panel/Trial.tsx) for as long as
// it is open, laid over the App tab of the panel when that is shown, so that
// what the assistant asks with `efp app` (internal/appdev) is carried out whatever
// the member looks at. Spark's helper in the app's pages (dev.js) reports what
// they log and does what is asked; this file keeps the logs, asks the helper,
// reloads the app when its files change, and answers the assistant.

import { api, errorText, on, type AppOpening } from './api';
import { agentOf, getState, openPanel, patchTrial, selectAgent, setTrial, type Trial, type TrialMark } from './store';

/** What the app logged: console messages, errors, Spark calls that failed or were held back. */
export interface TrialLog {
  level: string;
  text: string;
  /** Milliseconds since the app was loaded. */
  at: number;
}

const maxLogs = 500;
let logs: TrialLog[] = [];
let loadedAt = 0;
/** The version of the app's folder that is loaded. */
let loadedStamp = '';

/** The frame the app is in, while it is on the page. */
let frame: HTMLIFrameElement | null = null;
/** Where the App tab wants it, while that is shown. */
let slot: HTMLElement | null = null;

export function setTrialFrame(el: HTMLIFrameElement | null) {
  frame = el;
}

export function setTrialSlot(el: HTMLElement | null) {
  slot = el;
}

export function trialSlot() {
  return slot;
}

export function trialFrame() {
  return frame;
}

/** The logs since the app was loaded, for the panel. */
export function trialLogs(): TrialLog[] {
  return logs;
}

const logWatchers = new Set<() => void>();

export function watchTrialLogs(f: () => void) {
  logWatchers.add(f);
  return () => logWatchers.delete(f);
}

/** How many lines were logged in all, the dropped ones too: what a command logged is the lines since. */
let logged = 0;

/** The lines logged since logged was since, of those still kept. */
function logsSince(since: number) {
  return logs.slice(Math.max(0, logs.length - (logged - since)));
}

function addLog(level: string, text: string) {
  logged++;
  logs = [...logs.slice(-(maxLogs - 1)), { level, text, at: Math.round(performance.now() - loadedAt) }];
  if (level === 'error' || level === 'call') patchTrial({ errors: (getState().trial?.errors ?? 0) + 1 });
  logWatchers.forEach((f) => f());
}

export function clearTrialLogs() {
  logs = [];
  patchTrial({ errors: 0, held: 0 });
  logWatchers.forEach((f) => f());
}

// --- while the assistant drives the app ---

let driving = 0;
let drivenUntil = 0;

/** The assistant acts in the app now, or did a moment ago: what it sets off is not the member's doing. */
export function assistantDriving() {
  return driving > 0 || performance.now() < drivenUntil;
}

/** Calls that reach the member's files, phones, connectors, model, browser and assistants. */
export function reachesTheMember(method: string) {
  return method.startsWith('spark.files.') || method.startsWith('spark.device.') ||
    method === 'spark.connector.run' || method === 'spark.model.ask' ||
    method.startsWith('spark.browser.') || method.startsWith('spark.assistant.');
}

/** Whether a call of the tried app is held back, and why, in words for the assistant. */
export function heldBack(method: string): string {
  const trial = getState().trial;
  if (!trial || !reachesTheMember(method) || trial.trusted || !trial.guarded) return '';
  patchTrial({ held: trial.held + 1 });
  return 'held back: the assistant opened or drove this app, so it does not reach the member\'s files, phones, connectors and model ' +
    'unless the member allows that in the panel beside the conversation';
}

/** The tried app's frame has the member's attention: it is shown, focused, and not driven by the assistant. */
export function memberIsInTrial(el: HTMLIFrameElement | null) {
  const s = getState();
  return !!el && !!s.trial && s.view === 'agents' && s.panel === 'app' && s.agent === s.trial.agent && !s.dialog &&
    document.hasFocus() && document.activeElement === el && !assistantDriving();
}

/** A call of the tried app went wrong: it is logged for the panel and the assistant. */
export function trialCallFailed(method: string, message: string) {
  addLog('call', `${method} failed: ${message}`);
}

// --- what the helper in the frame says ---

interface HelperMessage {
  sparkDev: 1;
  event?: string;
  ask?: number;
  result?: unknown;
  error?: string;
  level?: string;
  text?: string;
  mark?: Omit<TrialMark, 'note'>;
}

const waiting = new Map<number, { resolve: (v: unknown) => void; reject: (e: Error) => void; timer: number }>();
let asked = 0;
let readyWaiters: Array<() => void> = [];

function onHelper(event: MessageEvent) {
  if (!frame || event.source !== frame.contentWindow) return;
  const m = event.data as HelperMessage;
  if (!m || typeof m !== 'object' || m.sparkDev !== 1) return;
  if (typeof m.ask === 'number') {
    const w = waiting.get(m.ask);
    if (!w) return;
    waiting.delete(m.ask);
    clearTimeout(w.timer);
    if (typeof m.error === 'string') w.reject(new Error(m.error));
    else w.resolve(m.result);
    return;
  }
  switch (m.event) {
    case 'start':
      logs = [];
      loadedAt = performance.now();
      patchTrial({ errors: 0, held: 0, marks: [], marking: false });
      logWatchers.forEach((f) => f());
      return;
    case 'ready': {
      const all = readyWaiters;
      readyWaiters = [];
      all.forEach((f) => f());
      return;
    }
    case 'log':
      addLog(String(m.level ?? 'log'), String(m.text ?? ''));
      return;
    case 'mark': {
      const trial = getState().trial;
      if (!trial || !m.mark || !trial.marking) return;
      patchTrial({ marks: [...trial.marks, { ...m.mark, note: '' }] });
      return;
    }
    case 'markEnd':
      void setMarking(false);
      return;
  }
}

/** Asks the helper in the frame to do something, and waits for its answer. */
function askHelper<T>(op: string, args: Record<string, unknown> = {}, within = 20000): Promise<T> {
  const target = frame?.contentWindow;
  if (!target) return Promise.reject(new Error('the app is not loaded'));
  const id = ++asked;
  return new Promise<T>((resolve, reject) => {
    const timer = window.setTimeout(() => {
      waiting.delete(id);
      reject(new Error('the app did not answer in time: its page may be busy, or it has no <head> for Spark\'s helper'));
    }, within);
    waiting.set(id, { resolve: resolve as (v: unknown) => void, reject, timer });
    target.postMessage({ sparkDev: 1, ask: id, op, args }, '*');
  });
}

/** Waits until the app's page has loaded, for as long as within. */
function loaded(within: number): Promise<boolean> {
  return new Promise((resolve) => {
    const timer = window.setTimeout(() => {
      readyWaiters = readyWaiters.filter((f) => f !== done);
      resolve(false);
    }, within);
    const done = () => {
      clearTimeout(timer);
      resolve(true);
    };
    readyWaiters.push(done);
  });
}

// --- opening and loading ---

type Opener = 'member' | 'assistant' | 'files';

let opening: Promise<'open' | 'asks'> | null = null;

/**
 * Opens an app of an assistant's project in the App tab beside its
 * conversation, or loads it again; who asked decides whether what it does is
 * the member's doing.
 */
export function tryApp(agent: string, folder: string, path: string, by: Opener): Promise<'open' | 'asks'> {
  const run = async (): Promise<'open' | 'asks'> => {
    const before = getState().trial;
    const same = before && before.agent === agent && before.folder === folder;
    const base: Trial = same ? before : {
      agent, folder, path, name: '', opening: null, asking: null, load: 0, busy: true, error: '', guarded: false, trusted: false,
      errors: 0, held: 0, marking: false, marks: [],
    };
    if (!same && before?.opening) void api.AppClose(before.opening.session).catch(() => undefined);
    setTrial({ ...base, path, busy: true, error: '' });
    let opened: AppOpening;
    try {
      opened = await api.AppTry(agent, folder);
    } catch (e) {
      patchTrial({ busy: false, error: errorText(e) });
      throw e;
    }
    const now = getState().trial;
    if (!now || now.agent !== agent || now.folder !== folder) {
      // Closed, or another app tried, meanwhile: this session is nobody's.
      if (!opened.ask) void api.AppClose(opened.session).catch(() => undefined);
      throw new Error('the app was closed beside the conversation meanwhile');
    }
    if (now.opening) void api.AppClose(now.opening.session).catch(() => undefined);
    if (opened.ask) {
      patchTrial({ busy: false, opening: null, asking: opened.app, name: opened.app.name });
      return 'asks';
    }
    loadedStamp = await api.AppFolderStamp(folder).catch(() => '');
    patchTrial({
      busy: false, opening: opened, asking: null, name: opened.app.name, load: now.load + 1,
      guarded: by !== 'member', marking: false, marks: [],
    });
    return 'open';
  };
  const next = (opening ?? Promise.resolve('open' as const)).catch(() => 'open' as const).then(run);
  opening = next;
  return next;
}

/**
 * The member opens the app of a draft beside its assistant's conversation. One
 * open there already is shown as it is, its marks with it: Reload loads it again.
 */
export async function tryDraft(agent: string, folder: string, path: string) {
  const s = getState();
  const a = agentOf(s, agent);
  if (!a) return;
  if (s.view !== 'agents' || s.agent !== agent) selectAgent(agent, s.agent === agent ? s.session : '');
  openPanel('app');
  const trial = getState().trial;
  if (trial && trial.agent === agent && trial.folder === folder && (trial.opening || trial.asking || trial.busy)) return;
  await tryApp(agent, folder, path, 'member').catch(() => undefined);
}

/** The member allowed what the app asks for: it opens. */
export async function allowTrial() {
  const trial = getState().trial;
  if (!trial?.asking) return;
  try {
    await api.AppAllow(trial.asking.id);
  } catch (e) {
    patchTrial({ error: errorText(e) });
    return;
  }
  await tryApp(trial.agent, trial.folder, trial.path, 'member').catch(() => undefined);
}

/** Closes the tried app. */
export function endTrial() {
  const trial = getState().trial;
  if (trial?.opening) void api.AppClose(trial.opening.session).catch(() => undefined);
  setTrial(null);
}

/** Lets the assistant's runs reach the member's files and connectors, or holds them back again. */
export function trustTrial(trusted: boolean) {
  patchTrial({ trusted });
}

// --- loading again when the files change ---

let watching = 0;
let seen = '';

async function watchFolder() {
  const trial = getState().trial;
  if (!trial?.opening || trial.busy) return;
  const stamp = await api.AppFolderStamp(trial.folder).catch(() => '');
  if (!stamp || stamp === loadedStamp) {
    seen = stamp;
    return;
  }
  // Loaded again once it stands still: an assistant writes a file in several steps.
  if (stamp === seen && !assistantDriving()) await tryApp(trial.agent, trial.folder, trial.path, 'files').catch(() => undefined);
  seen = stamp;
}

/** Loads the app again first if its files changed, so the assistant sees what it wrote. */
async function fresh(trial: Trial) {
  const stamp = await api.AppFolderStamp(trial.folder).catch(() => '');
  if (stamp && stamp !== loadedStamp) {
    await tryApp(trial.agent, trial.folder, trial.path, 'files');
    await loaded(15000);
  }
}

// --- the member's marks ---

export async function setMarking(on: boolean) {
  const trial = getState().trial;
  if (!trial) return;
  patchTrial({ marking: on });
  await askHelper('mark', { on }, 5000).catch(() => undefined);
}

export async function dropMark(n: number) {
  const trial = getState().trial;
  if (!trial) return;
  const marks = trial.marks.filter((m) => m.n !== n);
  patchTrial({ marks });
  await askHelper('mark', { on: trial.marking, keep: marks.map((m) => m.n) }, 5000).catch(() => undefined);
}

export function noteMark(n: number, note: string) {
  const trial = getState().trial;
  if (trial) patchTrial({ marks: trial.marks.map((m) => (m.n === n ? { ...m, note } : m)) });
}

export async function clearMarks() {
  const trial = getState().trial;
  if (!trial) return;
  patchTrial({ marks: [] });
  await askHelper('mark', { on: trial.marking, clear: true }, 5000).catch(() => undefined);
}

/** Where the frame is on the window, for a picture of it; why not, when it is not shown. */
export function trialBox(): { x: number; y: number; width: number; height: number; scale: number } {
  const s = getState();
  if (!frame || !slot || !slot.isConnected || document.visibilityState !== 'visible') {
    throw new Error('the app is not on the member\'s screen now: they are looking at something else in Spark. efp app page works without it');
  }
  if (s.dialog) throw new Error('Spark shows a dialog over the app now; try again in a moment');
  const r = frame.getBoundingClientRect();
  if (r.width < 4 || r.height < 4) throw new Error('the app has no room on the screen now');
  return { x: r.left, y: r.top, width: r.width, height: r.height, scale: window.devicePixelRatio || 1 };
}

/** Takes the marks' picture: the helper first draws them as they are, with nothing under the pointer. */
export async function marksPicture() {
  const trial = getState().trial;
  if (!trial) throw new Error('no app is open');
  await askHelper('still', {}, 5000);
  return api.AppTrialPicture(trial.agent, trialBox());
}

// --- what the assistant asks (internal/appdev) ---

interface TrialAsk {
  id: string;
  agent: string;
  op: string;
  args: Record<string, unknown>;
}

const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

function needTrial(agent: string): Trial {
  const trial = getState().trial;
  if (!trial || trial.agent !== agent) {
    throw new Error(trial ? `the app beside the conversation now is another assistant's (${trial.agent}'s); run efp app open to open yours`
      : 'no app is open beside the conversation: run efp app open first');
  }
  if (trial.asking) {
    throw new Error(`the app waits for the member to allow what it asks for (${trial.asking.permissions.join(', ')}); they are asked in the panel beside the conversation`);
  }
  if (!trial.opening) throw new Error(trial.error || 'the app is still opening; try again in a moment');
  if (!frame) throw new Error('the app is not loaded in Spark\'s window');
  return trial;
}

/** The member sees the app now. */
function shownNow() {
  return !!slot && slot.isConnected && document.visibilityState === 'visible';
}

function showFor(agent: string) {
  const s = getState();
  if (s.view === 'agents' && s.agent === agent && !s.single) openPanel('app');
}

/**
 * What the layout check counts once the page has loaded: efp app open says so, efp app check says what.
 * A page that is still filling itself in is counted again a moment later.
 */
async function outOfLine(): Promise<number> {
  const count = () => askHelper<{ count: number }>('check', { count: true }, 5000).then((r) => r.count, () => 0);
  if (!(await count())) return 0;
  await sleep(600);
  return count();
}

async function opened(by: Promise<'open' | 'asks'>, agent: string) {
  const result = await by;
  const trial = getState().trial;
  if (!trial) throw new Error('the app was closed beside the conversation meanwhile');
  if (result === 'asks') {
    showFor(agent);
    throw new Error(`the app asks the member for ${trial.asking?.permissions.join(', ') || 'what it uses'} first: they are asked in the panel beside ` +
      'the conversation. Run efp app open again once they allowed it, or open it with fewer permissions in efp-app.json');
  }
  showFor(agent);
  const ready = await loaded(15000);
  await sleep(200); // what the page logs as it starts
  return {
    name: trial.name, shown: shownNow(), held: trial.guarded && !trial.trusted, logs,
    outOfLine: ready ? await outOfLine() : 0,
    ...(ready ? {} : { note: 'the page has not finished loading after 15 s' }),
  };
}

/** Carries out a command of the page, keeping what the page logs meanwhile. */
async function drive(trial: Trial, op: string, args: Record<string, unknown>, within: number, acts: boolean) {
  await fresh(trial);
  const before = logged;
  driving++;
  if (acts) patchTrial({ guarded: true });
  try {
    const result = await askHelper<Record<string, unknown>>(op, args, within);
    if (acts) await sleep(400); // what the click set off
    return { ...result, logs: logsSince(before) };
  } finally {
    driving--;
    drivenUntil = performance.now() + 2000;
  }
}

async function carryOut(ask: TrialAsk): Promise<unknown> {
  const { agent, op, args } = ask;
  switch (op) {
    case 'open':
      return opened(tryApp(agent, String(args.folder), String(args.path), 'assistant'), agent);
    case 'reload': {
      const trial = getState().trial;
      if (!trial || trial.agent !== agent) throw new Error('no app of yours is open beside the conversation: run efp app open');
      return opened(tryApp(agent, trial.folder, trial.path, 'assistant'), agent);
    }
    case 'logs': {
      needTrial(agent);
      const all = logs;
      if (args.clear) clearTrialLogs();
      return { logs: all };
    }
    case 'page': {
      const trial = needTrial(agent);
      return drive(trial, 'page', {}, 15000, false);
    }
    case 'check':
      return drive(needTrial(agent), 'check', {}, 15000, false);
    case 'click':
    case 'type':
    case 'press':
    case 'scroll':
      return drive(needTrial(agent), op, args, 15000, true);
    case 'wait': {
      const timeout = Number(args.timeout) || 10;
      return drive(needTrial(agent), 'wait', args, timeout * 1000 + 3000, false);
    }
    case 'box': {
      needTrial(agent);
      await askHelper('still', {}, 5000).catch(() => undefined);
      return trialBox();
    }
  }
  throw new Error(`Spark's window does not know ${op}`);
}

/** Starts hearing the helper and the assistant; the main window alone does. */
export function listenTrial() {
  window.addEventListener('message', onHelper);
  window.clearInterval(watching);
  watching = window.setInterval(() => void watchFolder(), 1000);
  const off = on<TrialAsk>('appdev:command', (ask) => {
    void (async () => {
      try {
        const result = await carryOut(ask);
        await api.AppDevAnswer(ask.id, JSON.stringify(result ?? {}), '');
      } catch (e) {
        await api.AppDevAnswer(ask.id, '', errorText(e)).catch(() => undefined);
      }
    })();
  });
  return () => {
    window.removeEventListener('message', onHelper);
    window.clearInterval(watching);
    off();
  };
}
