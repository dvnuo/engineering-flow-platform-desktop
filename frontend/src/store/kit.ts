// An assistant's instructions and skills.

import { api, errorText, type KitChoice } from '../api';
import { patchAgent } from './agents';
import { fail, set, state } from './core';

/** Reads what an agent has of instructions and skills; quiet says nothing when that fails (the start screen). */
export async function loadKit(agent: string, quiet = false) {
  try {
    const view = await api.AgentKit(agent);
    set({ kits: { ...state.kits, [agent]: view } });
  } catch (e) {
    if (!quiet) fail(e);
  }
}

/**
 * Saves where an agent's instructions and skills come from and brings them
 * in. It returns why that failed, or nothing when it worked.
 */
export async function saveKit(agent: string, choice: KitChoice): Promise<string> {
  try {
    const view = await api.SetAgentKit(agent, choice);
    set({ kits: { ...state.kits, [agent]: view } });
    patchAgent(agent, { kit: view.choice });
    return '';
  } catch (e) {
    return errorText(e);
  }
}
