// The app's own updates.

import { api, type UpdateState } from '../api';
import { fail, set, state, t, toast } from './core';

/** While a newer build is being fetched and put in place; the window closes at the end of it. */
export const updating = (u: UpdateState | null) => !!u && ['downloading', 'installing', 'restarting'].includes(u.phase);

export function onUpdate(update: UpdateState) {
  const was = state.update;
  set({ update });
  // A version the Portal no longer answers is said once, unasked; after that
  // the rail's mark stays until the app is updated.
  if (update.required && !was?.required && !state.dialog) set({ dialog: { kind: 'update' } });
}

export async function loadUpdate() {
  try {
    onUpdate(await api.UpdateState());
  } catch {
    // Nothing is known about a newer build: nothing is shown.
  }
}

/** Asks the Portal now, and says what it found. */
export async function checkForUpdate() {
  try {
    const update = await api.CheckForUpdate();
    set({ update });
    if (update.available || update.required) set({ dialog: { kind: 'update' } });
    else toast(t(update.page ? 'updateUpToDate' : 'updateNoPortal'));
  } catch (e) {
    fail(e);
  }
}

export async function installUpdate() {
  try {
    set({ update: await api.InstallUpdate() });
  } catch (e) {
    // The app has sent the state with the reason in it, and the dialog shows it.
    try {
      set({ update: await api.UpdateState() });
    } catch {
      fail(e);
    }
  }
}
