// Which view the window shows, and what is open in it.

import { loadMcp, loadTools } from './connectors';
import { agentOf, set, state, type View } from './core';
import { loadApps } from './portal';
import { loadSchedules } from './schedules';

export function togglePane() {
  set({ pane: !state.pane });
}

export function setView(view: View) {
  set({ view, pane: true });
  if (view === 'connectors') void loadTools();
  if (view === 'connectors' && agentOf(state, state.agent)?.state === 'ready') void loadMcp(state.agent);
  if (view === 'apps') void loadApps();
  if (view === 'schedules') void loadSchedules();
}

export function openConnector(id: string) {
  set({ connector: id });
}

export function openApp(id: string) {
  set({ app: id });
}
