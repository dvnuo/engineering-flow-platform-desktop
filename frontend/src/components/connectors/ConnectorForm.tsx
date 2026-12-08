// A connector's settings, changed in the app: the Portal lays the form out
// (its fields, their labels in the member's language, the stored values) and
// stores what is sent back the way its own Connectors page does. The app draws
// whatever the Portal sends, so a new connector or field needs no change here.
// A credential is never sent: the form says whether one is stored, the member
// types a new one or clears it, and one left empty keeps what is stored.

import { useEffect, useMemo, useRef, useState } from 'react';
import { api, errorText, type CardTest, type ConnectorBody, type ConnectorForm, type FormField, type FormRows, type FormValue } from '../../api';
import { toast, useStore, useT } from '../../store';
import { IconAlert, IconX } from '../../icons';
import { Spinner } from '../Common';

type Card = { key: Record<string, string>; values: Record<string, FormValue>; set: Record<string, boolean>; clear: string[] };

/** The connectors whose cards are instances their tool can sign in to, one at a time. */
const TESTED = new Set(['jira', 'confluence', 'jenkins', 'nexus', 'splunk', 'pgsql']);

/** A card's test: running, or how it ended. */
type Tested = { busy: boolean; result?: CardTest; error?: string };

interface Draft {
  values: Record<string, FormValue>;
  rows: Record<string, Card[]>;
  clear: string[]; // the form's secrets to empty when saved
}

/** What the form says of a secret field, and how the member clears one. */
interface SecretState {
  set?: boolean; // undefined: a Portal that does not say
  cleared: boolean;
  clear: (on: boolean) => void;
}

const isRows = (item: { kind: string }): item is FormRows => item.kind === 'rows';
const isField = (item: { kind: string }): item is FormField => !['rows', 'note', 'heading'].includes(item.kind);

function draftOf(form: ConnectorForm): Draft {
  const draft: Draft = { values: {}, rows: {}, clear: [] };
  for (const item of form.items) {
    if (isRows(item)) draft.rows[item.name] = item.rows.map((r) => ({ key: { ...r.key }, values: { ...r.values }, set: { ...r.set }, clear: [] }));
    else if (isField(item)) draft.values[item.name] = item.value ?? '';
  }
  return draft;
}

/** values without the secrets left empty: those keep what is stored. said tells which
 * secrets the Portal reported as set or not; a Portal that does not say clears on a
 * sent blank, so those blanks are still sent. */
function sent(values: Record<string, FormValue>, fields: FormField[], said: (name: string) => boolean): Record<string, FormValue> {
  const secret = new Set(fields.filter((f) => f.kind === 'secret').map((f) => f.name));
  return Object.fromEntries(Object.entries(values).filter(([name, v]) => !(secret.has(name) && v === '' && said(name))));
}

/** The set of names with name in it or not. */
const toggled = (names: string[], name: string, on: boolean) => (on ? [...names.filter((n) => n !== name), name] : names.filter((n) => n !== name));

function blank(field: FormField): FormValue {
  if (field.kind === 'toggle') return field.name === 'enabled';
  if (field.kind === 'multiselect') return [];
  return '';
}

/** How a card's test ended, under its fields. */
function TestResult({ test }: { test: Tested }) {
  const t = useT();
  if (test.busy) return <span className="conn-test-result">{t('connTesting')}</span>;
  if (test.error) return <span className="conn-test-result bad selectable" data-test-result="error">{test.error}</span>;
  const r = test.result;
  if (!r) return null;
  if (r.ok) {
    return (
      // Without a sign-in is how a card meant for anonymous reads works, so it is not an error.
      <span className={`conn-test-result${r.anonymous ? '' : ' ok'}`} data-test-result={r.anonymous ? 'anonymous' : 'ok'}>
        {r.anonymous ? t('connTestAnonymous') : r.who ? t('connTestOkAs', { who: r.who }) : t('connTestOk')}
      </span>
    );
  }
  return (
    <span className="conn-test-result bad selectable" data-test-result="failed">
      {r.message}
      {r.hint && <small>{r.hint}</small>}
    </span>
  );
}

/** The settings of one connector of the Portal, under its panel. ready: its tool is on
 * this computer and switched on, so a card can be tested here. */
