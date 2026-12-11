// What an assistant can reach: its MCP servers, and the tools that run on this PC.

import { api, errorText, type ConnectorProposal, type ProxyInput, type ProxyView, type ToolsStatus } from '../api';
import { fail, noListing, set, shown, state, t, toast, type McpOf, type State } from './core';
import { asked } from './portal';
import { mine } from './windows';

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

// --- the connectors' proxy, kept on this computer ---

export async function loadProxy() {
  try {
    set({ proxy: await api.ConnectorProxy() });
  } catch (e) {
    fail(e);
  }
}

/** Keeps the choice; the view that comes back holds no password. */
export async function saveProxy(input: ProxyInput): Promise<ProxyView> {
  const view = await api.SaveConnectorProxy(input);
  set({ proxy: view });
  return view;
}

// --- tools that run on this PC ---

/** Takes the Portal's state in. Apps belong to the sign-in: without it there is nothing of them to show. */
export function putTools(tools: ToolsStatus) {
  const patch: Partial<State> = { tools };
  if (!tools.signedIn) {
    patch.apps = noListing;
    if (state.running) {
      void api.AppClose(state.running.session).catch(() => undefined);
      patch.running = null;
    }
    asked.apps++; // a list still on its way belongs to the sign-in that ended
    if (state.view === 'apps') {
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

// --- changes the main assistant proposed (internal/desktop/connectors_chat.go) ---

export async function loadProposals() {
  if (state.single) return; // the main window keeps them
  try {
    set({ proposals: await api.ListConnectorProposals() });
  } catch {
    // Spark's own call: nothing for the member to do
  }
}

/** The proposed changes as they are now (connectors:proposals). One that is new and not in view gets a word. */
export function putProposals(list: ConnectorProposal[]) {
  if (state.single) return;
  const known = new Set(state.proposals.map((p) => p.id));
  for (const p of list) {
    if (known.has(p.id) || p.state !== 'proposed') continue;
    const inView = state.view === 'agents' && state.agent === p.agent && state.session === p.session && !!p.session;
    if (!inView || !mine(p.agent, p.session)) toast(t('connProposalToast', { agent: shown(p.agent) }));
  }
  set({ proposals: list });
}

/** Saves a proposed change with what the member typed on its card; false when it was refused, and they are told why. */
export async function saveProposal(id: string, typed: Record<string, string>): Promise<boolean> {
  try {
    const saved = await api.SaveConnectorProposal(id, typed);
    set({ proposals: state.proposals.map((p) => (p.id === id ? saved : p)) });
    toast(t('connSaved'));
    return true;
  } catch (e) {
    fail(e);
    return false;
  }
}

export async function declineProposal(id: string) {
  try {
    await api.DeclineConnectorProposal(id);
    set({ proposals: state.proposals.map((p) => (p.id === id ? { ...p, state: 'declined' as const } : p)) });
  } catch (e) {
    fail(e);
  }
}
