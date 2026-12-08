// The Mobile tab beside a conversation (store/mobile.ts): start a recording
// on a BrowserStack device or on a phone, emulator or simulator of this
// computer, use the app through the Appium Inspector Spark carries, save what
// was done as a recording in the assistant's project, compile it into a
// script, and replay either on the device. The tab stays drawn while another
// is shown, so the Inspector keeps its place.

import { useEffect, useRef, useState } from 'react';
import {
  api, type AgentView, type MobileApp, type MobileDevice, type MobileItem, type MobilePlatform, type MobileProvider, type MobileStatus,
} from '../../api';
import {
  compileRecording, compiledMessage, extendRecording, finishRecording, loadMobileLibrary, MOBILE_NAME, mobileCall, mobileText, openConnector,
  recordingMessage, replayMessage, resumeRecording, saveAgain, saveRecording, setView, showPreview, startRecording, startReplay, stopReplay,
  tellAssistant, useStore, useT, type MobileRun, type MobileSaved,
} from '../../store';
import type { Key } from '../../i18n';
import { IconAlert, IconChat, IconFile, IconPhone, IconPlay, IconRefresh, IconStop } from '../../icons';
import { Spinner } from '../Common';

const PROVIDER_KEY = 'spark.mobile.provider';

/**
 * Whether the Mobile tab is offered: in the main window (the Inspector is
 * served to it), while a connector with mobile-auto is switched on.
 */
export function useMobileOn(): boolean {
  return useStore((s) => !s.single && s.tools?.signedIn === true && s.tools.connectors.some((c) => c.on && c.tools.some((x) => x.name === 'mobile-auto')));
}

/** What Spark says of the BrowserStack connector, asked again when the connectors change. */
function useMobileStatus(): MobileStatus | null {
  const tools = useStore((s) => s.tools);
  const [status, setStatus] = useState<MobileStatus | null>(null);
  useEffect(() => {
    let live = true;
    api.MobileStatus().then((s) => live && setStatus(s)).catch(() => live && setStatus({ connector: 'none', account: false, localDevices: false, inspector: false, os: '' }));
    return () => {
      live = false;
    };
  }, [tools]);
  return status;
}

export function MobileTab({ agent, shown }: { agent: AgentView; shown: boolean }) {
  const status = useMobileStatus();
  const run = useStore((s) => s.mobile[agent.name]);
  useEffect(() => {
    void resumeRecording(agent.name);
    void loadMobileLibrary(agent.name);
  }, [agent.name]);
  const ready = status?.connector === 'ready' && (status.account || status.localDevices);
  return (
    <div className={`mobile-tab${shown ? '' : ' hidden'}`} data-mobile={run ? run.recording.status : ready ? 'start' : 'not-ready'}>
      {run && <Recording agent={agent.name} run={run} status={status} />}
      {!run && !status && <div className="panel-note"><Spinner /></div>}
      {!run && status && !ready && <NotReady status={status} />}
      {!run && status && ready && <Start agent={agent.name} status={status} />}
    </div>
  );
}

function NotReady({ status }: { status: MobileStatus }) {
  const t = useT();
  const words: Record<string, Key> = {
    signed_out: 'mobileSignIn', none: 'mobileNoConnector', downloading: 'mobileDownloading', ready: 'mobileNeedsSetup', failed: 'mobileConnectorFailed',
  };
  const go = () => {
    setView('connectors');
    openConnector(status.connector === 'signed_out' ? 'portal' : 'tool:browserstack');
  };
  return (
    <div className="mobile-cover">
      <IconPhone size={26} />
      <p>{t(words[status.connector] ?? 'mobileSwitchOn')}</p>
      {status.connector === 'downloading' && <Spinner />}
      {status.connector !== 'none' && status.connector !== 'downloading' && (
        <button type="button" className="btn small" data-action="mobile-connector" onClick={go}>{t('mobileOpenConnector')}</button>
      )}
    </div>
  );
}

/** Whether a device can be used now: adb's own word for one that cannot. */
const usable = (d: MobileDevice) => d.usable ?? !['unauthorized', 'offline', 'no permissions'].includes(d.state ?? '');

