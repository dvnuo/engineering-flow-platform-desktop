import { useEffect, useLayoutEffect, useMemo, useRef, useState, type ClipboardEvent, type DragEvent, type KeyboardEvent } from 'react';
import { api, type AgentView, type Attachment, type Command } from '../api';
import {
  abort, attachPasted, chatKey, dropQueued, emptyDraft, fail, getState, moveQueued, queueMessage, send, setDraft, setModel, splitAttachments,
  useStore, useT, type Chat, type Queued,
} from '../store';
import { builtInFor, builtIns, type BuiltIn } from '../commands';
import type { Key } from '../i18n';
import { IconArrowUp, IconChevronDown, IconClip, IconFile, IconGrip, IconStop, IconX } from '../icons';
import { Menu, type MenuItem } from './Common';
import { ComposerFile } from './Images';

const noCommands: Command[] = [];

const queuedType = 'application/x-efp-queued';

/**
 * The messages waiting for the running turn to end, the next one first. With
 * more than one, they can be put in another order: dragged by the row, or
 * moved with the arrow keys on the grip.
 */
function QueuedList({ queued }: { queued: Queued[] }) {
  const t = useT();
  const [dragged, setDragged] = useState('');
  const [slot, setSlot] = useState(-1); // where the dragged one would land: before row `slot`, or after the last
  const movable = queued.length > 1;
  const from = queued.findIndex((q) => q.id === dragged);

  const over = (e: DragEvent<HTMLDivElement>, i: number) => {
    if (!dragged || !e.dataTransfer.types.includes(queuedType)) return;
    e.preventDefault();
    e.dataTransfer.dropEffect = 'move';
    const box = e.currentTarget.getBoundingClientRect();
    setSlot(e.clientY > box.top + box.height / 2 ? i + 1 : i);
  };
  const end = () => {
    setDragged('');
    setSlot(-1);
  };
  const drop = (e: DragEvent<HTMLDivElement>) => {
    if (!dragged || from < 0 || slot < 0) return end();
    e.preventDefault();
    moveQueued(dragged, slot > from ? slot - 1 : slot);
    end();
  };
  // A slot right before or after the dragged row would leave it where it is.
  const shows = (s: number) => dragged !== '' && slot === s && s !== from && s !== from + 1;

  return (
    <div className="queued-list" aria-label={t('queuedTitle')} onDragLeave={(e) => {
      if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setSlot(-1);
    }}>
      {queued.map((q, i) => (
        <div
          key={q.id} title={q.text} draggable={movable}
          className={`queued${movable ? ' movable' : ''}${q.id === dragged ? ' dragging' : ''}${shows(i) ? ' drop-before' : ''}${i === queued.length - 1 && shows(i + 1) ? ' drop-after' : ''}`}
          onDragStart={(e) => {
            e.dataTransfer.setData(queuedType, q.id);
            e.dataTransfer.effectAllowed = 'move';
            setDragged(q.id);
          }}
          onDragOver={(e) => over(e, i)}
          onDrop={drop}
          onDragEnd={end}
        >
          {movable && (
            <button
              type="button" className="queued-grip" title={t('queuedMove')} aria-label={t('queuedMove')}
              onKeyDown={(e) => {
                const step = e.key === 'ArrowUp' ? -1 : e.key === 'ArrowDown' ? 1 : 0;
                if (!step) return;
                e.preventDefault();
                moveQueued(q.id, i + step);
                const grip = e.currentTarget;
                // The row moves; the grip that moved with it keeps the focus.
                requestAnimationFrame(() => {
                  const list = grip.closest('.queued-list');
                  const rows = list ? Array.from(list.querySelectorAll<HTMLButtonElement>('.queued-grip')) : [];
                  rows[Math.max(0, Math.min(rows.length - 1, i + step))]?.focus();
                });
              }}
            >
              <IconGrip size={13} />
            </button>
          )}
          <span className="queued-tag">{t('queuedTag')}</span>
          <span className="queued-text">{q.text || q.files.map((f) => f.name).join(', ')}</span>
          {q.files.length > 0 && q.text && <span className="queued-files"><IconFile size={13} />{q.files.length}</span>}
          <button type="button" className="icon-btn sm" title={t('queuedDrop')} onClick={() => dropQueued(q.id)}><IconX size={13} /></button>
        </div>
      ))}
    </div>
  );
}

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

