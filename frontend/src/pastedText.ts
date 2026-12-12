// Full content travels in the prompt, so history/retries do not depend on UI memory.
export interface PastedText { id: string; name: string; content: string }
export const PASTE_THRESHOLD = 3000;
export const PASTE_LINE_THRESHOLD = 30;
/** The lines of a text; a line break at its very end starts no line. */
export function pastedLines(text: string): number {
  const lines = text.split(/\r\n|\r|\n/);
  return lines.length > 1 && lines[lines.length - 1] === '' ? lines.length - 1 : lines.length;
}
const marker = '\n\n--- Spark pasted text v1: ';
const footer = '\n--- End Spark pasted text ---';
const named = (n: number) => `Pasted text #${n}`;

// randomUUID is there only in a secure context, which a page served under an app's own scheme need not be.
const newId = () => globalThis.crypto?.randomUUID?.() ?? `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 12)}`;

/** A text pasted into a draft, under the first number no other one there has. */
export function newPaste(others: readonly PastedText[], content: string): PastedText {
  return { id: newId(), name: freeName(others), content };
}

function freeName(others: readonly PastedText[]): string {
  let n = 1;
  while (others.some((p) => p.name === named(n))) n++;
  return named(n);
}

/**
 * The pasted texts of several drafts put together, each once. Each draft
 * numbers its own from one, so a text whose name an earlier one has takes the
 * first number that is free.
 */
export function joinPastes(...lists: readonly (readonly PastedText[] | undefined)[]): PastedText[] {
  const all: PastedText[] = [];
  for (const p of lists.flatMap((list) => list ?? [])) {
    if (all.some((o) => o.id === p.id)) continue;
    all.push(all.some((o) => o.name === p.name) ? { ...p, name: freeName(all) } : p);
  }
  return all;
}

/** The number in a name given here, for the name to be said in the member's language; 0 for any other name. */
export const pasteNumber = (name: string) => Number(/^Pasted text #(\d+)$/.exec(name)?.[1] ?? 0);

export function serializePastes(text: string, pastes: readonly PastedText[] = []): string {
  return (pastes.length && !text.trim() ? 'Pasted text attachments:' : text) + pastes.map(({ id, name, content }) => `${marker}${JSON.stringify({ id, name, length: content.length })} ---\n${content}${footer}`).join('');
}

export function splitPastes(text: string): { text: string; pastes: PastedText[] } {
  // Length framing handles delimiter-like strings, trailing spaces and nested artifacts verbatim.
  let start = text.indexOf(marker);
  while (start >= 0) {
    let at = start;
    const pastes: PastedText[] = [];
    try {
      while (at < text.length) {
        if (!text.startsWith(marker, at)) throw new Error('marker');
        const end = text.indexOf(' ---\n', at + marker.length);
        if (end < 0) throw new Error('header');
        const header = JSON.parse(text.slice(at + marker.length, end));
        if (typeof header.id !== 'string' || typeof header.name !== 'string' || !Number.isSafeInteger(header.length) || header.length < 0) throw new Error('metadata');
        at = end + 5;
        const content = text.slice(at, at + header.length);
        if (content.length !== header.length) throw new Error('length');
        pastes.push({ id: header.id, name: header.name, content });
        at += header.length;
        if (!text.startsWith(footer, at)) throw new Error('footer');
        at += footer.length;
      }
      if (pastes.length) return { text: text.slice(0, start) === 'Pasted text attachments:' ? '' : text.slice(0, start), pastes };
    } catch { /* Ordinary text containing a marker stays ordinary text. */ }
    start = text.indexOf(marker, start + marker.length);
  }
  return { text, pastes: [] };
}

/** Whether a text begins with a pasted text's frame, as a command's words do when nothing was typed before it. */
export const beginsFramed = (text: string) => text.startsWith(marker.trimStart());

/** A message as its words alone: what was typed, then what was pasted, without the lines that frame it. */
export function withoutFrames(text: string): string {
  const { text: typed, pastes } = splitPastes(text);
  return [typed, ...pastes.map((p) => p.content)].filter((part) => part !== '').join('\n\n');
}
