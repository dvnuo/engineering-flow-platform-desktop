// The connectors' proxy, as a part of this computer: how the tools Spark runs
// for the connectors reach Jira, AWS and the rest (internal/hosttools,
// proxy.go). The system's proxy, none, or one of the member's own with a user
// name and password. Kept on this computer: never sent to the Portal, nor into
// the assistants' sandbox. Spark's own requests to the Portal, its updates and
// the browser beside a conversation follow the system whatever is chosen.

import { useEffect, useState, type FormEvent } from 'react';
import { api, errorText, type ProxyInput, type ProxyMode, type ProxyTest, type ProxyView } from '../../api';
import { fail, loadProxy, saveProxy, toast, useStore, useT } from '../../store';
import { IconAlert, IconServer, IconShield } from '../../icons';
import { proxyProblem, savedPasswordFits } from '../../proxyForm';
import { Spinner } from '../Common';

export const PROXY = 'local:proxy';

const modes: ProxyMode[] = ['system', 'none', 'manual'];

/** What the form holds: the password as typed, never the one kept. */
interface Form {
  mode: ProxyMode;
  address: string;
  user: string;
  password: string;
  clearPassword: boolean;
  direct: string;
}

const formOf = (v: ProxyView): Form => ({
  mode: v.mode, address: v.address, user: v.user, password: '', clearPassword: false, direct: v.direct.join(', '),
});

const inputOf = (f: Form): ProxyInput => ({
  mode: f.mode, address: f.address.trim(), user: f.user.trim(), password: f.password, clearPassword: f.clearPassword,
  direct: f.direct.split(/[\s,;]+/).filter(Boolean),
});

const sameForm = (a: Form, b: Form) => a.mode === b.mode && a.address.trim() === b.address.trim() && a.user.trim() === b.user.trim()
  && a.password === b.password && a.clearPassword === b.clearPassword && inputOf(a).direct.join(',') === inputOf(b).direct.join(',');

/** The connector's panel. */
export function ProxyConnector() {
  const view = useStore((s) => s.proxy);
  useEffect(() => void loadProxy(), []);
  if (!view) return <Spinner />;
  return <ProxyPanel view={view} />;
}

