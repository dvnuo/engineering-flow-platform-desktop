// An agent's instructions and skills: where they come from, and what it has
// of them. Anyone can point an agent at a folder on their own computer; a
// member who signed in to the EFP Portal can also start from one of the
// Portal's assistant types.

import { useEffect, useRef, useState } from 'react';
import { api, errorText, type KitChoice } from '../../api';
import { agentOf, fail, getState, loadKit, openDialog, saveKit, useStore, useT, type Dialog } from '../../store';
import { IconAlert } from '../../icons';
import { Clamp, Modal, Spinner } from '../Common';
import { stateLabel } from './Sidebar';
import { fixedName, shownName } from '../../names';

export const noKit: KitChoice = { kind: '' };

/** A choice that can be saved: a folder has to be named. */
export const kitValid = (c: KitChoice) => c.kind !== 'folder' || (c.folder ?? '').trim().length > 2;

const tidy = (c: KitChoice): KitChoice => (c.kind === 'folder' ? { kind: 'folder', folder: (c.folder ?? '').trim() } : c);

const same = (a: KitChoice, b: KitChoice) =>
  a.kind === b.kind && (a.kind !== 'folder' || (a.folder ?? '').trim() === (b.folder ?? '')) && (a.kind !== 'type' || a.typeId === b.typeId);

/**
 * The source of an agent's instructions and skills. saved is what the agent
 * has now; problem is why the choice cannot be used, shown at the field.
 */
export function KitPicker({ value, onChange, disabled, saved, problem }: {
  value: KitChoice; onChange: (c: KitChoice) => void; disabled?: boolean; saved?: KitChoice; problem?: string;
}) {
  const t = useT();
  const tools = useStore((s) => s.tools);
  const [error, setError] = useState('');
  const offered = tools?.signedIn ? tools.assistantTypes ?? [] : [];
  // A type chosen earlier stays in the list while signed out, under the name it
  // had: the one picked now, and the one the agent has, which can be picked again.
  const types = [...offered];
  for (const c of [saved, value]) {
    if (c?.kind === 'type' && c.typeId && !types.some((x) => x.id === c.typeId)) {
      types.push({ id: c.typeId, name: c.typeName || c.typeId, description: '', icon: '' });
    }
  }
  const type = value.kind === 'type' ? types.find((x) => x.id === value.typeId) : undefined;

  const pick = (to: string) => {
    if (to === 'folder') onChange({ kind: 'folder', folder: value.folder ?? '' });
    else if (to.startsWith('type:')) {
      const found = types.find((x) => x.id === to.slice(5));
      onChange({ kind: 'type', typeId: to.slice(5), typeName: found?.name ?? '' });
    } else onChange(noKit);
  };
  const browse = async () => {
    try {
      const picked = await api.PickFolder(t('kitSource'), value.folder ?? '');
      if (picked) onChange({ kind: 'folder', folder: picked });
    } catch (e) {
      setError(errorText(e));
    }
  };

  let hint = t('kitNoneHint');
  if (value.kind === 'folder') hint = t('kitFolderHint');
  else if (value.kind === 'type') hint = type?.description || t('kitTypeHint');
  else if (!tools?.signedIn && tools?.portal) hint += ' ' + t('kitSignInHint');

  return (
    <div className="field">
      <span>{t('kitSource')}</span>
      <select
        value={value.kind === 'type' ? `type:${value.typeId}` : value.kind} disabled={disabled} data-field="kit"
        aria-label={t('kitSource')} onChange={(e) => pick(e.target.value)}
      >
        <option value="">{t('kitNone')}</option>
        <option value="folder">{t('kitFolder')}</option>
        {types.length > 0 && (
          <optgroup label={t('kitTypes')}>
            {types.map((x) => <option key={x.id} value={`type:${x.id}`}>{x.name}</option>)}
          </optgroup>
        )}
      </select>
      {value.kind === 'folder' && (
        <div className="row below">
          <input
            value={value.folder ?? ''} disabled={disabled} spellCheck={false} data-field="kit-folder" aria-label={t('kitFolder')}
            onChange={(e) => onChange({ kind: 'folder', folder: e.target.value })}
          />
          <button type="button" className="btn" onClick={() => void browse()} disabled={disabled}>{t('browse')}</button>
        </div>
      )}
      {/* Only the Portal's description of a type can run long; the app's own hints are kept whole. */}
      <small>{type?.description ? <Clamp text={type.description} /> : hint}</small>
      {(problem || error) && <small className="bad selectable" data-kit-problem>{problem || error}</small>}
    </div>
  );
}

