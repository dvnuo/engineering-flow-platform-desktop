import type { Api, BrowserBox, BrowserLogin, BrowserProfile, BrowserState, ProfileColor } from '../api';
import { emit, query, sleep } from './core';
import { agents, settings } from './index';

// The browser beside a conversation. Its page is a window of the app's own,
// laid over the tab; here a box of this page stands in for the page of the
// tab in use. A link of the stand-in opens a tab, as a page's new window does.
export function demoBrowser(): Pick<Api, 'BrowserPlace' | 'BrowserState' | 'BrowserNavigate' | 'BrowserGo' | 'BrowserHold' | 'BrowserAnswer' | 'BrowserDialog'
  | 'BrowserNewTab' | 'BrowserSelectTab' | 'BrowserCloseTab' | 'BrowserClose' | 'BrowserOutside' | 'BrowserClear'
  | 'BrowserPopOut' | 'BrowserDock' | 'BrowserRaise' | 'BrowserTile'
  | 'BrowserProfiles' | 'BrowserAddProfile' | 'BrowserSaveProfile' | 'BrowserClearProfile' | 'BrowserDeleteProfile'
  | 'BrowserLogins' | 'BrowserSaveLogin' | 'BrowserDeleteLogin'> {
  type Page = {
    id: number; url: string; title: string; loading: boolean; dialog: BrowserState['dialog']; problem: string; history: string[]; at: number;
    profile: string; popped: boolean;
  };
  type Kept = { tabs: Page[]; active: number; next: number; held: boolean; driving: boolean; ask: BrowserState['ask'] };
  const browsers = new Map<string, Kept>();
  let shown: { agent: string; box: BrowserBox } | null = null;
  const of = (agent: string) => {
    let b = browsers.get(agent);
    if (!b) browsers.set(agent, (b = { tabs: [], active: 0, next: 1, held: false, driving: false, ask: null }));
    return b;
  };
  const page = (url = '', profile = ''): Page => ({ id: 0, url, title: '', loading: false, dialog: null, problem: '', history: url ? [url] : [], at: url ? 0 : -1, profile, popped: false });
  // The named profiles and the saved sign-ins: on this computer, in the app; here, in memory.
  let profiles: BrowserProfile[] = [{ id: 'p-prod', name: 'AWS prod', color: 'red' }, { id: 'p-dev', name: 'AWS dev', color: 'green' }];
  let logins: BrowserLogin[] = [{
    id: 'l1', name: 'AWS prod admin', sites: ['signin.aws.amazon.com', '*.signin.aws'], profile: 'p-prod', agents: [], ask: true, user: 'admin',
    hasPassword: true, hasCode: false, used: 0, usedBy: '',
  }];
  let nextProfile = 1;
  const tellProfiles = () => {
    emit('browser:profiles', profiles);
    for (const agent of browsers.keys()) emit('browser:state', view(agent));
  };
  const named = (id: string) => profiles.find((p) => p.id === id);
  const add = (b: Kept, after?: number, p = page()) => {
    if (b.tabs.length >= 8) throw '8 tabs are open, as many as the browser keeps: close one first';
    p.id = b.next++;
    const at = b.tabs.findIndex((x) => x.id === after);
    b.tabs.splice(at >= 0 ? at + 1 : b.tabs.length, 0, p);
    if (!b.active) b.active = p.id;
    return p;
  };
  const inUse = (b: Kept) => b.tabs.find((x) => x.id === b.active);
  const view = (agent: string): BrowserState => {
    const b = of(agent);
    const p = inUse(b);
    return {
      agent, active: b.active, held: b.held, driving: b.driving, ask: b.ask,
      tabs: b.tabs.map((x) => ({
        id: x.id, title: x.title, url: x.url, loading: x.loading, asking: !!x.dialog, profile: x.profile,
        profileName: named(x.profile)?.name ?? '', color: named(x.profile)?.color ?? '', popped: x.popped,
      })),
      open: !!p?.history.length, url: p?.url ?? '', title: p?.title ?? '', loading: !!p?.loading,
      canBack: !!p && p.at > 0, canForward: !!p && p.at < p.history.length - 1, dialog: p?.dialog ?? null, problem: p?.problem ?? '',
    };
  };
  const draw = () => {
    let el = document.getElementById('demo-browser-page');
    const p = shown ? inUse(of(shown.agent)) : undefined;
    if (!shown || !p?.history.length || p.popped) {
      el?.remove();
      return;
    }
    if (!el) {
      el = document.createElement('div');
      el.id = 'demo-browser-page';
      el.style.cssText = 'position:fixed;z-index:5;background:#fff;color:#222;font:14px system-ui;padding:24px;overflow:hidden;box-sizing:border-box;';
      document.body.append(el);
    }
    const { box, agent } = shown;
    Object.assign(el.style, { left: `${box.x}px`, top: `${box.y}px`, width: `${box.width}px`, height: `${box.height}px` });
    el.innerHTML = '';
    const h = document.createElement('h2');
    h.textContent = p.title;
    const u = document.createElement('p');
    u.textContent = `${p.url} (a stand-in for the page)`;
    const a = document.createElement('a');
    a.href = '#';
    a.textContent = 'Open the docs in a new window';
    a.dataset.demo = 'popup';
    a.onclick = (e) => {
      e.preventDefault();
      const b = of(agent);
      try {
        const opened = add(b, p.id);
        b.active = opened.id;
        void go(agent, opened, `https://docs.example.com/${opened.id}`);
      } catch (why) {
        console.info(`[mock] ${why}`);
      }
    };
    el.append(h, u, a);
  };
  const tell = (agent: string) => {
    emit('browser:state', view(agent));
    draw();
  };
  const go = async (agent: string, p: Page, url: string, push = true) => {
    if (push) {
      p.history = [...p.history.slice(0, p.at + 1), url];
      p.at = p.history.length - 1;
    }
    Object.assign(p, { url, title: '', loading: true, problem: '' });
    tell(agent);
    await sleep(400);
    p.loading = false;
    p.title = new URL(url).hostname;
    tell(agent);
  };
  // ?browser=ask opens a page with the assistant waiting for an OK; ?browser=dialog, with the page asking;
  // ?browser=tabs, three tabs, one of which asks; ?browser=profiles, tabs in two profiles, one in a window of
  // its own; ?browser=signin, the assistant waiting to use a saved sign-in.
  const demo = query.get('browser');
  if ((demo === 'profiles' || demo === 'signin') && agents[0]) {
    const b = of(agents[0].name);
    add(b, undefined, { ...page('https://eu-west-1.console.aws.amazon.com/ec2', 'p-prod'), title: 'Instances | EC2 | prod' });
    const dev = add(b, undefined, { ...page('https://eu-west-1.console.aws.amazon.com/ec2', 'p-dev'), title: 'Instances | EC2 | dev' });
    if (demo === 'profiles') dev.popped = true;
    if (demo === 'signin') {
      const s = add(b, undefined, { ...page('https://signin.aws.amazon.com/', 'p-prod'), title: 'Amazon Web Services Sign-In' });
      b.active = s.id;
      b.driving = true;
      b.ask = { id: 'ask-signin', kind: 'signin', action: 'sign in with "AWS prod admin"', site: 'signin.aws.amazon.com', why: '', tab: s.id, login: 'AWS prod admin' };
    }
  }
  if ((demo === 'ask' || demo === 'dialog' || demo === 'tabs') && agents[0]) {
    const b = of(agents[0].name);
    const p = add(b, undefined, { ...page('https://mail.example.com/compose'), title: 'New message' });
    b.driving = demo === 'ask';
    if (demo === 'ask') b.ask = { id: 'ask1', kind: '', action: 'click [12] button "Send"', site: 'mail.example.com', why: 'it submits a form', tab: p.id, login: '' };
    if (demo === 'dialog') p.dialog = { kind: 'prompt', message: 'Name the new folder', default: 'Untitled' };
    if (demo === 'tabs') {
      add(b, undefined, { ...page('https://docs.example.com/guide/getting-started'), title: 'Getting started with the example service' });
      add(b, undefined, { ...page('https://jira.example.com/browse/EFP-42'), title: 'EFP-42 Retry the upload', dialog: { kind: 'leave', message: '', default: '' } });
    }
  }
  return {
    async BrowserPlace(agent, box) {
      shown = box ? { agent, box } : null;
      draw();
    },
    async BrowserState(agent) {
      return view(agent);
    },
    async BrowserNavigate(agent, address) {
      if (settings.noBrowser) throw 'the browser is switched off in Connectors';
      const url = /^[a-z]+:/i.test(address) ? address : `https://${address}`;
      if (!/^https?:/i.test(url)) throw "Spark's browser opens web pages only";
      const b = of(agent);
      void go(agent, inUse(b) ?? add(b), url);
    },
    async BrowserGo(agent, how) {
      const p = inUse(of(agent));
      if (!p) return;
      if (how === 'back' && p.at > 0) void go(agent, p, p.history[--p.at], false);
      if (how === 'forward' && p.at < p.history.length - 1) void go(agent, p, p.history[++p.at], false);
      if (how === 'reload' && p.history.length) void go(agent, p, p.url, false);
      if (how === 'stop') {
        p.loading = false;
        tell(agent);
      }
    },
    async BrowserHold(agent, held) {
      of(agent).held = held;
      tell(agent);
    },
    async BrowserAnswer(agent, askId, choice) {
      const b = of(agent);
      if (b.ask?.id !== askId) return;
      if (b.ask.kind === 'signin' && (choice === 'once' || choice === 'always')) {
        const login = logins.find((l) => l.name === b.ask?.login);
        if (login) {
          login.used = Math.floor(Date.now() / 1000);
          login.usedBy = agent;
          if (choice === 'always') login.ask = false;
        }
        emit('browser:signed', { agent, name: b.ask.login, site: b.ask.site });
      }
      b.ask = null;
      b.driving = false;
      tell(agent);
      console.info(`[mock] the member answered ${choice}`);
    },
    async BrowserDialog(agent, accept, text) {
      const p = inUse(of(agent));
      if (p) p.dialog = null;
      tell(agent);
      console.info(`[mock] the page's question: ${accept ? `OK ${text}` : 'cancelled'}`);
    },
    async BrowserNewTab(agent, profile) {
      if (settings.noBrowser) throw 'the browser is switched off in Connectors';
      const b = of(agent);
      b.active = add(b, b.active, page('', profile)).id;
      tell(agent);
    },
    async BrowserSelectTab(agent, id) {
      const b = of(agent);
      if (b.tabs.some((x) => x.id === id)) b.active = id;
      tell(agent);
    },
    async BrowserPopOut(agent, id) {
      const b = of(agent);
      const p = b.tabs.find((x) => x.id === (id || b.active));
      if (!p?.history.length) throw 'tab has no page to put in a window: open one first';
      p.popped = true;
      console.info(`[mock] tab ${p.id} is in a window of its own`);
      tell(agent);
    },
    async BrowserDock(agent, id) {
      const b = of(agent);
      const p = b.tabs.find((x) => x.id === (id || b.active));
      if (p) p.popped = false;
      tell(agent);
    },
    async BrowserRaise() {
      console.info('[mock] the window comes to the front');
    },
    async BrowserTile() {
      console.info('[mock] the windows are side by side');
    },
    async BrowserProfiles() {
      return profiles;
    },
    async BrowserAddProfile(name, color) {
      const clean = name.trim();
      if (!clean) throw 'name the profile';
      if (['shared', 'default'].includes(clean.toLowerCase()) || profiles.some((p) => p.name.toLowerCase() === clean.toLowerCase())) {
        throw `there is a profile named "${clean}" already`;
      }
      const used = new Set(profiles.map((p) => p.color));
      const pick = (color || ['blue', 'green', 'orange', 'purple', 'red', 'teal', 'pink', 'gray'].find((c) => !used.has(c as ProfileColor)) || 'blue') as ProfileColor;
      const made = { id: `p${nextProfile++}`, name: clean, color: pick };
      profiles = [...profiles, made];
      tellProfiles();
      return made;
    },
    async BrowserSaveProfile(id, name, color) {
      profiles = profiles.map((p) => (p.id === id ? { ...p, name: name.trim() || p.name, color: (color || p.color) as ProfileColor } : p));
      tellProfiles();
    },
    async BrowserClearProfile(id) {
      for (const [agent, b] of browsers) {
        b.tabs = b.tabs.filter((x) => x.profile !== id);
        if (!b.tabs.some((x) => x.id === b.active)) b.active = b.tabs[0]?.id ?? 0;
        tell(agent);
      }
    },
    async BrowserDeleteProfile(id) {
      await this.BrowserClearProfile(id);
      profiles = profiles.filter((p) => p.id !== id);
      tellProfiles();
    },
    async BrowserLogins() {
      return logins;
    },
    async BrowserSaveLogin(input) {
      if (!input.name.trim()) throw 'name the sign-in';
      if (!input.sites.length) throw 'name the sites it is for';
      const was = logins.find((l) => l.id === input.id);
      if (!was && !input.password) throw 'type its password';
      const saved: BrowserLogin = {
        id: was?.id ?? `l${Date.now()}`, name: input.name, sites: input.sites, profile: input.profile, agents: input.agents, ask: input.ask,
        user: input.user, hasPassword: true, hasCode: input.noCode ? false : !!input.code || !!was?.hasCode, used: was?.used ?? 0, usedBy: was?.usedBy ?? '',
      };
      logins = was ? logins.map((l) => (l.id === was.id ? saved : l)) : [...logins, saved];
      return saved;
    },
    async BrowserDeleteLogin(id) {
      logins = logins.filter((l) => l.id !== id);
    },
    async BrowserCloseTab(agent, id) {
      const b = of(agent);
      const at = b.tabs.findIndex((x) => x.id === id);
      if (at < 0) return;
      b.tabs.splice(at, 1);
      if (!b.tabs.length) browsers.delete(agent);
      else if (b.active === id) b.active = b.tabs[Math.min(at, b.tabs.length - 1)].id;
      tell(agent);
    },
    async BrowserClose(agent) {
      browsers.delete(agent);
      tell(agent);
    },
    async BrowserOutside(agent) {
      const url = inUse(of(agent))?.url;
      if (url) window.open(url, '_blank', 'noreferrer');
    },
    async BrowserClear() {
      for (const agent of [...browsers.keys()]) {
        browsers.delete(agent);
        tell(agent);
      }
    },
  };
}
