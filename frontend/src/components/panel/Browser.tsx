// The Browser tab of the panel beside a conversation: the assistant's browser
// (internal/desktop/browser.go). Its page is not part of this page: it is a window of its own
// that Spark lays over the tab's slot, so the slot is followed every frame,
// and the page is hidden while something of Spark's (a menu, a dialog) lies
// over it. Above the page: its bar, what the assistant waits for the member
// to allow, and what the page asks. A tab may be open in a named profile (its
// colour marks it), and its page may be in a window of its own, out of the
// panel: the slot then says so.

import { useEffect, useRef, useState, type FormEvent } from 'react';
import { api, appWindow, type AgentView, type BrowserAsk, type BrowserBox, type BrowserDialog, type BrowserState, type BrowserTabInfo } from '../../api';
import { fail, getState, loadBrowserProfiles, openConnector, putBrowser, setView, useStore, useT } from '../../store';
import type { Key } from '../../i18n';
import {
  IconAlert, IconBack, IconChevronDown, IconForward, IconGlobe, IconGrid, IconLayers, IconPlus, IconPointer, IconPower, IconRefresh, IconStop, IconWindow, IconX,
} from '../../icons';
import { Menu } from '../Common';
import { BROWSER, ProfileDot } from '../connectors/BrowserConnector';

// The page is placed in order: a hide must not land after the place that follows it.
let placing: Promise<unknown> = Promise.resolve();
function place(agent: string, box: BrowserBox | null) {
  placing = placing.then(() => api.BrowserPlace(agent, box)).catch(() => undefined);
}

/** Something of Spark's that lies over r: the page would hide it. */
function covered(r: { left: number; top: number; right: number; bottom: number }): boolean {
  // While the panel is resized the pointer crosses the page, whose window would take the drag.
  if (getState().dialog || document.body.classList.contains('resizing')) return true;
  for (const el of document.querySelectorAll('.menu, .overlay, .lightbox, .drop-hint')) {
    const o = el.getBoundingClientRect();
    if (o.right > r.left && o.left < r.right && o.bottom > r.top && o.top < r.bottom) return true;
  }
  return false;
}

type WailsFlags = { enableResize?: boolean; borderThickness?: number };

/**
 * How far the page keeps from the window's edges. On Windows the window has
 * no frame: it is resized by this page, which watches for the pointer within
 * a few pixels of an edge (Wails's runtime). The page's own window would take
 * the pointer there, so it stops short of that strip, and a little more.
 */
function edgeClearance(maximised: boolean): number {
  const flags = (window as { wails?: { flags?: WailsFlags } }).wails?.flags;
  return flags?.enableResize && !maximised ? (flags.borderThickness ?? 6) + 2 : 0;
}

/** Keeps the page over the slot while the tab is shown; notes go to its left meanwhile. A page in a window of its own stays there. */
function usePlacement(agent: string, slot: React.RefObject<HTMLDivElement | null>, popped: boolean) {
  useEffect(() => {
    let raf = 0;
    let last = '-';
    const root = document.documentElement;
    // A maximised window is not resized from its edges: the page fills them.
    let maximised = false;
    const sync = () => void appWindow.isMaximized().then((m) => { maximised = m; }).catch(() => undefined);
    sync();
    window.addEventListener('resize', sync);
    const follow = () => {
      const el = slot.current;
      let box: BrowserBox | null = null;
      if (el?.isConnected && !popped) {
        const r = el.getBoundingClientRect();
        const edge = edgeClearance(maximised);
        // Wails measures the right and bottom edges from the outer size.
        const left = Math.max(r.left, edge);
        const top = Math.max(r.top, edge);
        const right = Math.min(r.right, Math.min(window.innerWidth, window.outerWidth || window.innerWidth) - edge);
        const bottom = Math.min(r.bottom, Math.min(window.innerHeight, window.outerHeight || window.innerHeight) - edge);
        if (right - left > 1 && bottom - top > 1 && !covered({ left, top, right, bottom })) {
          box = { x: left, y: top, width: right - left, height: bottom - top, scale: window.devicePixelRatio || 1 };
        }
      }
      const at = box ? `${box.x},${box.y},${box.width},${box.height},${box.scale}` : '';
      if (at !== last) {
        last = at;
        place(agent, box);
        if (box) root.style.setProperty('--toasts-right', `${Math.max(16, window.innerWidth - box.x + 16)}px`);
        else root.style.removeProperty('--toasts-right');
      }
      raf = requestAnimationFrame(follow);
    };
    raf = requestAnimationFrame(follow);
    return () => {
      cancelAnimationFrame(raf);
      window.removeEventListener('resize', sync);
      place(agent, null);
      root.style.removeProperty('--toasts-right');
    };
  }, [agent, slot, popped]);
}

