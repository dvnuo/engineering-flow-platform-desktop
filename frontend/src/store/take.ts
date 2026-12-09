// What the member takes out of a conversation to this computer: text, a
// table, a document or a picture onto the clipboard; a file of the project
// folder onto the clipboard as a file, or saved as a copy where they say; and
// what the page drew (a diagram, a page or a picture of a reply) saved as a
// file. Each says what it did, or why it could not. The page puts text and
// pictures on the clipboard itself; where its engine does not let it (some
// allow it only within a click, some not at all), Go does.

import { api } from '../api';
import { copyFormatted, copyPicture, copyText } from '../clipboard';
import { base64Of } from '../pictures';
import { fail, t, toast } from './core';
import type { Key } from '../i18n';

/** A file of an assistant's project folder, by its path in the sandbox. */
export interface TakenFile {
  agent: string;
  path: string;
}

/** A table past this many cells goes as text alone: its formatted form would be several times its size. */
const FORMATTED_UP_TO = 50_000;

function said(ok: boolean, done: Key, part = false) {
  if (!ok) toast(t('copyFailed'), 'error');
  else toast(part ? t('takeCopiedPart') : t(done));
}

const byGo = (text: string) => api.CopyText(text).then(() => true, () => false);

async function plain(text: string): Promise<boolean> {
  return (await copyText(text)) || byGo(text);
}

async function formatted(html: string, text: string): Promise<boolean> {
  return (await copyFormatted(html, text)) || byGo(text);
}

/** part: only the start of the file is in text, and the member is told so. */
export async function takeText(text: string, part = false) {
  said(await plain(text), 'takeCopiedText', part);
}

/** A cell as a spreadsheet reads it from text: one with a tab, a line break or a quote in it is quoted. */
function cell(value: string): string {
  return /[\t\r\n"]/.test(value) ? `"${value.replace(/"/g, '""')}"` : value;
}

function escaped(text: string): string {
  return text.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;');
}

/**
 * Rows as a table: cells apart by tabs as text, which a spreadsheet puts into
 * cells, and a table as formatted text, which a mail or a document keeps as one.
 */
export async function takeCells(rows: string[][], part = false) {
  const width = rows.reduce((w, row) => Math.max(w, row.length), 0);
  const whole = rows.map((row) => Array.from({ length: width }, (_, i) => row[i] ?? ''));
  const text = whole.map((row) => row.map(cell).join('\t')).join('\r\n');
  if (rows.length * width > FORMATTED_UP_TO) {
    said(await plain(text), 'takeCopiedTable', part);
    return;
  }
  const html = `<table>${whole.map((row) => `<tr>${row.map((value) => `<td>${escaped(value)}</td>`).join('')}</tr>`).join('')}</table>`;
  said(await formatted(html, text), 'takeCopiedTable', part);
}

/** A document as it is shown: its formatted form, and its words alone. */
export async function takeDocument(html: string, text: string) {
  said(await formatted(html, text), 'takeCopiedDocument');
}

/**
 * A picture, drawn as a PNG by png. It is called at once: the clipboard wants
 * to be asked within the click. Where the engine does not let the page put a
 * picture there, Go does.
 */
export async function takePicture(png: () => Promise<Blob>) {
  try {
    const drawn = png();
    try {
      await copyPicture(drawn);
    } catch {
      await api.CopyPicture(await base64Of(await drawn));
    }
    toast(t('takeCopiedPicture'));
  } catch (e) {
    console.warn('copying the picture:', e);
    toast(t('takePictureFailed'), 'error');
  }
}

/** The file itself, as the file manager copies one. */
export async function takeFile(file: TakenFile) {
  try {
    await api.CopyFile(file.agent, file.path);
    toast(t('takeCopiedFile'));
  } catch (e) {
    fail(e);
  }
}

/** Where the file is on this computer. */
export async function takePath(file: TakenFile) {
  try {
    said(await plain(await api.LocalPath(file.agent, file.path)), 'takeCopiedPath');
  } catch (e) {
    fail(e);
  }
}

/** A copy of the file, where the member says. */
export async function saveCopy(file: TakenFile) {
  try {
    const to = await api.SaveFileCopy(file.agent, file.path);
    if (to) toast(t('takeSaved', { path: to }));
  } catch (e) {
    fail(e);
  }
}

/** What the page made, as a file where the member says: text as it is, a picture once it is drawn. */
export async function saveDrawn(name: string, made: string | (() => Promise<Blob>)) {
  try {
    const blob = typeof made === 'string' ? new Blob([made]) : await made();
    const to = await api.SaveData(name, await base64Of(blob));
    if (to) toast(t('takeSaved', { path: to }));
  } catch (e) {
    fail(e);
  }
}
