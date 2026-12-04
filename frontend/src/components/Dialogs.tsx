import { useEffect, useState } from 'react';
import { api, errorText, type McpServer, type Settings } from '../api';
import {
  addAgent, agentOf, deleteSession, mcpStatus, openDialog, removeAgent, saveSettings, sessionTitle, useStore, useT,
  type Dialog,
} from '../store';
import { langForTag, languages } from '../i18n';
import { IconAlert, IconCheck, IconCopy } from '../icons';
import { copyText, Modal, Spinner } from './Common';
import { Logo } from '../brand';

export function DialogHost() {
  const dialog = useStore((s) => s.dialog);
  if (!dialog) return null;
  switch (dialog.kind) {
    case 'new-agent': return <NewAgent />;
    case 'adopt': return <Adopt dialog={dialog} />;
    case 'remove-agent': return <RemoveAgent dialog={dialog} />;
    case 'delete-session': return <DeleteSession dialog={dialog} />;
    case 'settings': return <SettingsDialog />;
    case 'connectors': return <Connectors />;
  }
}

const close = () => openDialog(null);

function joinPath(root: string, name: string) {
  if (!root) return name;
  return root.replace(/[\\/]+$/, '') + '\\' + name;
}

function baseName(path: string) {
  return path.replace(/[\\/]+$/, '').split(/[\\/]/).pop() ?? '';
}

function suggestName(folder: string) {
  const base = baseName(folder).replace(/[^A-Za-z0-9_-]+/g, '-').replace(/^-+|-+$/g, '');
  return base ? `opencode-${base}`.slice(0, 64) : '';
}

function NewAgent() {
  const t = useT();
  const env = useStore((s) => s.env)!;
  const [folder, setFolder] = useState(joinPath(env.workspaceRoot, ''));
  const [name, setName] = useState('');
  const [nameEdited, setNameEdited] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [command, setCommand] = useState('');
  const [copied, setCopied] = useState(false);
  const shownName = nameEdited ? name : suggestName(folder);
  const valid = /^[A-Za-z0-9_-]{1,64}$/.test(shownName) && baseName(folder) !== '' && folder.trim().length > 3;

  const browse = async () => {
    try {
      const picked = await api.PickFolder(t('projectFolder'), env.workspaceRoot);
      if (picked) setFolder(picked);
    } catch (e) {
      setError(errorText(e));
    }
  };

  const create = async () => {
    setBusy(true);
    setError('');
    setCommand('');
    try {
      const view = await api.CreateAgent(shownName, folder.trim());
      await addAgent(view);
      close();
    } catch (e) {
      setError(errorText(e));
      try {
        setCommand(await api.CreateCommand(shownName, folder.trim()));
      } catch {
        // The hint is optional.
      }
      setBusy(false);
    }
  };

  return (
    <Modal
      title={t('newAgentTitle')} onClose={close} busy={busy}
      footer={
        <>
          {busy && <span className="foot-note"><Spinner /> {t('creating')}</span>}
          <span className="grow" />
          <button type="button" className="btn" onClick={close} disabled={busy}>{t('cancel')}</button>
          <button type="button" className="btn primary" onClick={() => void create()} disabled={busy || !valid}>{t('create')}</button>
        </>
      }
    >
      <p className="lead">{t('newAgentIntro')}</p>
      <label className="field">
        <span>{t('projectFolder')}</span>
        <div className="row">
          <input value={folder} onChange={(e) => setFolder(e.target.value)} disabled={busy} spellCheck={false} data-autofocus />
          <button type="button" className="btn" onClick={() => void browse()} disabled={busy}>{t('browse')}</button>
        </div>
        <small>{t('projectFolderHint', { root: env.workspaceRoot })}</small>
      </label>
      <label className="field">
        <span>{t('agentName')}</span>
        <input
          value={shownName} disabled={busy} spellCheck={false} maxLength={64}
          onChange={(e) => {
            setName(e.target.value);
            setNameEdited(true);
          }}
        />
        <small>{t('agentNameHint')}</small>
      </label>
      {error && (
        <div className="callout error">
          <IconAlert size={16} />
          <div>
            <b>{t('createFailed')}</b>
            <div className="selectable">{error}</div>
            {command && (
              <>
                <div className="callout-note">{t('createFallback')}</div>
                <div className="command">
                  <code>{command}</code>
                  <button
                    type="button" className="icon-btn sm" title={t('copy')}
                    onClick={() => void copyText(command).then((ok) => {
                      setCopied(ok);
                      setTimeout(() => setCopied(false), 1600);
                    })}
                  >
                    {copied ? <IconCheck size={15} /> : <IconCopy size={15} />}
                  </button>
                </div>
              </>
            )}
          </div>
        </div>
      )}
    </Modal>
  );
}

