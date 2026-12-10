// What is being written to an assistant, with the files attached to it.

import { api, type Attachment, type Command } from '../api';
import { translate, type Lang } from '../i18n';
import { beginsFramed, serializePastes, splitPastes, type PastedText } from '../pastedText';
import { mergeQuotes, quoteLine, serializeQuotes, splitQuotes } from '../quotes';
import { selectAgent } from './agents';
import { agentOf, chatKey, emptyDraft, fail, set, state, t, toast, type Draft } from './core';

/**
 * Puts text, and files, at the end of what is being written to an assistant
 * in the conversation shown, for the member to read and send.
 */
export function addToComposer(agent: string, text: string, files: Attachment[] = []) {
  const key = chatKey(agent, state.agent === agent ? state.session : '');
  const draft = state.drafts[key] ?? emptyDraft;
  const fresh = files.filter((f) => !draft.files.some((o) => o.path === f.path));
  setDraft(key, { ...draft, text: draft.text.trim() ? `${draft.text.trimEnd()}\n\n${text}` : text, files: [...draft.files, ...fresh] });
  if (state.agent !== agent || state.view !== 'agents') selectAgent(agent, state.agent === agent ? state.session : '');
  set({ seed: { nonce: state.seed.nonce + 1 } });
}

/** Puts text into the composer of the open conversation for the user to edit and send. */
export function fillComposer(text: string) {
  const key = chatKey(state.agent, state.session);
  const parsed = asWritten(text);
  // The words are replaced; what is beside them stays, the quotes and the texts pasted there as the files do.
  const draft = state.drafts[key] ?? emptyDraft;
  const kept = draft.pastes ?? [];
  setDraft(key, {
    ...draft, text: parsed.text, quotes: mergeQuotes(draft.quotes, parsed.quotes),
    pastes: [...kept, ...parsed.pastes.filter((p) => !kept.some((k) => k.id === p.id))],
  });
  set({ seed: { nonce: state.seed.nonce + 1 } });
}

const draftHistory = new Map<string, { undo: Draft[]; redo: Draft[]; group: string; at: number }>();

/**
 * Changes what is being written in a conversation, as a step that can be
 * undone. Changes of one group that follow each other within its window (in
 * milliseconds) are one step: what is typed without a pause.
 */
export function setDraft(key: string, draft: Draft, group = '', within = 700) {
  const before = state.drafts[key] ?? emptyDraft;
  const history = draftHistory.get(key) ?? { undo: [], redo: [], group: '', at: 0 };
  if (!group || history.group !== group || Date.now() - history.at > within) history.undo.push(before);
  if (history.undo.length > 100) history.undo.shift();
  history.redo = [];
  history.group = group;
  history.at = Date.now();
  draftHistory.set(key, history);
  putDraft(key, draft);
}

function putDraft(key: string, draft: Draft) {
  const preview = state.preview;
  const source = preview?.source;
  const artifact = source?.kind === 'paste' && source.draftKey === key
    ? draft.pastes?.find((p) => p.id === source.artifact.id) ?? state.drafts[key]?.pastes?.find((p) => p.id === source.artifact.id) : undefined;
  const drafts = { ...state.drafts };
  if (!draft.text && draft.files.length === 0 && !draft.pastes?.length && !draft.quotes?.length) delete drafts[key];
  else drafts[key] = draft;
  set({ drafts, ...(preview && source?.kind === 'paste' && artifact ? {
    preview: { ...preview, source: { ...source, artifact }, shown: { kind: 'text', name: artifact.name, text: artifact.content, size: new TextEncoder().encode(artifact.content).length } },
  } : {}) });
}

/** Draft text and artifact changes undo together, including edits in Preview. */
export function undoDraft(key: string, redo = false): boolean {
  const h = draftHistory.get(key);
  const from = redo ? h?.redo : h?.undo;
  const next = from?.pop();
  if (!h || !next) return false;
  (redo ? h.undo : h.redo).push(state.drafts[key] ?? emptyDraft);
  h.group = '';
  // A picture taken off the message lost the page's copy of it: given back, it is read from the project.
  const files = next.files.map((f) => (f.preview && dropped.has(f.preview) ? { ...f, preview: undefined } : f));
  putDraft(key, { ...next, files });
  return true;
}

const dropped = new Set<string>();

/** Lets go of the page's own copy of a pasted picture that was taken off a message. */
export function dropPreview(url: string) {
  URL.revokeObjectURL(url);
  dropped.add(url);
}

export function clearDraft(key: string) {
  draftHistory.delete(key);
  putDraft(key, emptyDraft);
}

export function moveDraftHistory(from: string, to: string) {
  const history = draftHistory.get(from);
  if (history) { draftHistory.set(to, history); draftHistory.delete(from); }
}

/** Forgets the steps of a draft that is no more. */
export function dropDraftHistory(key: string) {
  draftHistory.delete(key);
}

/** Adds files to what is being written in a conversation. */
function addFiles(key: string, files: Attachment[]) {
  const draft = state.drafts[key] ?? emptyDraft;
  const fresh = files.filter((f) => !draft.files.some((o) => o.path === f.path));
  if (fresh.length) setDraft(key, { ...draft, files: [...draft.files, ...fresh] });
}