function ProxyPanel({ view }: { view: ProxyView }) {
  const t = useT();
  const [form, setForm] = useState<Form>(() => formOf(view));
  const [busy, setBusy] = useState(false);
  // A new view (saved here, or read again) is what the form starts from.
  useEffect(() => setForm(formOf(view)), [view]);
  const patch = (p: Partial<Form>) => setForm((f) => ({ ...f, ...p }));
  const dirty = !sameForm(form, formOf(view));
  const save = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    try {
      await saveProxy(inputOf(form));
      toast(t('proxySaved'));
    } catch (err) {
      fail(err);
    } finally {
      setBusy(false);
    }
  };
  const modeWords: Record<ProxyMode, [string, string]> = {
    system: [t('proxySystem'), t('proxySystemHint')],
    none: [t('proxyNone'), t('proxyNoneHint')],
    manual: [t('proxyManual'), t('proxyManualHint')],
  };
  // The saved password goes with the saved proxy and user name alone: typed
  // for another, the form says it is left behind.
  const keptPassword = savedPasswordFits(view, form.address, form.user) && !form.clearPassword;
  const leftBehind = view.hasPassword && !form.clearPassword && !keptPassword && form.mode === 'manual' && !form.password;
  const problem = proxyProblem(inputOf(form));
  return (
    <section className="panel" data-panel={PROXY} data-mode={view.mode}>
      <div className="panel-head">
        <span className="panel-icon"><IconServer size={18} /></span>
        <div className="panel-title">
          <h1>{t('proxyConnector')}</h1>
          <div className="panel-sub">
            <span className="dot ready" />
            <span>{modeWords[view.mode][0]}</span>
            <span className="tag">{t('thisComputer')}</span>
          </div>
        </div>
        <span className="grow" />
        {busy && <Spinner />}
      </div>
      <p className="panel-text">{t('proxyHint')}</p>
      <div className="notice" data-note="local-only">
        <IconShield size={14} />
        <span>{t('proxyLocalOnly')}</span>
      </div>
      {view.problem && <div className="callout error selectable"><IconAlert size={16} /><div>{view.problem}</div></div>}
      <form className="proxy-form" data-form="proxy" onSubmit={(e) => void save(e)} autoComplete="off">
        <div className="choices" role="radiogroup" aria-label={t('proxyConnector')}>
          {modes.map((m) => (
            <label key={m} className="choice share-choice" data-proxy-mode={m}>
              <input type="radio" name="proxy-mode" value={m} checked={form.mode === m} disabled={busy} onChange={() => patch({ mode: m })} />
              <span className="share-choice-text">
                <span>{modeWords[m][0]}</span>
                <small>{modeWords[m][1]}</small>
              </span>
            </label>
          ))}
        </div>
        {form.mode === 'manual' && (
          <div className="conn-grid proxy-fields">
            <label className="field">
              <span>{t('proxyAddress')}</span>
              <input
                value={form.address} onChange={(e) => patch({ address: e.target.value })} spellCheck={false} placeholder="proxy.example.com:8080"
                data-field="proxy-address" required
              />
              <small>{t('proxyAddressHint')}</small>
              {/^\s*https:\/\//i.test(form.address) && <small data-note="proxy-https-mobile">{t('proxyHttpsMobile')}</small>}
            </label>
            <label className="field">
              <span>{t('proxyUser')}</span>
              <input value={form.user} onChange={(e) => patch({ user: e.target.value })} spellCheck={false} autoComplete="off" data-field="proxy-user" />
              <small>{t('proxyUserHint')}</small>
            </label>
            <label className="field">
              <span>{t('proxyPassword')}</span>
              <input
                type="password" value={form.password} autoComplete="new-password" data-field="proxy-password"
                onChange={(e) => patch({ password: e.target.value, clearPassword: false })}
                placeholder={keptPassword ? t('browserLoginKept') : ''}
              />
              <small data-note={leftBehind ? 'password-left-behind' : undefined}>
                {form.clearPassword ? t('proxyPasswordWillGo') : leftBehind ? t('proxyPasswordNotKept') : t('proxyPasswordHint')}
                {keptPassword && (
                  <>{' '}<button type="button" className="link-btn" data-action="proxy-password-clear" onClick={() => patch({ password: '', clearPassword: true })}>{t('proxyPasswordClear')}</button></>
                )}
              </small>
            </label>
            <label className="field wide-field">
              <span>{t('proxyDirect')}</span>
              <input
                value={form.direct} onChange={(e) => patch({ direct: e.target.value })} spellCheck={false} placeholder=".corp.example, 10.1.2.3"
                data-field="proxy-direct"
              />
              <small>{t('proxyDirectHint', { always: view.always.join(', ') })}</small>
            </label>
          </div>
        )}
        {problem && (
          <div className="callout error selectable" data-proxy-problem={problem.key}><IconAlert size={16} /><div>{t(problem.key, problem.vars)}</div></div>
        )}
        <div className="panel-actions">
          <button type="submit" className="btn small primary" data-action="proxy-save" disabled={busy || !dirty || !!problem}>{t('save')}</button>
          {dirty && <button type="button" className="btn small" disabled={busy} onClick={() => setForm(formOf(view))}>{t('cancel')}</button>}
        </div>
      </form>
      <ul className="notes">
        <li>{t('proxyNoteNext')}</li>
        <li>{t('proxyNoteOwn')}</li>
      </ul>
      <ProxyTry view={view} form={form} blocked={!!problem} useHttp={() => patch({ address: form.address.trim().replace(/^https:\/\//i, 'http://') })} />
    </section>
  );
}

/**
 * The Test: an address reached through the setting as the form has it.
 * useHttp changes the form's https:// proxy to http://; nothing is saved until Save.
 */
function ProxyTry({ view, form, blocked, useHttp }: { view: ProxyView; form: Form; blocked: boolean; useHttp: () => void }) {
  const t = useT();
  const [address, setAddress] = useState(view.suggest);
  const [ran, setRan] = useState<{ busy: boolean; result?: ProxyTest; error?: string } | null>(null);
  useEffect(() => setAddress((a) => a || view.suggest), [view.suggest]);
  const run = async (e: FormEvent) => {
    e.preventDefault();
    setRan({ busy: true });
    try {
      setRan({ busy: false, result: await api.TestConnectorProxy(inputOf(form), address.trim()) });
    } catch (err) {
      setRan({ busy: false, error: errorText(err) });
    }
  };
  return (
    <>
      <h2 className="page-section">{t('proxyTestTitle')}</h2>
      <p className="panel-text">{t('proxyTestHint')}</p>
      <form className="proxy-test" data-form="proxy-test" onSubmit={(e) => void run(e)}>
        <input
          value={address} onChange={(e) => setAddress(e.target.value)} spellCheck={false} placeholder="https://jira.example.com"
          aria-label={t('proxyTestAddress')} data-field="proxy-test-address"
        />
        <button type="submit" className="btn small" data-action="proxy-test" disabled={ran?.busy || !address.trim() || blocked}>{t('connTest')}</button>
      </form>
      {ran && <TestSaid ran={ran} useHttp={useHttp} />}
    </>
  );
}

function TestSaid({ ran, useHttp }: { ran: { busy: boolean; result?: ProxyTest; error?: string }; useHttp: () => void }) {
  const t = useT();
  if (ran.busy) return <p className="conn-test-result" data-test-result="busy">{t('proxyTesting')}</p>;
  if (ran.error) return <p className="conn-test-result bad selectable" data-test-result="error">{ran.error}</p>;
  const r = ran.result!;
  const vars = { address: r.address, proxy: r.via, status: String(r.status ?? '') };
  let words: string;
  switch (r.outcome) {
    case 'reached': words = t(r.via ? 'proxyTestReachedVia' : 'proxyTestReachedDirect', vars); break;
    case 'proxy_auth': words = t('proxyTestAuth', vars); break;
    case 'proxy_refused': words = t('proxyTestRefused', vars); break;
    case 'proxy_unreachable': words = t('proxyTestProxyDown', vars); break;
    case 'no_route': words = r.via ? t(r.status ? 'proxyTestNoRouteStatus' : 'proxyTestNoRoute', vars) : t('proxyTestNoRouteDirect', vars); break;
    case 'certificate': words = t('proxyTestCertificate', vars); break;
    case 'proxy_is_http': words = t('proxyTestIsHttp', vars); break;
    default: words = t('proxyTestFailed', vars);
  }
  return (
    <p className={`conn-test-result selectable${r.outcome === 'reached' ? ' ok' : ' bad'}`} data-test-result={r.outcome}>
      {words}
      {r.outcome === 'proxy_is_http' && (
        <>{' '}<button type="button" className="link-btn" data-action="proxy-use-http" onClick={useHttp}>{t('proxyUseHttp')}</button></>
      )}
      {r.detail && <small>{r.detail}</small>}
    </p>
  );
}