function deviceLabel(d: MobileDevice, t: ReturnType<typeof useT>) {
  const os = d.os_version ? ` · ${d.os === 'ios' ? 'iOS' : 'Android'} ${d.os_version}` : '';
  const kind = d.kind === 'emulator' ? t('mobileKindEmulator') : d.kind === 'simulator' ? t('mobileKindSimulator') : '';
  const state = !usable(d) ? ` (${d.state === 'unauthorized' ? t('mobileUnauthorized') : d.state})` : '';
  return `${d.device}${os}${kind ? ` · ${kind}` : ''}${state}`;
}

const fileName = (path: string) => path.split(/[\\/]/).pop() ?? path;

/** The start of a recording: where, which platform and device, and the app on it. */
function Start({ agent, status }: { agent: string; status: MobileStatus }) {
  const t = useT();
  const both = status.account && status.localDevices;
  const [picked, setPicked] = useState<MobileProvider>(() => {
    const kept = localStorage.getItem(PROVIDER_KEY);
    return kept === 'local' || kept === 'browserstack' ? kept : status.localDevices ? 'local' : 'browserstack';
  });
  const where: MobileProvider = picked === 'local' && !status.localDevices ? 'browserstack' : picked === 'browserstack' && !status.account ? 'local' : picked;
  const iosHere = where === 'browserstack' || status.os === 'darwin';
  const [platform, setPlatform] = useState<MobilePlatform>('android');
  const os: MobilePlatform = platform === 'ios' && !iosHere ? 'android' : platform;
  const [devices, setDevices] = useState<{ list: MobileDevice[]; warnings: string[]; loading: boolean; error: string }>({ list: [], warnings: [], loading: true, error: '' });
  const [device, setDevice] = useState('');
  const [apps, setApps] = useState<{ list: MobileApp[]; loading: boolean; error: string }>({ list: [], loading: false, error: '' });
  const [app, setApp] = useState('');
  const [build, setBuild] = useState('');
  const [appId, setAppId] = useState('');
  const [installed, setInstalled] = useState(false);
  const [name, setName] = useState('');
  const [busy, setBusy] = useState('');
  const [error, setError] = useState('');

  // Each list asked for is numbered: one that answers after another was asked
  // for (the member changed where or the platform meanwhile) is dropped.
  const asked = useRef(0);
  const loadDevices = async () => {
    const n = ++asked.current;
    setDevices((d) => ({ ...d, loading: true, error: '' }));
    try {
      const data = await mobileCall<{ devices?: MobileDevice[]; warnings?: string[] }>(agent, 'devices.list', { platform: os, provider: where });
      if (n !== asked.current) return;
      const list = data.devices ?? [];
      setDevices({ list, warnings: data.warnings ?? [], loading: false, error: '' });
      setDevice((now) => {
        const value = (d: MobileDevice) => (where === 'local' ? d.id ?? d.device : d.device);
        if (list.some((d) => value(d) === now)) return now;
        if (where === 'browserstack') return '';
        const first = list.find(usable);
        return first ? value(first) : '';
      });
    } catch (e) {
      if (n === asked.current) setDevices({ list: [], warnings: [], loading: false, error: mobileText(e) });
    }
  };
  useEffect(() => {
    void loadDevices();
  }, [where, os]);

  const loadApps = async () => {
    setApps((a) => ({ ...a, loading: true, error: '' }));
    try {
      const data = await mobileCall<{ apps?: MobileApp[] }>(agent, 'apps.list');
      setApps({ list: data.apps ?? [], loading: false, error: '' });
    } catch (e) {
      setApps({ list: [], loading: false, error: mobileText(e) });
    }
  };
  useEffect(() => {
    if (where === 'browserstack') void loadApps();
  }, [where]);
  const builds = apps.list.filter((a) => !a.platform || a.platform === os);
  useEffect(() => {
    if (where === 'browserstack' && !builds.some((a) => a.app_url === app)) setApp(builds[0]?.app_url ?? '');
  }, [where, os, apps.list]);

  const pick = async () => {
    setError('');
    setBusy('pick');
    try {
      const path = await api.MobilePickBuild(os, where);
      if (!path) return;
      if (where === 'local') {
        setBuild(path);
        setInstalled(false);
        return;
      }
      // A build for BrowserStack goes to the member's app library first.
      setBusy('upload');
      const data = await mobileCall<{ app?: MobileApp }>(agent, 'apps.upload', { path });
      if (data.app) {
        setApps((a) => ({ ...a, list: [data.app!, ...a.list.filter((x) => x.app_url !== data.app!.app_url)] }));
        setApp(data.app.app_url);
      }
    } catch (e) {
      setError(mobileText(e));
    } finally {
      setBusy('');
    }
  };

  const start = async () => {
    setError('');
    const segment = name.trim();
    if (segment && !MOBILE_NAME.test(segment)) return setError(t('mobileBadName'));
    const params: Record<string, unknown> = { provider: where, platform: os };
    if (segment) params.segment = segment;
    if (device) params.device = device;
    if (where === 'local') {
      if (!device) return setError(t('mobileNeedDevice'));
      if (installed) {
        if (!appId.trim()) return setError(t('mobileNeedAppId'));
        params.app_id = appId.trim();
      } else {
        if (!build) return setError(t('mobileNeedBuild'));
        params.app = build;
      }
    } else {
      if (!app) return setError(t('mobileNeedApp'));
      params.app = app;
    }
    setBusy('start');
    try {
      localStorage.setItem(PROVIDER_KEY, where);
      await startRecording(agent, params);
    } catch (e) {
      setError(mobileText(e));
    } finally {
      setBusy('');
    }
  };

  const deviceValue = (d: MobileDevice) => (where === 'local' ? d.id ?? d.device : d.device);
  return (
    <div className="mobile-scroll">
      <div className="mobile-form">
        <p className="mobile-lead">{t('mobileIntro')}</p>
        {both && (
          <div className="field">
            <span>{t('mobileWhere')}</span>
            <div className="segmented" role="radiogroup" aria-label={t('mobileWhere')}>
              {(['local', 'browserstack'] as const).map((p) => (
                <button key={p} type="button" role="radio" aria-checked={where === p} className={where === p ? 'on' : ''} data-provider={p} onClick={() => setPicked(p)}>
                  {t(p === 'local' ? 'mobileWhereLocal' : 'mobileWhereBrowserStack')}
                </button>
              ))}
            </div>
          </div>
        )}
        <div className="field">
          <span>{t('mobilePlatform')}</span>
          <div className="segmented" role="radiogroup" aria-label={t('mobilePlatform')}>
            {(['android', 'ios'] as const).map((p) => (
              <button
                key={p} type="button" role="radio" aria-checked={os === p} className={os === p ? 'on' : ''} data-platform={p}
                disabled={p === 'ios' && !iosHere} onClick={() => setPlatform(p)}
              >
                {p === 'ios' ? 'iOS' : 'Android'}
              </button>
            ))}
          </div>
          {!iosHere && <small>{t('mobileIosNeedsMac')}</small>}
        </div>
        <label className="field">
          <span className="mobile-field-head">
            {t('mobileDevice')}
            <button type="button" className="icon-btn sm" title={t('refresh')} aria-label={t('refresh')} disabled={devices.loading} onClick={() => void loadDevices()}>
              <IconRefresh size={13} />
            </button>
          </span>
          <select value={device} data-field="device" disabled={devices.loading} onChange={(e) => setDevice(e.target.value)}>
            {where === 'browserstack' && <option value="">{t('mobileAnyPhone')}</option>}
            {where === 'local' && !devices.list.some(usable) && <option value="">{devices.loading ? t('mobileLooking') : t('mobileNoDevice')}</option>}
            {devices.list.map((d) => (
              <option key={deviceValue(d)} value={deviceValue(d)} disabled={!usable(d)}>{deviceLabel(d, t)}</option>
            ))}
          </select>
          {devices.error && <small className="bad">{devices.error}</small>}
          {where === 'local' && !devices.loading && !devices.error && devices.list.length === 0 && (
            <small>{t(os === 'ios' ? 'mobileNoDeviceIos' : 'mobileNoDeviceAndroid')}</small>
          )}
          {devices.list.some((d) => d.state === 'unauthorized') && <small>{t('mobileAllowDebugging')}</small>}
          {devices.warnings.map((w) => <small key={w}>{w}</small>)}
        </label>
        {where === 'local' ? (
          <div className="field">
            <span>{t('mobileApp')}</span>
            <div className="segmented" role="radiogroup" aria-label={t('mobileApp')}>
              <button type="button" role="radio" aria-checked={!installed} className={installed ? '' : 'on'} onClick={() => setInstalled(false)}>{t('mobileAppBuild')}</button>
              <button type="button" role="radio" aria-checked={installed} className={installed ? 'on' : ''} onClick={() => setInstalled(true)}>{t('mobileAppInstalled')}</button>
            </div>
            {installed ? (
              <input
                className="mobile-app-id" value={appId} data-field="app-id" spellCheck={false}
                placeholder={os === 'ios' ? 'com.example.app' : 'com.example.app'} onChange={(e) => setAppId(e.target.value)}
              />
            ) : (
              <div className="mobile-build">
                <button type="button" className="btn small" data-action="mobile-pick" disabled={busy !== ''} onClick={() => void pick()}>{t('mobilePickBuild')}</button>
                <span className="mobile-build-name" title={build}>{build ? fileName(build) : t('mobileNoBuild')}</span>
              </div>
            )}
            <small>{t(installed ? 'mobileAppInstalledHint' : os === 'ios' ? 'mobileBuildHintIos' : 'mobileBuildHintAndroid')}</small>
          </div>
        ) : (
          <label className="field">
            <span className="mobile-field-head">
              {t('mobileApp')}
              <button type="button" className="icon-btn sm" title={t('refresh')} aria-label={t('refresh')} disabled={apps.loading} onClick={() => void loadApps()}>
                <IconRefresh size={13} />
              </button>
            </span>
            <select value={app} data-field="app" disabled={apps.loading || busy === 'upload'} onChange={(e) => setApp(e.target.value)}>
              {builds.length === 0 && <option value="">{apps.loading ? t('mobileLooking') : t('mobileNoApps')}</option>}
              {builds.map((a) => (
                <option key={a.app_url} value={a.app_url}>{`${a.app_name}${a.app_version ? ` ${a.app_version}` : ''}${a.custom_id ? ` · ${a.custom_id}` : ''}`}</option>
              ))}
            </select>
            {apps.error && <small className="bad">{apps.error}</small>}
            <div className="mobile-build">
              <button type="button" className="btn small" data-action="mobile-upload" disabled={busy !== ''} onClick={() => void pick()}>{t('mobileUpload')}</button>
              {busy === 'upload' && <><Spinner /><span className="mobile-build-name">{t('mobileUploading')}</span></>}
            </div>
          </label>
        )}
        <label className="field">
          <span>{t('mobileFirstName')}</span>
          <input value={name} maxLength={64} placeholder="login" data-field="segment" spellCheck={false} onChange={(e) => setName(e.target.value)} />
          <small>{t('mobileFirstNameHint')}</small>
        </label>
        {error && <div className="callout error selectable"><IconAlert size={16} /><div>{error}</div></div>}
        <div className="panel-actions">
          <button type="button" className="btn primary" data-action="mobile-start" disabled={busy !== '' || devices.loading} onClick={() => void start()}>
            {busy === 'start' ? <Spinner /> : <IconPlay size={14} />}
            <span>{t('mobileStart')}</span>
          </button>
        </div>
        {!status.inspector && <div className="notice">{t('mobileNoInspector')}</div>}
      </div>
      <Library agent={agent} />
    </div>
  );
}

