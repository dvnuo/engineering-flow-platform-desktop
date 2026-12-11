// The start of the page, and the settings saved.

import { api, windowTarget, type Settings } from '../api';
import { refreshAgents, selectAgent } from './agents';
import { applyAppearance } from './appearance';
import { loadProposals, putTools } from './connectors';
import { fail, set, state } from './core';
import { wire } from './events';
import { loadErrands, loadNotes } from './main';
import { readFolded, readOrder, readPinned } from './order';
import { loadAppRuns, loadSchedules, tellLanguage } from './schedules';
import { loadUpdate } from './update';

export async function boot() {
  wire();
  const single = await windowTarget().catch(() => null);
  if (single) set({ single, pane: false });
  else set({ order: readOrder(), pinned: readPinned(), folded: readFolded() });
  const env = await api.Environment();
  set({ env });
  applyAppearance(env.settings);
  tellLanguage();
  if (!single) void loadUpdate();
  // Their runs mark conversations in the list.
  if (!single) {
    void loadSchedules();
    void loadAppRuns();
    void loadNotes();
  }
  // What the main assistant handed over or proposed waits for the member in
  // its conversation, whichever window shows it.
  void loadErrands();
  void loadProposals();
  // Whether a member is signed in to the Portal decides what the rail offers.
  void api.ToolsStatus().then(putTools).catch(() => undefined);
  await refreshAgents();
  if (single) {
    set({ booted: true });
    selectAgent(single.agent, single.session);
    return;
  }
  const managed = state.agents.filter((a) => a.managed);
  const last = localStorage.getItem('efp.agent');
  const pick = managed.find((a) => a.name === last) ?? managed[0];
  set({ booted: true });
  if (pick) selectAgent(pick.name);
}

export async function saveSettings(settings: Settings): Promise<boolean> {
  try {
    const before = state.env?.settings;
    const env = await api.SaveSettings(settings);
    set({ env });
    applyAppearance(env.settings);
    tellLanguage();
    if (!before || before.demo !== env.settings.demo || before.lorPath !== env.settings.lorPath) {
      // Another lor: everything that came from the old one is stale.
      set({ agent: '', session: '', sessions: {}, chats: {}, models: {}, commands: {}, mcp: {}, kits: {}, connector: '', errands: [], notes: [], proposals: [] });
      await refreshAgents();
      void loadErrands();
      void loadNotes();
      void loadProposals();
      const first = state.agents.find((a) => a.managed);
      if (first) selectAgent(first.name);
    }
    return true;
  } catch (e) {
    fail(e);
    return false;
  }
}
