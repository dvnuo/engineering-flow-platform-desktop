// The browser beside a conversation, as a connector of this computer: its
// switch, its named profiles, the sign-ins the member saved for the
// assistants, and a way to forget what it keeps. All of it stays on this
// computer (internal/browser): nothing here goes to the Portal, or into the
// assistants' sandbox.

import { useEffect, useState, type FormEvent } from 'react';
import {
  anyProfile, api, errorText, on, profileColors, type BrowserLogin, type BrowserLoginInput, type BrowserProfile, type ProfileColor,
} from '../../api';
import { fail, loadBrowserProfiles, saveSettings, toast, useStore, useT } from '../../store';
import { IconAlert, IconGlobe, IconShield } from '../../icons';
import { Spinner } from '../Common';

export const BROWSER = 'local:browser';

/** The connector's panel. */
export function BrowserConnector() {
  const t = useT();
  const env = useStore((s) => s.env);
  const off = env?.settings.noBrowser === true;
  const [switching, setSwitching] = useState(false);
  const flip = async () => {
    if (!env) return;
    setSwitching(true);
    await saveSettings({ ...env.settings, noBrowser: !off });
    setSwitching(false);
  };
  useEffect(loadBrowserProfiles, []);
  return (
    <section className="panel" data-panel={BROWSER}>
      <div className="panel-head">
        <span className="panel-icon"><IconGlobe size={18} /></span>
        <div className="panel-title">
          <h1>{t('browserConnector')}</h1>
          <div className="panel-sub">
            <span className={`dot ${off ? 'stopped' : 'ready'}`} />
            <span>{off ? t('browserOff') : t('browserOn')}</span>
            <span className="tag">{t('thisComputer')}</span>
          </div>
        </div>
        <span className="grow" />
        {switching && <Spinner />}
        <button
          type="button" role="switch" aria-checked={!off} aria-label={t('enabled')} className="toggle" disabled={switching || !env}
          data-action="browser-switch" onClick={() => void flip()}
        />
      </div>
      <p className="panel-text">{t('browserSettingHint')}</p>
      <div className="notice" data-note="local-only">
        <IconShield size={14} />
        <span>{t('browserLocalOnly')}</span>
      </div>
      <Profiles />
      <Logins />
      <ClearData />
    </section>
  );
}

/** The colour dot of a profile; the shared profile has none of its own. */
export function ProfileDot({ color }: { color: string }) {
  return <span className={`profile-dot${color ? ` c-${color}` : ''}`} aria-hidden />;
}

function ColorPick({ value, onPick, disabled }: { value: string; onPick: (c: ProfileColor) => void; disabled?: boolean }) {
  const t = useT();
  return (
    <span className="profile-colors" role="radiogroup" aria-label={t('browserProfileColor')}>
      {profileColors.map((c) => (
        <button
          key={c} type="button" role="radio" aria-checked={value === c} aria-label={c} className={`profile-color c-${c}${value === c ? ' on' : ''}`}
          disabled={disabled} onClick={() => onPick(c)}
        />
      ))}
    </span>
  );
}

function Profiles() {
  const t = useT();
  const profiles = useStore((s) => s.browserProfiles);
  const [name, setName] = useState('');
  const [color, setColor] = useState<ProfileColor | ''>('');
  const [busy, setBusy] = useState(false);
  const add = async (e: FormEvent) => {
    e.preventDefault();
    if (!name.trim()) return;
    setBusy(true);
    try {
      await api.BrowserAddProfile(name.trim(), color);
      setName('');
      setColor('');
    } catch (err) {
      fail(err);
    } finally {
      setBusy(false);
    }
  };
  return (
    <>
      <h2 className="page-section">{t('browserProfiles')}</h2>
      <div className="conn-rows">
        <div className="conn-card" data-profile="shared">
          <div className="conn-card-head">
            <ProfileDot color="" />
            <b>{t('browserSharedProfile')}</b>
          </div>
          <p className="conn-card-text">{t('browserSharedNote')}</p>
        </div>
        {profiles === null && <Spinner />}
        {profiles?.map((p) => <ProfileCard key={p.id} profile={p} />)}
      </div>
      <form className="profile-add" onSubmit={(e) => void add(e)}>
        <input
          value={name} onChange={(e) => setName(e.target.value)} placeholder={t('browserProfileName')} aria-label={t('browserProfileName')}
          maxLength={40} spellCheck={false} data-field="profile-name"
        />
        <ColorPick value={color} onPick={setColor} disabled={busy} />
        <button type="submit" className="btn small" data-action="profile-add" disabled={busy || !name.trim()}>{t('browserAddProfile')}</button>
      </form>
      <ul className="notes">
        <li>{t('browserProfilesNote')}</li>
      </ul>
    </>
  );
}

