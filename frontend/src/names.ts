// What the page calls an assistant. Its name is fixed once it is made: it is
// the name of its sandbox, the key of everything kept of it, and what goes to
// the Go side. The display name the member gave it is what the page shows in
// its place; the rules for one are the Go side's (internal/desktop/titles.go),
// and the page's stand-in keeps them too.

export interface Named {
  name: string;
  /** The display name; empty, or missing, when it is shown by its name. */
  title?: string;
  /** The display names it had before: no new assistant is named so. */
  titles?: string[];
  /** False for a sandbox lor lists that Spark does not manage, which has a name only; missing counts as managed. */
  managed?: boolean;
}

/** An assistant's shown name: its display name, else its name. */
export const shownName = (agent: Named) => agent.title || agent.name;

/** The shown name of the assistant called name; the name itself for one not among them (removed, or never managed). */
export function nameAmong(agents: readonly Named[], name: string): string {
  const agent = agents.find((a) => a.name === name);
  return agent ? shownName(agent) : name;
}

/** The fixed name beside the shown one, for where which assistant it is matters; '' when they are the same. */
export const fixedName = (agent: Named) => (agent.title && agent.title !== agent.name ? agent.name : '');

/** The spaces Go's strings.TrimSpace takes off either end; JavaScript's trim() takes others (a byte order mark). */
const SPACE = '[\\t\\n\\v\\f\\r \\u0085\\u00a0\\u1680\\u2000-\\u200a\\u2028\\u2029\\u202f\\u205f\\u3000]';
const ENDS = new RegExp(`^${SPACE}+|${SPACE}+$`, 'gu');

/** A text trimmed as the Go side trims it. */
export const trimSpace = (text: string) => text.replace(ENDS, '');

/**
 * Whether a character shows nothing, as the Go side says (blank in titles.go): a format character (a zero-width
 * space or joiner, a mark of direction, a soft hyphen, a byte order mark), a filler of Hangul or of Braille, or a
 * mark that picks a variant of the character before it.
 */
export function blank(c: string): boolean {
  const r = c.codePointAt(0) ?? 0;
  return /\p{Cf}/u.test(c)
    || [0x034f, 0x115f, 0x1160, 0x17b4, 0x17b5, 0x2800, 0x3164, 0xffa0].includes(r)
    || (r >= 0x180b && r <= 0x180f) || (r >= 0xfe00 && r <= 0xfe0f) || (r >= 0xe0100 && r <= 0xe01ef);
}

/** Whether a character shows: a letter, a digit, a punctuation mark or a symbol that is not blank. */
const visible = (c: string) => !blank(c) && /[\p{L}\p{N}\p{P}\p{S}]/u.test(c);

/**
 * What names and display names are compared by, as the Go side compares them (nameKey in titles.go): NFKC, without
 * the characters that show nothing, in lower case one character at a time. So ｏｐｓ and ops, or é written as one
 * character and as two, are one name. İ is i, as Go lowers it.
 */
export function nameKey(text: string): string {
  return [...text.normalize('NFKC')].filter((c) => !blank(c)).map((c) => (c === '\u0130' ? 'i' : c.toLowerCase())).join('');
}

/** Whether two names are one by nameKey. */
export const sameName = (a: string, b: string) => nameKey(a) === nameKey(b);

/** Whether no new assistant is named so: a name Windows keeps for a device (CON, NUL, COM1 …), or lor's agent type. */
export function reservedName(name: string): boolean {
  return /^(con|prn|aux|nul|com[0-9]|lpt[0-9]|opencode)$/i.test(name);
}

/**
 * The name a new assistant gets of its project folder's name, as the Go side makes it (nameFromFolder in
 * internal/desktop/agents.go): ASCII letters, digits, - and _ kept, each run of anything else one -, no - at either
 * end, cut to leave room for a number; "assistant" when nothing is left. A name in taken (as nameKey compares them),
 * or a reserved one, gets -2, -3 and so on until it is not; '' when every one is taken.
 */
export function nameFromFolder(folder: string, taken: readonly string[] = []): string {
  const base = folder.replace(/[^A-Za-z0-9_-]+/g, '-').replace(/^-+|-+$/g, '').slice(0, 60).replace(/-+$/, '') || 'assistant';
  const used = new Set(taken.filter(Boolean).map(nameKey));
  for (let n = 1; n <= 999; n++) {
    const name = n > 1 ? `${base}-${n}` : base;
    if (!used.has(nameKey(name)) && !reservedName(name)) return name;
  }
  return '';
}

/**
 * What a new assistant over a folder is named, of the list the page has (the assistants, and the sandboxes Spark
 * does not manage), as the Go side names it (nameForFolder): not as an assistant is, is shown or was shown before,
 * nor as a sandbox is. sandbox is the sandbox Spark does not manage that has the name the folder's alone gives, when
 * that is why the name has a number: it may be this folder's, and then it is added, not made again.
 */
export function newName(agents: readonly Named[], folder: string): { name: string; sandbox: string } {
  const taken = agents.flatMap((a) => (a.managed === false ? [a.name] : [a.name, a.title ?? '', ...(a.titles ?? [])]));
  const name = nameFromFolder(folder, taken);
  const plain = nameFromFolder(folder);
  const sandbox = name === plain ? undefined : agents.find((a) => a.managed === false && sameName(a.name, plain));
  return { name, sandbox: sandbox?.name ?? '' };
}

/** Who an assistant is, for a hover title: its shown name, and under it its fixed name when that differs. */
export const whoIs = (agent: Named) => [shownName(agent), fixedName(agent)].filter(Boolean).join('\n');

/** How long a display name may be, in characters. */
export const MAX_TITLE = 64;

/**
 * A display name as the Go side keeps it, or why it refuses it (cleanTitle and titleTaken in titles.go): trimmed, on
 * one line, at most MAX_TITLE characters, without a character that shows nothing and with one that shows, and not,
 * as nameKey compares them, another assistant's name or display name, nor the name of a sandbox Spark does not
 * manage (agents may hold those, managed false). The assistant's own name is no display name.
 */
export function checkTitle(agents: readonly Named[], name: string, title: string): { title: string } | { error: string } {
  const clean = trimSpace(title);
  if ([...clean].length > MAX_TITLE) return { error: `a display name is at most ${MAX_TITLE} characters` };
  if (/[\p{Cc}\u2028\u2029]/u.test(clean)) return { error: 'a display name is one line, without control characters' };
  if (/\p{Cf}/u.test(clean)) {
    return { error: 'a display name has no characters that show nothing (a zero-width space or joiner, a mark of direction, a soft hyphen)' };
  }
  if (clean && ![...clean].some(visible)) return { error: 'a display name needs a letter, a digit or a sign that shows' };
  if (clean === name || !clean) return { title: '' };
  for (const other of agents) {
    if (other.managed === false || other.name === name) continue;
    if (sameName(clean, other.name)) return { error: `"${other.name}" is the name of another assistant; choose another display name` };
    if (other.title && sameName(clean, other.title)) return { error: `another assistant is shown as "${other.title}"; choose another display name` };
  }
  for (const other of agents) {
    if (other.managed !== false || other.name === name) continue;
    if (sameName(clean, other.name)) return { error: `there is a sandbox named "${other.name}" that Spark does not manage; choose another display name` };
  }
  return { title: clean };
}
