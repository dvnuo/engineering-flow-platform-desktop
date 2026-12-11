/**
 * Puts each {name} of a text's words in, in one pass: a value that holds
 * another's {name} (a title written so) is put in as it is, and a {name} with
 * no value is left.
 */
export function fill(text: string, vars: Record<string, string>): string {
  return text.replace(/\{(\w+)\}/g, (all, name: string) => (Object.hasOwn(vars, name) ? vars[name] : all));
}
