// A connector's settings, changed in the app: the Portal lays the form out
// (its fields, their labels in the member's language, the stored values) and
// stores what is sent back the way its own Connectors page does. The app draws
// whatever the Portal sends, so a new connector or field needs no change here.
// A credential is never sent: the form says whether one is stored, the member
// types a new one or clears it, and one left empty keeps what is stored.
//
// Three things are the app's own. Whose the settings are (the group's default
// or the member's own) is said in a band above the form, with the button
// that changes it. A list of many cards is short to read: each card is one
// line until it is opened, and a box narrows the list. And the settings are
// tried on this computer: card by card, or as a whole where the connector is
// one sign-in (which, the tools' status says: ToolConnector.test).

import { useEffect, useMemo, useRef, useState } from 'react';
import { api, errorText, type CardTest, type ConnectorBody, type ConnectorForm, type FormField, type FormRows, type FormValue } from '../../api';
import { getState, toast, useStore, useT } from '../../store';
import { copyText } from '../../clipboard';
import { isMac } from '../../platform';
import { IconAlert, IconChevron, IconChevronDown, IconEdit, IconSearch, IconUsers, IconX } from '../../icons';
import { Spinner } from '../Common';

/** A card of the draft. uid tells the cards apart while they are changed, and is the same
 * for a stored card each time the form is shown; fresh: added here, not saved yet. */
type Card = { uid: string; key: Record<string, string>; values: Record<string, FormValue>; set: Record<string, boolean>; clear: string[]; fresh?: boolean };

/** What ToolConnector.test says of a connector that is tried as a whole. */
const WHOLE = 'whole';

/** A list of this many stored cards is a long one: its cards are one line each until opened, and a
 * box narrows it. The stored ones are counted, so a list keeps its shape while cards are added or removed. */
const LONG = 6;
const isLong = (rows: FormRows) => rows.rows.length >= LONG;

/** A card known by its place in the list, for want of anything the Portal matches it by. */
const byPlace = (uid: string) => /:#\d+$/.test(uid);

/** A test, of a card or of the connector as a whole: running, or how it ended. */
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
    if (isRows(item)) {
      // A stored card is known by what the Portal matches it by; cards the Portal cannot tell apart, by their place.
      const seen = new Set<string>();
      draft.rows[item.name] = item.rows.map((r, n) => {
        let uid = `${item.name}:${JSON.stringify(r.key)}`;
        if (Object.keys(r.key).length === 0 || seen.has(uid)) uid = `${item.name}:#${n}`;
        seen.add(uid);
        return { uid, key: { ...r.key }, values: { ...r.values }, set: { ...r.set }, clear: [] };
      });
    }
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

/** What a card says in words: its fields in order, without its credentials and switches.
 * A choice is said as the member reads it; raw: as it is stored as well, for a search. */
function cardWords(rows: FormRows, card: Card, raw = false): string[] {
  return rows.fields
    .filter((f) => f.kind !== 'secret' && f.kind !== 'toggle')
    .flatMap((f) => {
      const v = card.values[f.name];
      if (Array.isArray(v)) return [v.join(', ')];
      const stored = String(v ?? '').trim();
      // An empty choice ("Any region") says nothing of the card.
      const label = f.kind === 'select' && stored ? f.options?.find((o) => o.value === stored)?.label.trim() : undefined;
      return label && label !== stored ? (raw ? [label, stored] : [label]) : [stored];
    })
    .filter(Boolean);
}

/** How a test ended, beside its button. */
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
      {r.logId && <CopyDetails logId={r.logId} />}
    </span>
  );
}

/**
 * Copies the log Spark kept of a test that failed (its whole output and the facts of this computer, without
 * credentials), for the member to send to whoever helps them.
 */
export function CopyDetails({ logId }: { logId: string }) {
  const t = useT();
  const [state, setState] = useState<'' | 'busy' | 'copied'>('');
  const copy = async () => {
    setState('busy');
    try {
      const text = await api.RunLog(logId);
      if (!(await copyText(text))) await api.CopyText(text);
      setState('copied');
      setTimeout(() => setState(''), 1600);
    } catch (e) {
      setState('');
      toast(errorText(e), 'error');
    }
  };
  return (
    <small className="conn-test-details">
      {state === 'copied'
        ? <span data-test-copied>{t('copied')}</span>
        : <button type="button" className="link-btn" data-action="copy-test-details" disabled={state === 'busy'} onClick={() => void copy()}>{t('connTestCopy')}</button>}
    </small>
  );
}

