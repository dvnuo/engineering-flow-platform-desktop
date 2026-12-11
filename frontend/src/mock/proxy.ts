import type { Api, ProxyInput, ProxyTest, ProxyView } from '../api';
import { proxyAddressKey } from '../proxyForm';
import { sleep } from './core';

// The connectors' proxy, kept on this computer (internal/hosttools, proxy.go).
// The stand-in keeps it in memory and answers a Test by what the address
// says: "cert" is a certificate nobody trusts, "nowhere" is an address the
// proxy cannot reach, "blocked" one it refuses, and a proxy whose address
// says "down" is not there. A proxy of the member's own asks for a sign-in
// until it has a password.
export function demoProxy(suggest: () => string): Pick<Api, 'ConnectorProxy' | 'SaveConnectorProxy' | 'TestConnectorProxy'> {
  const always = ['localhost', '127.0.0.1', '::1'];
  let kept = { mode: 'system' as ProxyView['mode'], address: '', user: '', direct: [] as string[], password: '' };
  const view = (): ProxyView => ({
    mode: kept.mode, address: kept.address, user: kept.user, hasPassword: kept.password !== '', direct: [...kept.direct], always, suggest: suggest(), problem: '',
  });
  const changed = (input: ProxyInput) => {
    const next = { ...kept, mode: input.mode };
    if (!['system', 'none', 'manual'].includes(input.mode)) throw `"${input.mode}" is not a choice of proxy: pick the system's, none, or one of your own`;
    if (input.clearPassword) next.password = '';
    if (input.mode !== 'manual') return next;
    const typed = input.address.trim();
    if (!typed) throw "type the proxy's address, such as proxy.example.com:8080";
    if (/^https:/i.test(typed)) throw 'an https:// proxy is not supported: BrowserStack Local and mobile-auto reach a proxy over plain HTTP only. A company proxy is usually http://, for https:// sites too';
    if (/^socks/i.test(typed)) throw 'a SOCKS proxy is not supported: the AWS CLI, the tools\' own clients and BrowserStack Local cannot use one. Type the HTTP proxy';
    const m = /^(?:http:\/\/)?([^\s/:@]+):(\d{1,5})\/?$/i.exec(typed);
    if (typed.includes('@')) throw 'type the user name and the password in their own boxes, not in the address';
    if (!m) throw "the proxy's address needs its host and port, such as proxy.example.com:8080";
    next.address = `http://${m[1].toLowerCase()}:${m[2]}`;
    next.user = input.user.trim();
    if (!/^[\x20-\x7e]*$/.test(next.user) || !/^[\x20-\x7e]*$/.test(input.password)) {
      throw "the proxy's user name and password hold printable ASCII alone: the AWS CLI and other tools cannot send other characters to a proxy";
    }
    if (/^ | $/.test(input.password)) throw "the proxy's password begins or ends with a space, which mobile-auto takes off before it signs in";
    next.direct = [...new Set(input.direct.map((d) => d.trim().toLowerCase().replace(/^\*\./, '.')).filter(Boolean))];
    const range = next.direct.find((d) => /[/*<>]/.test(d));
    if (range) throw `"${range}" stands for more than one address, which not every tool reads (the AWS CLI does not)`;
    if (input.password) next.password = input.password;
    // The kept one goes with the proxy and the user name it was saved for.
    else if (proxyAddressKey(next.address) !== proxyAddressKey(kept.address) || next.user !== kept.user) next.password = '';
    if (!next.user && next.password) throw 'a password needs the user name it goes with: type the user name, or remove the password';
    return next;
  };
  return {
    async ConnectorProxy() {
      return view();
    },
    async SaveConnectorProxy(input) {
      await sleep(300);
      kept = changed(input);
      return view();
    },
    async TestConnectorProxy(input, address) {
      const p = changed(input);
      let typed = address.trim();
      if (!typed) throw 'type an address to reach, such as https://jira.example.com';
      if (!typed.includes('://')) typed = `https://${typed}`;
      let target: URL;
      try {
        target = new URL(typed);
      } catch {
        throw 'the address to reach is an http:// or https:// address, such as https://jira.example.com';
      }
      await sleep(900);
      const host = target.hostname;
      const direct = p.mode === 'none' || always.includes(host)
        || (p.mode === 'manual' && p.direct.some((d) => host === d.replace(/^\./, '') || (d.startsWith('.') && host.endsWith(d))));
      const via = direct ? '' : p.mode === 'manual' ? p.address : 'http://proxy.demo.example:8080';
      const test: ProxyTest = { outcome: 'reached', address: target.toString(), via };
      if (via.includes('down')) return { ...test, outcome: 'proxy_unreachable', detail: `proxyconnect tcp: dial tcp ${via.replace('http://', '')}: connection refused` };
      if (p.mode === 'manual' && !p.password) return { ...test, outcome: 'proxy_auth', status: 407, detail: 'Proxy Authentication Required' };
      if (via && /blocked/.test(host)) return { ...test, outcome: 'proxy_refused', status: 403, detail: 'Forbidden' };
      if (/nowhere/.test(host)) {
        return via ? { ...test, outcome: 'no_route', status: 502, detail: 'Bad Gateway' } : { ...test, outcome: 'no_route', detail: `dial tcp: lookup ${host}: no such host` };
      }
      if (/cert/.test(host)) return { ...test, outcome: 'certificate', detail: 'tls: failed to verify certificate: x509: certificate signed by unknown authority' };
      return { ...test, status: 200 };
    },
  };
}
