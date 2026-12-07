// The model and thinking level an assistant works with, and how full its context is.

import { api, type Model, type Models } from '../api';
import type { Key } from '../i18n';
import { choose } from './agents';
import { agentOf, chatOf, fail, state, t, toast, type State } from './core';

// --- the model menu ---
// The menu shows the platform's default, the newest model of each family
// (as OpenCode tells them apart, by provider) and the one picked. The older
// ones wait under "More models".

/**
 * The model menu of an agent: the platform's default (null when the models
 * do not name one), the other models it shows in the order of the list, and
 * the rest. A pick of the default's own id counts as the default.
 */
export function modelChoices(models: Models, picked: string) {
  const fallback = models.items.find((m) => m.id === models.default) ?? null;
  const shown: Model[] = [];
  const more: Model[] = [];
  for (const m of models.items) {
    if (m === fallback) continue;
    (m.latest || m.id === picked ? shown : more).push(m);
  }
  return { fallback, shown, more };
}

export async function setModel(agent: string, model: string) {
  choose(agent, { model });
  try {
    await api.SetAgentModel(agent, model);
  } catch (e) {
    fail(e);
  }
}

// --- thinking level ---
// OpenCode calls a model's thinking levels its variants and lists them with
// the model; a message names the one to use. The level picked belongs to the
// assistant, like its model, and stays when the model changes.

/** OpenCode's level names, from least to most thinking. */
const effortLadder = ['none', 'minimal', 'low', 'medium', 'high', 'xhigh', 'max'];

const effortKeys: Record<string, Key> = {
  none: 'effortOff', minimal: 'effortMinimal', low: 'effortLow', medium: 'effortMedium',
  high: 'effortHigh', xhigh: 'effortXhigh', max: 'effortMax', thinking: 'effortOn',
};

/** What a level is called; empty is the model's default. A name of a model's own shows as it is. */
export function effortLabel(name: string, tr: (key: Key) => string = t): string {
  if (!name) return tr('effortDefault');
  const key = effortKeys[name];
  return key ? tr(key) : name;
}

/** The model a message to the agent goes to: the one picked, else the platform's default. */
export function modelOf(s: State, agent: string): Model | undefined {
  const models = s.models[agent];
  if (!models) return undefined;
  const picked = agentOf(s, agent)?.model;
  return models.items.find((m) => m.id === picked) ?? models.items.find((m) => m.id === models.default);
}

/**
 * How full a conversation's context window is, as Claude Code shows it: what
 * the last reply took, against the window of the model the next message goes
 * to. `used` is 0 before the first reply and `window` 0 when the server does
 * not say (Auto picks a model per request).
 */
export function contextUse(s: State, agent: string, session: string): { used: number; window: number } {
  const messages = chatOf(s, agent, session).messages;
  let used = 0;
  for (let i = messages.length - 1; i >= 0; i--) {
    const m = messages[i];
    if (m.role === 'assistant' && m.context) {
      used = m.context;
      break;
    }
  }
  return { used, window: modelOf(s, agent)?.context ?? 0 };
}

/**
 * The thinking level a message to the agent goes with: the one picked, when
 * its model has it. A model without it gets the nearest level below it that
 * still thinks, as Claude Code does, and its default when there is none. Until
 * the models are known, the level picked goes as it is (OpenCode ignores a
 * name the model does not have).
 */
export function effortOf(s: State, agent: string): string {
  const wanted = agentOf(s, agent)?.effort ?? '';
  const model = modelOf(s, agent);
  if (!wanted || !model) return wanted;
  const levels = model.variants ?? [];
  if (levels.includes(wanted)) return wanted;
  for (let i = effortLadder.indexOf(wanted) - 1; i > 0; i--) {
    if (levels.includes(effortLadder[i])) return effortLadder[i];
  }
  return '';
}

export async function setEffort(agent: string, effort: string) {
  choose(agent, { effort });
  try {
    await api.SetAgentEffort(agent, effort);
  } catch (e) {
    fail(e);
  }
}

/**
 * /effort, as in Claude Code: with a level (its name, or what the page calls
 * it), picks it; "auto" or "default" goes back to the model's default; with
 * nothing, says which level is in use and which the model has.
 */
export function effortCommand(args: string) {
  const agent = state.agent;
  if (!state.models[agent]) {
    toast(t('effortLoading'));
    return;
  }
  const model = modelOf(state, agent);
  const levels = model?.variants ?? [];
  if (!model || levels.length === 0) {
    toast(t('effortNoChoice', { model: model?.name ?? t('model') }));
    return;
  }
  const choices = ['', ...levels].map((v) => effortLabel(v)).join(t('effortSep'));
  const word = args.trim().toLowerCase();
  if (!word) {
    toast(t('effortNow', { level: effortLabel(effortOf(state, agent)), model: model.name, choices }));
    return;
  }
  const pick = ['auto', 'default', effortLabel('').toLowerCase()].includes(word)
    ? ''
    : levels.find((v) => v === word || effortLabel(v).toLowerCase() === word);
  if (pick === undefined) {
    toast(t('effortUnknown', { level: args.trim(), model: model.name, choices }), 'error');
    return;
  }
  void setEffort(agent, pick);
  toast(t('effortSet', { level: effortLabel(pick) }));
}