function ProfileCard({ profile: p }: { profile: BrowserProfile }) {
  const t = useT();
  const [name, setName] = useState(p.name);
  const [sure, setSure] = useState<'' | 'clear' | 'delete'>('');
  const [busy, setBusy] = useState(false);
  useEffect(() => setName(p.name), [p.name]);
  const run = async (f: () => Promise<void>, done?: string) => {
    setBusy(true);
    try {
      await f();
      if (done) toast(done);
      setSure('');
    } catch (err) {
      fail(err);
    } finally {
      setBusy(false);
    }
  };
  const rename = () => {
    const typed = name.trim();
    if (!typed || typed === p.name) {
      setName(p.name);
      return;
    }
    void run(() => api.BrowserSaveProfile(p.id, typed, p.color));
  };
  return (
    <div className="conn-card" data-profile={p.name}>
      <div className="conn-card-head">
        <ProfileDot color={p.color} />
        <input
          className="profile-name" value={name} maxLength={40} spellCheck={false} aria-label={t('browserProfileName')} disabled={busy}
          onChange={(e) => setName(e.target.value)} onBlur={rename}
          onKeyDown={(e) => {
            if (e.key === 'Enter') e.currentTarget.blur();
            if (e.key === 'Escape') { setName(p.name); e.currentTarget.blur(); }
          }}
        />
        <span className="grow" />
        <ColorPick value={p.color} disabled={busy} onPick={(c) => void run(() => api.BrowserSaveProfile(p.id, p.name, c))} />
      </div>
      {sure ? (
        <p className="conn-card-text">
          {sure === 'clear' ? t('browserProfileClearSure', { name: p.name }) : t('browserProfileDeleteSure', { name: p.name })}{' '}
          <button
            type="button" className="link-btn danger" data-action={`profile-${sure}-yes`} disabled={busy}
            onClick={() => void run(
              () => (sure === 'clear' ? api.BrowserClearProfile(p.id) : api.BrowserDeleteProfile(p.id)),
              sure === 'clear' ? t('browserProfileCleared', { name: p.name }) : undefined,
            )}
          >
            {sure === 'clear' ? t('browserClearYes') : t('delete')}
          </button>
          {' · '}
          <button type="button" className="link-btn" disabled={busy} onClick={() => setSure('')}>{t('cancel')}</button>
        </p>
      ) : (
        <p className="conn-card-text">
          <button type="button" className="link-btn" data-action="profile-clear" onClick={() => setSure('clear')}>{t('browserProfileClear')}</button>
          {' · '}
          <button type="button" className="link-btn danger" data-action="profile-delete" onClick={() => setSure('delete')}>{t('delete')}</button>
        </p>
      )}
    </div>
  );
}

/** Where a saved sign-in may be used, as the member reads it. */
function profileWords(id: string, profiles: BrowserProfile[] | null, t: ReturnType<typeof useT>) {
  if (id === anyProfile) return t('browserAnyProfile');
  if (id === '') return t('browserSharedProfile');
  return profiles?.find((p) => p.id === id)?.name ?? t('browserGoneProfile');
}