/** Where files dropped or pasted now go: the composer of the open conversation, if one is shown. */
function composerKey(): string | null {
  const agent = agentOf(state, state.agent);
  if (state.view !== 'agents' || !agent?.managed || state.dialog) return null;
  return chatKey(agent.name, state.session);
}

export function setDragging(dragging: boolean) {
  if (state.dragging !== dragging) set({ dragging });
}

/** Files dropped on the window: they are attached to the message being written. */
export async function attachDropped(dropped: string[]) {
  setDragging(false);
  // A drag within the page that ends on it (a conversation moved in the list)
  // can come as a drop with one empty path on a Mac: that is no file.
  const paths = dropped.filter((p) => p !== '');
  const key = composerKey();
  if (!key || paths.length === 0) return;
  const agent = state.agent;
  try {
    addFiles(key, await api.AttachPaths(agent, paths));
    set({ seed: { nonce: state.seed.nonce + 1 } });
  } catch (e) {
    fail(e);
  }
}

const maxPaste = 25 << 20;

/** Files pasted into the composer (a screenshot, a copied file). */
export async function attachPasted(agent: string, session: string, files: File[]) {
  const key = chatKey(agent, session);
  for (const file of files) {
    if (file.size > maxPaste) {
      toast(t('pasteTooLarge', { name: file.name || 'image.png' }), 'error');
      continue;
    }
    try {
      const data = await base64Of(file);
      const saved = await api.AttachData(agent, file.name || 'image.png', data);
      addFiles(key, [{ ...saved, preview: file.type.startsWith('image/') ? URL.createObjectURL(file) : undefined }]);
    } catch (e) {
      fail(e);
    }
  }
}

function base64Of(file: Blob): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(String(reader.result).replace(/^data:[^,]*,/, ''));
    reader.onerror = () => reject(reader.error ?? new Error('the file could not be read'));
    reader.readAsDataURL(file);
  });
}

// What a message says of its attachments: a list of their paths at its end,
// under a line that names them, in any of the app's languages.
const attachedLabels = ['en', 'zh-Hans', 'zh-Hant-HK'].map((lang) => translate(lang as Lang, 'attachedFiles'));

/** A message's text as it is sent: what was written, with what is quoted and the texts pasted beside it. */
export const asSent = (text: string, quotes: readonly string[] = [], pastes: readonly PastedText[] = []) =>
  serializePastes(serializeQuotes(text, quotes), pastes);

/** A message's text as it was written: its words, and what was quoted and pasted beside them. */
export function asWritten(text: string): { text: string; quotes: string[]; pastes: PastedText[] } {
  const pasted = splitPastes(text);
  return { ...splitQuotes(pasted.text), pastes: pasted.pastes };
}

/** The text that is sent for a message with files: the files are named by their paths in the sandbox. */
export function withAttachments(text: string, files: Attachment[]): string {
  const parsed = splitPastes(text);
  const body = serializePastes(parsed.text.trim(), parsed.pastes);
  if (files.length === 0) return body;
  const list = `${t('attachedFiles')}\n` + files.map((a) => `- ${a.path}`).join('\n');
  return body ? `${body}\n\n${list}` : list;
}

/** A message's text without its list of attachments, and the attachments. */
export function splitAttachments(text: string): { body: string; files: Attachment[] } {
  for (const label of attachedLabels) {
    const at = text.lastIndexOf(`${label}\n`);
    if (at < 0 || (at > 0 && text.slice(at - 2, at) !== '\n\n')) continue;
    const lines = text.slice(at + label.length + 1).split('\n');
    if (!lines.every((line) => /^- \/\S/.test(line))) continue;
    const files = lines.map((line) => {
      const path = line.slice(2).trim();
      // A folder's path ends in a slash.
      return { name: path.replace(/\/+$/, '').split('/').pop() || path, path };
    });
    return { body: text.slice(0, Math.max(0, at - 2)), files };
  }
  return { body: text, files: [] };
}

/**
 * A message's text as a command OpenCode ran made it (the command's whole
 * text, which begins with its lead), told back: `typed` is how it shows, the
 * command and, when they go in at its end, the words typed after it; `again`
 * is what to send again or change, the command as typed when it can be told,
 * else the whole text. A text no command made comes back as it is.
 */
export function asTyped(text: string, commands: Command[]): { ran?: Command; typed: string; again: string } {
  const ran = commands.find((c) => c.lead && text.startsWith(c.lead));
  if (!ran?.lead) return { typed: text, again: text };
  const words = ran.words ? text.slice(ran.lead.length).trim() : '';
  // A pasted text or a quote sent as a command's only words comes back without the blank line it begins after.
  const typed = words ? `/${ran.name}${beginsFramed(words) || quoteLine(words.split('\n', 1)[0]) ? '\n\n' : ' '}${words}` : `/${ran.name}`;
  return { ran, typed, again: ran.words ? typed : text };
}

/** asTyped with the commands of an assistant, as the store has them. */
export const againOf = (agent: string, text: string) => asTyped(text, state.commands[agent] ?? []).again;

/** Gives the message box of the open conversation the keys. */
export function focusComposer() {
  set({ seed: { nonce: state.seed.nonce + 1 } });
}
