// The Apps and Tasks views: what a member who signed in to the EFP Portal has
// there. Both are a look at the Portal, not a second place to manage it: an
// app opens in the browser, and a task is started, followed and cancelled on
// the Portal's own page.

import { useEffect, useRef } from 'react';
import { api, type PortalApp, type PortalTask } from '../api';
import { fail, loadApps, loadTasks, openApp, openTask, useStore, useT } from '../store';
import type { Key } from '../i18n';
import { IconAlert, IconGrid, IconList, IconRefresh } from '../icons';
import { Spinner } from './Common';
import { Header } from './Chat';

const open = (address: string) => void api.OpenExternal(address).catch(fail);

function Problem({ text, retry }: { text: string; retry: () => void }) {
  const t = useT();
  return (
    <div className="callout error selectable page-callout">
      <IconAlert size={16} />
      <div>
        {text}
        <div className="callout-note"><button type="button" className="link-btn" onClick={retry}>{t('retry')}</button></div>
      </div>
    </div>
  );
}

// --- apps ---

export function AppsPane() {
  const t = useT();
  const apps = useStore((s) => s.apps);
  const picked = useStore((s) => s.app);
  const list = apps.data?.apps ?? [];
  const shown = list.find((a) => a.id === picked);
  const mine = list.filter((a) => a.mine);
  const shared = list.filter((a) => !a.mine);
  const row = (a: PortalApp) => (
    <div key={a.id} className={`nav-row${shown?.id === a.id ? ' open' : ''}`} data-app={a.id} onClick={() => openApp(a.id)}>
      <span className={`dot ${a.ready ? 'ready' : 'stopped'}`} />
      <span className="agent-name" title={a.name}>{a.name}</span>
    </div>
  );
  return (
    <aside className="pane">
      <div className="pane-head">
        <span className="pane-title">{t('apps')}</span>
        <span className="grow" />
        <button type="button" className="icon-btn sm" title={t('refresh')} disabled={apps.loading} onClick={() => void loadApps()}>
          <IconRefresh size={14} />
        </button>
      </div>
      <div className="side-scroll">
        {mine.length > 0 && <div className="side-label"><span>{t('appsMine')}</span></div>}
        {mine.map(row)}
        {shared.length > 0 && <div className="side-label"><span>{t('appsShared')}</span></div>}
        {shared.map(row)}
        {apps.data && list.length === 0 && <div className="session-empty flat">{t(apps.data.enabled ? 'appsNone' : 'appsOff')}</div>}
      </div>
    </aside>
  );
}

/** Brings what was picked in the list into view on the page. */
function useShown(picked: boolean) {
  const ref = useRef<HTMLElement>(null);
  useEffect(() => {
    if (picked) ref.current?.scrollIntoView({ block: 'nearest', behavior: 'smooth' });
  }, [picked]);
  return ref;
}

/** The member's apps, and those shared with them, as cards to open. */
export function AppsView() {
  const t = useT();
  const apps = useStore((s) => s.apps);
  const picked = useStore((s) => s.app);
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
          {apps.data?.enabled && list.length === 0 && <div className="notice">{t('appsNone')}</div>}
          {mine.length > 0 && <h2 className="page-section">{t('appsMine')}</h2>}
          {mine.length > 0 && <div className="cards">{mine.map((a) => <AppCard key={a.id} app={a} picked={a.id === picked} />)}</div>}
          {shared.length > 0 && <h2 className="page-section">{t('appsShared')}</h2>}
          {shared.length > 0 && <div className="cards">{shared.map((a) => <AppCard key={a.id} app={a} picked={a.id === picked} />)}</div>}
          {apps.data?.enabled && (
            <p className="page-note">
              <span>{t('appsNote')}</span>
              {center && <button type="button" className="link-btn" data-action="app-center" onClick={() => open(center)}>{t('appsOpenCenter')}</button>}
            </p>
          )}
        </div>
      </div>
    </>
  );
}

function AppCard({ app, picked }: { app: PortalApp; picked: boolean }) {
  const t = useT();
  const ref = useShown(picked);
  return (
    <section
      ref={ref} className={`card${picked ? ' picked' : ''}`} data-panel={`app:${app.id}`}
      onClick={() => openApp(app.id)}
    >
      <div className="panel-head">
        <span className="panel-icon"><IconGrid size={18} /></span>
        <div className="panel-title">
          <h1 title={app.name}>{app.name}</h1>
          <div className="panel-sub">
            <span className={`dot ${app.ready ? 'ready' : 'stopped'}`} />
            <span>{t(app.ready ? 'appReady' : 'appNotReady')}</span>
            {!app.mine && <span className="tag">{t('appShared')}</span>}
          </div>
        </div>
      </div>
      <p className={`card-text${app.description ? '' : ' none'}`}>{app.description || t('appNoDescription')}</p>
      <div className="card-foot">
        <span className="card-owner">{app.mine ? t('you') : app.owner}</span>
        <span className="grow" />
        {app.page && (
          <button type="button" className="link-btn" onClick={(e) => { e.stopPropagation(); open(app.page); }}>{t('openOnPortal')}</button>
        )}
        <button
          type="button" className="btn small primary" data-action="app-open" disabled={!app.ready || !app.url}
          onClick={(e) => { e.stopPropagation(); open(app.url); }}
        >
          {t('appOpen')}
        </button>
      </div>
    </section>
  );
}