function Logins() {
  const t = useT();
  const [list, setList] = useState<BrowserLogin[] | null>(null);
  const [error, setError] = useState('');
  const [editing, setEditing] = useState<BrowserLogin | 'new' | null>(null);
  const profiles = useStore((s) => s.browserProfiles);
  const lang = useStore((s) => s.lang);
  const load = () => void api.BrowserLogins().then((l) => { setList(l ?? []); setError(''); }).catch((e) => setError(errorText(e)));
  useEffect(load, []);
  // A sign-in used meanwhile: when, and by whom.
  useEffect(() => on('browser:signed', load), []);
  const remove = async (l: BrowserLogin) => {
    try {
      await api.BrowserDeleteLogin(l.id);
      load();
    } catch (err) {
      fail(err);
    }
  };
  return (
    <>
      <h2 className="page-section">{t('browserLogins')}</h2>
      {error && <div className="callout error selectable"><IconAlert size={16} /><div>{error}</div></div>}
      {list === null && !error && <Spinner />}
      {list && list.length === 0 && editing === null && <div className="notice">{t('browserLoginsNone')}</div>}
      <div className="conn-rows">
        {list?.map((l) => (editing !== null && editing !== 'new' && editing.id === l.id ? (
          <LoginForm key={l.id} login={l} onDone={() => { setEditing(null); load(); }} />
        ) : (
          <div key={l.id} className="conn-card" data-login={l.name}>
            <div className="conn-card-head">
              <b>{l.name}</b>
              <span className="grow" />
              {l.ask ? <span className="tag">{t('browserLoginAsks')}</span> : <span className="tag">{t('browserLoginNoAsk')}</span>}
              {l.hasCode && <span className="tag">{t('browserLoginCode')}</span>}
            </div>
            <dl className="facts plain">
              <dt>{t('browserLoginSites')}</dt><dd>{l.sites.join(', ')}</dd>
              {l.user && (<><dt>{t('browserLoginUser')}</dt><dd>{l.user}</dd></>)}
              <dt>{t('browserLoginProfile')}</dt><dd>{profileWords(l.profile, profiles, t)}</dd>
              <dt>{t('browserLoginAgents')}</dt><dd>{l.agents.length ? l.agents.join(', ') : t('browserLoginEveryAgent')}</dd>
              {l.used > 0 && (<><dt>{t('browserLoginUsed')}</dt><dd>{new Date(l.used * 1000).toLocaleString(lang)}{l.usedBy ? ` · ${l.usedBy}` : ''}</dd></>)}
            </dl>
            <p className="conn-card-text">
              <button type="button" className="link-btn" data-action="login-edit" disabled={editing !== null} onClick={() => setEditing(l)}>{t('browserLoginEdit')}</button>
              {' · '}
              <button type="button" className="link-btn danger" data-action="login-delete" onClick={() => void remove(l)}>{t('delete')}</button>
            </p>
          </div>
        )))}
        {editing === 'new' && <LoginForm onDone={() => { setEditing(null); load(); }} />}
      </div>
      {editing === null && list !== null && (
        <div className="panel-actions">
          <button type="button" className="btn small" data-action="login-add" onClick={() => setEditing('new')}>{t('browserAddLogin')}</button>
        </div>
      )}
      <ul className="notes">
        <li>{t('browserLoginsNote')}</li>
        <li>{t('browserLoginsSites')}</li>
        <li>{t('browserLoginsCode')}</li>
      </ul>
    </>
  );
}