/**
 * Where the user writes. What is written stays with its conversation while
 * the user looks at another one; files can be picked, dropped on the window
 * or pasted; while a turn runs, what is sent waits for it to end.
 */
export function Composer({ agent, chat, session }: { agent: AgentView; chat: Chat; session: string }) {
  const t = useT();
  const key = chatKey(agent.name, session);
  const draft = useStore((s) => s.drafts[key]) ?? emptyDraft;
  const { text, files } = draft;
  const [pick, setPick] = useState(0);
  const [menuOff, setMenuOff] = useState(false); // the user closed the slash menu with Escape
  const single = useStore((s) => s.single !== null);
  const area = useRef<HTMLTextAreaElement>(null);
  const commands = useStore((s) => s.commands[agent.name]) ?? noCommands;
  const models = useStore((s) => s.models[agent.name]);
  const seed = useStore((s) => s.seed);
  const lang = useStore((s) => s.lang);
  const seeded = useRef(seed.nonce);

  // The draft as it is now: a handler may run before the next render.
  const current = () => getState().drafts[key] ?? emptyDraft;
  const setText = (value: string) => setDraft(key, { ...current(), text: value });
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

  useEffect(() => {
    const el = area.current;
    el?.focus();
    el?.setSelectionRange(el.value.length, el.value.length);
  }, []);

  useLayoutEffect(() => {
    const el = area.current;
    if (!el) return;
    el.style.height = 'auto';
    el.style.height = `${Math.min(el.scrollHeight, 260)}px`;
  }, [text]);

  // Everything "/" can call: the app's own commands, then what the server lists.
  const entries = useMemo(() => {
    const own: Entry[] = builtIns.filter((c) => !(c.mainOnly && single)).map((c) => ({
      name: c.name, about: t(c.about), takes: c.takes ? t(c.takes) : '', group: 'slashCommands', also: c.aliases ?? [], own: c,
    }));
    const taken = new Set(builtIns.flatMap((c) => [c.name, ...(c.aliases ?? [])]));
    const served: Entry[] = commands
      .filter((c) => !taken.has(c.name.toLowerCase()))
      .map((c) => ({ name: c.name, about: c.description, takes: '', group: groupOf(c.source), also: [] }));
    return [...own, ...served];
  }, [commands, lang, single]); // eslint-disable-line react-hooks/exhaustive-deps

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

  const canSend = (text.trim().length > 0 || files.length > 0) && agent.sandbox !== 'missing';

  const submit = () => {
    // The app's own commands do not wait for a turn to end: /undo stops one.
    const own = builtInFor(text);
    if (own && files.length === 0) {
      setText('');
      void own.command.run(own.args, t);
      return;
    }
    if (!canSend) return;
    const message = text;
    // A pasted picture's preview is the page's own and goes no further.
    const attached = files.map(({ preview, ...file }) => {
      if (preview) URL.revokeObjectURL(preview);
      return file;
    });
    setDraft(key, emptyDraft);
    // While a turn runs, the message waits for it to end.
    if (chat.busy) queueMessage(message, attached);
    else void send(message, attached);
  };

  // What the user said last in this conversation, without its files.
  const lastSaid = () => {
    for (let i = chat.messages.length - 1; i >= 0; i--) {
      const m = chat.messages[i];
      if (m.role !== 'user') continue;
      const said = m.parts.filter((p) => p.type === 'text').map((p) => p.text ?? '').join('\n');
      return splitAttachments(said).body;
    }
    return '';
  };

  const onKeyDown = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.nativeEvent.isComposing || e.keyCode === 229) return; // an input method is still composing
    if (e.key === 'Escape' && !menuOpen && chat.busy) {
      e.preventDefault();
      void abort();
      return;
    }
    // An empty box takes back what was said last, to change it and send it again.
    if (e.key === 'ArrowUp' && !text && files.length === 0 && !menuOpen) {
      const said = lastSaid();
      if (said) {
        e.preventDefault();
        setText(said);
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
    if (e.key === 'Enter' && !e.shiftKey) {
      e.preventDefault();
      submit();
    }
  };

  const attach = async () => {
    try {
      const picked = await api.AttachFiles(agent.name);
      const old = current().files;
      if (picked?.length) setFiles([...old, ...picked.filter((p) => !old.some((o) => o.path === p.path))]);
    } catch (e) {
      fail(e);
    }
    area.current?.focus();
  };

  // A pasted screenshot or copied file is attached. Text that comes with a
  // picture of itself (cells copied from a spreadsheet) is pasted as text.
  const onPaste = (e: ClipboardEvent<HTMLTextAreaElement>) => {
    const pasted = [...e.clipboardData.files];
    if (pasted.length === 0 || e.clipboardData.getData('text/plain')) return;
    e.preventDefault();
    void attachPasted(agent.name, session, pasted);
  };

  const unattach = (path: string) => {
    const gone = current().files.find((x) => x.path === path);
    if (gone?.preview) URL.revokeObjectURL(gone.preview);
    setFiles(current().files.filter((x) => x.path !== path));
  };

  const modelItems: MenuItem[] = [];
  let modelLabel = t('model');
  if (models) {
    const fallback = models.items.find((m) => m.id === models.default);
    const current = models.items.find((m) => m.id === agent.model);
    modelLabel = current?.name ?? fallback?.name ?? t('defaultModel');
    modelItems.push({
      label: t('defaultModel'), hint: fallback?.name, checked: !current,
      onSelect: () => void setModel(agent.name, ''),
    });
    let provider = '';
    for (const m of models.items) {
      if (m.provider !== provider) {
        provider = m.provider;
        modelItems.push({ label: m.providerName, heading: true });
      }
      modelItems.push({ label: m.name, checked: m.id === agent.model, onSelect: () => void setModel(agent.name, m.id) });
    }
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
      {chat.queued.length > 0 && <QueuedList queued={chat.queued} />}
      <div className="composer">
        {files.length > 0 && (
          <div className="attachments">
            {files.map((f) => (
              <ComposerFile key={f.path} agent={agent.name} name={f.name} path={f.path} preview={f.preview} onRemove={() => unattach(f.path)} />
            ))}
          </div>
        )}
        <textarea
          ref={area} rows={1} value={text} spellCheck={false}
          placeholder={chat.busy ? t('placeholderBusy') : t('placeholder', { agent: agent.name })}
          onChange={(e) => change(e.target.value)}
          onKeyDown={onKeyDown}
          onPaste={onPaste}
        />
        <div className="composer-bar">
          <button type="button" className="icon-btn" title={t('attach')} onClick={() => void attach()}><IconClip /></button>
          <Menu items={modelItems} className="model-btn" up title={t('model')} disabled={!models}>
            <span>{modelLabel}</span>
            <IconChevronDown size={14} />
          </Menu>
          <span className="grow" />
          {chat.busy && canSend && (
            <button type="button" className="send queue" title={t('queueSend')} onClick={submit}><IconArrowUp /></button>
          )}
          {chat.busy ? (
            <button type="button" className="send stop" title={`${t('stopTurn')} (Esc)`} onClick={() => void abort()}><IconStop /></button>
          ) : (
            <button type="button" className="send" title={t('send')} disabled={!canSend} onClick={submit}><IconArrowUp /></button>
          )}
        </div>
      </div>
    </div>
  );
}