const blank = (agent: string): BrowserState => ({
  agent, tabs: [], active: 0, open: false, url: '', title: '', loading: false, canBack: false, canForward: false, held: false, driving: false, ask: null, dialog: null, problem: '',
});

export function BrowserTab({ agent }: { agent: AgentView }) {
  const t = useT();
  const name = agent.name;
  const kept = useStore((s) => s.browsers[name]);
  const off = useStore((s) => s.env?.settings.noBrowser === true);
  const profiles = useStore((s) => s.browserProfiles);
  const b = kept ?? blank(name);
  const inUse = b.tabs.find((tab) => tab.id === b.active);
  const popped = inUse?.popped === true;
  const slot = useRef<HTMLDivElement>(null);
  const [address, setAddress] = useState(b.url);
  const [editing, setEditing] = useState(false);

  useEffect(() => {
    void api.BrowserState(name).then(putBrowser).catch(() => undefined);
  }, [name]);
  useEffect(() => {
    if (!editing) setAddress(b.url === 'about:blank' ? '' : b.url);
  }, [b.url, editing]);
  // Another tab: what was typed for the one before is let go.
  useEffect(() => setEditing(false), [b.active]);
  useEffect(loadBrowserProfiles, []);
  usePlacement(name, slot, popped);

  const go = (how: 'back' | 'forward' | 'reload' | 'stop') => void api.BrowserGo(name, how).catch(fail);
  const submit = (e: FormEvent) => {
    e.preventDefault();
    const typed = address.trim();
    if (!typed) return;
    setEditing(false);
    (document.activeElement as HTMLElement | null)?.blur();
    void api.BrowserNavigate(name, typed).catch(fail);
  };

  // A new tab opens in the profile of the one in use, unless another is picked.
  const newTab = (profile = inUse?.profile ?? '') => void api.BrowserNewTab(name, profile).then(() => {
    requestAnimationFrame(() => document.querySelector<HTMLInputElement>('[data-field="browser-address"]')?.focus());
  }).catch(fail);
  const manage = () => {
    setView('connectors');
    openConnector(BROWSER);
  };
  const profileItems = [
    { label: t('browserNewTabIn', { profile: t('browserSharedProfile') }), name: 'shared', icon: <ProfileDot color="" />, onSelect: () => newTab('') },
    ...(profiles ?? []).map((p) => ({
      label: t('browserNewTabIn', { profile: p.name }), name: p.name, icon: <ProfileDot color={p.color} />, onSelect: () => newTab(p.id),
    })),
    { label: '', divider: true },
    { label: t('browserManageProfiles'), name: 'manage', onSelect: manage },
  ];
  const popOut = () => void api.BrowserPopOut(name, b.active).catch(fail);

  return (
    <div className="browser" data-browser={name}>
      {(b.tabs.length > 1 || b.tabs.some((tab) => tab.profile || tab.popped)) && <TabStrip agent={name} tabs={b.tabs} active={b.active} asked={b.ask?.tab ?? 0} />}
      <form className="preview-head browser-bar" onSubmit={submit}>
        <button type="button" className="icon-btn sm" title={t('browserBack')} aria-label={t('browserBack')} data-action="browser-back" disabled={!b.canBack} onClick={() => go('back')}>
          <IconBack size={15} />
        </button>
        <button
          type="button" className="icon-btn sm" title={t('browserForward')} aria-label={t('browserForward')} data-action="browser-forward" disabled={!b.canForward}
          onClick={() => go('forward')}
        >
          <IconForward size={15} />
        </button>
        {b.loading ? (
          <button type="button" className="icon-btn sm" title={t('browserStop')} aria-label={t('browserStop')} data-action="browser-stop" onClick={() => go('stop')}>
            <IconStop size={14} />
          </button>
        ) : (
          <button type="button" className="icon-btn sm" title={t('browserReload')} aria-label={t('browserReload')} data-action="browser-reload" disabled={!b.open} onClick={() => go('reload')}>
            <IconRefresh size={14} />
          </button>
        )}
        <input
          className="browser-address" value={address} placeholder={t('browserAddress')} aria-label={t('browserAddress')} spellCheck={false} disabled={off}
          title={b.title ? `${b.title}\n${b.url}` : b.url} data-field="browser-address"
          onChange={(e) => { setEditing(true); setAddress(e.target.value); }}
          onFocus={(e) => e.target.select()}
          onBlur={() => setEditing(false)}
          onKeyDown={(e) => {
            if (e.key === 'Escape') {
              e.preventDefault();
              setEditing(false);
              setAddress(b.url);
              e.currentTarget.blur();
            }
          }}
        />
        <span className="browser-new">
          <button type="button" className="icon-btn sm" title={t('browserNewTab')} aria-label={t('browserNewTab')} data-action="browser-new-tab" disabled={off} onClick={() => newTab()}>
            <IconPlus size={15} />
          </button>
          <Menu className="icon-btn sm browser-new-pick" title={t('browserNewTabProfile')} align="right" disabled={off} items={profileItems} data={{ 'data-action': 'browser-new-tab-profile' }}>
            <IconChevronDown size={11} />
          </Menu>
        </span>
        {b.driving && !b.held && <span className="browser-driving" title={t('browserDriving')} aria-label={t('browserDriving')} data-note="driving" />}
        <button
          type="button" className={`icon-btn sm${b.held ? ' on' : ''}`} title={b.held ? t('browserGiveBack') : t('browserTake')} aria-pressed={b.held}
          data-action="browser-hold" disabled={!b.open} onClick={() => void api.BrowserHold(name, !b.held).catch(fail)}
        >
          <IconPointer size={15} />
        </button>
        <button
          type="button" className={`icon-btn sm${popped ? ' on' : ''}`} title={popped ? t('browserDock') : t('browserPopOut')} aria-label={popped ? t('browserDock') : t('browserPopOut')}
          aria-pressed={popped} data-action="browser-pop-out" disabled={!b.open}
          onClick={() => (popped ? void api.BrowserDock(name, b.active).catch(fail) : popOut())}
        >
          <IconLayers size={14} />
        </button>
        <button type="button" className="icon-btn sm" title={t('browserOutside')} aria-label={t('browserOutside')} data-action="browser-outside" disabled={!b.open} onClick={() => void api.BrowserOutside(name).catch(fail)}>
          <IconWindow size={14} />
        </button>
        <button type="button" className="icon-btn sm" title={t('browserClose')} aria-label={t('browserClose')} data-action="browser-close" disabled={b.tabs.length === 0} onClick={() => void api.BrowserClose(name).catch(fail)}>
          <IconPower size={14} />
        </button>
      </form>
      {b.held && (
        <div className="notice browser-note" data-note="held">
          <IconPointer size={13} />
          <span>{t('browserHeld')}</span>
          <span className="grow" />
          <button type="button" className="btn small" data-action="browser-give-back" onClick={() => void api.BrowserHold(name, false).catch(fail)}>{t('browserGiveBack')}</button>
        </div>
      )}
      {/* The question shows over its own tab; elsewhere the strip marks that tab. */}
      {b.ask && (b.ask.tab === b.active || b.tabs.length < 2) && <AskBar agent={name} ask={b.ask} />}
      {b.dialog && <DialogBar key={b.dialog.message + b.dialog.kind} agent={name} dialog={b.dialog} />}
      {b.problem && <div className="notice bad browser-note" data-note="problem"><IconAlert size={13} /> <span>{b.problem}</span></div>}
      <div ref={slot} className="browser-slot">
        {b.open && popped && (
          <div className="browser-empty browser-popped" data-note="popped">
            <IconLayers size={28} />
            <p>{inUse?.profile ? t('browserPoppedIn', { profile: inUse.profileName }) : t('browserPopped')}</p>
            <div className="panel-actions">
              <button type="button" className="btn small primary" data-action="browser-raise" onClick={() => void api.BrowserRaise(name, b.active).catch(fail)}>{t('browserRaise')}</button>
              <button type="button" className="btn small" data-action="browser-dock" onClick={() => void api.BrowserDock(name, b.active).catch(fail)}>{t('browserDock')}</button>
              <button type="button" className="btn small" data-action="browser-tile" onClick={() => void api.BrowserTile(name).catch(fail)}>
                <IconGrid size={13} /> {t('browserTile')}
              </button>
            </div>
            <small>{t('browserPoppedNote')}</small>
          </div>
        )}
        {!b.open && (
          <div className="browser-empty">
            <IconGlobe size={28} />
            {off ? <p>{t('browserIsOff')}</p> : (
              <>
                <p>{t('browserEmpty')}</p>
                <small>{t('browserEmptyNote')}</small>
              </>
            )}
          </div>
        )}
      </div>
    </div>
  );
}

