import { useEffect, useState } from 'react';
import { api, errorText, type AppGrant, type KitChoice, type Settings } from '../../api';
import { isMac } from '../../platform';
import { MAX_CHAT_ZOOM, MIN_CHAT_ZOOM, resetChatLook, setChatLook, useChatLook, zoomChat } from '../../chatlook';
import {
  addAgent, agentOf, allowApp, checkForUpdate, forgetApp, deleteSession, installUpdate, mainOf, openDialog, refreshAgents, removeAgent, removeSchedule, saveSettings,
  sessionTitle, setAgentTitle, setMainAssistant, shownOf, updating, useStore, useT, type Dialog,
} from '../../store';
import { checkTitle, fixedName, newName, shownName } from '../../names';
import { builtIns } from '../../commands';
import { langForTag, languages } from '../../i18n';
import { IconAlert, IconCheck, IconChevron, IconCopy } from '../../icons';
import { copyText, megabytes, Modal, Spinner } from '../Common';
import { PictureView } from '../chat/Images';
import { ShareDialog } from '../chat/Share';
import { KitDialog, KitPicker, kitValid, noKit } from '../agents/Kit';
import { Mark } from '../../brand';
import { permissionText } from '../apps/Apps';
import { ManageDialog, NewAppDialog, PublishDialog } from '../apps/AppMake';

export function DialogHost() {
  const dialog = useStore((s) => s.dialog);
  if (!dialog) return null;
  switch (dialog.kind) {
    case 'new-agent': return <NewAgent />;
    case 'adopt': return <Adopt dialog={dialog} />;
    case 'remove-agent': return <RemoveAgent dialog={dialog} />;
    case 'rename-agent': return <RenameAgent name={dialog.name} />;
    case 'main-assistant': return dialog.leave ? <LeaveMain name={dialog.name} /> : <MakeMain name={dialog.name} />;
    case 'kit': return <KitDialog dialog={dialog} />;
    case 'delete-session': return <DeleteSession dialog={dialog} />;
    case 'remove-schedule': return <RemoveSchedule dialog={dialog} />;
    case 'settings': return <SettingsDialog />;
    case 'help': return <Help />;
    case 'update': return <UpdateDialog />;
    case 'image': return <PictureView src={dialog.src} name={dialog.name} />;
    case 'share': return <ShareDialog agent={dialog.agent} session={dialog.session} />;
    case 'app-allow': return <AppAllow dialog={dialog} />;
    case 'app-link': return <AppLink dialog={dialog} />;
    case 'app-grants': return <AppGrants dialog={dialog} />;
    case 'app-new': return <NewAppDialog />;
    case 'app-publish': return <PublishDialog key={dialog.draft.id} draft={dialog.draft} />;
    case 'app-manage': return <ManageDialog key={dialog.id} id={dialog.id} name={dialog.name} />;
  }
}

const close = () => openDialog(null);

/** A folder under root, with root's own separator. */
function joinPath(root: string, name: string) {
  if (!root) return name;
  const sep = root.includes('/') && !root.includes('\\') ? '/' : '\\';
  const parts = name.split(/[\\/]+/).map((part) => part.trim()).filter(Boolean);
  return root.replace(/[\\/]+$/, '') + sep + parts.join(sep);
}

/** Whether a path is a full one: a drive or a share on Windows, / elsewhere. */
function isFull(path: string) {
  return /^([A-Za-z]:[\\/]|[\\/])/.test(path.trim());
}

/** Where path is under root, with / between its parts; null when it is not under it. Case is ignored, as Windows and a Mac do. */
function under(root: string, path: string): string | null {
  const plain = (p: string) => p.trim().replace(/[\\/]+/g, '/').replace(/\/+$/, '');
  const r = plain(root);
  const p = plain(path);
  if (!r || p.length <= r.length + 1 || p[r.length] !== '/') return null;
  const head = p.slice(0, r.length);
  return head.toLowerCase() === r.toLowerCase() ? p.slice(r.length + 1) : null;
}

function baseName(path: string) {
  return path.replace(/[\\/]+$/, '').split(/[\\/]/).pop() ?? '';
}

