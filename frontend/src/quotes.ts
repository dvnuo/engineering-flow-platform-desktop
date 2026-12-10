// Words quoted from a reply are kept beside the message, not written into it.
// They go with it as Markdown quotes: before what was written, or after it
// when that is a command, which is told by its first character. A message is
// told back the same way, so one that is taken back, or shown, has them
// beside it again and not as "> " lines among its words.

const mark = (text: string) => text.split('\n').map((line) => (line ? `> ${line}` : '>')).join('\n');
const unmark = (lines: string[]) => lines.map((line) => line.replace(/^> ?/, '')).join('\n');
/** Whether a line is one of a quote, as they are written here: ">100" at a line's start is not. */
export const quoteLine = (line: string | undefined) => line !== undefined && (line === '>' || line.startsWith('> '));
const command = (text: string) => text.trimStart().startsWith('/');

/**
 * What is quoted, as it is kept: its lines ended one way, no blank line before
 * it and nothing blank after it. The first line keeps the spaces it begins
 * with, as the lines after it do: code stays in line.
 */
export const cleanQuote = (text: string) => text.replace(/\r\n?/g, '\n').replace(/^(?:[ \t]*\n)+/, '').trimEnd();

/** Quotes with one more; the same words are quoted once. */
export function withQuote(quotes: readonly string[] | undefined, text: string): string[] {
  const clean = cleanQuote(text);
  const list = quotes ?? [];
  return !clean.trim() || list.includes(clean) ? [...list] : [...list, clean];
}

/** Lists of quotes as one, each quote once. */
export const mergeQuotes = (...lists: (readonly string[] | undefined)[]) => [...new Set(lists.flatMap((list) => list ?? []))];

/** What was written with what is quoted beside it, as one text. */
export function serializeQuotes(text: string, quotes: readonly string[] = []): string {
  if (quotes.length === 0) return text;
  const blocks = quotes.map(mark).join('\n\n');
  const words = text.trim();
  if (!words) return blocks;
  // A command has to begin the message to be run: what is quoted follows its words.
  return command(words) ? `${words}\n\n${blocks}` : `${blocks}\n\n${words}`;
}

/**
 * A text as what was written and what is quoted beside it: the quotes that
 * begin it, each a run of "> " lines with a blank line after it, or, for a
 * command, the ones that end it. A quote elsewhere among the words stays there.
 */
export function splitQuotes(text: string): { text: string; quotes: string[] } {
  const lines = text.replace(/\r\n?/g, '\n').split('\n');
  const quotes: string[] = [];
  let rest: string;
  if (command(text)) {
    let end = lines.length;
    while (end > 0 && lines[end - 1].trim() === '') end--;
    for (;;) {
      let start = end;
      while (start > 0 && quoteLine(lines[start - 1])) start--;
      // The command's own line comes first, and a blank line before each quote.
      if (start === end || start < 2 || lines[start - 1] !== '') break;
      quotes.unshift(unmark(lines.slice(start, end)));
      end = start - 1;
    }
    rest = lines.slice(0, end).join('\n').trimEnd();
  } else {
    let at = 0;
    for (;;) {
      let end = at;
      while (quoteLine(lines[end])) end++;
      // Words that run on from a quote's last line are part of it in Markdown: that one was typed.
      if (end === at || (end < lines.length && lines[end] !== '')) break;
      quotes.push(unmark(lines.slice(at, end)));
      at = Math.min(end + 1, lines.length);
    }
    rest = lines.slice(at).join('\n').replace(/^\n+/, '');
  }
  const told = quotes.map(cleanQuote).filter((q) => q.trim() !== '');
  return quotes.length ? { text: rest, quotes: told } : { text, quotes: [] };
}