/** The browser's tabs, when it has more than one: pick one, close one (or middle-click it). */
function TabStrip({ agent, tabs, active, asked }: { agent: string; tabs: BrowserTabInfo[]; active: number; asked: number }) {
  const t = useT();
  const pick = (id: number) => void api.BrowserSelectTab(agent, id).catch(fail);
  const close = (id: number) => void api.BrowserCloseTab(agent, id).catch(fail);
  return (
    <div className="browser-tabs" role="tablist" aria-label={t('browserTabs')}>
      {tabs.map((tab) => {
        const label = tab.title || hostOf(tab.url) || t('browserNewTab');
        // Its page, or the assistant about it, waits for the member.
        const asking = tab.asking || tab.id === asked;
        return (
          <div
            key={tab.id} className={`browser-tab${tab.id === active ? ' on' : ''}`} data-tab={tab.id}
            onAuxClick={(e) => { if (e.button === 1) { e.preventDefault(); close(tab.id); } }}
          >
            <button
              type="button" role="tab" aria-selected={tab.id === active} className="browser-tab-pick" data-action="browser-tab"
              title={[
                tab.title, tab.url, tab.profile ? t('browserTabProfile', { profile: tab.profileName }) : '', tab.popped ? t('browserPopped') : '', asking ? t('browserTabAsks') : '',
              ].filter(Boolean).join('\n')}
              onClick={() => pick(tab.id)}
            >
              {(asking || tab.loading) && <span className={`browser-tab-dot${asking ? ' asks' : ''}`} aria-label={asking ? t('browserTabAsks') : undefined} />}
              {tab.profile && <ProfileDot color={tab.color} />}
              <span className="browser-tab-title">{label}</span>
              {tab.popped && <IconLayers size={11} />}
            </button>
            <button type="button" className="browser-tab-close" title={t('browserCloseTab')} aria-label={t('browserCloseTab')} data-action="browser-close-tab" onClick={() => close(tab.id)}>
              <IconX size={11} />
            </button>
          </div>
        );
      })}
    </div>
  );
}