function NewAgent() {
  const t = useT();
  const env = useStore((s) => s.env)!;
  // The project folder is one under the folder Lorica shares folders from:
  // the member names it, or picks it with Browse.
  const root = env.workspaceRoot;
  const [sub, setSub] = useState('');
  const [outside, setOutside] = useState('');
  // A full path typed or pasted counts by its part under the root.
  // The root itself is no name yet.
  const typed = root && isFull(sub) ? under(root, sub) ?? (under(root, sub.trim() + '/x') === 'x' ? '' : null) : sub;
  const folder = typed === null ? '' : joinPath(root, typed);
  // The member names it as they like; Spark names it after the folder.
  const [title, setTitle] = useState('');
  const agents = useStore((s) => s.agents);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [command, setCommand] = useState('');
  const [copied, setCopied] = useState(false);
  const [kit, setKit] = useState<KitChoice>(noKit);
  const [kitProblem, setKitProblem] = useState('');
  const folderName = typed?.trim() ? baseName(folder) : '';
  // What Spark will call it, as the Go side works it out from the same list: with a number when an assistant or a
  // sandbox has that name. The list is read again as the dialog opens, for a sandbox made in a terminal meanwhile.
  useEffect(() => {
    void refreshAgents();
  }, []);
  const made = folderName ? newName(agents, folderName) : { name: '', sandbox: '' };
  const fixed = made.name;
  const titled = checkTitle(agents, fixed, title);
  const subValid = typed !== null && typed.trim() !== '' && !typed.split(/[\\/]/).some((part) => part.trim() === '..') && (!!root || typed.trim().length > 3);
  const valid = folderName !== '' && subValid && kitValid(kit) && !('error' in titled);

  const browse = async () => {
    try {
      const picked = await api.PickFolder(t('projectFolder'), root);
      if (!picked) return;
      const inside = root ? under(root, picked) : picked;
      setOutside(inside === null ? picked : '');
      setSub(inside ?? '');
    } catch (e) {
      setError(errorText(e));
    }
  };

  const create = async () => {
    setBusy(true);
    setError('');
    setCommand('');
    setKitProblem('');
    const choice: KitChoice = kit.kind === 'folder' ? { kind: 'folder', folder: (kit.folder ?? '').trim() } : kit;
    try {
      // A source that cannot be used is said where it was chosen, before
      // anything is made: it has nothing to do with lor.
      const problem = await api.CheckAgentKit(choice);
      if (problem) {
        setKitProblem(problem);
        setBusy(false);
        return;
      }
      const view = await api.CreateAgent('', folder.trim(), title.trim(), choice);
      await addAgent(view);
      close();
    } catch (e) {
      setError(errorText(e));
      try {
        // The Go side names the sandbox as it named it for this Create: lor may have made it before it failed.
        setCommand(await api.CreateCommand('', folder.trim()));
      } catch {
        // The hint is optional.
      }
      // A sandbox lor made before it failed is listed, to be added.
      void refreshAgents();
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
          <div className={`prefixed${busy ? ' disabled' : ''}`}>
            {/* A long one loses its start, not the end next to the name. */}
            {root && <span className="prefix" dir="rtl" title={root}><bdi dir="ltr">{joinPath(root, '')}</bdi></span>}
            <input
              value={sub} disabled={busy} spellCheck={false} data-autofocus data-field="folder" placeholder={root ? 'my-project' : ''}
              aria-label={t('projectFolder')}
              onChange={(e) => {
                setSub(e.target.value);
                setOutside('');
              }}
            />
          </div>
          <button type="button" className="btn" onClick={() => void browse()} disabled={busy}>{t('browse')}</button>
        </div>
        <small>
          {outside || typed === null
            ? <span className="bad">{t('projectFolderOutside', { root, folder: outside || sub.trim() })}</span>
            : t('projectFolderHint')}
        </small>
      </label>
      <label className="field">
        <span>{t('agentTitleOptional')}</span>
        <input value={title} disabled={busy} spellCheck={false} placeholder={folderName} data-field="agent-title" onChange={(e) => setTitle(e.target.value)} />
        {'error' in titled && <small><span className="bad">{titled.error}</span></small>}
        {fixed && <small data-fixed-name={fixed}>{t('agentFixedNew', { name: fixed })}</small>}
        {made.sandbox && <small data-unmanaged={made.sandbox}>{t('agentNameUnmanaged', { sandbox: made.sandbox, name: fixed })}</small>}
      </label>
      <KitPicker
        value={kit} disabled={busy} problem={kitProblem}
        onChange={(c) => {
          setKit(c);
          setKitProblem('');
        }}
      />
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
  const fields = Object.values(dialog.fields);
  const guess = fields.find((v) => under(env.workspaceRoot, v) !== null) ?? fields.find((v) => /^[A-Za-z]:[\\/]/.test(v)) ?? '';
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
  const agent = useStore((s) => agentOf(s, dialog.name));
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
      title={t('removeTitle', { name: agent ? shownName(agent) : dialog.name })} onClose={close} busy={busy}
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
      {agent && fixedName(agent) && <p className="lead" data-fixed-name>{t('agentFixedIs', { name: dialog.name })}</p>}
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

/**
 * Makes an assistant the main one: says what that changes, and asks which
 * conversation goes on as its one when one of its conversations is open.
 */
function MakeMain({ name }: { name: string }) {
  const t = useT();
  // The conversation of this assistant the window shows, if it does: it can be the one that goes on.
  const open = useStore((s) => (s.agent === name && s.session ? s.sessions[name]?.list.find((x) => x.id === s.session) : undefined));
  const before = useStore((s) => mainOf(s)?.name ?? '');
  const shown = useStore((s) => shownOf(s, name));
  const beforeShown = useStore((s) => shownOf(s, before));
  const [keep, setKeep] = useState(false);
  const [busy, setBusy] = useState(false);
  const run = async () => {
    setBusy(true);
    if (await setMainAssistant(name, keep && open ? open.id : '')) close();
    else setBusy(false);
  };
  return (
    <Modal
      title={t('mainMakeTitle', { name: shown })} onClose={close} busy={busy}
      footer={
        <>
          <span className="grow" />
          <button type="button" className="btn" onClick={close} disabled={busy}>{t('cancel')}</button>
          <button type="button" className="btn primary" data-action="main-confirm" onClick={() => void run()} disabled={busy} data-autofocus>
            {busy ? <Spinner /> : null} {t('mainMakeConfirm')}
          </button>
        </>
      }
    >
      <p className="lead">{t('mainMakeOne')}</p>
      <p className="lead">{t('mainMakeWork')}</p>
      <p className="lead">{t('mainMakeKept')}</p>
      {before && before !== name && <p className="lead">{t('mainMakeReplaces', { name: beforeShown })}</p>}
      {open && (
        <div className="choices">
          <label className="choice">
            <input type="radio" name="main-start" checked={!keep} onChange={() => setKeep(false)} disabled={busy} />
            <span>{t('mainStartNew')}</span>
          </label>
          <label className="choice">
            <input type="radio" name="main-start" checked={keep} onChange={() => setKeep(true)} disabled={busy} />
            <span>{t('mainStartOpen', { title: sessionTitle(open, t('untitled')) })}</span>
          </label>
        </div>
      )}
    </Modal>
  );
}

/** The main assistant becomes an assistant like the others again. */
function LeaveMain({ name }: { name: string }) {
  const t = useT();
  const shown = useStore((s) => shownOf(s, name));
  const [busy, setBusy] = useState(false);
  const run = async () => {
    setBusy(true);
    if (await setMainAssistant('')) close();
    else setBusy(false);
  };
  return (
    <Modal
      title={t('mainLeaveTitle', { name: shown })} onClose={close} busy={busy}
      footer={
        <>
          <span className="grow" />
          <button type="button" className="btn" onClick={close} disabled={busy} data-autofocus>{t('cancel')}</button>
          <button type="button" className="btn primary" data-action="main-leave-confirm" onClick={() => void run()} disabled={busy}>{t('mainLeaveConfirm')}</button>
        </>
      }
    >
      <p className="lead">{t('mainLeaveBody')}</p>
    </Modal>
  );
}

/**
 * Gives an assistant a display name: what the member calls it, shown in place
 * of its name. The name stays; cleared, the field shows it again.
 */
function RenameAgent({ name }: { name: string }) {
  const t = useT();
  const agent = useStore((s) => agentOf(s, name));
  const [title, setTitle] = useState(agent?.title ?? '');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const save = async () => {
    if (busy) return;
    setBusy(true);
    setError('');
    const problem = await setAgentTitle(name, title);
    if (!problem) {
      close();
      return;
    }
    setError(problem);
    setBusy(false);
  };
  return (
    <Modal
      title={t('renameAgentTitle', { name: agent ? shownName(agent) : name })} onClose={close} busy={busy}
      footer={
        <>
          <span className="grow" />
          <button type="button" className="btn" onClick={close} disabled={busy}>{t('cancel')}</button>
          <button type="button" className="btn primary" data-action="rename-agent-save" onClick={() => void save()} disabled={busy}>
            {busy ? <Spinner /> : null} {t('save')}
          </button>
        </>
      }
    >
      <label className="field">
        <span>{t('agentTitle')}</span>
        <input
          value={title} placeholder={name} disabled={busy} spellCheck={false} data-field="agent-title" data-autofocus
          onChange={(e) => {
            setTitle(e.target.value);
            setError('');
          }}
          onKeyDown={(e) => {
            if (e.key === 'Enter' && !e.nativeEvent.isComposing) void save();
          }}
        />
        {error && <small data-error><span className="bad">{error}</span></small>}
        <small data-fixed-name={name}>{t('agentFixedKept', { name })}</small>
      </label>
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

/** Deletes a scheduled conversation; the conversations of its runs stay with the assistant. */
function RemoveSchedule({ dialog }: { dialog: Extract<Dialog, { kind: 'remove-schedule' }> }) {
  const t = useT();
  const [busy, setBusy] = useState(false);
  const run = async () => {
    setBusy(true);
    if (await removeSchedule(dialog.id)) close();
    else setBusy(false);
  };
  return (
    <Modal
      title={t('scheduleRemoveTitle')} onClose={close} busy={busy}
      footer={
        <>
          <span className="grow" />
          <button type="button" className="btn" onClick={close} disabled={busy} data-autofocus>{t('cancel')}</button>
          <button type="button" className="btn danger" data-action="schedule-remove-confirm" onClick={() => void run()} disabled={busy}>{t('delete')}</button>
        </>
      }
    >
      <p className="lead">{t('scheduleRemoveBody', { name: dialog.name })}</p>
    </Modal>
  );
}

/** A choice of a few, side by side, that takes effect when it is picked. */
function Segmented(props: { label: string; value: string; options: Array<{ value: string; label: string; lang?: string }>; onPick: (value: string) => void }) {
  return (
    <div className="segmented" role="radiogroup" aria-label={props.label}>
      {props.options.map((o) => (
        <button
          key={o.value} type="button" role="radio" aria-checked={props.value === o.value} data-value={o.value} lang={o.lang}
          className={props.value === o.value ? 'on' : ''} onClick={() => props.value !== o.value && props.onPick(o.value)}
        >
          {o.label}
        </button>
      ))}
    </div>
  );
}

type Advanced = Pick<Settings, 'demo' | 'portalUrl' | 'lorPath'>;
const advancedOf = (s: Settings): Advanced => ({ demo: s.demo, portalUrl: s.portalUrl, lorPath: s.lorPath });

/**
 * Settings. The language and the look take effect as they are picked. Where
 * lor is and the Portal's address are set up once, for
 * the most part by whoever installs the app: they sit under Advanced, open
 * only while lor has not been found, and are saved together.
 */
function SettingsDialog() {
  const t = useT();
  const env = useStore((s) => s.env)!;
  const [open, setOpen] = useState(!env.settings.demo && !env.lorVersion);
  const [form, setForm] = useState<Advanced>(advancedOf(env.settings));
  const [busy, setBusy] = useState(false);
  const put = (patch: Partial<Advanced>) => setForm({ ...form, ...patch });
  const saved = advancedOf(env.settings);
  const changed = (Object.keys(saved) as Array<keyof Advanced>).some((k) => form[k] !== saved[k]);

  const apply = (patch: Partial<Settings>) => void saveSettings({ ...env.settings, ...patch });
  const save = async () => {
    setBusy(true);
    const ok = await saveSettings({ ...env.settings, ...form });
    setBusy(false);
    return ok;
  };
  // Done keeps what was typed under Advanced; it is not lost by closing.
  const done = async () => {
    if (!changed || (await save())) close();
  };

  return (
    <Modal
      title={t('settingsTitle')} onClose={close} busy={busy} wide
      footer={
        <>
          <span className="foot-note">
            {t('version', { version: env.version })}
            <button type="button" className="link-btn" data-action="check-update" onClick={() => void checkForUpdate()} disabled={busy}>{t('updateCheck')}</button>
            <button type="button" className="link-btn" data-action="help" onClick={() => openDialog({ kind: 'help' })} disabled={busy}>{t('helpLink')}</button>
          </span>
          <span className="grow" />
          <button type="button" className="btn primary" data-action="settings-done" onClick={() => void done()} disabled={busy} data-autofocus>{t('done')}</button>
        </>
      }
    >
      <div className="settings-rows">
        <div className="setting" data-setting="language">
          <span className="setting-name">{t('language')}</span>
          <Segmented
            label={t('language')} value={langForTag(env.settings.language) ?? ''} onPick={(language) => apply({ language })}
            options={[{ value: '', label: t('langSystem') }, ...languages.map((l) => ({ value: l.code, label: l.name, lang: l.code }))]}
          />
        </div>
        <div className="setting" data-setting="theme">
          <span className="setting-name">{t('theme')}</span>
          <Segmented
            label={t('theme')} value={env.settings.theme} onPick={(theme) => apply({ theme })}
            options={[{ value: '', label: t('themeSystem') }, { value: 'light', label: t('themeLight') }, { value: 'dark', label: t('themeDark') }]}
          />
        </div>
        <div className="setting" data-setting="phones">
          <span className="setting-main">
            <span className="setting-name">{t('phonesSetting')}</span>
            <small className="setting-hint">{t('phonesSettingHint')}</small>
          </span>
          <Segmented
            label={t('phonesSetting')} value={env.settings.noPhones ? 'off' : 'on'} onPick={(v) => apply({ noPhones: v === 'off' })}
            options={[{ value: 'on', label: t('browserOn') }, { value: 'off', label: t('browserOff') }]}
          />
        </div>
        {!isMac && (
          <div className="setting" data-setting="on-close">
            <span className="setting-main">
              <span className="setting-name">{t('onCloseSetting')}</span>
              <small className="setting-hint">{t('onCloseSettingHint')}</small>
            </span>
            <Segmented
              label={t('onCloseSetting')} value={env.settings.onClose} onPick={(v) => apply({ onClose: v as Settings['onClose'] })}
              options={[{ value: '', label: t('onCloseAsk') }, { value: 'background', label: t('onCloseBackground') }, { value: 'quit', label: t('onCloseQuit') }]}
            />
          </div>
        )}
        {env.signIn && (
          <div className="setting" data-setting="sign-in">
            <span className="setting-main">
              <span className="setting-name">{t('startAtSignIn')}</span>
              <small className="setting-hint">{t(isMac ? 'startAtSignInHintMac' : 'startAtSignInHint')}</small>
            </span>
            <button
              type="button" role="switch" aria-checked={env.settings.startAtSignIn} aria-label={t('startAtSignIn')} className="toggle"
              data-action="sign-in-switch" onClick={() => apply({ startAtSignIn: !env.settings.startAtSignIn })}
            />
          </div>
        )}
        <ChatReadingSettings />
      </div>

      <button type="button" className={`disclosure${open ? ' open' : ''}`} aria-expanded={open} data-action="settings-advanced" onClick={() => setOpen(!open)}>
        <IconChevron size={14} />
        <span>{t('settingsAdvanced')}</span>
      </button>
      {open && (
        <div className="advanced">
          <p className="lead">{t('settingsAdvancedHint')}</p>
          <label className="switch">
            <input type="checkbox" checked={form.demo} onChange={(e) => put({ demo: e.target.checked })} />
            <span className="switch-track" />
            <span className="switch-text"><b>{t('demoMode')}</b><small>{t('demoModeHint')}</small></span>
          </label>

          <fieldset disabled={form.demo} className="group">
            <label className="field">
              <span>{t('portalUrl')}</span>
              <input
                value={form.portalUrl} onChange={(e) => put({ portalUrl: e.target.value })} spellCheck={false}
                placeholder={env.portalDefault || 'https://'} data-field="portal"
              />
              <small>{t('portalUrlHint')}</small>
            </label>
            <label className="field">
              <span>{t('lorPath')}</span>
              <div className="row">
                <input value={form.lorPath} onChange={(e) => put({ lorPath: e.target.value })} spellCheck={false} placeholder={isMac ? '/usr/local/bin/lor' : 'C:\\…\\lor.exe'} />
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
          </fieldset>
          <div className="row advanced-foot">
            {changed && !busy && <span className="foot-note">{t('settingsUnsaved')}</span>}
            {busy && <Spinner />}
            <span className="grow" />
            {changed && <button type="button" className="btn" onClick={() => setForm(saved)} disabled={busy}>{t('cancel')}</button>}
            <button type="button" className="btn primary" data-action="settings-save" onClick={() => void save()} disabled={busy || !changed}>{t('save')}</button>
          </div>
        </div>
      )}
    </Modal>
  );
}

/** Local reading preferences apply immediately, independently of agent settings. */
function ChatReadingSettings() {
  const t = useT();
  const look = useChatLook();
  return (
    <>
      <div className="setting" data-setting="chat-zoom">
        <span className="setting-main">
          <span className="setting-name">{t('chatTextSize')}</span>
          <small className="setting-hint">{t('chatTextSizeHint')} · {isMac ? '⌘' : 'Ctrl'}+=, {isMac ? '⌘' : 'Ctrl'}+-, {isMac ? '⌘' : 'Ctrl'}+0</small>
        </span>
        <div className="row reading-controls">
          <button type="button" className="btn small" aria-label={t('chatZoomOut')} data-action="chat-zoom-out" disabled={look.zoom <= MIN_CHAT_ZOOM} onClick={() => zoomChat(-10)}>−</button>
          <output aria-live="polite">{look.zoom}%</output>
          <button type="button" className="btn small" aria-label={t('chatZoomIn')} data-action="chat-zoom-in" disabled={look.zoom >= MAX_CHAT_ZOOM} onClick={() => zoomChat(10)}>+</button>
        </div>
      </div>
      <div className="setting" data-setting="chat-width">
        <span className="setting-name">{t('chatWidth')}</span>
        <Segmented label={t('chatWidth')} value={look.width} onPick={(width) => setChatLook({ width: width as typeof look.width })}
          options={[{ value: 'standard', label: t('chatWidthStandard') }, { value: 'wide', label: t('chatWidthWide') }, { value: 'full', label: t('chatWidthFull') }]} />
      </div>
      <div className="reading-reset"><button type="button" className="link-btn" data-action="chat-reading-reset" onClick={resetChatLook}>{t('chatReadingReset')}</button></div>
    </>
  );
}

/**
 * A newer build of the app: what it is, and one button that fetches it, puts
 * it in place and restarts. A build that cannot replace itself sends the
 * member to the Portal's download instead.
 */
function UpdateDialog() {
  const t = useT();
  const update = useStore((s) => s.update);
  const working = useStore((s) => Object.values(s.chats).some((c) => c.busy));
  if (!update) return null;
  const busy = updating(update);
  const canInstall = !!update.available && !update.blocked;
  const percent = String(Math.round(update.progress * 100));
  const progress = update.phase === 'downloading' ? t('updateDownloading', { percent })
    : update.phase === 'installing' ? t('updateInstalling') : t('updateRestarting');
  return (
    <Modal
      title={t('updateTitle')} onClose={close} busy={busy}
      footer={
        <>
          <span className="grow" />
          {!busy && <button type="button" className="btn" onClick={close}>{t(update.available ? 'updateLater' : 'close')}</button>}
          {!canInstall && (update.available || update.required) && update.page && (
            <button type="button" className="btn primary" data-action="update-page" onClick={() => void api.OpenExternal(update.page)}>{t('updateOpenPage')}</button>
          )}
          {canInstall && (
            <button type="button" className="btn primary" data-action="update-install" onClick={() => void installUpdate()} disabled={busy} data-autofocus>
              {busy ? <Spinner /> : null} {t('updateNow')}
            </button>
          )}
        </>
      }
    >
      <p className="lead" data-update={update.available}>
        {update.available
          ? t('updateBody', { available: update.available, version: update.version, size: megabytes(update.size) })
          : t(update.required ? 'updateNone' : 'updateUpToDate')}
      </p>
      {update.required && <div className="callout error"><IconAlert size={16} /><div>{t('updateRequired')}</div></div>}
      {update.available && update.blocked && <p className="lead after">{t(update.blocked === 'http' ? 'updateBlockedHttp' : 'updateBlockedFolder')}</p>}
      {canInstall && working && !busy && <p className="lead after">{t('updateWorking')}</p>}
      {busy && (
        <>
          <div className="progress"><span style={{ width: `${update.phase === 'downloading' ? percent : '100'}%` }} /></div>
          <p className="progress-note" data-update-phase={update.phase}>{progress}</p>
        </>
      )}
      {!busy && update.error && <div className="callout error selectable after"><IconAlert size={16} /><div>{update.error}</div></div>}
    </Modal>
  );
}

/**
 * Export diagnostics: Spark's logs and a summary of this computer in a zip, saved where the member says, for
 * whoever helps them. Once saved, where it is takes the button's place.
 */
function ExportDiagnostics() {
  const t = useT();
  const [state, setState] = useState<{ busy?: boolean; saved?: string; error?: string }>({});
  const run = async () => {
    setState({ busy: true });
    try {
      const saved = await api.ExportDiagnostics();
      setState(saved ? { saved } : {});
    } catch (e) {
      setState({ error: errorText(e) });
    }
  };
  return (
    <span className="foot-note diagnostics">
      {state.saved
        ? <span className="diag-note selectable" data-diagnostics-saved>{t('diagSaved', { path: state.saved })}</span>
        : <button type="button" className="link-btn" data-action="export-diagnostics" disabled={state.busy} onClick={() => void run()}>{t('diagExport')}</button>}
      {state.busy && <Spinner />}
      {state.error && <span className="diag-note bad selectable">{state.error}</span>}
    </span>
  );
}

/** The commands the app carries out itself, and the keys of the message box. */
function Help() {
  const t = useT();
  const mod = isMac ? '⌘' : 'Ctrl';
  return (
    <Modal
      title={t('helpTitle')} onClose={close} wide
      footer={<><ExportDiagnostics /><span className="grow" /><button type="button" className="btn primary" onClick={close} data-autofocus>{t('close')}</button></>}
    >
      <p className="lead">{t('helpIntro')}</p>
      <dl className="help">
        {builtIns.map((c) => (
          <div key={c.name}>
            <dt>
              <code>/{c.name}</code>
              {c.takes && <i> {t(c.takes)}</i>}
              {c.aliases?.map((a) => <code key={a} className="alias">/{a}</code>)}
            </dt>
            <dd>{t(c.about)}</dd>
          </div>
        ))}
      </dl>
      <h3>{t('helpKeys')}</h3>
      <dl className="help keys">
        <div><dt><kbd>Enter</kbd></dt><dd>{t('send')}</dd></div>
        <div><dt><kbd>Shift</kbd> <kbd>Enter</kbd></dt><dd>{t('keyNewLine')}</dd></div>
        <div><dt><kbd>/</kbd></dt><dd>{t('keySlash')}</dd></div>
        <div><dt><kbd>↑</kbd></dt><dd>{t('keyRecall')}</dd></div>
        <div><dt><kbd>Esc</kbd></dt><dd>{t('keyEscape')}</dd></div>
        <div><dt><kbd>{mod}</kbd> <kbd>N</kbd></dt><dd>{t('newChat')}</dd></div>
        <div><dt><kbd>{mod}</kbd> <kbd>K</kbd></dt><dd>{t('searchChats')}</dd></div>
        <div><dt><kbd>{mod}</kbd> <kbd>F</kbd></dt><dd>{t('keyFind')}</dd></div>
        <div><dt><kbd>{mod}</kbd> <kbd>B</kbd></dt><dd>{t('keyPane')}</dd></div>
        <div><dt><kbd>Ctrl</kbd> <kbd>`</kbd></dt><dd>{t('panelTerminal')}</dd></div>
        <div><dt><kbd>{mod}</kbd> <kbd>,</kbd></dt><dd>{t('settings')}</dd></div>
        <div><dt><kbd>{mod}</kbd> <kbd>+</kbd></dt><dd>{t('chatZoomIn')}</dd></div>
        <div><dt><kbd>{mod}</kbd> <kbd>-</kbd></dt><dd>{t('chatZoomOut')}</dd></div>
        <div><dt><kbd>{mod}</kbd> <kbd>0</kbd></dt><dd>{t('chatZoomReset')}</dd></div>
      </dl>
      <ul className="notes">
        <li>{t('helpUndoNote')}</li>
        <li>{t('helpLeftOut')}</li>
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
        <div className="home-mark"><Mark size={48} state="wink" /></div>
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

// --- Spark apps ---

/** The member's say before an app opens: who shares it, and what it asks to use. */
function AppAllow({ dialog }: { dialog: Extract<Dialog, { kind: 'app-allow' }> }) {
  const t = useT();
  const [busy, setBusy] = useState(false);
  const app = dialog.app;
  const allow = async () => {
    setBusy(true);
    if (!(await allowApp(app))) setBusy(false);
  };
  return (
    <Modal
      title={t('appAllowTitle', { name: app.name })} onClose={close} busy={busy}
      footer={
        <>
          <span className="grow" />
          <button type="button" className="btn" onClick={close} disabled={busy}>{t('cancel')}</button>
          <button type="button" className="btn primary" data-action="app-allow" onClick={() => void allow()} disabled={busy} data-autofocus>
            {busy ? <Spinner /> : null} {t('appAllow')}
          </button>
        </>
      }
    >
      <p className="lead">
        {app.local ? t('appAllowLocal') : app.mine ? t('appAllowMine') : t('appAllowShared', { owner: app.owner })}
      </p>
      {app.permissions.length > 0 ? (
        <>
          <p>{t('appAllowAsks')}</p>
          <ul className="app-asks-list">
            {app.permissions.map((p) => <li key={p}>{permissionText(t, p)}</li>)}
          </ul>
        </>
      ) : (
        <p>{t('appAllowNothing')}</p>
      )}
      <p className="muted">{t('appAllowNote')}</p>
    </Modal>
  );
}

/** An app asks to open an address in the browser: the member sees where it leads first. */
function AppLink({ dialog }: { dialog: Extract<Dialog, { kind: 'app-link' }> }) {
  const t = useT();
  const answer = (open: boolean) => {
    dialog.answer(open);
    close();
  };
  let host = dialog.url;
  try {
    host = new URL(dialog.url).host;
  } catch {
    // shown as it is
  }
  return (
    <Modal
      title={t('appLinkTitle', { host })} onClose={() => answer(false)}
      footer={
        <>
          <span className="grow" />
          <button type="button" className="btn" onClick={() => answer(false)} data-autofocus>{t('cancel')}</button>
          <button type="button" className="btn primary" onClick={() => answer(true)}>{t('appLinkOpen')}</button>
        </>
      }
    >
      <p className="lead">{t('appLinkBody', { app: dialog.app })}</p>
      <p className="selectable app-link-url">{dialog.url}</p>
    </Modal>
  );
}

/** What the member allowed an app, the folders they gave it, and taking it all back. */
function AppGrants({ dialog }: { dialog: Extract<Dialog, { kind: 'app-grants' }> }) {
  const t = useT();
  const app = dialog.app;
  const [grant, setGrant] = useState<AppGrant | null>(null);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    api.AppGrants(app.id).then(setGrant, (e) => setError(errorText(e)));
  }, [app.id]);
  const forget = async () => {
    setBusy(true);
    await forgetApp(app);
    setBusy(false);
  };
  return (
    <Modal
      title={t('appGrantsTitle', { name: app.name })} onClose={close} busy={busy}
      footer={
        <>
          <button type="button" className="btn danger" onClick={() => void forget()} disabled={busy || !grant?.allowed}>{t('appForget')}</button>
          <span className="grow" />
          <button type="button" className="btn primary" onClick={close} disabled={busy} data-autofocus>{t('done')}</button>
        </>
      }
    >
      {error && <div className="callout error"><IconAlert size={16} /><div>{error}</div></div>}
      {!grant && !error && <Spinner />}
      {grant && (
        <>
          <p className="lead">{grant.permissions.length ? t('appGrantsAllowed') : t('appAllowNothing')}</p>
          {grant.permissions.length > 0 && (
            <ul className="app-asks-list">{grant.permissions.map((p) => <li key={p}>{permissionText(t, p)}</li>)}</ul>
          )}
          {grant.permissions.includes('files') && (
            <>
              <p>{t('appGrantsFolders')}</p>
              {grant.folders.length ? (
                <ul className="app-asks-list selectable">{grant.folders.map((f) => <li key={f.id} title={f.path}>{f.path}</li>)}</ul>
              ) : (
                <p className="muted">{t('appGrantsNoFolders')}</p>
              )}
            </>
          )}
          <p className="muted">{t('appForgetNote')}</p>
        </>
      )}
    </Modal>
  );
}
