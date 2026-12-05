// The Apps and Tasks views: what a member who signed in to the EFP Portal has
// there. Both are a look at the Portal, not a second place to manage it: an
// app opens in the browser, and a task is started, followed and cancelled on
// the Portal's own page.

import { useEffect } from 'react';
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
  const shown = list.find((a) => a.id === picked) ?? list[0];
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

export function AppsView() {
  const t = useT();
  const apps = useStore((s) => s.apps);
  const picked = useStore((s) => s.app);
  const list = apps.data?.apps ?? [];
  const app = list.find((a) => a.id === picked) ?? list[0];
  const center = apps.data?.page ?? '';
  return (
    <>
      <Header title={t('apps')} />
      <div className="page">
        <div className="page-inner">
          {apps.error && <Problem text={apps.error} retry={() => void loadApps()} />}
          {!apps.data && apps.loading && <Spinner />}
          {apps.data && !apps.data.enabled && <div className="notice">{t('appsOff')}</div>}
          {apps.data?.enabled && list.length === 0 && <div className="notice">{t('appsNone')}</div>}
          {app && <AppPanel app={app} />}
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

function AppPanel({ app }: { app: PortalApp }) {
  const t = useT();
  return (
    <section className="panel" data-panel={`app:${app.id}`}>
      <div className="panel-head">
        <span className="panel-icon"><IconGrid size={18} /></span>
        <div className="panel-title">
          <h1>{app.name}</h1>
          <div className="panel-sub">
            <span className={`dot ${app.ready ? 'ready' : 'stopped'}`} />
            <span>{t(app.ready ? 'appReady' : 'appNotReady')}</span>
            {!app.mine && <span className="tag">{t('appShared')}</span>}
          </div>
        </div>
      </div>
      {app.description && <p className="panel-text">{app.description}</p>}
      <div className="panel-actions">
        <button type="button" className="btn primary" data-action="app-open" disabled={!app.ready || !app.url} onClick={() => open(app.url)}>{t('appOpen')}</button>
        {app.page && <button type="button" className="link-btn" onClick={() => open(app.page)}>{t('openOnPortal')}</button>}
      </div>
      <dl className="facts">
        <dt>{t('factOwner')}</dt><dd>{app.mine ? t('you') : app.owner}</dd>
        <dt>{t('factRunsOn')}</dt><dd>{t('factRunsOnPortal')}</dd>
      </dl>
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
  const shown = list.find((x) => x.id === picked) ?? list[0];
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

export function TasksView() {
  const t = useT();
  const tasks = useStore((s) => s.tasks);
  const picked = useStore((s) => s.task);
  const list = tasks.data?.tasks ?? [];
  const task = list.find((x) => x.id === picked) ?? list[0];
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
        <div className="page-inner">
          {tasks.error && <Problem text={tasks.error} retry={() => void loadTasks()} />}
          {!tasks.data && tasks.loading && <Spinner />}
          {tasks.data && list.length === 0 && <div className="notice">{t('tasksNone')}</div>}
          {task && <TaskPanel task={task} />}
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

function TaskPanel({ task }: { task: PortalTask }) {
  const t = useT();
  const lang = useStore((s) => s.lang);
  const known = taskStates[task.status];
  const state = known ? t(known.label) : task.status;
  const when = (text: string) => {
    const at = new Date(text);
    return Number.isNaN(at.getTime()) ? text : at.toLocaleString(lang, { dateStyle: 'medium', timeStyle: 'short' });
  };
  return (
    <section className="panel" data-panel={`task:${task.id}`} data-state={task.status}>
      <div className="panel-head">
        <span className="panel-icon"><IconList size={18} /></span>
        <div className="panel-title">
          <h1>{task.title}</h1>
          <div className="panel-sub">
            <span className={`dot ${taskDot(task.status)}`} />
            <span>{state}</span>
          </div>
        </div>
      </div>
      <div className="panel-actions">
        <button type="button" className="btn primary" data-action="task-open" disabled={!task.page} onClick={() => open(task.page)}>{t('openOnPortal')}</button>
      </div>
      <dl className="facts">
        {task.assistant && (<><dt>{t('factAssistant')}</dt><dd>{task.assistant}</dd></>)}
        {task.created && (<><dt>{t('factCreated')}</dt><dd>{when(task.created)}</dd></>)}
        {task.updated && (<><dt>{t('factUpdated')}</dt><dd>{when(task.updated)}</dd></>)}
        <dt>{t('factRunsOn')}</dt><dd>{t('factRunsOnPortal')}</dd>
      </dl>
    </section>
  );
}
