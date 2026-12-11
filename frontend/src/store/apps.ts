// Spark apps: opened full-page in the Apps view, and made and published here.

import { api, errorText, type AppCard, type AppDraft, type AppList, type AppVisibility, type PublishStep } from '../api';
import { selectAgent } from './agents';
import { setDraft } from './composer';
import { agentOf, chatKey, fail, set, shown, state, t, toast } from './core';
import { loadApps } from './portal';

// --- Spark apps: open full-page in the Apps view (apphost.ts carries their calls) ---

/** Opens an app; asks the member first when they have not allowed it what it asks for now. */
export async function runApp(card: AppCard) {
  if (state.opening) return;
  set({ app: card.id, opening: card.id });
  try {
    const opened = card.local ? await api.AppOpenFolder(card.folder) : await api.AppOpen(card.id);
    if (opened.ask) {
      set({ dialog: { kind: 'app-allow', app: opened.app } });
      return;
    }
    if (state.running) void api.AppClose(state.running.session);
    set({ running: opened, view: 'apps' });
  } catch (e) {
    fail(e);
    void loadApps(); // an app no longer listed leaves the list too
  } finally {
    set({ opening: '' });
  }
}

/** Opens an app from a folder on this computer, for its author to try; '' asks for the folder. */
export async function runAppFolder(folder = '') {
  if (state.opening) return;
  set({ opening: folder ? `folder:${folder}` : 'folder' });
  try {
    const opened = await api.AppOpenFolder(folder);
    if (!opened.app.id) return; // the member cancelled
    if (opened.ask) {
      set({ dialog: { kind: 'app-allow', app: opened.app } });
      return;
    }
    if (state.running) void api.AppClose(state.running.session);
    set({ running: opened, app: opened.app.id, view: 'apps' });
  } catch (e) {
    fail(e);
  } finally {
    set({ opening: '' });
  }
}

/** The member allowed the app what it asks for: it opens. */
export async function allowApp(card: AppCard) {
  try {
    await api.AppAllow(card.id);
  } catch (e) {
    fail(e);
    return false;
  }
  set({ dialog: null });
  await runApp({ ...card, allowed: true });
  return true;
}

/** Closes the open app: its tools stop and the links it made stop working. */
export function closeApp() {
  const running = state.running;
  if (!running) return;
  set({ running: null });
  void api.AppClose(running.session).catch(() => undefined);
}

/** Opens the open app again, in a new session. */
export function reloadApp() {
  const running = state.running;
  if (!running) return;
  closeApp();
  void runApp(running.app);
}

/** Takes back what the member allowed the app; it closes, and asks again next time. */
export async function forgetApp(card: AppCard) {
  if (state.running?.app.id === card.id) closeApp();
  try {
    await api.AppForget(card.id);
  } catch (e) {
    fail(e);
  }
  set({ dialog: null });
  void loadApps();
}

// --- apps made here: in an assistant's project, then published from Spark (internal/desktop/appmake.go) ---

export async function loadMaking() {
  try {
    set({ making: await api.AppDrafts() });
  } catch (e) {
    fail(e);
  }
}

/**
 * Opens a new conversation of an assistant with text waiting in its message
 * box. The main assistant has one conversation: there the text comes after
 * what is being written in it.
 */
function handTo(agent: string, text: string) {
  const a = agentOf(state, agent);
  const main = !!a?.managed && a.main;
  const session = main ? a.mainSession : '';
  const key = chatKey(agent, session);
  // Before it has a conversation, the main assistant's one place to write is its new one.
  const draft = main ? state.drafts[key] : undefined;
  setDraft(key, draft ? { ...draft, text: draft.text.trim() ? `${draft.text.trimEnd()}\n\n${text}` : text } : { text, files: [] });
  selectAgent(agent, session);
  set({ seed: { nonce: state.seed.nonce + 1 } });
}

/** Makes a new app in an assistant's project and hands it to the assistant to write. */
export async function makeApp(agent: string, name: string, what: string) {
  const made = await api.AppNew(agent, name, what);
  set({ making: [made, ...state.making.filter((d) => d.id !== made.id)], dialog: null });
  handTo(agent, t('appNewPrompt', { path: made.path, what: what.trim() || name.trim() }));
  toast(t('appNewMade', { name: made.name, agent: shown(agent) }));
}

/** Goes back to the assistant an app is made with, to change it. */
export function keepMaking(draft: AppDraft) {
  handTo(draft.agent, t('appContinuePrompt', { path: draft.path, name: draft.name }));
}

export async function forgetDraft(draft: AppDraft) {
  try {
    await api.AppDraftForget(draft.id);
    set({ making: state.making.filter((d) => d.id !== draft.id) });
    toast(t('appDraftForgotten'));
  } catch (e) {
    fail(e);
  }
}

export function onPublishStep(step: PublishStep) {
  const run = state.publish;
  if (!run || run.draft !== step.draft) return;
  set({ publish: { ...run, steps: { ...run.steps, [step.step]: { state: step.state, note: step.note } } } });
}

/** Publishes an app being made; the Publish dialog shows each step. */
export async function publishApp(draft: AppDraft, visibility: AppVisibility | '') {
  if (state.publish?.busy) return;
  set({ publish: { draft: draft.id, steps: {}, busy: true, error: '', done: null } });
  try {
    const done = await api.AppPublish(draft.id, visibility);
    if (state.publish?.draft === draft.id) set({ publish: { ...state.publish, busy: false, done } });
    void loadApps();
  } catch (e) {
    if (state.publish?.draft === draft.id) set({ publish: { ...state.publish, busy: false, error: errorText(e) } });
  }
  void loadMaking();
}

export function endPublish() {
  if (!state.publish?.busy) set({ publish: null });
}

/** Fetches the icons of the listed apps that have one, once each. */
export async function loadIcons(list: AppList) {
  for (const app of list.apps) {
    if (!app.hasIcon || state.icons[`${app.id}@${app.version}`] !== undefined) continue;
    try {
      const url = await api.AppIcon(app.id);
      set({ icons: { ...state.icons, [`${app.id}@${app.version}`]: url } });
    } catch {
      set({ icons: { ...state.icons, [`${app.id}@${app.version}`]: '' } });
    }
  }
}