/** The remaining minutes of a device's hold, kept current. */
function useMinutesLeft(deadline: string | undefined): number | null {
  const [now, setNow] = useState(Date.now());
  useEffect(() => {
    if (!deadline) return;
    const timer = window.setInterval(() => setNow(Date.now()), 20000);
    return () => window.clearInterval(timer);
  }, [deadline]);
  if (!deadline) return null;
  const left = Date.parse(deadline) - now;
  return Number.isFinite(left) ? Math.max(0, Math.round(left / 60000)) : null;
}

/** A recording held for the assistant: the device, what is saved, replays, and the Inspector. */
function Recording({ agent, run, status }: { agent: string; run: MobileRun; status: MobileStatus | null }) {
  const t = useT();
  const rec = run.recording;
  const minutes = useMinutesLeft(rec.status === 'active' ? rec.hold_deadline : undefined);
  const [saving, setSaving] = useState(false);
  const [replaying, setReplaying] = useState(false);
  const [leftUnsaved, setLeftUnsaved] = useState(0); // Finish stopped: actions since the last save
  const finish = async (force: boolean) => {
    setLeftUnsaved(0);
    const left = await finishRecording(agent, force);
    if (left > 0) {
      setLeftUnsaved(left);
      setReplaying(false);
    }
  };
  const live = rec.status === 'active';
  const over = rec.status === 'finished' || rec.status === 'failed';
  const replayRuns = run.replay?.status === 'running';
  const where = rec.provider === 'local' ? t('mobileWhereLocal') : 'BrowserStack';
  return (
    <div className="mobile-run">
      <div className="mobile-head">
        <span className={`dot ${live ? 'ready' : rec.status === 'starting' ? 'starting' : over ? 'stopped' : 'starting still'}`} />
        <span className="mobile-device" title={`${rec.device ?? ''} ${rec.os_version ?? ''}`}>
          {rec.device || t('mobileDeviceStarting')}{rec.os_version ? ` · ${rec.platform === 'ios' ? 'iOS' : 'Android'} ${rec.os_version}` : ''}
        </span>
        <span className="tag">{where}</span>
        <span className="grow" />
        {minutes !== null && (
          <button type="button" className="link-btn mobile-hold" title={t('mobileExtend')} disabled={run.busy !== '' || replayRuns} onClick={() => void extendRecording(agent)}>
            {t('mobileHeld', { minutes: String(minutes) })}
          </button>
        )}
        <button type="button" className="btn small" data-action="mobile-finish" disabled={run.busy === 'finish'} onClick={() => void finish(false)}>
          {run.busy === 'finish' ? <Spinner /> : null}
          <span>{over ? t('close') : rec.status === 'starting' ? t('cancel') : t('mobileFinish')}</span>
        </button>
      </div>
      {rec.status === 'starting' && (
        <div className="mobile-starting">
          <Spinner />
          <span>{rec.progress || t('mobileStarting')}</span>
        </div>
      )}
      {live && (
        <div className="mobile-bar">
          <span className="mobile-segment" title={t('mobileRecordingInto')}>
            <span className="mobile-rec-dot" aria-hidden />
            {t('mobileRecordingInto')} <b>{rec.segment}</b>
            {(rec.summary?.actions ?? 0) > 0 && <span className="row-fact">{t('mobileActions', { count: String(rec.summary?.actions ?? 0) })}</span>}
          </span>
          <span className="grow" />
          <button
            type="button" className={`btn small${saving ? ' on' : ''}`} data-action="mobile-save" disabled={run.busy !== '' || replayRuns || !!run.unsaved}
            onClick={() => { setSaving(!saving); setReplaying(false); }}
          >
            {t('mobileSave')}
          </button>
          <button
            type="button" className={`btn small${replaying ? ' on' : ''}`} data-action="mobile-replay" disabled={run.busy === 'save'}
            onClick={() => { setReplaying(!replaying); setSaving(false); }}
          >
            <IconPlay size={12} />
            <span>{t('mobileReplay')}</span>
          </button>
        </div>
      )}
      {live && leftUnsaved > 0 && !saving && (
        <div className="mobile-sheet" data-sheet="finish">
          <span className="mobile-small warn">{t('mobileFinishUnsaved', { count: String(leftUnsaved), name: rec.segment })}</span>
          <div className="panel-actions">
            <button type="button" className="btn primary small" onClick={() => { setLeftUnsaved(0); setSaving(true); setReplaying(false); }}>{t('mobileSaveFirst')}</button>
            <button type="button" className="btn small" data-action="mobile-finish-anyway" onClick={() => void finish(true)}>{t('mobileFinishAnyway')}</button>
            <button type="button" className="btn small" onClick={() => setLeftUnsaved(0)}>{t('cancel')}</button>
          </div>
        </div>
      )}
      {live && saving && <SaveForm agent={agent} run={run} onDone={() => setSaving(false)} />}
      {run.note && <div className={`mobile-note${run.note.tone ? ` ${run.note.tone}` : ''}`} data-note={run.note.tone}>{run.note.text}</div>}
      {run.unsaved && (
        <div className="callout error selectable">
          <IconAlert size={16} />
          <div>
            {t('mobileUnsaved', { name: run.unsaved.name, error: run.unsaved.error })}
            <div className="callout-note"><button type="button" className="link-btn" onClick={() => void saveAgain(agent)}>{t('mobileSaveAgain')}</button></div>
          </div>
        </div>
      )}
      {run.saved.length > 0 && <SavedList agent={agent} run={run} />}
      {live && replaying && <ReplayForm agent={agent} run={run} />}
      {!replaying && run.replayDone && <ReplayDone agent={agent} run={run} />}
      {live && run.inspector && (
        <iframe className="mobile-inspector" title="Appium Inspector" src={run.inspector} data-recording={rec.id} />
      )}
      {live && !run.inspector && (
        <div className="mobile-cover"><p>{status?.inspector === false ? t('mobileNoInspector') : t('mobileInspectorWaits')}</p></div>
      )}
      {rec.status === 'starting' && <div className="mobile-cover"><IconPhone size={26} /><p>{t('mobileStartingNote')}</p></div>}
      {over && <div className="mobile-cover"><p>{rec.status === 'failed' ? t('mobileOverFailed') : t('mobileOver')}</p></div>}
    </div>
  );
}

