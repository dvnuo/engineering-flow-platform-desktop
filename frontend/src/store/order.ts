// The order the member gave each assistant's conversations, kept on this computer.

import { type Session } from '../api';
import { set, state } from './core';

const orderKey = 'efp.order';

/** The orders the member gave the lists, as kept on this computer. */
export function readOrder(): Record<string, string[]> {
  try {
    const kept: unknown = JSON.parse(localStorage.getItem(orderKey) ?? '{}');
    if (!kept || typeof kept !== 'object' || Array.isArray(kept)) return {};
    const order: Record<string, string[]> = {};
    for (const [agent, ids] of Object.entries(kept)) {
      if (Array.isArray(ids)) order[agent] = ids.filter((id): id is string => typeof id === 'string');
    }
    return order;
  } catch {
    return {};
  }
}

function putOrder(order: Record<string, string[]>) {
  set({ order });
  // The main window keeps it; a window of one conversation has no list.
  if (!state.single) localStorage.setItem(orderKey, JSON.stringify(order));
}

/**
 * An agent's conversations as its list shows them: the latest first, or, once
 * the member moved one, in the member's order, with the ones started since on
 * top (the latest first).
 */
export function inOrder(list: Session[], order: string[] | undefined): Session[] {
  if (!order) return list;
  const place = new Map(order.map((id, i) => [id, i]));
  const since = list.filter((s) => !place.has(s.id));
  const placed = list.filter((s) => place.has(s.id)).sort((a, b) => place.get(a.id)! - place.get(b.id)!);
  return [...since, ...placed];
}

/** Puts a conversation at place `to` of its agent's list as shown; the list keeps the member's order from then on. */
export function moveSession(agent: string, id: string, to: number) {
  const kept = state.order[agent];
  const shown = inOrder(state.sessions[agent]?.list ?? [], kept).map((s) => s.id);
  const from = shown.indexOf(id);
  if (from < 0) return;
  const rest = shown.filter((x) => x !== id);
  const at = Math.max(0, Math.min(rest.length, to));
  if (at === from) return;
  // A list read from the copy on this computer may lack some: they stay in the
  // order, after the ones it shows. A live list has them all.
  const unseen = state.sessions[agent]?.live ? [] : (kept ?? []).filter((x) => !shown.includes(x));
  putOrder({ ...state.order, [agent]: [...rest.slice(0, at), id, ...rest.slice(at), ...unseen] });
}

/** Lists an agent's conversations by their latest activity again. */
export function orderByTime(agent: string) {
  if (!state.order[agent]) return;
  const order = { ...state.order };
  delete order[agent];
  putOrder(order);
}

/** A conversation that is gone leaves the member's order too. */
export function dropFromOrder(agent: string, id: string) {
  const kept = state.order[agent];
  if (kept?.includes(id)) putOrder({ ...state.order, [agent]: kept.filter((x) => x !== id) });
}