/** One agent's instructions and skills: their source, what was read from it, and what was left out. */
export function KitDialog({ dialog }: { dialog: Extract<Dialog, { kind: 'kit' }> }) {
  const t = useT();
  const agent = useStore((s) => agentOf(s, dialog.name));
  const view = useStore((s) => s.kits[dialog.name]);
  const [choice, setChoice] = useState<KitChoice | null>(null); // null until the saved one is known
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const open = useRef(true);
  const close = () => openDialog(null);

  useEffect(() => {
    open.current = true;
    void loadKit(dialog.name);
    return () => {
      open.current = false;
    };
  }, [dialog.name]);

  const saved = view?.choice ?? agent?.kit ?? noKit;
  const current = choice ?? saved;
  const changed = !same(current, saved);
  const status = view?.status;
  const starting = agent?.state === 'starting';
  const nothing = !!status && !status.agents && status.instructions.length === 0 && status.skills.length === 0;

  // Fetching a kit can take minutes. The dialog can be closed meanwhile: the
  // choice is saved first, and what comes of it is shown when it is opened again.
  const apply = async () => {
    setBusy(true);
    setError('');
    const problem = await saveKit(dialog.name, tidy(current));
    if (!open.current) {
      if (problem) fail(problem);
      return;
    }
    setError(problem);
    if (!problem) setChoice(getState().kits[dialog.name]?.choice ?? null);
    setBusy(false);
  };

  return (
    <Modal
      title={t('kitTitle', { name: agent ? shownName(agent) : dialog.name })} onClose={close} wide className="kit-dialog"
      footer={
        <>
          {busy && <span className="foot-note"><Spinner /> {t('startingKit')}</span>}
          <span className="grow" />
          <button type="button" className="btn" onClick={close}>{t('close')}</button>
          <button
            type="button" className="btn primary" data-action="kit-apply"
            disabled={busy || starting || !view || !kitValid(current) || (!changed && current.kind === '')} onClick={() => void apply()}
          >
            {t(changed ? 'save' : 'kitUpdate')}
          </button>
        </>
      }
    >
      {agent && fixedName(agent) && <p className="lead" data-fixed-name>{t('agentFixedIs', { name: dialog.name })}</p>}
      <KitPicker value={current} onChange={setChoice} disabled={busy} saved={saved} />
      {error && <div className="callout error selectable"><IconAlert size={16} /><div>{error}</div></div>}

      <h3>{t('kitHas')}</h3>
      {!status && <Spinner />}
      {status && (
        <div className="kit" data-kit={dialog.name}>
          {status.error && (
            <div className="callout error selectable">
              <IconAlert size={16} />
              <div><b>{t('kitProblem')}</b><div>{status.error}</div></div>
            </div>
          )}
          {starting && agent && <div className="notice"><Spinner /><span>{t(stateLabel(agent))}</span></div>}
          {status.pending && !starting && <div className="notice">{t('kitPending')}</div>}
          {nothing && <p className="kit-none">{t('kitEmpty')}</p>}
          {!nothing && (
            <dl className="facts plain">
              {(status.agents || status.instructions.length > 0) && (
                <>
                  <dt>{t('kitInstructions')}</dt>
                  <dd className="kit-files">
                    {status.agents && <code>AGENTS.md</code>}
                    {status.instructions.map((name) => <code key={name}>{name}</code>)}
                  </dd>
                </>
              )}
              {(status.welcome || status.cards?.length > 0) && (
                <>
                  <dt>{t('kitStart')}</dt>
                  <dd>
                    {[status.welcome && t('kitWelcome'), status.cards?.length > 0 && t('kitCards', { count: String(status.cards.length) })]
                      .filter(Boolean).join(' · ')}
                  </dd>
                </>
              )}
              {status.skills.length > 0 && (
                <>
                  <dt>{t('skills')}</dt>
                  <dd>
                    <ul className="kit-skills">
                      {status.skills.map((s) => (
                        <li key={s.name}>{s.description ? <Clamp lead={<code>/{s.name}</code>} text={s.description} /> : <code>/{s.name}</code>}</li>
                      ))}
                    </ul>
                  </dd>
                </>
              )}
            </dl>
          )}
          {status.skipped.length > 0 && (
            <div className="kit-skipped">
              <b>{t('kitSkipped')}</b>
              <ul>{status.skipped.map((line) => <li key={line}>{line}</li>)}</ul>
            </div>
          )}
        </div>
      )}
      <ul className="notes">
        <li>{t('kitNoteCopy')}</li>
        <li>{t('kitNoteRestart')}</li>
      </ul>
    </Modal>
  );
}