// --- tasks ---

/** How a task's state reads, and the dot it gets. A state this version does not know is shown as the Portal names it. */
const taskStates: Record<string, { label: Key; dot: string }> = {
  queued: { label: 'taskQueued', dot: 'starting still' },
  running: { label: 'taskRunning', dot: 'starting' },
  done: { label: 'taskDone', dot: 'ready' },
  failed: { label: 'taskFailed', dot: 'error' },
  blocked: { label: 'taskBlocked', dot: 'error' },
  stale: { label: 'taskStale', dot: 'error' },
  cancelled: { label: 'taskCancelled', dot: 'stopped' },
  pending_restart: { label: 'taskPendingRestart', dot: 'starting still' },
  cancel_failed: { label: 'taskCancelFailed', dot: 'error' },
};

const taskDot = (status: string) => taskStates[status]?.dot ?? 'stopped';

export function TasksPane() {
  const t = useT();
  const tasks = useStore((s) => s.tasks);
  const picked = useStore((s) => s.task);
  const list = tasks.data?.tasks ?? [];
  const shown = list.find((x) => x.id === picked);
  return (
    <aside className="pane">
      <div className="pane-head">
        <span className="pane-title">{t('tasks')}</span>
        <span className="grow" />
        <button type="button" className="icon-btn sm" title={t('refresh')} disabled={tasks.loading} onClick={() => void loadTasks()}>
          <IconRefresh size={14} />
        </button>
      </div>
      <div className="side-scroll padded">
        {list.map((task) => (
          <div key={task.id} className={`nav-row${shown?.id === task.id ? ' open' : ''}`} data-task={task.id} onClick={() => openTask(task.id)}>
            <span className={`dot ${taskDot(task.status)}`} />
            <span className="agent-name" title={task.title}>{task.title}</span>
          </div>
        ))}
        {tasks.data && list.length === 0 && <div className="session-empty flat">{t('tasksNone')}</div>}
      </div>
    </aside>
  );
}

/** The member's tasks on the Portal, one to a row, newest first as the Portal lists them. */
export function TasksView() {
  const t = useT();
  const tasks = useStore((s) => s.tasks);
  const picked = useStore((s) => s.task);
  const list = tasks.data?.tasks ?? [];
  const all = tasks.data?.page ?? '';

  // A task moves on by itself: the list is read again while it is looked at.
  useEffect(() => {
    const timer = setInterval(() => void loadTasks(), 20000);
    return () => clearInterval(timer);
  }, []);

  return (
    <>
      <Header title={t('tasks')} />
      <div className="page">
        <div className="page-inner wide">
          {tasks.error && <Problem text={tasks.error} retry={() => void loadTasks()} />}
          {!tasks.data && tasks.loading && <Spinner />}
          {tasks.data && list.length === 0 && <div className="notice">{t('tasksNone')}</div>}
          {list.length > 0 && <div className="rows">{list.map((x) => <TaskRow key={x.id} task={x} picked={x.id === picked} />)}</div>}
          {tasks.data && (
            <p className="page-note">
              <span>{t('tasksNote')}</span>
              {all && <button type="button" className="link-btn" data-action="task-list" onClick={() => open(all)}>{t('tasksOpenAll')}</button>}
            </p>
          )}
        </div>
      </div>
    </>
  );
}

function TaskRow({ task, picked }: { task: PortalTask; picked: boolean }) {
  const t = useT();
  const lang = useStore((s) => s.lang);
  const ref = useShown(picked);
  const known = taskStates[task.status];
  const state = known ? t(known.label) : task.status;
  const when = (text: string) => {
    const at = new Date(text);
    return Number.isNaN(at.getTime()) ? text : at.toLocaleString(lang, { dateStyle: 'medium', timeStyle: 'short' });
  };
  const changed = task.updated || task.created;
  return (
    <section
      ref={ref} className={`row-item${picked ? ' picked' : ''}`} data-panel={`task:${task.id}`} data-state={task.status}
      onClick={() => openTask(task.id)}
    >
      <span className="panel-icon"><IconList size={16} /></span>
      <div className="row-main">
        <h1 title={task.title}>{task.title}</h1>
        <div className="panel-sub">
          <span className={`dot ${taskDot(task.status)}`} />
          <span>{state}</span>
          {task.assistant && <span className="row-fact">{task.assistant}</span>}
          {changed && <span className="row-fact" title={t(task.updated ? 'factUpdated' : 'factCreated')}>{when(changed)}</span>}
        </div>
      </div>
      <button
        type="button" className="btn small" data-action="task-open" disabled={!task.page}
        onClick={(e) => { e.stopPropagation(); open(task.page); }}
      >
        {t('openOnPortal')}
      </button>
    </section>
  );
}
