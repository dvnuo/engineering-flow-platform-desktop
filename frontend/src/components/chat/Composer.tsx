import { useEffect, useLayoutEffect, useMemo, useRef, useState, type ClipboardEvent, type KeyboardEvent } from 'react';
import { api, type AgentView, type Attachment, type Command, type Model } from '../../api';
import {
  abort, asSent, asTyped, asWritten, attachPasted, chatKey, clearDraft, compactChat, contextUse, dropPreview, dropQueued, editQueued, effortLabel, effortOf, emptyDraft, fail,
  getState, modelChoices, modelOf, queueMessage, send, sendQueued, setDraft, setEffort, setModel, splitAttachments, undoDraft, useStore, useT, type Chat,
} from '../../store';
import { builtInFor, builtIns, type BuiltIn } from '../../commands';
import { levelOf, ownRules, setLevel } from '../../store';
import { useChatLook } from '../../chatlook';
import { newPaste, PASTE_THRESHOLD } from '../../pastedText';
import { mergeQuotes } from '../../quotes';
import { isMac } from '../../platform';
import type { Key } from '../../i18n';
import { LEVELS, type Level } from '../../api';
import { IconArrowUp, IconEdit, IconFile, IconFolder, IconList, IconPlus, IconQuote, IconRocket, IconShield, IconSparkles, IconStop, IconX } from '../../icons';
import { Menu, type MenuItem } from '../Common';
import { ComposerFile } from './Images';
import { PasteChip, pasteLabel } from './PastedText';
import { Quoted } from './Quote';
import { changedEnd, useUndoStep } from './typing';
import { shownName } from '../../names';
import { errandEvent } from '../../errandEvents';

const noCommands: Command[] = [];
const noLevels: string[] = [];

/** One line of the slash menu: a command the app carries out, or one the server runs. */
interface Entry {
  name: string;
  about: string;
  takes: string;
  group: Key;
  also: string[]; // other names it answers to
  own?: BuiltIn; // set for a command of the app
}

const groupOrder: Key[] = ['slashCommands', 'skills', 'slashMcp'];

function groupOf(source: string | undefined): Key {
  if (source === 'command') return 'slashCommands';
  if (source === 'mcp') return 'slashMcp';
  return 'skills';
}

/** 84k, 1M: a count of tokens as Claude Code shows one. */
function tokensShort(n: number): string {
  if (n >= 1e6) return `${+(n / 1e6).toFixed(1)}M`;
  if (n >= 1e3) return `${Math.round(n / 1e3)}k`;
  return String(n);
}

/**
 * How full the context window is, as a ring beside the model; its menu gives
 * the numbers and compacts the conversation.
 */
function ContextGauge({ agent, session, busy }: { agent: string; session: string; busy: boolean }) {
  const t = useT();
  // Each on its own: a selector must give back the same value while nothing changed.
  const used = useStore((s) => contextUse(s, agent, session).used);
  const window = useStore((s) => contextUse(s, agent, session).window);
  if (used <= 0) return null;
  const share = window > 0 ? Math.min(1, used / window) : 0;
  const percent = Math.round(share * 100);
  const summary = window > 0
    ? t('contextUsed', { used: tokensShort(used), window: tokensShort(window), percent: String(percent) })
    : t('contextUsedOnly', { used: tokensShort(used) });
  const level = share >= 0.95 ? 'full' : share >= 0.8 ? 'high' : '';
  const r = 6.5;
  const around = 2 * Math.PI * r;
  const items: MenuItem[] = [
    { label: t('contextTitle'), heading: true },
    { label: summary, disabled: true, name: 'context-numbers' },
    { label: '', divider: true },
    { label: t('contextCompact'), hint: '/compact', disabled: busy, name: 'context-compact', onSelect: () => void compactChat() },
  ];
  return (
    <Menu items={items} className={`context-btn ${level}`} up align="right" title={summary} data={{ 'data-percent': String(percent) }}>
      <svg width="16" height="16" viewBox="0 0 16 16" aria-hidden="true">
        <circle cx="8" cy="8" r={r} className="context-track" />
        <circle
          cx="8" cy="8" r={r} className="context-fill"
          strokeDasharray={`${around * share} ${around}`} transform="rotate(-90 8 8)"
        />
      </svg>
      {window > 0 && <span className="context-percent">{percent}%</span>}
    </Menu>
  );
}

