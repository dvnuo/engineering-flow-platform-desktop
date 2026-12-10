// What the page calls an assistant. Its name is fixed once it is made: it is
// the name of its sandbox, the key of everything kept of it, and what goes to
// the Go side. The display name the member gave it is what the page shows in
// its place; the rules for one are the Go side's (internal/desktop/titles.go),
// and the page's stand-in keeps them too.

export interface Named {
  name: string;
  /** The display name; empty, or missing, when it is shown by its name. */
  title?: string;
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

/**
 * The name a new assistant gets of its project folder's name, as the Go side
 * makes it (nameFromFolder in internal/desktop/agents.go): ASCII letters,
 * digits, - and _ kept, each run of anything else one -, no - at either end,
 * cut to leave room for a number; "assistant" when nothing is left. The Go
 * side adds -2, -3 and so on when the name is taken; this does not know.
 */
export function nameFromFolder(folder: string): string {
  const base = folder.replace(/[^A-Za-z0-9_-]+/g, '-').replace(/^-+|-+$/g, '').slice(0, 60).replace(/-+$/, '');
  return base || 'assistant';
}

/** Who an assistant is, for a hover title: its shown name, and under it its fixed name when that differs. */
export const whoIs = (agent: Named) => [shownName(agent), fixedName(agent)].filter(Boolean).join('\n');

/** How long a display name may be, in characters. */
export const MAX_TITLE = 64;

/**
 * A display name as the Go side keeps it, or why it refuses it: trimmed, on
 * one line, at most MAX_TITLE characters, and not another assistant's name
 * or display name, case aside. The assistant's own name is no display name.
 */
export function checkTitle(agents: readonly Named[], name: string, title: string): { title: string } | { error: string } {
  const clean = title.trim();
  if ([...clean].length > MAX_TITLE) return { error: `a display name is at most ${MAX_TITLE} characters` };
  if (/[\p{Cc}\u2028\u2029]/u.test(clean)) return { error: 'a display name is one line, without control characters' };
  if (clean === name) return { title: '' };
  const same = (a: string) => a.toLowerCase() === clean.toLowerCase();
  for (const other of agents) {
    if (other.name === name || !clean) continue;
    if (same(other.name)) return { error: `"${other.name}" is the name of another assistant; choose another display name` };
    if (other.title && same(other.title)) return { error: `another assistant is shown as "${other.title}"; choose another display name` };
  }
  return { title: clean };
}
