// What the connectors' proxy form checks before anything is sent, so that the
// member reads it in their own language. Spark refuses the same itself, in
// English (internal/hosttools, proxy.go), whatever the page lets through.
import type { ProxyInput, ProxyView } from './api';
import type { Key } from './i18n';

/** A proxy's host and port, for comparing two: http:// and https:// of the same proxy are one. */
export function proxyAddressKey(typed: string): string {
  const address = typed.trim().toLowerCase();
  const at = address.indexOf('://');
  return (at >= 0 ? address.slice(at + 3) : address).replace(/\/+$/, '');
}

/**
 * Whether the saved password goes with what the form says. It belongs to the
 * proxy and the user name it was saved with: typed for another, it is left
 * behind and goes to no one.
 */
export function savedPasswordFits(view: ProxyView, address: string, user: string): boolean {
  return view.hasPassword && proxyAddressKey(address) === proxyAddressKey(view.address) && user.trim() === view.user;
}

export interface ProxyProblem {
  key: Key;
  vars?: Record<string, string>;
}

// Printable ASCII, a space to ~: what the AWS CLI can send to a proxy.
const printable = /^[\x20-\x7e]*$/;

/** What is wrong with the form, in words the page has; null for nothing. */
export function proxyProblem(input: ProxyInput): ProxyProblem | null {
  if (input.mode !== 'manual') return null;
  if (!printable.test(input.user)) return { key: 'proxyUserNotAscii' };
  if (!printable.test(input.password)) return { key: 'proxyPasswordNotAscii' };
  if (input.password.startsWith(' ') || input.password.endsWith(' ')) return { key: 'proxyPasswordSpaces' };
  for (const typed of input.direct) {
    let item = typed.toLowerCase();
    if (item.startsWith('*.')) item = item.slice(1);
    if (/[/*<>]/.test(item)) return { key: 'proxyDirectRange', vars: { item: typed } };
    if (!directAddress(item)) return { key: 'proxyDirectBad', vars: { item: typed } };
  }
  return null;
}

/** A host name, .domain, or one IP address. */
function directAddress(item: string): boolean {
  if (/^\d{1,3}(\.\d{1,3}){3}$/.test(item)) return item.split('.').every((n) => Number(n) <= 255);
  if (item.includes(':')) return /^[0-9a-f:.]+$/.test(item) && item.split('::').length <= 2;
  const name = item.replace(/^\./, '');
  if (!name || name.length > 253) return false;
  return name.split('.').every((label) => /^[a-z0-9_]([a-z0-9_-]{0,61}[a-z0-9_])?$/.test(label));
}
