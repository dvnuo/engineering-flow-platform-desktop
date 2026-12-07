// What a member signed in to the EFP Portal sees of it: their apps and tasks.

import { api, errorText } from '../api';
import { closeApp, loadIcons, loadMaking } from './apps';
import { set, state } from './core';

// The latest request for each list. An answer to an earlier one is not shown:
// it was overtaken, or the sign-in it was asked under has ended.
export const asked = { apps: 0, tasks: 0 };

export async function loadApps() {
  const mine = ++asked.apps;
  set({ apps: { ...state.apps, loading: true } });
  if (!state.single) void loadMaking();
  try {
    const data = await api.AppList();
    if (mine !== asked.apps) return;
    set({ apps: { data, loading: false, error: '' } });
    // An app the list no longer holds was taken down or is no longer shared: it closes.
    const running = state.running;
    if (running && !running.app.local && !data.apps.some((a) => a.id === running.app.id)) closeApp();
    void loadIcons(data);
  } catch (e) {
    // What was read before stays on screen; the reason is shown above it.
    if (mine === asked.apps) set({ apps: { data: state.apps.data, loading: false, error: errorText(e) } });
  }
}

export async function loadTasks() {
  const mine = ++asked.tasks;
  set({ tasks: { ...state.tasks, loading: true } });
  try {
    const data = await api.PortalTasks();
    if (mine === asked.tasks) set({ tasks: { data, loading: false, error: '' } });
  } catch (e) {
    if (mine === asked.tasks) set({ tasks: { data: state.tasks.data, loading: false, error: errorText(e) } });
  }
}