/** Adds a sign-in, or changes one: its password and code key are never shown again, only replaced. */
function LoginForm({ login, onDone }: { login?: BrowserLogin; onDone: () => void }) {
  const t = useT();
  const profiles = useStore((s) => s.browserProfiles);
  const agents = useStore((s) => s.agents).filter((a) => a.managed).map((a) => a.name);
  const [form, setForm] = useState<BrowserLoginInput>({
    id: login?.id ?? '', name: login?.name ?? '', sites: login?.sites ?? [], profile: login?.profile ?? anyProfile, agents: login?.agents ?? [],
    ask: login?.ask ?? true, user: login?.user ?? '', password: '', code: '', noCode: false,
  });
  const [sites, setSites] = useState((login?.sites ?? []).join(', '));
  const [busy, setBusy] = useState(false);
  const patch = (p: Partial<BrowserLoginInput>) => setForm((f) => ({ ...f, ...p }));
  const save = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    try {
      await api.BrowserSaveLogin({ ...form, name: form.name.trim(), user: form.user.trim(), sites: sites.split(/[\s,]+/).filter(Boolean) });
      onDone();
    } catch (err) {
      fail(err);
    } finally {
      setBusy(false);
    }
  };
  return (
    <form className="conn-card conn-form login-form" data-form="login" onSubmit={(e) => void save(e)} autoComplete="off">
      <div className="conn-card-head"><b>{login ? login.name : t('browserAddLogin')}</b></div>
      <div className="conn-grid">
        <label className="field">
          <span>{t('browserLoginName')}</span>
          <input value={form.name} onChange={(e) => patch({ name: e.target.value })} spellCheck={false} maxLength={60} data-field="login-name" required />
        </label>
        <label className="field">
          <span>{t('browserLoginSites')}</span>
          <input value={sites} onChange={(e) => setSites(e.target.value)} spellCheck={false} placeholder="signin.aws.amazon.com" data-field="login-sites" required />
          <small>{t('browserLoginSitesHint')}</small>
        </label>
        <label className="field">
          <span>{t('browserLoginUser')}</span>
          <input value={form.user} onChange={(e) => patch({ user: e.target.value })} spellCheck={false} autoComplete="off" data-field="login-user" />
        </label>
        <label className="field">
          <span>{t('browserLoginPassword')}</span>
          <input
            type="password" value={form.password} onChange={(e) => patch({ password: e.target.value })} autoComplete="new-password"
            placeholder={login?.hasPassword ? t('browserLoginKept') : ''} data-field="login-password" required={!login}
          />
        </label>
        <label className="field">
          <span>{t('browserLoginProfile')}</span>
          <select value={form.profile} onChange={(e) => patch({ profile: e.target.value })} data-field="login-profile">
            <option value={anyProfile}>{t('browserAnyProfile')}</option>
            <option value="">{t('browserSharedProfile')}</option>
            {profiles?.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
            {form.profile !== anyProfile && form.profile !== '' && !profiles?.some((p) => p.id === form.profile) && (
              <option value={form.profile}>{t('browserGoneProfile')}</option>
            )}
          </select>
        </label>
        <label className="field">
          <span>{t('browserLoginCodeKey')}</span>
          <input
            type="password" value={form.code} onChange={(e) => patch({ code: e.target.value, noCode: false })} autoComplete="off" spellCheck={false}
            placeholder={login?.hasCode && !form.noCode ? t('browserLoginKept') : t('browserLoginCodeNone')} data-field="login-code"
          />
          <small>
            {t('browserLoginCodeHint')}
            {login?.hasCode && !form.noCode && (
              <>{' '}<button type="button" className="link-btn" onClick={() => patch({ code: '', noCode: true })}>{t('browserLoginCodeRemove')}</button></>
            )}
          </small>
        </label>
        {agents.length > 1 && (
          <div className="field multi-field">
            <span>{t('browserLoginAgents')}</span>
            <div className="conn-choices">
              {agents.map((a) => (
                <label key={a} className={`conn-choice${form.agents.includes(a) ? ' on' : ''}`}>
                  <input
                    type="checkbox" checked={form.agents.includes(a)}
                    onChange={(e) => patch({ agents: e.target.checked ? [...form.agents, a] : form.agents.filter((x) => x !== a) })}
                  />
                  {a}
                </label>
              ))}
            </div>
            <small>{t('browserLoginAgentsHint')}</small>
          </div>
        )}
        <div className="field toggle-field">
          <span>{t('browserLoginAsk')}</span>
          <button type="button" role="switch" aria-checked={form.ask} aria-label={t('browserLoginAsk')} className="toggle" data-field="login-ask" onClick={() => patch({ ask: !form.ask })} />
          <small>{t('browserLoginAskHint')}</small>
        </div>
      </div>
      <div className="panel-actions">
        <button type="submit" className="btn small primary" data-action="login-save" disabled={busy}>{t('save')}</button>
        <button type="button" className="btn small" disabled={busy} onClick={onDone}>{t('cancel')}</button>
      </div>
    </form>
  );
}

function ClearData() {
  const t = useT();
  const [sure, setSure] = useState(false);
  const [busy, setBusy] = useState(false);
  const clear = async () => {
    setBusy(true);
    try {
      await api.BrowserClear();
      toast(t('browserCleared'));
      setSure(false);
    } catch (e) {
      fail(e);
    } finally {
      setBusy(false);
    }
  };
  return (
    <>
      <h2 className="page-section">{t('browserData')}</h2>
      <p className="panel-text">
        {sure ? (
          <>
            {t('browserClearSure')}{' '}
            <button type="button" className="link-btn danger" data-action="browser-clear-yes" disabled={busy} onClick={() => void clear()}>{t('browserClearYes')}</button>
            {' · '}
            <button type="button" className="link-btn" disabled={busy} onClick={() => setSure(false)}>{t('cancel')}</button>
          </>
        ) : (
          <>
            {t('browserDataNote')}{' '}
            <button type="button" className="link-btn" data-action="browser-clear" onClick={() => setSure(true)}>{t('browserClear')}</button>
          </>
        )}
      </p>
    </>
  );
}