function SaveForm({ agent, run, onDone }: { agent: string; run: MobileRun; onDone: () => void }) {
  const t = useT();
  const library = useStore((s) => s.mobileLibrary[agent]);
  const [name, setName] = useState(run.recording.segment);
  const [next, setNext] = useState('');
  const [error, setError] = useState('');
  const taken = (library ?? []).some((i) => i.kind === 'recording' && i.name === name.trim());
  const save = async () => {
    const n = name.trim();
    const x = next.trim();
    if ((n && !MOBILE_NAME.test(n)) || (x && !MOBILE_NAME.test(x))) return setError(t('mobileBadName'));
    setError('');
    await saveRecording(agent, n, x);
    onDone();
  };
  return (
    <div className="mobile-sheet" data-sheet="save">
      <div className="grid2">
        <label className="field">
          <span>{t('mobileSaveAs')}</span>
          <input value={name} maxLength={64} spellCheck={false} data-field="save-name" onChange={(e) => setName(e.target.value)} />
        </label>
        <label className="field">
          <span>{t('mobileNextName')}</span>
          <input value={next} maxLength={64} spellCheck={false} placeholder={t('mobileNextNameAuto')} data-field="next-name" onChange={(e) => setNext(e.target.value)} />
        </label>
      </div>
      <small className="mobile-small">{t('mobileSaveHint')}</small>
      {taken && <small className="mobile-small warn">{t('mobileReplaces', { name: name.trim() })}</small>}
      {error && <small className="mobile-small bad">{error}</small>}
      <div className="panel-actions">
        <button type="button" className="btn small primary" data-action="mobile-save-go" disabled={run.busy !== ''} onClick={() => void save()}>
          {run.busy === 'save' && <Spinner />}<span>{t('mobileSaveGo')}</span>
        </button>
        <button type="button" className="btn small" onClick={onDone}>{t('cancel')}</button>
      </div>
    </div>
  );
}