function Adopt({ dialog }: { dialog: Extract<Dialog, { kind: 'adopt' }> }) {
  const t = useT();
  const env = useStore((s) => s.env)!;
  // lor may print the project folder in one of its columns; offer it when it does.
  const guess = Object.values(dialog.fields).find((v) => /^[A-Za-z]:[\\/]/.test(v)) ?? '';
  const [folder, setFolder] = useState(guess);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  const adopt = async () => {
    setBusy(true);
    setError('');
    try {
      const view = await api.AdoptAgent(dialog.name, folder.trim());
      await addAgent(view);
      close();
    } catch (e) {
      setError(errorText(e));
      setBusy(false);
    }
  };

  return (
    <Modal
      title={t('adoptTitle')} onClose={close} busy={busy}
      footer={
        <>
          {busy && <span className="foot-note"><Spinner /> {t('adopting')}</span>}
          <span className="grow" />
          <button type="button" className="btn" onClick={close} disabled={busy}>{t('cancel')}</button>
          <button type="button" className="btn primary" onClick={() => void adopt()} disabled={busy || folder.trim().length < 4}>{t('adopt')}</button>
        </>
      }
    >
      <p className="lead">{t('adoptIntro', { name: dialog.name })}</p>
      <label className="field">
        <span>{t('projectFolder')}</span>
        <div className="row">
          <input value={folder} onChange={(e) => setFolder(e.target.value)} disabled={busy} spellCheck={false} data-autofocus />
          <button
            type="button" className="btn" disabled={busy}
            onClick={() => void api.PickFolder(t('projectFolder'), env.workspaceRoot).then((p) => p && setFolder(p)).catch((e) => setError(errorText(e)))}
          >
            {t('browse')}
          </button>
        </div>
      </label>
      {error && <div className="callout error"><IconAlert size={16} /><div className="selectable">{error}</div></div>}
    </Modal>
  );
}

function RemoveAgent({ dialog }: { dialog: Extract<Dialog, { kind: 'remove-agent' }> }) {
  const t = useT();
  const exists = dialog.sandbox !== 'missing';
  const [wipe, setWipe] = useState(false);
  const [busy, setBusy] = useState(false);
  const run = async () => {
    setBusy(true);
    if (await removeAgent(dialog.name, exists && wipe)) close();
    else setBusy(false);
  };
  return (
    <Modal
      title={t('removeTitle', { name: dialog.name })} onClose={close} busy={busy}
      footer={
        <>
          <span className="grow" />
          <button type="button" className="btn" onClick={close} disabled={busy}>{t('cancel')}</button>
          <button type="button" className={`btn ${wipe ? 'danger' : 'primary'}`} onClick={() => void run()} disabled={busy}>
            {busy ? <Spinner /> : null} {t('removeConfirm')}
          </button>
        </>
      }
    >
      <p className="lead">{t('removeIntro')}</p>
      {exists && (
        <div className="choices">
          <label className="choice">
            <input type="radio" name="wipe" checked={!wipe} onChange={() => setWipe(false)} disabled={busy} />
            <span>{t('removeKeep')}</span>
          </label>
          <label className="choice">
            <input type="radio" name="wipe" checked={wipe} onChange={() => setWipe(true)} disabled={busy} />
            <span>{t('removeDelete')}</span>
          </label>
        </div>
      )}
    </Modal>
  );
}

