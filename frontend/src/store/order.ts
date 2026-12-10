// The order the member gave each assistant's conversations, the ones they
// pinned to the top of its list, and the parts of the list they folded, kept
// on this computer.

import { type Session } from '../api';
import { set, state } from './core';

const orderKey = 'efp.order';
const pinnedKey = 'efp.pinned';
const foldedKey = 'efp.folded';

/** The orders the member gave the lists, as kept on this computer. */
export function readOrder(): Record<string, string[]> {
  return readKept(orderKey);
}

/** The conversations the member pinned, by agent, the latest pinned first, as kept on this computer. */
export function readPinned(): Record<string, string[]> {
  return readKept(pinnedKey);
}

/** The parts of each agent's list the member folded, as kept on this computer. */
export function readFolded(): Record<string, string[]> {
  return readKept(foldedKey);
}

function readKept(key: string): Record<string, string[]> {
  try {
    const kept: unknown = JSON.parse(localStorage.getItem(key) ?? '{}');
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

function putPinned(pinned: Record<string, string[]>) {
  set({ pinned });
  if (!state.single) localStorage.setItem(pinnedKey, JSON.stringify(pinned));
}

/**
 * Folds a part of an agent's list, or unfolds it: 'list' for all of it, or
 * one of its headings (pinnedChats, today, yesterday, last7, earlier).
 */
export function toggleFold(agent: string, part: string) {
  const parts = state.folded[agent] ?? [];
  const folded = { ...state.folded, [agent]: parts.includes(part) ? parts.filter((x) => x !== part) : [...parts, part] };
  if (folded[agent].length === 0) delete folded[agent];
  set({ folded });
  if (!state.single) localStorage.setItem(foldedKey, JSON.stringify(folded));
}

/** Pins a conversation to the top of its agent's list, over the ones pinned before. */
export function pinSession(agent: string, id: string) {
  const list = state.pinned[agent] ?? [];
  if (!list.includes(id)) putPinned({ ...state.pinned, [agent]: [id, ...list] });
}

/** Puts a pinned conversation back in its place in the list. */
export function unpinSession(agent: string, id: string) {
  const list = state.pinned[agent];
  if (!list?.includes(id)) return;
  const pinned = { ...state.pinned, [agent]: list.filter((x) => x !== id) };
  if (pinned[agent].length === 0) delete pinned[agent];
  putPinned(pinned);
}

/**
 * An agent's conversations as its list shows them: the pinned ones on top,
 * the latest pinned first, then the others in the list's order (inOrder). A
 * pin of a conversation the list does not have (deleted while Spark was not
 * running, or not listed yet) shows nothing, and stays.
 */
export function splitPinned(list: Session[], pinned: string[] | undefined, order: string[] | undefined): { pinned: Session[]; rest: Session[] } {
  if (!pinned?.length) return { pinned: [], rest: inOrder(list, order) };
  const byId = new Map(list.map((s) => [s.id, s]));
  const top = pinned.map((id) => byId.get(id)).filter((s): s is Session => !!s);
  const on = new Set(pinned);
  return { pinned: top, rest: inOrder(list.filter((s) => !on.has(s.id)), order) };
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

/**
 * Puts a conversation right before another of its agent's list, or last for
 * ''; the list keeps the member's order from then on. Pinned ones keep their
 * place in that order too, for when they are unpinned.
 */
export function moveSession(agent: string, id: string, before: string) {
  const kept = state.order[agent];
  const shown = inOrder(state.sessions[agent]?.list ?? [], kept).map((s) => s.id);
  const from = shown.indexOf(id);
  if (from < 0 || before === id) return;
  const rest = shown.filter((x) => x !== id);
  const at = before ? rest.indexOf(before) : rest.length;
  if (at < 0 || at === from) return;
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

/** A conversation that is gone leaves the member's order and pins too. */
export function dropFromOrder(agent: string, id: string) {
  const kept = state.order[agent];
  if (kept?.includes(id)) putOrder({ ...state.order, [agent]: kept.filter((x) => x !== id) });
  unpinSession(agent, id);
}
