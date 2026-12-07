// A connector's settings, changed in the app: the Portal lays the form out
// (its fields, their labels in the member's language, the stored values) and
// stores what is sent back the way its own Connectors page does. The app draws
// whatever the Portal sends, so a new connector or field needs no change here.

import { useEffect, useMemo, useState } from 'react';
import { api, errorText, type ConnectorBody, type ConnectorForm, type FormField, type FormRows, type FormValue } from '../../api';
import { toast, useStore, useT } from '../../store';
import { IconAlert, IconX } from '../../icons';
import { Spinner } from '../Common';

type Card = { key: Record<string, string>; values: Record<string, FormValue> };

interface Draft {
  values: Record<string, FormValue>;
  rows: Record<string, Card[]>;
}

const isRows = (item: { kind: string }): item is FormRows => item.kind === 'rows';
const isField = (item: { kind: string }): item is FormField => !['rows', 'note', 'heading'].includes(item.kind);

function draftOf(form: ConnectorForm): Draft {
  const draft: Draft = { values: {}, rows: {} };
  for (const item of form.items) {
    if (isRows(item)) draft.rows[item.name] = item.rows.map((r) => ({ key: { ...r.key }, values: { ...r.values } }));
    else if (isField(item)) draft.values[item.name] = item.value ?? '';
  }
  return draft;
}

function blank(field: FormField): FormValue {
  if (field.kind === 'toggle') return field.name === 'enabled';
  if (field.kind === 'multiselect') return [];
  return '';
}

/** The settings of one connector of the Portal, under its panel. */
export function ConnectorSettings({ id }: { id: string }) {
  const t = useT();
  const settingsUrl = useStore((s) => s.tools?.settingsUrl ?? '');
  const [form, setForm] = useState<ConnectorForm | null>(null);
  const [draft, setDraft] = useState<Draft | null>(null);
  const [problem, setProblem] = useState('');
  const [none, setNone] = useState(false); // the Portal does not let the app change this one
  const [busy, setBusy] = useState(false);
  const [refused, setRefused] = useState('');

  const show = (next: ConnectorForm) => {
    setForm(next);
    setDraft(draftOf(next));
    setRefused('');
  };

  useEffect(() => {
    let live = true;
    setForm(null);
    setDraft(null);
    setProblem('');
    setNone(false);
    setRefused('');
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
    setDraft({ ...draft, rows: { ...draft.rows, [rows.name]: [...draft.rows[rows.name], { key: {}, values }] } });
  };
  const removeCard = (kind: string, index: number) =>
    setDraft({ ...draft, rows: { ...draft.rows, [kind]: draft.rows[kind].filter((_, i) => i !== index) } });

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
      const body: ConnectorBody = { values: draft.values, rows: draft.rows };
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

  const input = (field: FormField, value: FormValue | undefined, set: (v: FormValue) => void, at: string) => {
    const label = <span>{field.label}</span>;
    const hint = field.hint && <small>{field.hint}</small>;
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
                    {item.fields.map((f) => input(f, card.values[f.name], (v) => setCard(item.name, n, f.name, v), `${item.name}.${n}.${f.name}`))}
                  </div>
                </div>
              ))}
              {form.editable && (
                <button type="button" className="btn small" data-action={`add-${item.name}`} disabled={busy} onClick={() => addCard(item)}>{item.add}</button>
              )}
            </div>
          );
        }
        if (!isField(item)) return null;
        return input(item, draft.values[item.name], (v) => setValue(item.name, v), item.name);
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