function DeleteSession({ dialog }: { dialog: Extract<Dialog, { kind: 'delete-session' }> }) {
  const t = useT();
  const [busy, setBusy] = useState(false);
  const run = async () => {
    setBusy(true);
    if (await deleteSession(dialog.agent, dialog.session.id)) close();
    else setBusy(false);
  };
  return (
    <Modal
      title={t('deleteSessionTitle')} onClose={close} busy={busy}
      footer={
        <>
          <span className="grow" />
          <button type="button" className="btn" onClick={close} disabled={busy} data-autofocus>{t('cancel')}</button>
          <button type="button" className="btn danger" onClick={() => void run()} disabled={busy}>{t('delete')}</button>
        </>
      }
    >
      <p className="lead">{t('deleteSessionBody', { title: sessionTitle(dialog.session, t('untitled')) })}</p>
    </Modal>
  );
}

function SettingsDialog() {
  const t = useT();
  const env = useStore((s) => s.env)!;
  const [form, setForm] = useState<Settings>(env.settings);
  const [busy, setBusy] = useState(false);
  const put = (patch: Partial<Settings>) => setForm({ ...form, ...patch });

  const save = async () => {
    setBusy(true);
    if (await saveSettings(form)) close();
    else setBusy(false);
  };

  return (
    <Modal
      title={t('settingsTitle')} onClose={close} busy={busy} wide
      footer={
        <>
          <span className="foot-note">{t('version', { version: env.version })}</span>
          <span className="grow" />
          <button type="button" className="btn" onClick={close} disabled={busy}>{t('cancel')}</button>
          <button type="button" className="btn primary" onClick={() => void save()} disabled={busy}>{t('save')}</button>
        </>
      }
    >
      <div className="grid2">
        <label className="field">
          <span>{t('language')}</span>
          <select value={langForTag(form.language) ?? ''} onChange={(e) => put({ language: e.target.value })}>
            <option value="">{t('langSystem')}</option>
            {languages.map((l) => <option key={l.code} value={l.code} lang={l.code}>{l.name}</option>)}
          </select>
        </label>
        <label className="field">
          <span>{t('theme')}</span>
          <select value={form.theme} onChange={(e) => put({ theme: e.target.value })}>
            <option value="">{t('themeSystem')}</option>
            <option value="light">{t('themeLight')}</option>
            <option value="dark">{t('themeDark')}</option>
          </select>
        </label>
      </div>

      <label className="switch">
        <input type="checkbox" checked={form.demo} onChange={(e) => put({ demo: e.target.checked })} />
        <span className="switch-track" />
        <span className="switch-text"><b>{t('demoMode')}</b><small>{t('demoModeHint')}</small></span>
      </label>

      <fieldset disabled={form.demo} className="group">
        <label className="field">
          <span>{t('lorPath')}</span>
          <div className="row">
            <input value={form.lorPath} onChange={(e) => put({ lorPath: e.target.value })} spellCheck={false} placeholder="C:\…\lor.exe" />
            <button type="button" className="btn" onClick={() => void api.PickLor().then((p) => p && put({ lorPath: p })).catch(() => undefined)}>
              {t('browse')}
            </button>
          </div>
          <small>
            {t('lorPathHint')}
            {!env.settings.demo && ' · '}
            {!env.settings.demo && (env.lorVersion
              ? <span className="ok">{t('lorFound', { version: env.lorVersion })}</span>
              : <span className="bad">{t('lorNotFound')}{env.lorError && env.lorPath ? `: ${env.lorError}` : ''}</span>)}
          </small>
        </label>
        <label className="field">
          <span>{t('workspaceRoot')}</span>
          <div className="row">
            <input value={form.workspaceRoot} onChange={(e) => put({ workspaceRoot: e.target.value })} spellCheck={false} />
            <button type="button" className="btn" onClick={() => void api.PickFolder(t('workspaceRoot'), form.workspaceRoot).then((p) => p && put({ workspaceRoot: p })).catch(() => undefined)}>
              {t('browse')}
            </button>
          </div>
          <small>{t('workspaceRootHint')}</small>
        </label>
        <label className="field">
          <span>{t('kitDir')}</span>
          <div className="row">
            <input value={form.kitDir} onChange={(e) => put({ kitDir: e.target.value })} spellCheck={false} />
            <button type="button" className="btn" onClick={() => void api.PickFolder(t('kitDir'), form.kitDir || form.workspaceRoot).then((p) => p && put({ kitDir: p })).catch(() => undefined)}>
              {t('browse')}
            </button>
          </div>
          <small>{t('kitDirHint')}</small>
        </label>
      </fieldset>
    </Modal>
  );
}

