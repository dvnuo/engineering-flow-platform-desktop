import { useEffect, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent } from 'react';
import { api, type AgentView, type Attachment, type Command } from '../api';
import { abort, fail, send, setModel, useStore, useT, type Chat } from '../store';
import { builtInFor, builtIns, type BuiltIn } from '../commands';
import type { Key } from '../i18n';
import { IconArrowUp, IconChevronDown, IconClip, IconFile, IconStop, IconX } from '../icons';
import { Menu, type MenuItem } from './Common';

const noCommands: Command[] = [];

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

export function Composer({ agent, chat }: { agent: AgentView; chat: Chat }) {
  const t = useT();
  const [text, setText] = useState('');
  const [files, setFiles] = useState<Attachment[]>([]);
  const [pick, setPick] = useState(0);
  const [menuOff, setMenuOff] = useState(false); // the user closed the slash menu with Escape
  const area = useRef<HTMLTextAreaElement>(null);
  const commands = useStore((s) => s.commands[agent.name]) ?? noCommands;
  const models = useStore((s) => s.models[agent.name]);
  const seed = useStore((s) => s.seed);
  const lang = useStore((s) => s.lang);
  const seeded = useRef(seed.nonce);

  // A suggestion chip or an undone message fills the box; the user still decides to send.
  useEffect(() => {
    if (seed.nonce !== seeded.current) {
      seeded.current = seed.nonce;
      setText(seed.text);
      area.current?.focus();
    }
  }, [seed]);

  useEffect(() => {
    area.current?.focus();
  }, []);

  useLayoutEffect(() => {
    const el = area.current;
    if (!el) return;
    el.style.height = 'auto';
    el.style.height = `${Math.min(el.scrollHeight, 260)}px`;
  }, [text]);

  // Everything "/" can call: the app's own commands, then what the server lists.
  const entries = useMemo(() => {
    const own: Entry[] = builtIns.map((c) => ({
      name: c.name, about: t(c.about), takes: c.takes ? t(c.takes) : '', group: 'slashCommands', also: c.aliases ?? [], own: c,
    }));
    const taken = new Set(builtIns.flatMap((c) => [c.name, ...(c.aliases ?? [])]));
    const served: Entry[] = commands
      .filter((c) => !taken.has(c.name.toLowerCase()))
      .map((c) => ({ name: c.name, about: c.description, takes: '', group: groupOf(c.source), also: [] }));
    return [...own, ...served];
  }, [commands, lang]); // eslint-disable-line react-hooks/exhaustive-deps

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

  const canSend = text.trim().length > 0 && !chat.busy && agent.sandbox !== 'missing';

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
    const attached = files;
    setText('');
    setFiles([]);
    void send(message, attached);
  };

  const onKeyDown = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.nativeEvent.isComposing || e.keyCode === 229) return; // an input method is still composing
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
      if (picked?.length) setFiles((old) => [...old, ...picked.filter((p) => !old.some((o) => o.path === p.path))]);
    } catch (e) {
      fail(e);
    }
    area.current?.focus();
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
      <div className="composer">
        {files.length > 0 && (
          <div className="attachments">
            {files.map((f) => (
              <span key={f.path} className="file-chip" title={f.path}>
                <IconFile size={14} />
                {f.name}
                <button type="button" className="chip-x" aria-label={t('delete')} onClick={() => setFiles(files.filter((x) => x.path !== f.path))}>
                  <IconX size={12} />
                </button>
              </span>
            ))}
          </div>
        )}
        <textarea
          ref={area} rows={1} value={text} spellCheck={false}
          placeholder={t('placeholder', { agent: agent.name })}
          onChange={(e) => change(e.target.value)}
          onKeyDown={onKeyDown}
        />
        <div className="composer-bar">
          <button type="button" className="icon-btn" title={t('attach')} onClick={() => void attach()}><IconClip /></button>
          <Menu items={modelItems} className="model-btn" up title={t('model')} disabled={!models}>
            <span>{modelLabel}</span>
            <IconChevronDown size={14} />
          </Menu>
          <span className="grow" />
          {chat.busy ? (
            <button type="button" className="send stop" title={t('stopTurn')} onClick={() => void abort()}><IconStop /></button>
          ) : (
            <button type="button" className="send" title={t('send')} disabled={!canSend} onClick={submit}><IconArrowUp /></button>
          )}
        </div>
      </div>
    </div>
  );
}
