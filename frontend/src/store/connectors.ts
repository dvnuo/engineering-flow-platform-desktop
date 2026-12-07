// What an assistant can reach: its MCP servers, and the tools that run on this PC.

import { api, errorText, type ToolsStatus } from '../api';
import { fail, noListing, set, state, type McpOf, type State } from './core';
import { asked } from './portal';

// --- connectors ---

const noMcp: McpOf = { list: [], loaded: false, error: '', switching: '' };

function patchMcp(agent: string, patch: Partial<McpOf>) {
  set({ mcp: { ...state.mcp, [agent]: { ...(state.mcp[agent] ?? noMcp), ...patch } } });
}

export async function loadMcp(agent: string) {
  try {
    patchMcp(agent, { list: await api.McpStatus(agent), loaded: true, error: '' });
  } catch (e) {
    patchMcp(agent, { loaded: true, error: errorText(e) });
  }
}

/** Switches one MCP server of an agent on or off; the app remembers it for that agent. */
export async function setMcp(agent: string, name: string, on: boolean) {
  patchMcp(agent, { switching: name });
  try {
    patchMcp(agent, { list: await api.SetMcpEnabled(agent, name, on), loaded: true, error: '', switching: '' });
  } catch (e) {
    patchMcp(agent, { switching: '' });
    fail(e);
  }
}

// --- tools that run on this PC ---

/** Takes the Portal's state in. Apps and tasks belong to the sign-in: without it there is nothing of them to show. */
export function putTools(tools: ToolsStatus) {
  const patch: Partial<State> = { tools };
  if (!tools.signedIn) {
    patch.apps = noListing;
    patch.tasks = noListing;
    if (state.running) {
      void api.AppClose(state.running.session).catch(() => undefined);
      patch.running = null;
    }
    asked.apps++; // a list still on its way belongs to the sign-in that ended
    asked.tasks++;
    if (state.view === 'apps' || state.view === 'tasks') {
      patch.view = 'connectors';
      patch.connector = 'portal';
    }
  }
  set(patch);
}

export async function loadTools() {
  try {
    putTools(await api.ToolsStatus());
  } catch (e) {
    fail(e);
  }
}

async function toolsCall(busy: string, call: () => Promise<ToolsStatus>) {
  set({ toolsBusy: busy });
  try {
    putTools(await call());
  } catch (e) {
    // The app has sent the state as it is now; what is left to say is why.
    if (errorText(e) !== 'context canceled') fail(e);
    void loadTools();
  } finally {
    set({ toolsBusy: '' });
  }
}

export const refreshTools = () => toolsCall('refresh', () => api.RefreshTools());
export const portalSignIn = () => toolsCall('signin', () => api.PortalSignIn());
export const portalSignOut = () => toolsCall('signout', () => api.PortalSignOut());
export const setToolConnector = (id: string, on: boolean) => toolsCall(id, () => api.SetToolConnector(id, on));

export async function portalCancelSignIn() {
  try {
    putTools(await api.PortalCancelSignIn());
  } catch (e) {
    fail(e);
  }
}