/** What was saved from this recording: each can be compiled, and handed to the assistant. */
function SavedList({ agent, run }: { agent: string; run: MobileRun }) {
  const t = useT();
  const [compiling, setCompiling] = useState('');
  const [error, setError] = useState('');
  const platform: MobilePlatform = run.recording.platform === 'ios' ? 'ios' : 'android';
  const compile = async (s: MobileSaved) => {
    setCompiling(s.path);
    setError('');
    try {
      await compileRecording(agent, s.name, s.path, platform);
    } catch (e) {
      setError(t('mobileCompileFailed', { name: s.name, error: mobileText(e) }));
    } finally {
      setCompiling('');
    }
  };
  return (
    <div className="mobile-saved">
      <div className="mobile-section">{t('mobileSavedHere')}</div>
      {run.saved.map((s) => (
        <div key={s.path} className="mobile-item" data-saved={s.name}>
          <IconFile size={14} />
          <button type="button" className="link-btn mobile-item-name" title={s.path} onClick={() => void showPreview({ kind: 'file', agent, path: s.path })}>{s.name}</button>
          <span className="row-fact">{t('mobileActions', { count: String(s.actions) })}</span>
          {s.script && (
            <button type="button" className="link-btn row-fact" title={s.script.path} onClick={() => void showPreview({ kind: 'file', agent, path: s.script!.path })}>
              {t('mobileScriptGrade', { grade: s.script.grade || '?' })}
            </button>
          )}
          <span className="grow" />
          {!s.script && (
            <button type="button" className="btn small" data-action="mobile-compile" disabled={compiling !== ''} onClick={() => void compile(s)}>
              {compiling === s.path && <Spinner />}<span>{t('mobileCompile')}</span>
            </button>
          )}
          <button
            type="button" className="icon-btn sm" title={t('mobileTell')} aria-label={t('mobileTell')} data-action="mobile-tell"
            onClick={() => tellAssistant(agent, s.script ? compiledMessage(s.script.name, s.script.path, s.script.path.replace(/\.yaml$/, '.report.json')) : recordingMessage(s.name, s.path))}
          >
            <IconChat size={14} />
          </button>
        </div>
      ))}
      {error && <small className="mobile-small bad">{error}</small>}
    </div>
  );
}