export function ConnectorSettings({ id, ready = false }: { id: string; ready?: boolean }) {
  const t = useT();
  const settingsUrl = useStore((s) => s.tools?.settingsUrl ?? '');
  const [form, setForm] = useState<ConnectorForm | null>(null);
  const [draft, setDraft] = useState<Draft | null>(null);
  const [problem, setProblem] = useState('');
  const [none, setNone] = useState(false); // the Portal does not let the app change this one
  const [busy, setBusy] = useState(false);
  const [refused, setRefused] = useState('');
  const [tests, setTests] = useState<Record<string, Tested>>({}); // by card name: they test what is saved
  const generation = useRef(0); // counts the forms shown, so a test that ends late is dropped

  const show = (next: ConnectorForm) => {
    generation.current++;
    setForm(next);
    setDraft(draftOf(next));
    setRefused('');
    setTests({});
  };

  useEffect(() => {
    let live = true;
    setForm(null);
    setDraft(null);
    setProblem('');
    setNone(false);
    setRefused('');
    setTests({});
    generation.current++;
    api.ConnectorForm(id).then(
      (f) => live && show(f),
      (e) => {
        if (!live) return;
        const text = errorText(e);
        if (/does not let Spark change/.test(text)) setNone(true);
        else setProblem(text);
      },
    );
    return () => {
      live = false;
    };
  }, [id]);

  const pristine = useMemo(() => (form ? JSON.stringify(draftOf(form)) : ''), [form]);
  const dirty = !!draft && JSON.stringify(draft) !== pristine;

  if (none) {
    return (
      <div className="notice" data-form="none">
        <span>{t('connNoForm')}</span>
        {settingsUrl && <button type="button" className="link-btn" onClick={() => void api.OpenExternal(settingsUrl)}>{t('portalOpenSettings')}</button>}
      </div>
    );
  }
  if (problem) return <div className="callout error selectable"><IconAlert size={16} /><div>{problem}</div></div>;
  if (!form || !draft) return <Spinner />;

  const editable = form.editable && !busy;
  const setValue = (name: string, value: FormValue) => setDraft({ ...draft, values: { ...draft.values, [name]: value } });
  const setCard = (kind: string, index: number, name: string, value: FormValue) =>
    setDraft({ ...draft, rows: { ...draft.rows, [kind]: draft.rows[kind].map((c, i) => (i === index ? { ...c, values: { ...c.values, [name]: value } } : c)) } });
  const addCard = (rows: FormRows) => {
    const values: Record<string, FormValue> = {};
    for (const f of rows.fields) values[f.name] = blank(f);
    setDraft({ ...draft, rows: { ...draft.rows, [rows.name]: [...draft.rows[rows.name], { key: {}, values, set: {}, clear: [] }] } });
  };
  // Clearing a secret drops what was typed into it; undoing leaves it empty, which keeps it.
  const clearValue = (name: string, on: boolean) =>
    setDraft({ ...draft, values: { ...draft.values, [name]: '' }, clear: toggled(draft.clear, name, on) });
  const clearCard = (kind: string, index: number, name: string, on: boolean) =>
    setDraft({
      ...draft,
      rows: { ...draft.rows, [kind]: draft.rows[kind].map((c, i) => (i === index ? { ...c, values: { ...c.values, [name]: '' }, clear: toggled(c.clear, name, on) } : c)) },
    });
  const removeCard = (kind: string, index: number) =>
    setDraft({ ...draft, rows: { ...draft.rows, [kind]: draft.rows[kind].filter((_, i) => i !== index) } });

  // A card is tested by its saved name, on this computer. Why it cannot be, or "";
  // inline: said beside the button, as what is true of this card alone.
  const testBlock = (rows: FormRows, card: Card): { why: string; inline: boolean } => {
    if (!ready) return { why: t('connTestNotReady'), inline: false };
    if (dirty) return { why: t('connTestSaveFirst'), inline: false };
    if (draft.values[`${id}_enabled`] === false || card.values.enabled === false) return { why: t('connTestOff'), inline: true };
    const name = String(card.values.name ?? '').trim().toLowerCase();
    if (!name) return { why: t('connTestNoName'), inline: true };
    // The tool names instances ignoring case, and the Portal renames a repeated one for it.
    if (draft.rows[rows.name].filter((c) => String(c.values.name ?? '').trim().toLowerCase() === name).length > 1) {
      return { why: t('connTestSameName'), inline: true };
    }
    // The Portal hands the tools no instance without an address.
    if (rows.fields.some((f) => f.name === 'url') && !String(card.values.url ?? '').trim()) return { why: t('connTestNoAddress'), inline: true };
    return { why: '', inline: false };
  };
  const runTest = async (name: string) => {
    const at = generation.current;
    setTests((all) => ({ ...all, [name]: { busy: true } }));
    let next: Tested;
    try {
      next = { busy: false, result: await api.TestConnectorCard(id, name) };
    } catch (e) {
      next = { busy: false, error: errorText(e) };
    }
    // A form shown anew since (saved, another connector) has its own tests.
    if (generation.current === at) setTests((all) => ({ ...all, [name]: next }));
  };
  const testRow = (rows: FormRows, card: Card) => {
    const name = String(card.values.name ?? '').trim();
    const block = testBlock(rows, card);
    const test = name ? tests[name] : undefined;
    return (
      <div className="conn-test" data-test-card={name}>
        <button
          type="button" className="btn small" data-action="connector-test" disabled={!!block.why || busy || !!test?.busy}
          title={block.why || t('connTestAbout')} onClick={() => void runTest(name)}
        >
          {t('connTest')}
        </button>
        {/* Once the tool is off or gone (switched off, signed out), what a test said no longer holds. */}
        {test && ready ? <TestResult test={test} /> : block.inline && <span className="conn-test-result">{block.why}</span>}
      </div>
    );
  };

  // A select fed by the cards of another kind offers the names those cards have now.
  const optionsOf = (field: FormField) => {
    const options = [...(field.options ?? [])];
    if (field.choices_from) {
      for (const card of draft.rows[field.choices_from] ?? []) {
        const name = String(card.values.name ?? '').trim();
        if (name && !options.some((o) => o.value === name)) options.push({ value: name, label: name });
      }
    }
    return options;
  };

  const save = async () => {
    setBusy(true);
    setRefused('');
    try {
      const fields = form.items.filter(isField);
      const body: ConnectorBody = {
        values: sent(draft.values, fields, (name) => fields.find((f) => f.name === name)?.set !== undefined),
        rows: Object.fromEntries(Object.entries(draft.rows).map(([kind, cards]) => {
          const layout = form.items.find((item): item is FormRows => isRows(item) && item.name === kind)?.fields ?? [];
          return [kind, cards.map((c) => ({ key: c.key, values: sent(c.values, layout, (name) => c.set[name] !== undefined),...(c.clear.length ? { clear: c.clear } : {}) }))];
        })),
        ...(draft.clear.length ? { clear: draft.clear } : {}),
      };
      const saved = await api.SaveConnector(id, body);
      show(saved.connector);
      if (saved.level === 'success') toast(t('connSaved'));
      else toast(t('connSavedWarn', { message: saved.message }), 'error');
    } catch (e) {
      setRefused(errorText(e));
    } finally {
      setBusy(false);
    }
  };

  const switchMode = async (mode: 'custom' | 'system') => {
    setBusy(true);
    setRefused('');
    try {
      const saved = await api.SetConnectorMode(id, mode);
      show(saved.connector);
      if (saved.level !== 'success') toast(t('connSavedWarn', { message: saved.message }), 'error');
    } catch (e) {
      setRefused(errorText(e));
    } finally {
      setBusy(false);
    }
  };

  // What an empty secret field says in place of the credential, which is never sent.
  const secretNote = (field: FormField, secret: SecretState) => {
    if (secret.set === undefined) return field.placeholder;
    if (!form.editable) {
      if (!secret.set) return t('connSecretNotSet');
      return form.managed && form.group ? t('connSecretSetBy', { group: form.group }) : t('connSecretSetByDefault');
    }
    if (secret.cleared) return t('connSecretCleared');
    return secret.set ? t('connSecretKept') : field.placeholder || t('connSecretNotSet');
  };

  const input = (field: FormField, value: FormValue | undefined, set: (v: FormValue) => void, at: string, secret?: SecretState) => {
    const label = <span>{field.label}</span>;
    const hint = field.hint && <small>{field.hint}</small>;
    if (field.kind === 'secret' && secret) {
      const typed = String(value ?? '');
      return (
        <label className="field" key={at}>
          {label}
          <span className="secret-row">
            <input
              type="password" value={secret.cleared ? '' : typed} placeholder={secretNote(field, secret)} title={secretNote(field, secret)}
              spellCheck={false} autoComplete="new-password" disabled={!editable || secret.cleared} data-field={field.name}
              data-secret={secret.cleared ? 'cleared' : secret.set ? 'set' : secret.set === false ? 'unset' : ''}
              onChange={(e) => set(e.target.value)}
            />
            {editable && secret.set && !typed && !secret.cleared && (
              <button type="button" className="link-btn" data-action={`clear-${field.name}`} onClick={() => secret.clear(true)}>{t('connSecretClear')}</button>
            )}
            {editable && secret.cleared && (
              <button type="button" className="link-btn" data-action={`undo-${field.name}`} onClick={() => secret.clear(false)}>{t('connSecretUndo')}</button>
            )}
          </span>
          {hint}
        </label>
      );
    }
    switch (field.kind) {
      case 'toggle':
        return (
          <div className="field toggle-field" key={at}>
            {label}
            <button type="button" role="switch" aria-checked={value === true} aria-label={field.label} className="toggle" disabled={!editable} onClick={() => set(value !== true)} />
            {hint}
          </div>
        );
      case 'select':
        return (
          <label className="field" key={at}>
            {label}
            <select value={String(value ?? '')} disabled={!editable} onChange={(e) => set(e.target.value)}>
              {/* A stored value the options lack still shows as it is. */}
              {!optionsOf(field).some((o) => o.value === String(value ?? '')) && <option value={String(value ?? '')}>{String(value ?? '')}</option>}
              {optionsOf(field).map((o) => <option key={o.value} value={o.value}>{o.label}</option>)}
            </select>
            {hint}
          </label>
        );
      case 'multiselect': {
        const picked = Array.isArray(value) ? value : [];
        return (
          <div className="field multi-field" key={at}>
            {label}
            <div className="conn-choices">
              {optionsOf(field).map((o) => (
                <label key={o.value} className={`conn-choice${picked.includes(o.value) ? ' on' : ''}`}>
                  <input
                    type="checkbox" checked={picked.includes(o.value)} disabled={!editable}
                    onChange={(e) => set(e.target.checked ? [...picked, o.value] : picked.filter((x) => x !== o.value))}
                  />
                  {o.label}
                </label>
              ))}
            </div>
            {hint}
          </div>
        );
      }
      default:
        return (
          <label className="field" key={at}>
            {label}
            <input
              type={field.kind === 'secret' ? 'password' : field.kind === 'number' ? 'number' : 'text'}
              value={String(value ?? '')} placeholder={field.placeholder} min={field.min} max={field.max}
              spellCheck={false} autoComplete="off" disabled={!editable} data-field={field.name}
              onChange={(e) => set(e.target.value)}
            />
            {hint}
          </label>
        );
    }
  };

  return (
    <div className="conn-form" data-form={form.mode} data-editable={form.editable}>
      <h2 className="page-section">{t('connSettings')}</h2>
      {form.managed && (
        <div className="notice">
          <span>{form.mode === 'system' ? (form.group ? t('connFollows', { group: form.group }) : t('connFollowsNoGroup')) : t('connOwn')}</span>
          <button
            // Unsaved changes are saved or undone first: the switch shows the form anew.
            type="button" className="link-btn" data-action={form.mode === 'system' ? 'customize' : 'follow'} disabled={busy || dirty}
            title={dirty ? t('connUnsaved') : undefined}
            onClick={() => void switchMode(form.mode === 'system' ? 'custom' : 'system')}
          >
            {form.mode === 'system' ? t('connCustomize') : t('connUseDefault')}
          </button>
        </div>
      )}
      {form.items.map((item, i) => {
        if (item.kind === 'note') return <p key={i} className="panel-text">{item.label}</p>;
        if (item.kind === 'heading') return <h3 key={i} className="conn-heading">{item.label}</h3>;
        if (isRows(item)) {
          return (
            <div key={item.name} className="conn-rows" data-rows={item.name}>
              {draft.rows[item.name].map((card, n) => (
                <div key={n} className="conn-card">
                  <div className="conn-card-head">
                    <b>{String(card.values.name ?? '').trim() || `${item.title} · ${t('connRowUntitled', { n: String(n + 1) })}`}</b>
                    <span className="grow" />
                    {form.editable && (
                      <button type="button" className="icon-btn sm" title={t('connRemoveRow')} aria-label={t('connRemoveRow')} disabled={busy} onClick={() => removeCard(item.name, n)}>
                        <IconX size={13} />
                      </button>
                    )}
                  </div>
                  <div className="conn-grid">
                    {item.fields.map((f) => input(f, card.values[f.name], (v) => setCard(item.name, n, f.name, v), `${item.name}.${n}.${f.name}`, {
                      set: card.set[f.name], cleared: card.clear.includes(f.name), clear: (on) => clearCard(item.name, n, f.name, on),
                    }))}
                  </div>
                  {TESTED.has(item.name) && item.name === id && testRow(item, card)}
                </div>
              ))}
              {form.editable && (
                <button type="button" className="btn small" data-action={`add-${item.name}`} disabled={busy} onClick={() => addCard(item)}>{item.add}</button>
              )}
            </div>
          );
        }
        if (!isField(item)) return null;
        return input(item, draft.values[item.name], (v) => setValue(item.name, v), item.name, {
          set: item.set, cleared: draft.clear.includes(item.name), clear: (on) => clearValue(item.name, on),
        });
      })}
      {refused && <div className="callout error selectable"><IconAlert size={16} /><div>{refused}</div></div>}
      {form.editable && (
        <div className="panel-actions">
          <button type="button" className="btn primary" data-action="connector-save" disabled={!dirty || busy} onClick={() => void save()}>{t('connSave')}</button>
          <button type="button" className="btn ghost" disabled={!dirty || busy} onClick={() => { setDraft(draftOf(form)); setRefused(''); }}>{t('connReset')}</button>
          {busy && <Spinner />}
          {dirty && !busy && <span className="side-note">{t('connUnsaved')}</span>}
        </div>
      )}
    </div>
  );
}