function hostOf(address: string): string {
  try {
    return new URL(address).hostname;
  } catch {
    return '';
  }
}

const whyKeys: Record<string, Key> = {
  'it submits a form': 'browserWhyForm',
  'Enter submits the form': 'browserWhyForm',
  'it looks like it sends, submits or changes something': 'browserWhySends',
  'Enter may send what was typed': 'browserWhyEnter',
};

/** What the assistant would do, until the member allows it or not. */
function AskBar({ agent, ask }: { agent: string; ask: BrowserAsk }) {
  const t = useT();
  const answer = (choice: 'once' | 'site' | 'always' | 'no') => void api.BrowserAnswer(agent, ask.id, choice).catch(fail);
  if (ask.kind === 'signin') {
    return (
      <div className="browser-ask" role="alertdialog" aria-label={t('browserAsksSignIn')} data-note="ask-signin">
        <div className="browser-ask-text">
          <span>{t('browserAsksSignIn')}</span>
          <code>{ask.login}</code>
          <small>{t('browserSignInWhere', { site: ask.site })}</small>
        </div>
        <div className="browser-ask-actions">
          <button type="button" className="btn small primary" data-action="browser-signin-once" onClick={() => answer('once')}>{t('browserAllowOnce')}</button>
          <button type="button" className="btn small" data-action="browser-signin-always" onClick={() => answer('always')}>{t('browserAllowAlways')}</button>
          <button type="button" className="btn small" data-action="browser-deny" onClick={() => answer('no')}>{t('browserDeny')}</button>
        </div>
      </div>
    );
  }
  const why = whyKeys[ask.why] ? t(whyKeys[ask.why]) : ask.why;
  return (
    <div className="browser-ask" role="alertdialog" aria-label={t('browserAsks')} data-note="ask">
      <div className="browser-ask-text">
        <span>{t('browserAsks')}</span>
        <code>{ask.action}</code>
        {why && <small>{why}{ask.site ? ` · ${ask.site}` : ''}</small>}
      </div>
      <div className="browser-ask-actions">
        <button type="button" className="btn small primary" data-action="browser-allow-once" onClick={() => answer('once')}>{t('browserAllowOnce')}</button>
        {ask.site && <button type="button" className="btn small" data-action="browser-allow-site" onClick={() => answer('site')}>{t('browserAllowSite', { site: ask.site })}</button>}
        <button type="button" className="btn small" data-action="browser-deny" onClick={() => answer('no')}>{t('browserDeny')}</button>
      </div>
    </div>
  );
}

