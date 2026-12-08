// The Apps view: Spark apps, which run here, full-page, each in a frame of its
// own (apphost.ts). The list comes from the EFP Portal; the apps being made
// here (AppMake.tsx) are listed above it, and an author can also open an app
// from a folder of theirs to try it.

import { useRef } from 'react';
import { api, type AppCard as Card } from '../../api';
import { useAppHost } from '../../apphost';
import { tryDraft } from '../../trial';
import { closeApp, fail, loadApps, openDialog, reloadApp, runApp, runAppFolder, useStore, useT } from '../../store';
import type { Key } from '../../i18n';
import { IconChevron, IconFolder, IconGrid, IconMore, IconPlus, IconRefresh, IconShield } from '../../icons';
import { MakingSection } from './AppMake';
import { Menu, Problem, Spinner, useShown } from '../Common';
import { Header } from '../chat/Chat';

const open = (address: string) => void api.OpenExternal(address).catch(fail);

const connectorNames: Record<string, string> = {
  jira: 'Jira', confluence: 'Confluence', jenkins: 'Jenkins', nexus: 'Nexus', heet: 'HEET', splunk: 'Splunk', aws: 'AWS',
};

/** A permission as a card names it, in a word. */
function permissionShort(t: (key: Key) => string, permission: string) {
  if (permission === 'files') return t('appPermFilesShort');
  if (permission === 'device') return t('appPermDeviceShort');
  if (permission === 'model') return t('appPermModelShort');
  if (permission === 'browser') return t('appPermBrowserShort');
  if (permission === 'assistant') return t('appPermAssistantShort');
  return connectorNames[permission.slice('connector:'.length)] ?? permission;
}

/** A permission in the member's words. */
export function permissionText(t: (key: Key, vars?: Record<string, string>) => string, permission: string) {
  if (permission === 'files') return t('appPermFiles');
  if (permission === 'device') return t('appPermDevice');
  if (permission === 'model') return t('appPermModel');
  if (permission === 'browser') return t('appPermBrowser');
  if (permission === 'assistant') return t('appPermAssistant');
  // The AWS connector is held to what reads (internal/apps/aws.go).
  if (permission === 'connector:aws') return t('appPermAWS');
  if (permission.startsWith('connector:')) {
    const id = permission.slice('connector:'.length);
    return t('appPermConnector', { name: connectorNames[id] ?? id });
  }
  return permission;
}

function AppIcon({ app, size = 18 }: { app: Card; size?: number }) {
  const icon = useStore((s) => s.icons[`${app.id}@${app.version}`]);
  if (icon) return <img className="app-icon" src={icon} alt="" width={size + 18} height={size + 18} />;
  return <span className="panel-icon">{app.local ? <IconFolder size={size} /> : <IconGrid size={size} />}</span>;
}

