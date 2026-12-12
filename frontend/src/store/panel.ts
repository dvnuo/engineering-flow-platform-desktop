// The panel beside a conversation: its tabs, the assistant's browser, the app
// tried there, and the Preview tab.

import { api, errorText, type BrowserProfile, type BrowserState, type Preview } from '../api';
import { set, shown, state, t, toast, type Alongside, type Panel, type PreviewSource, type State, type Trial } from './core';

// --- the panel beside the conversation: files, preview, terminal ---

/** Shows the panel on that tab. */
export function openPanel(panel: Panel) {
  set({ panel });
}

/** Shows the panel on that tab, or closes it when it shows that tab already. */
export function togglePanel(panel: Panel) {
  if (state.panel === panel) closePanel();
  else set({ panel });
}

/** Changes the app tried beside a conversation (trial.ts); null ends it. */
export function setTrial(trial: Trial | null) {
  const patch: Partial<State> = { trial };
  if (!trial && state.panel === 'app') patch.panel = null;
  set(patch);
}

/** Shows an errand's conversation in the Errand tab, beside the main assistant's, without leaving it. */
export function viewAlongside(alongside: Alongside) {
  set({ alongside, panel: 'errand' });
}

// --- the browser beside a conversation (internal/desktop/browser.go) ---

/** Puts what Spark said of an assistant's browser into the store. */
export function putBrowser(s: BrowserState) {
  set({ browsers: { ...state.browsers, [s.agent]: s } });
}

/**
 * Brings the browser of an assistant before the member: its tab, when the
 * main window shows that assistant's conversation. When it waits for their
 * answer and they look elsewhere, a note says so.
 */
export function revealBrowser(agent: string, waits: boolean) {
  if (state.single || state.env?.browser !== true) return;
  if (state.view === 'agents' && state.agent === agent) {
    if (state.panel !== 'browser') set({ panel: 'browser' });
  } else if (waits) {
    toast(t('browserWaits', { name: shown(agent) }));
  }
}

export function onBrowserState(s: BrowserState) {
  const before = state.browsers[s.agent];
  putBrowser(s);
  const asks = !!s.ask && s.ask.id !== before?.ask?.id;
  // A page's question, in the tab in use or another.
  const dialog = (!!s.dialog && !before?.dialog)
    || s.tabs.some((tab) => tab.asking && !before?.tabs.find((was) => was.id === tab.id)?.asking);
  if (asks || dialog) revealBrowser(s.agent, true);
}

/** The browser's named profiles, read when first asked for; Spark tells when they change. */
export function loadBrowserProfiles() {
  if (state.browserProfiles) return;
  void api.BrowserProfiles().then(putBrowserProfiles).catch(() => undefined);
}

export function putBrowserProfiles(list: BrowserProfile[] | null) {
  set({ browserProfiles: list ?? [] });
}

/** The assistant signed in with a sign-in the member saved: a note says so. */
export function onBrowserSigned({ agent, name, site }: { agent: string; name: string; site: string }) {
  toast(t('browserSigned', { name: shown(agent), login: name, site }));
}

/** Changes part of the app tried beside a conversation. */
export function patchTrial(patch: Partial<Trial>) {
  if (state.trial) set({ trial: { ...state.trial, ...patch } });
}

/** Closes the panel; what the Preview tab showed goes with it. The terminal keeps running. */
export function closePanel() {
  previewAsked++;
  const id = state.preview?.shown?.id;
  if (id) void api.PreviewEnd(id).catch(() => undefined);
  set({ panel: null, preview: null });
}

let previewAsked = 0;

const sameSource = (a: PreviewSource | undefined, b: PreviewSource) => {
  if (!a || a.kind !== b.kind) return false;
  if (a.kind === 'plan' && b.kind === 'plan') return a.agent === b.agent && a.sessionId === b.sessionId && a.path === b.path;
  return JSON.stringify(a) === JSON.stringify(b);
};

/** Updates the shown preview after a plan edit was saved to disk. */
export function putPlanPreview(shown: Preview) {
  const current = state.preview;
  if (!current || current.source.kind !== 'plan') return;
  set({
    preview: {
      ...current,
      source: { ...current.source, path: shown.path || current.source.path, fallbackText: shown.text ?? current.source.fallbackText },
      shown,
      error: '',
      loading: false,
      stamp: shown.stamp ?? current.stamp,
    },
  });
}

/**
 * Shows a file or a block of a reply in the Preview tab, and brings the tab
 * forward unless reveal is false (a file read anew because it changed); the
 * same file again is read anew.
 */
export async function showPreview(source: PreviewSource, reveal = true) {
  const mine = ++previewAsked;
  const before = state.preview;
  const again = sameSource(before?.source, source);
  // Another file leaves the panel at once; the same one stays shown until its new version is read.
  if (!again && before?.shown?.id) void api.PreviewEnd(before.shown.id).catch(() => undefined);
  set({
    panel: reveal ? 'preview' : state.panel,
    preview: { source, shown: again ? before?.shown ?? null : null, error: '', loading: true, stamp: before?.stamp ?? '' },
  });
  try {
    let shown: Preview;
    if (source.kind === 'paste') shown = { kind: 'text', name: source.artifact.name, size: new TextEncoder().encode(source.artifact.content).length, text: source.artifact.content };
    else if (source.kind === 'plan') {
      try {
        shown = await api.PreviewFile(source.agent, source.path);
      } catch (err) {
        if (source.fallbackText?.trim()) {
          shown = await api.SavePlan(source.agent, source.sessionId, source.path, source.fallbackText);
        } else {
          throw err;
        }
      }
    }
    else if (source.kind === 'file') shown = await api.PreviewFile(source.agent, source.path);
    else if (source.lang === 'mermaid') shown = { kind: 'diagram', name: 'mermaid', size: source.text.length, text: source.text };
    else shown = await api.PreviewPage(source.lang, source.text);
    if (mine !== previewAsked) {
      if (shown.id) void api.PreviewEnd(shown.id).catch(() => undefined);
      return;
    }
    set({ preview: { source, shown, error: '', loading: false, stamp: shown.stamp ?? '' } });
  } catch (e) {
    // What could not be shown is tried again only once the file changes.
    const path = source.kind === 'file' || source.kind === 'plan' ? source.path : '';
    const agent = source.kind === 'file' || source.kind === 'plan' ? source.agent : '';
    const stamp = path ? await api.PreviewStamp(agent, path).catch(() => '') : '';
    if (mine === previewAsked) set({ preview: { source, shown: null, error: errorText(e), loading: false, stamp } });
  }
  if (again && before?.shown?.id) void api.PreviewEnd(before.shown.id).catch(() => undefined);
}