/** What the page asks the member: a confirm, a prompt, or whether to leave it. */
function DialogBar({ agent, dialog }: { agent: string; dialog: BrowserDialog }) {
  const t = useT();
  const [text, setText] = useState(dialog.default);
  const answer = (accept: boolean) => void api.BrowserDialog(agent, accept, accept ? text : '').catch(fail);
  const leave = dialog.kind === 'leave';
  return (
    <div className="browser-ask page" role="alertdialog" aria-label={t('browserPageAsks')} data-note="dialog">
      <div className="browser-ask-text">
        <span>{t('browserPageAsks')}</span>
        <p>{leave ? t('browserLeave') : dialog.message}</p>
        {dialog.kind === 'prompt' && (
          <input
            value={text} onChange={(e) => setText(e.target.value)} spellCheck={false} data-field="browser-prompt" autoFocus
            onKeyDown={(e) => { if (e.key === 'Enter') { e.preventDefault(); answer(true); } }}
          />
        )}
      </div>
      <div className="browser-ask-actions">
        <button type="button" className="btn small primary" data-action="browser-dialog-ok" onClick={() => answer(true)}>{leave ? t('browserLeaveYes') : t('browserOk')}</button>
        <button type="button" className="btn small" data-action="browser-dialog-cancel" onClick={() => answer(false)}>{leave ? t('browserLeaveNo') : t('cancel')}</button>
      </div>
    </div>
  );
}