export function AppsPane() {
  const t = useT();
  const apps = useStore((s) => s.apps);
  const picked = useStore((s) => s.app);
  const running = useStore((s) => s.running);
  const making = useStore((s) => s.making);
  const tried = useStore((s) => s.trial?.folder ?? '');
  const list = apps.data?.apps ?? [];
  const mine = list.filter((a) => a.mine);
  const shared = list.filter((a) => !a.mine);
  const row = (a: Card) => (
    <div
      key={a.id} className={`nav-row${picked === a.id ? ' open' : ''}`} data-app={a.id}
      onClick={() => { if (running?.app.id !== a.id) void runApp(a); }}
    >
      <span className={`dot ${running?.app.id === a.id ? 'ready' : 'stopped'}`} />
      <span className="agent-name" title={a.name}>{a.name}</span>
    </div>
  );
  return (
    <aside className="pane">
      <div className="pane-head">
        <span className="pane-title">{t('apps')}</span>
        <span className="grow" />
        {apps.data?.enabled && (
          <button type="button" className="icon-btn sm" title={t('appNew')} data-action="app-new-pane" onClick={() => openDialog({ kind: 'app-new' })}>
            <IconPlus size={14} />
          </button>
        )}
        <button type="button" className="icon-btn sm" title={t('refresh')} disabled={apps.loading} onClick={() => void loadApps()}>
          <IconRefresh size={14} />
        </button>
      </div>
      <div className="side-scroll">
        {making.length > 0 && <div className="side-label"><span>{t('appsMaking')}</span></div>}
        {making.map((d) => {
          const shown = tried === d.folder;
          return (
            <div
              key={d.id} className={`nav-row${shown ? ' open' : ''}`} data-draft={d.id} title={d.problem || d.path}
              onClick={() => { if (!d.problem) void tryDraft(d.agent, d.folder, d.path); }}
            >
              <span className={`dot ${shown ? 'ready' : d.problem ? 'error' : 'stopped'}`} />
              <span className="agent-name">{d.name}</span>
            </div>
          );
        })}
        {running?.app.local && (
          <>
            <div className="side-label"><span>{t('appFromFolder')}</span></div>
            {row(running.app)}
          </>
        )}
        {mine.length > 0 && <div className="side-label"><span>{t('appsMine')}</span></div>}
        {mine.map(row)}
        {shared.length > 0 && <div className="side-label"><span>{t('appsShared')}</span></div>}
        {shared.map(row)}
        {apps.data && list.length === 0 && making.length === 0 && <div className="session-empty flat">{t(apps.data.enabled ? 'appsNone' : 'appsOff')}</div>}
      </div>
    </aside>
  );
}

/** The list of apps; nothing while one is open, which AppHost shows. */
export function AppsView() {
  const running = useStore((s) => s.running);
  return running ? null : <AppsList />;
}

/**
 * The open app, full-page. It stays on the page, hidden, while another view
 * is open, so that going back finds it as it was and its calls go on.
 */
export function AppHost() {
  const running = useStore((s) => s.running);
  const shown = useStore((s) => s.view === 'apps');
  if (!running) return null;
  return (
    <div className="app-host" hidden={!shown}>
      <AppFrame key={running.session} />
    </div>
  );
}

function AppsList() {
  const t = useT();
  const apps = useStore((s) => s.apps);
  const picked = useStore((s) => s.app);
  const opening = useStore((s) => s.opening);
  const making = useStore((s) => s.making);
  const list = apps.data?.apps ?? [];
  const mine = list.filter((a) => a.mine);
  const shared = list.filter((a) => !a.mine);
  const center = apps.data?.page ?? '';
  return (
    <>
      <Header title={t('apps')} />
      <div className="page">
        <div className="page-inner wide">
          {apps.error && <Problem text={apps.error} retry={() => void loadApps()} />}
          {!apps.data && apps.loading && <Spinner />}
          {apps.data && !apps.data.enabled && <div className="notice">{t('appsOff')}</div>}
          {apps.data?.enabled && list.length === 0 && making.length === 0 && <div className="notice">{t('appsNone')}</div>}
          {apps.data?.enabled && (
            <div className="page-bar">
              <span className="grow" />
              <button type="button" className="btn small primary" data-action="app-new" onClick={() => openDialog({ kind: 'app-new' })}>
                <IconPlus size={14} /> {t('appNew')}
              </button>
            </div>
          )}
          <MakingSection />
          {mine.length > 0 && <h2 className="page-section">{t('appsMine')}</h2>}
          {mine.length > 0 && <div className="cards">{mine.map((a) => <AppCard key={a.id} app={a} picked={a.id === picked} busy={opening === a.id} />)}</div>}
          {shared.length > 0 && <h2 className="page-section">{t('appsShared')}</h2>}
          {shared.length > 0 && <div className="cards">{shared.map((a) => <AppCard key={a.id} app={a} picked={a.id === picked} busy={opening === a.id} />)}</div>}
          <p className="page-note">
            <span>{t('appsNote')}</span>
            {apps.data?.enabled && center && (
              <button type="button" className="link-btn" data-action="app-center" onClick={() => open(center)}>{t('appsOpenCenter')}</button>
            )}
            <button type="button" className="link-btn" data-action="app-folder" disabled={opening !== ''} onClick={() => void runAppFolder()}>
              {t('appFromFolderOpen')}
            </button>
          </p>
        </div>
      </div>
    </>
  );
}