/** Starts a replay of a recording or a script of the project on the held device. */
function ReplayForm({ agent, run }: { agent: string; run: MobileRun }) {
  const t = useT();
  const library = useStore((s) => s.mobileLibrary[agent]);
  const platform = run.recording.platform === 'ios' ? 'ios' : 'android';
  const items = (library ?? []).filter((i) => i.kind === 'recording' || (i.kind === 'script' && i.platform === platform));
  const [path, setPath] = useState('');
  const [start, setStart] = useState('restart');
  const [missing, setMissing] = useState<string[]>([]);
  const [secrets, setSecrets] = useState<Record<string, string>>({});
  const item = items.find((i) => i.path === path) ?? items[0];
  const running = run.replay?.status === 'running';
  const go = async () => {
    if (!item) return;
    const empty = missing.filter((n) => !secrets[n]);
    if (empty.length) return;
    const asked = await startReplay(agent, item, secrets, start);
    if (asked) setMissing(asked);
    else setSecrets({});
  };
  return (
    <div className="mobile-sheet" data-sheet="replay">
      {running ? (
        <div className="mobile-replaying">
          <Spinner />
          <span>{run.replay?.progress || t('mobileReplayRunning')}</span>
          <span className="grow" />
          <button type="button" className="btn small" data-action="mobile-replay-stop" onClick={() => void stopReplay(agent)}>
            <IconStop size={12} /><span>{t('mobileReplayStop')}</span>
          </button>
        </div>
      ) : items.length === 0 ? (
        <small className="mobile-small">{t('mobileReplayNothing')}</small>
      ) : (
        <>
          <label className="field">
            <span>{t('mobileReplayWhat')}</span>
            <select value={item?.path ?? ''} data-field="replay-item" onChange={(e) => { setPath(e.target.value); setMissing([]); }}>
              {items.map((i) => (
                <option key={i.path} value={i.path}>{`${i.name} · ${t(i.kind === 'script' ? 'mobileKindScript' : 'mobileKindRecording')}`}</option>
              ))}
            </select>
          </label>
          <div className="field">
            <span>{t('mobileReplayStart')}</span>
            <div className="segmented" role="radiogroup" aria-label={t('mobileReplayStart')}>
              {(['restart', 'reset', 'current'] as const).filter((s) => s !== 'reset' || platform === 'android').map((s) => (
                <button key={s} type="button" role="radio" aria-checked={start === s} className={start === s ? 'on' : ''} onClick={() => setStart(s)}>
                  {t(s === 'restart' ? 'mobileStartRestart' : s === 'reset' ? 'mobileStartReset' : 'mobileStartCurrent')}
                </button>
              ))}
            </div>
          </div>
          {missing.length > 0 && (
            <div className="field">
              <span>{t('mobileSecrets')}</span>
              {missing.map((n) => (
                <input
                  key={n} type="password" className="mobile-secret" placeholder={n} aria-label={n} value={secrets[n] ?? ''} autoComplete="off"
                  onChange={(e) => setSecrets({ ...secrets, [n]: e.target.value })}
                />
              ))}
              <small>{t('mobileSecretsHint')}</small>
            </div>
          )}
          <div className="panel-actions">
            <button type="button" className="btn small primary" data-action="mobile-replay-go" disabled={run.busy !== '' || missing.some((n) => !secrets[n])} onClick={() => void go()}>
              {run.busy === 'replay' ? <Spinner /> : <IconPlay size={12} />}<span>{t('mobileReplayGo')}</span>
            </button>
          </div>
        </>
      )}
      {run.replayDone && !running && <ReplayDone agent={agent} run={run} />}
    </div>
  );
}

