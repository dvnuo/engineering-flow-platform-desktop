// The card of a change to a connector that the main assistant proposed in this
// conversation (efp connector propose): nothing changes until the member saves
// it here. A credential is typed on the card and goes from here to the Portal:
// it is in no command the assistant ran and in nothing the conversation keeps.

import { useState } from 'react';
import { api, errorText, type CardTest, type ConnectorProposal } from '../../api';
import { chatOf, declineProposal, openConnector, savedShown, saveProposal, setView, useStore, useT } from '../../store';
import { IconAlert, IconPlug } from '../../icons';
import { Spinner } from '../Common';
import { CopyDetails } from './ConnectorForm';

/** The changes proposed in this conversation: the ones that wait, and the ones the member saved since its last message. */
export function useConnectorProposals(agent: string, session: string): ConnectorProposal[] {
  const list = useStore((s) => s.proposals);
  const messages = useStore((s) => chatOf(s, agent, session).messages);
  return list.filter((p) => p.agent === agent && !!session && p.session === session &&
    (p.state === 'proposed' || (p.state === 'saved' && savedShown(p, messages))));
}

/** What a proposal changes, line by line. */
function Changes({ proposal: p }: { proposal: ConnectorProposal }) {
  const t = useT();
  const fields = p.fields ?? [];
  return (
    <div className="conn-proposal-changes">
      {p.mode && <div data-change="mode">{t(p.mode === 'custom' ? 'connProposalModeCustom' : 'connProposalModeSystem')}</div>}
      {p.card && (
        <div className="conn-proposal-card" data-change="card">
          {t(p.cardDo === 'add' ? 'connProposalAdd' : p.cardDo === 'remove' ? 'connProposalRemove' : 'connProposalCard', { name: p.card })}
        </div>
      )}
      {fields.length > 0 && (
        <dl>
          {fields.map((f) => (
            <div key={f.name} data-change={f.name}>
              <dt>{f.label}</dt>
              <dd className="selectable">
                {p.cardDo !== 'add' && <><span className="conn-proposal-was">{f.was || t('connProposalNothing')}</span>{' → '}</>}
                <b>{f.to || t('connProposalNothing')}</b>
              </dd>
            </div>
          ))}
        </dl>
      )}
      {p.switch && <div data-change="switch">{t(p.switch === 'on' ? 'connProposalSwitchOn' : 'connProposalSwitchOff')}</div>}
    </div>
  );
}

/** A saved one: a line that says what was saved, with a test of it on this computer. */
export function ConnectorNote({ proposal: p }: { proposal: ConnectorProposal }) {
  const t = useT();
  const ready = useStore((s) => s.tools?.connectors.find((c) => c.id === p.connector)?.state === 'ready');
  const single = useStore((s) => s.single !== null);
  const [test, setTest] = useState<{ busy: boolean; result?: CardTest; error?: string } | null>(null);
  // Card by card, the card this change was about, by the name the change gave
  // it; a connector that is one sign-in, as a whole. A card the change switched
  // off, or left with no address, is not handed to the tool, and is not tested
  // (usable, which Go reads from the connector's form).
  const name = p.fields?.find((f) => f.name === 'name')?.to || p.card || '';
  const card = p.test === 'whole' ? '' : name;
  const testable = ready && !!p.test && p.cardDo !== 'remove' && p.usable && (p.test === 'whole' || (!!card && p.list === p.test));
  const run = async () => {
    setTest({ busy: true });
    try {
      setTest({ busy: false, result: await api.TestConnectorCard(p.connector, card) });
    } catch (e) {
      setTest({ busy: false, error: errorText(e) });
    }
  };
  const r = test?.result;
  return (
    <div className="notice schedule-note conn-proposal-note" data-connector-note={p.id}>
      <IconPlug size={14} />
      <span>{t('connProposalSaved', { name: name ? `${p.title} · ${name}` : p.title })}</span>
      {testable && !test?.busy && (
        <button type="button" className="link-btn" data-action="proposal-test" onClick={() => void run()}>{t('connTest')}</button>
      )}
      {test?.busy && <span className="conn-test-result">{t('connTesting')}</span>}
      {test?.error && <span className="conn-test-result bad selectable" data-test-result="error">{test.error}</span>}
      {r && r.ok && (
        <span className={`conn-test-result${r.anonymous ? '' : ' ok'}`} data-test-result={r.anonymous ? 'anonymous' : 'ok'}>
          {r.anonymous ? t('connTestAnonymous') : r.who ? t('connTestOkAs', { who: r.who }) : t('connTestOk')}
        </span>
      )}
      {r && !r.ok && (
        <span className="conn-test-result bad selectable" data-test-result="failed">
          {r.message}{r.hint && <small>{r.hint}</small>}{r.logId && <CopyDetails logId={r.logId} />}
        </span>
      )}
      {/* The connectors' pages are in the main window. */}
      {!single && (
        <button type="button" className="link-btn" onClick={() => { setView('connectors'); openConnector(`tool:${p.connector}`); }}>{t('connProposalOpen')}</button>
      )}
    </div>
  );
}