/** The settings of one connector of the Portal, under its panel. ready: its tool is on
 * this computer and switched on, so it can be tested here. test: how, as the tools' status says. */
export function ConnectorSettings({ id, ready = false, test = '' }: { id: string; ready?: boolean; test?: string }) {
  const t = useT();
  const settingsUrl = useStore((s) => s.tools?.settingsUrl ?? '');
  const [form, setForm] = useState<ConnectorForm | null>(null);
  const [draft, setDraft] = useState<Draft | null>(null);
  const [problem, setProblem] = useState('');
  const [none, setNone] = useState(false); // the Portal does not let the app change this one
  const [busy, setBusy] = useState(false);
  const [refused, setRefused] = useState('');
  const [tests, setTests] = useState<Record<string, Tested>>({}); // by card name ('' for the whole): they test what is saved
  const [finds, setFinds] = useState<Record<string, string>>({}); // what narrows each list of cards, by the list's name
  const [opened, setOpened] = useState<string[]>([]); // the cards of long lists the member opened
  const [kept, setKept] = useState<string[]>([]); // the cards the last save stored: open and in sight until the member searches again
  const generation = useRef(0); // counts the forms shown, so a test that ends late is dropped
  const added = useRef({ count: 0, last: '' }); // the cards added here, and the one to bring into view
  const root = useRef<HTMLDivElement>(null);

  const show = (next: ConnectorForm) => {
    generation.current++;
    setForm(next);
    setDraft(draftOf(next));
    setRefused('');
    setTests({});
    // The places of a form shown anew are not the ones the member opened.
    setOpened((all) => all.filter((uid) => !byPlace(uid)));
  };

  useEffect(() => {
    let live = true;
    setForm(null);
    setDraft(null);
    setProblem('');
    setNone(false);
    setRefused('');
    setTests({});
    setFinds({});
    setOpened([]);
    setKept([]);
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
  // Each stored card as it came, to tell which ones the member has changed.
  const stored = useMemo(() => {
    const all = new Map<string, string>();
    if (form) for (const cards of Object.values(draftOf(form).rows)) for (const c of cards) all.set(c.uid, JSON.stringify(c));
    return all;
  }, [form]);

  // A card just added is brought into view and takes the typing: in a long list it is far down.
  useEffect(() => {
    const uid = added.current.last;
    if (!uid) return;
    added.current.last = '';
    const card = root.current?.querySelector<HTMLElement>(`[data-card="${uid}"]`);
    card?.scrollIntoView({ block: 'nearest' });
    card?.querySelector<HTMLInputElement>('input:not([type=checkbox]):not(:disabled)')?.focus();
  });

  // Ctrl+F (Cmd+F on a Mac) goes to the box that narrows the cards, when a list has one.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (!(isMac ? e.metaKey : e.ctrlKey) || e.altKey || e.shiftKey || e.isComposing || (e.key.toLowerCase() !== 'f' && e.code !== 'KeyF')) return;
      const box = root.current?.querySelector<HTMLInputElement>('.conn-find input');
      if (!box || getState().dialog) return;
      e.preventDefault();
      box.focus();
      box.select();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, []);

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
    const uid = `${rows.name}:new${++added.current.count}`;
    added.current.last = uid;
    setDraft({ ...draft, rows: { ...draft.rows, [rows.name]: [...draft.rows[rows.name], { uid, key: {}, values, set: {}, clear: [], fresh: true }] } });
  };
  // A card added or changed here is in the member's hands: it stays open and in sight.
  // So does one the last save stored, which would else be gone from a narrowed list the moment it is saved.
  const inHand = (c: Card) => c.fresh === true || stored.get(c.uid) !== JSON.stringify(c);
  // Which cards of a list are shown: all of them, or the ones that have every word
  // typed into its box.
  const shownOf = (rows: FormRows): Card[] => {
    const cards = draft.rows[rows.name];
    const words = (finds[rows.name] ?? '').toLowerCase().split(/\s+/).filter(Boolean);
    if (words.length === 0 || !isLong(rows)) return cards;
    return cards.filter((c) => {
      if (inHand(c) || kept.includes(c.uid)) return true;
      const text = cardWords(rows, c, true).join('\n').toLowerCase();
      return words.every((w) => text.includes(w));
    });
  };
  const narrow = (kind: string, text: string) => {
    setFinds({ ...finds, [kind]: text });
    setKept([]);
  };
  const toggleCard = (uid: string) => {
    if (kept.includes(uid)) setKept(kept.filter((u) => u !== uid));
    setOpened(opened.includes(uid) || kept.includes(uid) ? opened.filter((u) => u !== uid) : [...opened, uid]);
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

  // The form's own switch is its first, whatever the Portal calls it.
  const mainSwitch = form.items.find((item): item is FormField => isField(item) && item.kind === 'toggle' && item.name.endsWith('_enabled'));
  const off = !!mainSwitch && draft.values[mainSwitch.name] === false;

  // A card is tested by its saved name, on this computer. Why it cannot be, or "";
  // inline: said beside the button, as what is true of this card alone.
  const testBlock = (rows: FormRows, card: Card): { why: string; inline: boolean } => {
    if (!ready) return { why: t('connTestNotReady'), inline: false };
    if (dirty) return { why: t('connTestSaveFirst'), inline: false };
    if (off || card.values.enabled === false) return { why: t('connTestOff'), inline: true };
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
  // A card's test: its button, and what is said beside it. A card that is one line has the
  // button in that line and says only how a test ended: why it cannot be tested is the button's tip.
  const testOf = (rows: FormRows, card: Card, open: boolean) => {
    const name = String(card.values.name ?? '').trim();
    const block = testBlock(rows, card);
    const ran = name ? tests[name] : undefined;
    const button = (
      <button
        type="button" className="btn small" data-action="connector-test" disabled={!!block.why || busy || !!ran?.busy}
        title={block.why || t('connTestAbout')} onClick={() => void runTest(name)}
      >
        {t('connTest')}
      </button>
    );
    // Once the tool is off or gone (switched off, signed out), what a test said no longer holds.
    const said = ran && ready ? <TestResult test={ran} /> : open && block.inline ? <span className="conn-test-result">{block.why}</span> : null;
    return { name, button, said };
  };
  // A connector that is one sign-in is tested as a whole. There is one button, so why it cannot be is said beside it.
  const wholeTest = () => {
    const why = !ready ? t('connTestNotReady') : dirty ? t('connTestSaveFirst') : off ? t('connTestOff') : '';
    const ran = tests[''];
    return (
      <div className="conn-test whole" data-test-card="">
        <button
          type="button" className="btn small" data-action="connector-test" disabled={!!why || busy || !!ran?.busy}
          title={why || t('connTestAbout')} onClick={() => void runTest('')}
        >
          {t('connTest')}
        </button>
        {why ? <span className="conn-test-result">{why}</span> : ran && <TestResult test={ran} />}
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
          return [kind, cards.map((c) => ({ key: c.key, values: sent(c.values, layout, (name) => c.set[name] !== undefined), ...(c.clear.length ? { clear: c.clear } : {}) }))];
        })),
        ...(draft.clear.length ? { clear: draft.clear } : {}),
      };
      // The cards in the member's hands, by their place: the Portal keeps the order it was sent.
      const held = Object.entries(draft.rows).flatMap(([kind, cards]) => cards.flatMap((c, n) => (inHand(c) ? [{ kind, n, of: cards.length }] : [])));
      const saved = await api.SaveConnector(id, body);
      show(saved.connector);
      const now = draftOf(saved.connector).rows;
      setKept(held.flatMap((h) => (now[h.kind]?.length === h.of ? [now[h.kind][h.n].uid] : [])));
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
    <div className="conn-form" data-form={form.mode} data-editable={form.editable} ref={root}>
      <h2 className="page-section">{t('connSettings')}</h2>
      {form.managed && (
        // Whose settings these are, and the button that changes it: the one way to edit a form that follows the group's.
        <div className="conn-mode" data-mode={form.mode}>
          <span className="conn-mode-icon">{form.mode === 'system' ? <IconUsers size={16} /> : <IconEdit size={16} />}</span>
          <div className="conn-mode-text">
            <b>{form.mode === 'system' ? (form.group ? t('connFollows', { group: form.group }) : t('connFollowsNoGroup')) : t('connOwn')}</b>
            <span>{form.mode === 'system' ? t('connFollowsAbout') : t('connOwnAbout')}</span>
          </div>
          <button
            // Unsaved changes are saved or undone first: the switch shows the form anew.
            type="button" className={`btn${form.mode === 'system' ? ' primary' : ''}`} data-action={form.mode === 'system' ? 'customize' : 'follow'}
            disabled={busy || dirty} title={dirty ? t('connUnsaved') : undefined}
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
          const all = draft.rows[item.name];
          const long = isLong(item);
          const shown = new Set(shownOf(item));
          const find = finds[item.name] ?? '';
          return (
            <div key={item.name} className="conn-rows" data-rows={item.name}>
              {long && (
                <div className="conn-find">
                  <label>
                    <IconSearch size={14} />
                    <input
                      type="text" value={find} placeholder={t('connFind', { n: String(all.length) })} aria-label={t('connFind', { n: String(all.length) })}
                      spellCheck={false} autoComplete="off" data-find={item.name}
                      onChange={(e) => narrow(item.name, e.target.value)}
                      onKeyDown={(e) => { if (e.key === 'Escape' && find) { e.stopPropagation(); narrow(item.name, ''); } }}
                    />
                    {find && (
                      <button type="button" className="icon-btn sm" title={t('connFindClear')} aria-label={t('connFindClear')} onClick={() => narrow(item.name, '')}>
                        <IconX size={12} />
                      </button>
                    )}
                  </label>
                  {find.trim() && <span className="conn-find-count" data-find-count>{t('connFindCount', { shown: String(shown.size), total: String(all.length) })}</span>}
                </div>
              )}
              {shown.size === 0 && all.length > 0 && <div className="conn-find-none">{t('connFindNone')}</div>}
              {all.map((card, n) => {
                if (!shown.has(card)) return null;
                // In a long list a card is one line until the member opens it or has it in hand.
                const held = inHand(card);
                const open = !long || held || opened.includes(card.uid) || kept.includes(card.uid);
                const title = String(card.values.name ?? '').trim();
                const tried = test === item.name ? testOf(item, card, open) : null;
                const toggle = long && !held ? () => toggleCard(card.uid) : undefined;
                return (
                  <div key={card.uid} className={`conn-card${open ? '' : ' closed'}`} data-card={card.uid} data-open={open} data-test-card={tried ? tried.name : undefined}>
                    <div className={`conn-card-head${toggle ? ' can-toggle' : ''}`} onClick={toggle}>
                      {long && (
                        <button
                          type="button" className="icon-btn sm" aria-expanded={open} disabled={!toggle} data-action="card-toggle"
                          title={t(open ? 'connCardClose' : 'connCardOpen')} aria-label={t(open ? 'connCardClose' : 'connCardOpen')}
                          onClick={(e) => { e.stopPropagation(); toggle?.(); }}
                        >
                          {open ? <IconChevronDown size={13} /> : <IconChevron size={13} />}
                        </button>
                      )}
                      <b>{title || `${item.title} · ${t('connRowUntitled', { n: String(n + 1) })}`}</b>
                      {!open && card.values.enabled === false && <span className="tag">{t('toolState_off')}</span>}
                      {!open && <span className="conn-card-sum">{cardWords(item, card).filter((w) => w !== title).join(' · ')}</span>}
                      <span className="grow" />
                      {!open && tried && <span className="conn-card-test" onClick={(e) => e.stopPropagation()}>{tried.button}</span>}
                      {form.editable && (
                        <button
                          type="button" className="icon-btn sm" title={t('connRemoveRow')} aria-label={t('connRemoveRow')} disabled={busy}
                          onClick={(e) => { e.stopPropagation(); removeCard(item.name, n); }}
                        >
                          <IconX size={13} />
                        </button>
                      )}
                    </div>
                    {open && (
                      <div className="conn-grid">
                        {item.fields.map((f) => input(f, card.values[f.name], (v) => setCard(item.name, n, f.name, v), `${item.name}.${card.uid}.${f.name}`, {
                          set: card.set[f.name], cleared: card.clear.includes(f.name), clear: (on) => clearCard(item.name, n, f.name, on),
                        }))}
                      </div>
                    )}
                    {tried && (open || tried.said) && <div className="conn-test">{open && tried.button}{tried.said}</div>}
                  </div>
                );
              })}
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
      {test === WHOLE && wholeTest()}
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