/**
 * Where the user writes. What is written stays with its conversation while
 * the user looks at another one; files and folders can be picked, dropped on
 * the window or pasted. What is sent while a turn runs waits above the box
 * for the turn to end, where it can be changed, sent at once or taken off.
 */
/** Each level's name and what it does. */
const levelWords: Record<Level, [Key, Key]> = {
  plan: ['levelPlan', 'levelPlanHint'],
  ask: ['levelAsk', 'levelAskHint'],
  edits: ['levelEdits', 'levelEditsHint'],
  auto: ['levelAuto', 'levelAutoHint'],
  bypass: ['levelBypass', 'levelBypassHint'],
};

function levelIcon(level: Level, size: number) {
  switch (level) {
    case 'plan': return <IconList size={size} />;
    case 'ask': return <IconShield size={size} />;
    case 'edits': return <IconEdit size={size} />;
    case 'auto': return <IconSparkles size={size} />;
    default: return <IconRocket size={size} />;
  }
}

export function Composer({ agent, chat, session }: { agent: AgentView; chat: Chat; session: string }) {
  const t = useT();
  const key = chatKey(agent.name, session);
  const level = useStore(() => levelOf(agent.name, session));
  const own = useStore(() => ownRules(agent.name, session));
  const draft = useStore((s) => s.drafts[key]) ?? emptyDraft;
  const { text, files } = draft;
  const pastes = draft.pastes ?? [];
  const quotes = draft.quotes ?? [];
  const [pick, setPick] = useState(0);
  const [menuOff, setMenuOff] = useState(false); // the user closed the slash menu with Escape
  const single = useStore((s) => s.single !== null);
  const area = useRef<HTMLTextAreaElement>(null);
  const { zoom, width } = useChatLook();
  const commands = useStore((s) => s.commands[agent.name]) ?? noCommands;
  const models = useStore((s) => s.models[agent.name]);
  // The thinking levels of the model a message goes to, and the one it goes with.
  const levels = useStore((s) => modelOf(s, agent.name)?.variants) ?? noLevels;
  const effort = useStore((s) => effortOf(s, agent.name));
  const seed = useStore((s) => s.seed);
  const lang = useStore((s) => s.lang);
  const seeded = useRef(seed.nonce);
  const [copying, setCopying] = useState(false); // a folder is being copied into the project

  // The draft as it is now: a handler may run before the next render.
  const current = () => getState().drafts[key] ?? emptyDraft;
  const step = useUndoStep('typing');
  const setText = (value: string) => {
    const { group, within } = step.of();
    setDraft(key, { ...current(), text: value }, group, within);
  };
  const setFiles = (list: Attachment[]) => setDraft(key, { ...current(), files: list });

  // A suggestion chip, an undone message or a dropped file fills the box; the user still decides to send.
  useEffect(() => {
    if (seed.nonce !== seeded.current) {
      seeded.current = seed.nonce;
      const el = area.current;
      el?.focus();
      el?.setSelectionRange(el.value.length, el.value.length);
    }
  }, [seed]);

  // A conversation that opens gives the box the keys, unless what the
  // assistant waits for has them: Escape there says no, here it stops the turn.
  useEffect(() => {
    const el = area.current;
    if (!el) return;
    const card = document.activeElement?.closest('.permission, .question') ? (document.activeElement as HTMLElement) : null;
    if (!card) el.focus();
    // The caret is after what is written either way: what is typed while the card has the keys lands there.
    el.setSelectionRange(el.value.length, el.value.length);
    if (card && document.activeElement !== card) card.focus({ preventScroll: true });
  }, []);

  useLayoutEffect(() => {
    const el = area.current;
    if (!el) return;
    el.style.height = 'auto';
    el.style.height = `${Math.min(el.scrollHeight, 260)}px`;
  }, [text, zoom, width]);

  // Rewrap an existing draft when the window or side panel changes width.
  useEffect(() => {
    const el = area.current;
    if (!el?.parentElement) return;
    let lastWidth = -1;
    const watch = new ResizeObserver(([entry]) => {
      if (entry.contentRect.width === lastWidth) return;
      lastWidth = entry.contentRect.width;
      el.style.height = 'auto';
      el.style.height = `${Math.min(el.scrollHeight, 260)}px`;
    });
    watch.observe(el.parentElement);
    return () => watch.disconnect();
  }, []);

  // Everything "/" can call: the app's own commands, then what the server lists.
  const entries = useMemo(() => {
    // Typed all the same, a command that would make another conversation says why it does not.
    const own: Entry[] = builtIns.filter((c) => !(c.mainOnly && single) && !(c.another && agent.main)).map((c) => ({
      name: c.name, about: t(c.about), takes: c.takes ? t(c.takes) : '', group: 'slashCommands', also: c.aliases ?? [], own: c,
    }));
    const taken = new Set(builtIns.flatMap((c) => [c.name, ...(c.aliases ?? [])]));
    const served: Entry[] = commands
      .filter((c) => !taken.has(c.name.toLowerCase()))
      .map((c) => ({ name: c.name, about: c.description, takes: '', group: groupOf(c.source), also: [] }));
    return [...own, ...served];
  }, [commands, lang, single, agent.main]); // eslint-disable-line react-hooks/exhaustive-deps

  // The menu shows while the box holds only "/" and part of a name.
  const typed = /^\/([\w.:-]*)$/.exec(text);
  const matches = useMemo(() => {
    if (!typed) return [];
    const q = typed[1].toLowerCase();
    const rank = (e: Entry) => {
      const names = [e.name.toLowerCase(), ...e.also];
      if (names.some((n) => n.startsWith(q))) return 0;
      return names.some((n) => n.includes(q)) ? 1 : -1;
    };
    return entries
      .map((e, i) => ({ e, i, r: rank(e) }))
      .filter((x) => x.r >= 0)
      // Groups keep their order; inside one, names that start with what was typed come first.
      .sort((a, b) => groupOrder.indexOf(a.e.group) - groupOrder.indexOf(b.e.group) || a.r - b.r || a.i - b.i)
      .map((x) => x.e);
  }, [typed?.[1], entries]); // eslint-disable-line react-hooks/exhaustive-deps
  const menuOpen = !!typed && !menuOff && matches.length > 0;
  const chosen = Math.min(pick, Math.max(0, matches.length - 1));

  const change = (value: string) => {
    setText(value);
    setPick(0);
    setMenuOff(false);
  };

  // Picking a command of the app that takes no text runs it, as in OpenCode's
  // own interface; anything else is completed for the user to add to and send.
  const choose = (entry: Entry) => {
    if (entry.own && !entry.own.takes) {
      change('');
      void entry.own.run('', t);
    } else {
      change(`/${entry.name} `);
    }
    area.current?.focus();
  };

  const canSend = (text.trim().length > 0 || files.length > 0 || pastes.length > 0 || quotes.length > 0) && agent.sandbox !== 'missing';

  // A message waits for the turn that runs, but not for one that itself waits
  // for the member (a permission, a question): there it would wait for ever.
  const nowKeys = isMac ? '⌘Enter' : 'Ctrl+Enter';
  const waitsFor = (c: Chat) => c.busy && c.permissions.length === 0 && c.questions.length === 0;
  const waits = waitsFor(chat);

  // now: not to wait for the turn that runs, but to join it.
  const submit = (now = false) => {
    // The app's own commands do not wait for a turn to end: /undo stops one.
    // (What is quoted stays beside the box: such a command takes no message.)
    const own = builtInFor(text);
    if (own && files.length === 0 && pastes.length === 0) {
      setText('');
      void own.command.run(own.args, t);
      return;
    }
    if (!canSend) return;
    const written = current();
    // A pasted picture's preview is the page's own and goes no further.
    const attached = files.map(({ preview, ...file }) => {
      if (preview) URL.revokeObjectURL(preview);
      return file;
    });
    clearDraft(key);
    // While a turn runs the message waits for its end, as in Claude Code. Sent
    // now, it joins the turn: OpenCode reads it at the turn's next step.
    // (The conversation as it is now: a turn may have begun or ended since this was drawn.)
    if (!now && waitsFor(getState().chats[key] ?? chat)) queueMessage(written.text, attached, written.pastes ?? [], written.quotes ?? []);
    else void send(asSent(written.text, written.quotes, written.pastes), attached);
  };

  // What the user said last in this conversation, without its files. A
  // message Spark sent (an errand's outcome) is not theirs to write again.
  const lastSaid = () => {
    for (let i = chat.messages.length - 1; i >= 0; i--) {
      const m = chat.messages[i];
      if (m.role !== 'user' || errandEvent(m)) continue;
      const said = m.parts.filter((p) => p.type === 'text').map((p) => p.text ?? '').join('\n');
      return asTyped(splitAttachments(said).body, commands).again; // includes artifact content for recall
    }
    return '';
  };

  const onKeyDown = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.nativeEvent.isComposing || e.keyCode === 229) return; // an input method is still composing
    // What is written is kept in the store, with the texts pasted beside it,
    // so the store undoes it; the caret goes to where the words changed.
    const mod = isMac ? e.metaKey : e.ctrlKey;
    const letter = e.key.toLowerCase();
    if (mod && !e.altKey && (letter === 'z' || (!isMac && letter === 'y'))) {
      e.preventDefault();
      const was = current().text;
      if (!undoDraft(key, e.shiftKey || letter === 'y')) return;
      const now = current().text;
      if (now !== was) {
        const el = e.currentTarget;
        const at = changedEnd(was, now);
        requestAnimationFrame(() => el.setSelectionRange(at, at));
      }
      return;
    }
    if (e.key === 'Escape' && !menuOpen && chat.busy) {
      e.preventDefault();
      void abort();
      return;
    }
    // An empty box takes back what was said last, to change it and send it again.
    if (e.key === 'ArrowUp' && !text && files.length === 0 && pastes.length === 0 && quotes.length === 0 && !menuOpen) {
      // What still waits comes back first, the last of it.
      if (chat.queue.length > 0) {
        e.preventDefault();
        editQueued(chat.queue[chat.queue.length - 1].id);
        return;
      }
      const said = lastSaid();
      if (said) {
        e.preventDefault();
        const parsed = asWritten(said);
        setDraft(key, { ...current(), text: parsed.text, quotes: mergeQuotes(parsed.quotes), pastes: parsed.pastes });
      }
      return;
    }
    if (menuOpen) {
      if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
        e.preventDefault();
        const step = e.key === 'ArrowDown' ? 1 : -1;
        setPick((chosen + step + matches.length) % matches.length);
        return;
      }
      if (e.key === 'Enter' || e.key === 'Tab') {
        e.preventDefault();
        // Tab only completes the name.
        if (e.key === 'Tab') change(`/${matches[chosen].name} `);
        else choose(matches[chosen]);
        return;
      }
      if (e.key === 'Escape') {
        e.preventDefault();
        setMenuOff(true);
        return;
      }
    }
    if (e.key === 'Tab' && e.shiftKey && !menuOpen && !own) {
      e.preventDefault();
      // Shift+Tab goes through the levels in turn, as in Claude Code.
      setLevel(LEVELS[(LEVELS.indexOf(level) + 1) % LEVELS.length], agent.name, session);
      return;
    }
    if (e.key === 'Enter' && !e.shiftKey) {
      e.preventDefault();
      // With Ctrl (⌘ on a Mac) the message does not wait for the turn that runs.
      submit(isMac ? e.metaKey : e.ctrlKey);
    }
  };

  const addPicked = (picked: Attachment[] | null) => {
    const old = current().files;
    if (picked?.length) setFiles([...old, ...picked.filter((p) => !old.some((o) => o.path === p.path))]);
  };

  const attach = async () => {
    try {
      addPicked(await api.AttachFiles(agent.name));
    } catch (e) {
      fail(e);
    }
    area.current?.focus();
  };

  // A folder from elsewhere is copied into the project, which can take a while.
  const attachFolder = async () => {
    setCopying(true);
    try {
      addPicked(await api.AttachFolder(agent.name, t('attachFolderTitle')));
    } catch (e) {
      fail(e);
    } finally {
      setCopying(false);
    }
    area.current?.focus();
  };

  const plus: MenuItem[] = [
    { label: t('attachFiles'), icon: <IconFile size={15} />, name: 'attach-files', onSelect: () => void attach() },
    { label: t('attachFolder'), hint: t('attachFolderHint'), icon: <IconFolder size={15} />, name: 'attach-folder', onSelect: () => void attachFolder() },
  ];

  // A long text is kept beside the message, as a chip that opens it, and goes
  // with the message whole. A pasted screenshot or copied file is attached.
  // Text that comes with a picture of itself (cells copied from a
  // spreadsheet) is pasted as text.
  const onPaste = (e: ClipboardEvent<HTMLTextAreaElement>) => {
    const content = e.clipboardData.getData('text/plain');
    if (content.trim().length >= PASTE_THRESHOLD) {
      e.preventDefault();
      const el = e.currentTarget;
      const before = current();
      const existing = before.pastes ?? [];
      const start = el.selectionStart;
      setDraft(key, {
        ...before, text: before.text.slice(0, start) + before.text.slice(el.selectionEnd),
        pastes: [...existing, newPaste(existing, content)],
      });
      requestAnimationFrame(() => {
        el.focus();
        el.setSelectionRange(start, start);
      });
      return;
    }
    const pasted = [...e.clipboardData.files];
    if (pasted.length === 0 || e.clipboardData.getData('text/plain')) return;
    e.preventDefault();
    void attachPasted(agent.name, session, pasted);
  };

  const unquote = (quote: string) => {
    setDraft(key, { ...current(), quotes: current().quotes?.filter((q) => q !== quote) });
    area.current?.focus();
  };

  const unattach = (path: string) => {
    const gone = current().files.find((x) => x.path === path);
    if (gone?.preview) dropPreview(gone.preview);
    setFiles(current().files.filter((x) => x.path !== path));
  };

  // One button for the model and its thinking level, as in Claude Code: the
  // menu lists the newest model of each family under its provider's name, the
  // older ones under "More models", and the level in a submenu of its own when
  // the model has levels.
  const menu: MenuItem[] = [];
  let modelLabel = t('model');
  let modelTitle = t('modelMenu');
  if (models) {
    const { fallback, shown, more } = modelChoices(models, agent.model);
    const current = models.items.find((m) => m.id === agent.model);
    const using = current ?? fallback;
    modelLabel = using?.name ?? t('defaultModel');
    if (using) modelTitle = `${t('modelMenu')}: ${using.name} · ${using.providerName}`;
    menu.push({
      label: fallback?.name ?? t('defaultModel'),
      hint: fallback ? `${t(models.platform ? 'modelMainDefault' : 'modelDefault')} · ${fallback.providerName}` : undefined, name: 'model-default',
      checked: !current || current === fallback, onSelect: () => void setModel(agent.name, ''),
    });
    // Under the provider's name, as two providers may offer models of one name.
    const grouped = (list: Model[], item: (m: Model) => MenuItem) => {
      const out: MenuItem[] = [];
      let provider = '';
      for (const m of list) {
        if (m.provider !== provider) {
          provider = m.provider;
          out.push({ label: m.providerName, heading: true });
        }
        out.push(item(m));
      }
      return out;
    };
    // One provider may list a model twice under one name (a dated id beside
    // the plain one): the id tells them apart.
    const twin = (m: Model) => models.items.some((o) => o !== m && o.provider === m.provider && o.name === m.name);
    const hint = (m: Model) => (twin(m) ? m.id.slice(m.provider.length + 1) : undefined);
    menu.push(...grouped(shown, (m) => ({ label: m.name, hint: hint(m), checked: m === current, onSelect: () => void setModel(agent.name, m.id) })));
    if (more.length > 0) {
      const others = grouped(more, (m) => ({ label: m.name, hint: hint(m), onSelect: () => void setModel(agent.name, m.id) }));
      menu.push({ label: t('moreModels'), submenu: others, name: 'more-models' });
    }
  }

  // A level the model lacks gives way to a lower one; the submenu says which
  // it stands in for.
  if (levels.length > 0) {
    const effortItems: MenuItem[] = [];
    for (const level of ['', ...levels]) {
      const standsIn = level === effort && agent.effort && agent.effort !== effort;
      effortItems.push({
        label: effortLabel(level, t), checked: level === effort, name: `effort:${level || 'default'}`,
        hint: standsIn ? t('effortInstead', { level: effortLabel(agent.effort, t) }) : undefined,
        onSelect: () => void setEffort(agent.name, level),
      });
    }
    if (menu.length > 0) menu.push({ label: '', divider: true });
    menu.push({ label: t('effortTitle'), hint: effortLabel(effort, t), submenu: effortItems, name: 'effort' });
  }

  return (
    <div className="composer-wrap">
      {menuOpen && (
        <div className="slash" role="listbox" aria-label={t('slashCommands')}>
          {matches.map((c, i) => (
            <div key={c.name}>
              {(i === 0 || matches[i - 1].group !== c.group) && <div className="slash-title">{t(c.group)}</div>}
              <button
                type="button" role="option" aria-selected={i === chosen}
                className={`slash-item${i === chosen ? ' active' : ''}`}
                ref={i === chosen ? (el) => el?.scrollIntoView({ block: 'nearest' }) : undefined}
                onMouseMove={() => i !== chosen && setPick(i)}
                onMouseDown={(e) => {
                  e.preventDefault();
                  choose(c);
                }}
              >
                <span className="slash-name">/{c.name}{c.takes && <i> {c.takes}</i>}</span>
                <span className="slash-desc">{c.about}</span>
              </button>
            </div>
          ))}
        </div>
      )}
      {chat.queue.length > 0 && (
        <div className="queue" role="group" aria-label={t('queuedHead')}>
          <div className="queue-head">{t(chat.busy ? 'queuedHead' : 'queuedNext')}</div>
          {chat.queue.map((q) => {
            const beside = q.files.length + q.pastes.length;
            // A message of quotes alone shows the first of them.
            const said = q.text.trim() || q.quotes[0]?.replace(/\s+/g, ' ');
            return (
              <div key={q.id} className="queue-row" data-queued={q.id}>
                <span className="queue-text" title={q.text.trim() ? q.text : said}>{said || t('queuedOnlyFiles')}</span>
                {q.quotes.length > 0 && <span className="queue-beside" title={q.quotes.join('\n\n')}><IconQuote size={13} />{q.quotes.length}</span>}
                {beside > 0 && <span className="queue-beside" title={[...q.pastes.map((p) => pasteLabel(p.name, t)), ...q.files.map((f) => f.name)].join('\n')}><IconFile size={13} />{beside}</span>}
                <button type="button" className="btn small ghost" data-action="queued-edit" onClick={() => editQueued(q.id)}>{t('editMessage')}</button>
                <button type="button" className="btn small ghost" data-action="queued-send" title={t('sendNow')} onClick={() => sendQueued(q.id)}>{t('queuedSendNow')}</button>
                <button type="button" className="icon-btn sm" data-action="queued-remove" title={t('delete')} aria-label={t('delete')} onClick={() => dropQueued(q.id)}><IconX size={13} /></button>
              </div>
            );
          })}
        </div>
      )}
      <div className="composer">
        {quotes.length > 0 && (
          <div className="quotes" role="group" aria-label={t('quoted')}>
            {quotes.map((q) => <Quoted key={q} text={q} onRemove={() => unquote(q)} />)}
          </div>
        )}
        {pastes.length > 0 && <div className="attachments">{pastes.map((p) => <PasteChip key={p.id} artifact={p} draftKey={key} />)}</div>}
        {files.length > 0 && (
          <div className="attachments">
            {files.map((f) => (
              <ComposerFile key={f.path} agent={agent.name} name={f.name} path={f.path} preview={f.preview} onRemove={() => unattach(f.path)} />
            ))}
          </div>
        )}
        <textarea
          ref={area} rows={1} value={text} spellCheck={false}
          placeholder={waits ? t('placeholderBusy', { keys: nowKeys }) : t('placeholder', { agent: shownName(agent) })}
          onChange={(e) => change(e.target.value)}
          onKeyDown={onKeyDown}
          onPaste={onPaste}
          onCompositionStart={step.onCompositionStart}
          onCompositionEnd={step.onCompositionEnd}
        />
        <div className="composer-bar">
          <Menu items={plus} className="icon-btn plus-btn" up title={t('attach')} disabled={copying}>
            <IconPlus />
          </Menu>
          {copying && <span className="composer-note">{t('attachCopying')}</span>}
          <span className="grow" />
          {chat.busy && canSend && (
            <button
              type="button" className="send steer" data-action="queue-message"
              title={waits ? t('queueMessage', { keys: nowKeys }) : t('sendNow')} onClick={() => submit()}
            >
              <IconArrowUp />
            </button>
          )}
          {chat.busy ? (
            <button type="button" className="send stop" title={`${t('stopTurn')} (Esc)`} onClick={() => void abort()}><IconStop /></button>
          ) : (
            <button type="button" className="send" title={t('send')} disabled={!canSend} onClick={() => submit()}><IconArrowUp /></button>
          )}
        </div>
      </div>
      {/* Outside the box, on the right as in Claude Code: the model with its thinking level, the mode, and how full the context is. */}
      <div className="composer-foot">
        <span className="grow" />
        {/* The level shows beside the model once one is picked; the model's default goes unsaid. */}
        <Menu
          items={menu} className="model-btn" up align="right" title={modelTitle} disabled={menu.length === 0}
          data={{ 'data-effort': levels.length > 0 ? effort : '' }}
        >
          <span className="model-name">{modelLabel}</span>
          {levels.length > 0 && effort && <span className="model-effort">{effortLabel(effort, t)}</span>}
        </Menu>
        {/* An errand's conversation keeps the rules it began with: it has no level. */}
        {!own && (
          <Menu
            items={LEVELS.map((l) => ({
              label: t(levelWords[l][0]),
              title: t(levelWords[l][1]),
              icon: levelIcon(l, 14),
              checked: level === l,
              name: `level:${l}`,
              onSelect: () => setLevel(l, agent.name, session),
            }))}
            className="mode-btn" up align="right"
            title={`${t('permLevel')}: ${t(levelWords[level][0])} — ${t(levelWords[level][1])} (Shift+Tab)`}
            data={{ 'data-level': level, 'data-action': 'level-picker' }}
          >
            {levelIcon(level, 13)}
            <span>{t(levelWords[level][0])}</span>
          </Menu>
        )}
        {session && <ContextGauge agent={agent.name} session={session} busy={chat.busy} />}
      </div>
    </div>
  );
}