/**
 * A proposed change's card. turn: a turn runs in the conversation. The card
 * stays through it and can be typed in, but is answered once it is over: the
 * turn may propose the same card again, in place of this one.
 */
export function ConnectorProposalCard({ proposal: p, turn }: { proposal: ConnectorProposal; turn: boolean }) {
  const t = useT();
  const single = useStore((s) => s.single !== null);
  const [busy, setBusy] = useState('');
  const [typed, setTyped] = useState<Record<string, string>>({});
  const asks = p.asks ?? [];
  const answerable = !busy && !turn;
  const act = async (what: string, run: () => Promise<unknown>) => {
    setBusy(what);
    await run();
    setBusy('');
  };
  return (
    <div className="permission proposal conn-proposal" role="group" aria-label={t('connProposalTitle')} data-connector-proposal={p.id}>
      <div className="permission-head">
        <IconPlug size={16} />
        <b>{t('connProposalTitle')}</b>
        <span className="permission-tool" title={p.title}>{p.title}</span>
      </div>
      <Changes proposal={p} />
      {p.keepsSecret && (
        <div className="conn-proposal-warn" data-proposal-warn><IconAlert size={14} /><span>{t('connProposalKeeps')}</span></div>
      )}
      {asks.map((f) => (
        <label key={f.name} className="conn-proposal-ask">
          <span>{f.label}</span>
          <input
            type="password" value={typed[f.name] ?? ''} spellCheck={false} autoComplete="new-password" disabled={!!busy} data-ask={f.name}
            placeholder={t(f.stored ? 'connProposalSecretKeep' : 'connProposalSecretNew')}
            onChange={(e) => setTyped({ ...typed, [f.name]: e.target.value })}
          />
        </label>
      ))}
      {asks.length > 0 && <div className="proposal-hint">{t('connProposalSecretAbout')}</div>}
      {turn && <div className="proposal-hint" data-proposal-turn>{t('connProposalAfterTurn')}</div>}
      <div className="permission-actions">
        <button
          type="button" className="btn primary" data-action="conn-proposal-save" disabled={!answerable}
          onClick={() => void act('save', () => saveProposal(p.id, typed))}
        >
          {t('connProposalSave')}
        </button>
        {!single && (
          <button type="button" className="btn" data-action="conn-proposal-open" disabled={!!busy} onClick={() => { setView('connectors'); openConnector(`tool:${p.connector}`); }}>
            {t('connProposalOpen')}
          </button>
        )}
        {busy && <Spinner />}
        <span className="grow" />
        <button type="button" className="btn ghost" data-action="conn-proposal-decline" disabled={!answerable} onClick={() => void act('decline', () => declineProposal(p.id))}>
          {t('proposalDecline')}
        </button>
      </div>
    </div>
  );
}