function Connectors() {
  const t = useT();
  const agent = useStore((s) => agentOf(s, s.agent));
  const models = useStore((s) => s.models[s.agent]);
  const [servers, setServers] = useState<McpServer[] | null>(null);
  const [error, setError] = useState('');
  const ready = agent?.state === 'ready';
  const name = agent?.name ?? '';

  useEffect(() => {
    if (!ready) return;
    let stale = false;
    mcpStatus(name)
      .then((list) => !stale && setServers(list))
      .catch((e) => !stale && setError(errorText(e)));
    return () => {
      stale = true;
    };
  }, [ready, name]);

  return (
    <Modal title={t('connectorsTitle')} onClose={close} wide footer={<><span className="grow" /><button type="button" className="btn primary" onClick={close}>{t('close')}</button></>}>
      <p className="lead">{t('connectorsIntro')}</p>
      {!ready && <div className="notice">{t('connectorsNeedAgent')}</div>}
      {ready && (
        <>
          <h3>{t('connectorsAgent', { agent: name })}</h3>
          {error && <div className="callout error"><IconAlert size={16} /><div>{error}</div></div>}
          {!error && servers === null && <Spinner />}
          {servers && servers.length === 0 && <div className="notice">{t('connectorsNone')}</div>}
          {servers && servers.length > 0 && (
            <div className="rows">
              {servers.map((s) => {
                const ok = s.status === 'connected';
                return (
                  <div key={s.name} className="rowline">
                    <span className={`dot ${ok ? 'ready' : s.status === 'failed' ? 'error' : 'stopped'}`} />
                    <b>{s.name}</b>
                    <span className="grow" />
                    <span className="muted" title={s.error}>{ok ? t('connected') : s.error || s.status || t('notConnected')}</span>
                  </div>
                );
              })}
            </div>
          )}
          {models && models.items.length > 0 && (
            <>
              <h3>{t('models')}</h3>
              <div className="tags">
                {models.items.map((m) => <span key={m.id} className="tag" title={m.id}>{m.name}</span>)}
              </div>
            </>
          )}
        </>
      )}
      <ul className="notes">
        <li>{t('jiraNote')}</li>
        <li>{t('laterNote')}</li>
      </ul>
    </Modal>
  );
}

/** Shown in place of the chat when lor has not been found. */
export function Welcome() {
  const t = useT();
  const env = useStore((s) => s.env)!;
  const [busy, setBusy] = useState(false);
  const pick = async () => {
    try {
      const path = await api.PickLor();
      if (!path) return;
      setBusy(true);
      await saveSettings({ ...env.settings, lorPath: path });
    } finally {
      setBusy(false);
    }
  };
  const demo = async () => {
    setBusy(true);
    await saveSettings({ ...env.settings, demo: true });
    setBusy(false);
  };
  return (
    <div className="home">
      <div className="home-inner narrow">
        <div className="home-mark"><Logo size={40} motion="launch" /></div>
        <h1>{t('welcomeTitle')}</h1>
        <p className="home-sub">{t('welcomeBody')}</p>
        <div className="row center">
          <button type="button" className="btn primary" onClick={() => void pick()} disabled={busy}>{t('welcomePick')}</button>
          <button type="button" className="btn" onClick={() => void demo()} disabled={busy}>{busy ? <Spinner /> : null} {t('welcomeDemo')}</button>
        </div>
      </div>
    </div>
  );
}