function ReplayDone({ agent, run }: { agent: string; run: MobileRun }) {
  const t = useT();
  const done = run.replayDone!;
  if (!done.path) return null;
  return (
    <div className={`mobile-replay-done ${done.status}`} data-replay={done.status}>
      <span>{t('mobileReplayCount', { passed: String(done.passed), total: String(done.total) })}</span>
      <span className="grow" />
      <button type="button" className="link-btn" onClick={() => void showPreview({ kind: 'file', agent, path: done.path })}>{t('mobileOpenReport')}</button>
      {done.status === 'failed' && (
        <button type="button" className="link-btn" data-action="mobile-tell-replay" onClick={() => tellAssistant(agent, replayMessage(done))}>{t('mobileAskAssistant')}</button>
      )}
    </div>
  );
}

const KIND_ORDER: Record<MobileItem['kind'], Key> = { recording: 'mobileKindRecording', script: 'mobileKindScript', replay: 'mobileKindReplay' };

/** What the Mobile tab made in the assistant's project, the newest first. */
function Library({ agent }: { agent: string }) {
  const t = useT();
  const lang = useStore((s) => s.lang);
  const items = useStore((s) => s.mobileLibrary[agent]);
  const [compiling, setCompiling] = useState('');
  const [error, setError] = useState('');
  if (!items || items.length === 0) return null;
  const compile = async (item: MobileItem) => {
    setCompiling(item.path);
    setError('');
    try {
      await compileRecording(agent, item.name, item.path, 'android');
    } catch (e) {
      setError(t('mobileCompileFailed', { name: item.name, error: mobileText(e) }));
    } finally {
      setCompiling('');
    }
  };
  const scripts = new Set(items.filter((i) => i.kind === 'script').map((i) => i.name));
  return (
    <div className="mobile-library">
      <div className="mobile-section">
        <span>{t('mobileLibrary')}</span>
        <span className="grow" />
        <button type="button" className="icon-btn sm" title={t('refresh')} aria-label={t('refresh')} onClick={() => void loadMobileLibrary(agent)}><IconRefresh size={13} /></button>
      </div>
      {items.slice(0, 60).map((i) => (
        <div key={i.path} className="mobile-item" data-item={i.kind}>
          <span className={`tag${i.kind === 'replay' && i.status === 'failed' ? ' bad' : ''}`}>{t(KIND_ORDER[i.kind])}</span>
          <button type="button" className="link-btn mobile-item-name" title={i.path} onClick={() => void showPreview({ kind: 'file', agent, path: i.path })}>
            {i.name || i.path.split('/').slice(-2, -1)[0]}
          </button>
          {i.platform && <span className="row-fact">{i.platform === 'ios' ? 'iOS' : 'Android'}</span>}
          {i.grade && <span className="row-fact">{t('mobileGrade', { grade: i.grade })}</span>}
          {i.status && <span className="row-fact">{i.status}</span>}
          <span className="row-fact">{new Date(i.modified).toLocaleString(lang, { dateStyle: 'short', timeStyle: 'short' })}</span>
          <span className="grow" />
          {i.kind === 'recording' && !scripts.has(i.name) && (
            <button type="button" className="btn small" disabled={compiling !== ''} onClick={() => void compile(i)}>
              {compiling === i.path && <Spinner />}<span>{t('mobileCompile')}</span>
            </button>
          )}
        </div>
      ))}
      {error && <small className="mobile-small bad">{error}</small>}
    </div>
  );
}
