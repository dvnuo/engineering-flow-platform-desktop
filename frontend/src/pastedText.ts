// Full content travels in the prompt, so history/retries do not depend on UI memory.
export interface PastedText { id: string; name: string; content: string }
export const PASTE_THRESHOLD = 10000;
export const pastedLines = (text: string) => text.split(/\r\n|\r|\n/).length;
const marker = '\n\n--- Spark pasted text v1: ';
const footer = '\n--- End Spark pasted text ---';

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
