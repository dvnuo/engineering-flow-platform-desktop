// Sharing a conversation: a read-only copy of it on the EFP Portal, opened in
// a browser by the people it is shared with. Offered only to a member signed
// in to the Portal; who may open the link is picked as on the Portal: the
// member's group, every member of the Portal, or anyone with the link (where
// the Portal allows that).

import { useEffect, useState, type ReactNode } from 'react';
import { api, errorText, type Session, type ShareScope, type ShareState } from '../../api';
import { openDialog, sessionTitle, useStore, useT } from '../../store';
import { IconBuilding, IconCheck, IconCopy, IconGlobe, IconUsers } from '../../icons';
import { copyText, Modal, Spinner } from '../Common';

const close = () => openDialog(null);

type Busy = '' | 'load' | 'share' | 'scope' | 'stop';

export function ShareDialog({ agent, session }: { agent: string; session: Session }) {
  const t = useT();
  const lang = useStore((s) => s.lang);
  const [state, setState] = useState<ShareState | null>(null);
  const [scope, setScope] = useState<ShareScope>('group');
  const [busy, setBusy] = useState<Busy>('load');
  const [error, setError] = useState('');
  const [copied, setCopied] = useState(false);

  const take = (next: ShareState) => {
    setState(next);
    if (next.scope) setScope(next.scope);
  };
  useEffect(() => {
    api.ShareState(agent, session.id).then(take, (e) => setError(errorText(e))).finally(() => setBusy(''));
  }, [agent, session.id]);

  const shared = !!state?.shared;
  const run = async (kind: Busy, work: () => Promise<ShareState>) => {
    setBusy(kind);
    setError('');
    try {
      take(await work());
    } catch (e) {
      setError(errorText(e));
      if (state?.scope) setScope(state.scope); // the audience stays what it was
    } finally {
      setBusy('');
    }
  };
  const share = () => run('share', () => api.ShareSession(agent, session.id, scope));
  const pick = (value: ShareScope) => {
    setScope(value);
    if (shared && value !== state?.scope) void run('scope', () => api.SetShareScope(agent, session.id, value));
  };
  const stop = async () => {
    setBusy('stop');
    setError('');
    try {
      await api.Unshare(agent, session.id);
      setState((s) => (s ? { ...s, shared: false, url: undefined, scope: undefined } : s));
    } catch (e) {
      setError(errorText(e));
    } finally {
      setBusy('');
    }
  };
  const when = (text?: string) => {
    const at = new Date(text ?? '');
    return Number.isNaN(at.getTime()) ? '' : at.toLocaleString(lang, { dateStyle: 'medium', timeStyle: 'short' });
  };

  const options: Array<{ value: ShareScope; icon: ReactNode; label: string; hint: string; off?: boolean }> = [
    {
      value: 'group', icon: <IconUsers size={16} />,
      label: state?.groupName ? t('shareGroupNamed', { group: state.groupName }) : t('shareGroup'), hint: t('shareGroupHint'),
    },
    { value: 'members', icon: <IconBuilding size={16} />, label: t('shareMembers'), hint: t('shareMembersHint') },
    {
      value: 'anyone', icon: <IconGlobe size={16} />, label: t('shareAnyone'),
      hint: state && !state.anyoneEnabled ? t('shareAnyoneOff') : t('shareAnyoneHint'), off: !!state && !state.anyoneEnabled,
    },
  ];
  const working = busy !== '';

  return (
    <Modal
      title={t('shareTitle')} onClose={close} busy={busy === 'share' || busy === 'stop'} wide
      footer={
        <>
          {shared && (
            <button type="button" className="btn ghost danger-text" onClick={() => void stop()} disabled={working} data-action="share-stop">
              {busy === 'stop' ? <Spinner size={12} /> : t('shareStop')}
            </button>
          )}
          <span className="grow" />
          {shared ? (
            <button type="button" className="btn primary" onClick={close} disabled={busy === 'share' || busy === 'stop'} data-autofocus>{t('done')}</button>
          ) : (
            <>
              <button type="button" className="btn" onClick={close} disabled={busy === 'share'}>{t('cancel')}</button>
              <button type="button" className="btn primary" onClick={() => void share()} disabled={working || !state} data-action="share-create">
                {busy === 'share' ? <Spinner size={12} /> : t('shareCreate')}
              </button>
            </>
          )}
        </>
      }
    >
      <p className="lead">{t('shareLead', { title: sessionTitle(session, t('untitled')) })}</p>
      {busy === 'load' && <div className="share-loading"><Spinner /> {t('shareChecking')}</div>}
      {state && (
        <div className="choices" role="radiogroup" aria-label={t('shareWho')}>
          {options.map((o) => (
            <label key={o.value} className={`choice share-choice${o.off ? ' off' : ''}`}>
              <input
                type="radio" name="share-scope" value={o.value} checked={scope === o.value} disabled={working || (o.off && scope !== o.value)}
                onChange={() => pick(o.value)}
              />
              <span className="share-choice-icon">{o.icon}</span>
              <span className="share-choice-text">
                <span>{o.label}</span>
                <small>{o.hint}</small>
              </span>
              {busy === 'scope' && scope === o.value && <Spinner size={12} />}
            </label>
          ))}
        </div>
      )}
      {shared && state?.url && (
        <div className="share-link">
          <div className="share-link-row">
            <input readOnly value={state.url} aria-label={t('shareLink')} onFocus={(e) => e.currentTarget.select()} />
            <button
              type="button" className="btn" data-action="share-copy"
              onClick={() => void copyText(state.url!).then((ok) => {
                setCopied(ok);
                setTimeout(() => setCopied(false), 1600);
              })}
            >
              {copied ? <IconCheck size={14} /> : <IconCopy size={14} />} {copied ? t('copied') : t('shareCopyLink')}
            </button>
            <button type="button" className="btn" onClick={() => void api.OpenExternal(state.url!)}>{t('shareOpen')}</button>
          </div>
          <div className="share-meta">
            <span>{t('shareUpdated', { time: when(state.updated) })}</span>
            <button type="button" className="link-btn" onClick={() => void share()} disabled={working} data-action="share-update">
              {busy === 'share' ? <Spinner size={11} /> : t('shareUpdate')}
            </button>
          </div>
        </div>
      )}
      {error && <div className="callout error share-error"><div>{error}</div></div>}
    </Modal>
  );
}