function AppCard({ app, picked, busy }: { app: Card; picked: boolean; busy: boolean }) {
  const t = useT();
  const ref = useShown(picked);
  return (
    <section
      ref={ref} className={`card${picked ? ' picked' : ''}`} data-panel={`app:${app.id}`}
      onClick={() => void runApp(app)}
    >
      <div className="panel-head">
        <AppIcon app={app} />
        <div className="panel-title">
          <h1 title={app.name}>{app.name}</h1>
          <div className="panel-sub">
            {!app.mine && <span className="tag">{t('appShared')}</span>}
            {app.permissions.length > 0 && (
              <span className="app-asks" title={app.permissions.map((p) => permissionText(t, p)).join('\n')}>
                <IconShield size={12} /> {app.permissions.map((p) => permissionShort(t, p)).join(' · ')}
              </span>
            )}
          </div>
        </div>
      </div>
      <p className={`card-text${app.description ? '' : ' none'}`}>{app.description || t('appNoDescription')}</p>
      <div className="card-foot">
        <span className="card-owner">{app.mine ? t('you') : app.owner}</span>
        <span className="grow" />
        {app.mine && !app.local ? (
          <button
            type="button" className="link-btn" data-action="app-manage"
            onClick={(e) => { e.stopPropagation(); openDialog({ kind: 'app-manage', id: app.id, name: app.name }); }}
          >
            {t('appManage')}
          </button>
        ) : app.page ? (
          <button type="button" className="link-btn" onClick={(e) => { e.stopPropagation(); open(app.page); }}>{t('openOnPortal')}</button>
        ) : null}
        <button
          type="button" className="btn small primary" data-action="app-open" disabled={busy}
          onClick={(e) => { e.stopPropagation(); void runApp(app); }}
        >
          {busy ? <Spinner /> : null} {t('appOpen')}
        </button>
      </div>
    </section>
  );
}

/** The open app: a bar of Spark's own, and the app's frame below it. */
function AppFrame() {
  const t = useT();
  const running = useStore((s) => s.running)!;
  const frame = useRef<HTMLIFrameElement>(null);
  useAppHost(frame, running);
  const app = running.app;
  const items = [
    { label: t('appReload'), onSelect: () => reloadApp() },
    { label: t('appGrants'), onSelect: () => openDialog({ kind: 'app-grants', app }) },
    ...(app.mine && !app.local ? [{ label: t('appManage'), onSelect: () => openDialog({ kind: 'app-manage', id: app.id, name: app.name }) }] : []),
    ...(app.page ? [{ label: t('openOnPortal'), onSelect: () => open(app.page) }] : []),
    { label: t('appClose'), onSelect: () => closeApp() },
  ];
  return (
    <>
      <header className="topbar app-bar">
        <button type="button" className="icon-btn app-back" title={t('appClose')} data-action="app-close" onClick={() => closeApp()}>
          <IconChevron />
        </button>
        <AppIcon app={app} size={12} />
        <div className="topbar-title" title={app.name}>{app.name}</div>
        <span className="app-owner">{app.local ? t('appFromFolder') : app.mine ? t('you') : app.owner}</span>
        <span className="grow" />
        <Menu items={items} className="icon-btn" title={t('appMenu')} align="right">
          <IconMore />
        </Menu>
      </header>
      <div className="app-stage">
        {/* No allow-same-origin: the app's pages have no origin, and reach nothing of Spark's. */}
        <iframe
          ref={frame} className="app-frame" title={app.name} src={running.url}
          sandbox="allow-scripts allow-forms" referrerPolicy="no-referrer"
        />
      </div>
    </>
  );
}
